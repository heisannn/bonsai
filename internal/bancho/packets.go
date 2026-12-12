package bancho

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/bot"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// maxMessageRunes truncates chat messages, as bancho.py does.
const maxMessageRunes = 2000

// packetSpec is one client → server packet handler. restricted marks packets
// that are processed even for restricted players.
type packetSpec struct {
	restricted bool
	handle     func(s *Server, ctx context.Context, p *PlayerSession, payload []byte) error
}

var packetTable = map[uint16]packetSpec{
	protocol.PacketChangeAction:            {true, (*Server).handleChangeAction},
	protocol.PacketSendPublicMessage:       {false, (*Server).handlePublicMessage},
	protocol.PacketLogout:                  {true, (*Server).handleLogout},
	protocol.PacketRequestStatusUpdate:     {true, (*Server).handleRequestStatusUpdate},
	protocol.PacketPing:                    {true, func(*Server, context.Context, *PlayerSession, []byte) error { return nil }},
	protocol.PacketSendPrivateMessage:      {false, (*Server).handlePrivateMessage},
	protocol.PacketChannelJoin:             {true, (*Server).handleChannelJoin},
	protocol.PacketChannelPart:             {true, (*Server).handleChannelPart},
	protocol.PacketFriendAdd:               {false, (*Server).handleFriendAdd},
	protocol.PacketFriendRemove:            {false, (*Server).handleFriendRemove},
	protocol.PacketReceiveUpdates:          {true, (*Server).handleReceiveUpdates},
	protocol.PacketSetAwayMessage:          {false, (*Server).handleSetAwayMessage},
	protocol.PacketUserStatsRequest:        {true, (*Server).handleUserStatsRequest},
	protocol.PacketUserPresenceRequest:     {false, (*Server).handleUserPresenceRequest},
	protocol.PacketUserPresenceRequestAll:  {false, (*Server).handleUserPresenceRequestAll},
	protocol.PacketToggleBlockNonFriendDMs: {false, (*Server).handleToggleBlockNonFriendDMs},
}

// dispatch returns false once the session has been removed from the hub.
func (s *Server) dispatch(ctx context.Context, p *PlayerSession, f protocol.Frame) bool {
	spec, ok := packetTable[f.ID]
	s.hub.mu.Lock()
	active := s.hub.byToken[p.Token] == p
	allowed := spec.restricted || !p.restricted()
	s.hub.mu.Unlock()
	if !active || !ok || !allowed {
		return active
	}
	if err := spec.handle(s, ctx, p, f.Payload); err != nil {
		s.logger.Warn("packet handler", "packet", protocol.ClientPacketNames[f.ID], "user_id", p.UserID, "err", err)
	}
	return true
}

// Mod bits that move a player onto the relax/autopilot leaderboards.
const (
	modRelax     int32 = 128
	modAutopilot int32 = 8192
)

// statsMode maps a vanilla mode (0-3) and mods to the user_stats mode:
// relax adds 4 (not for mania), autopilot adds 8 (std only).
func statsMode(vanillaMode uint8, mods int32) uint8 {
	switch {
	case mods&modRelax != 0 && vanillaMode != 3:
		return vanillaMode + 4
	case mods&modAutopilot != 0 && vanillaMode == 0:
		return vanillaMode + 8
	default:
		return vanillaMode
	}
}

func (s *Server) handleChangeAction(ctx context.Context, p *PlayerSession, payload []byte) error {
	a, err := protocol.ReadChangeAction(payload)
	if err != nil {
		return err
	}
	mods := int32(a.Mods)
	s.hub.mu.Lock()
	vanillaChanged := p.Mode != a.Mode
	statsChanged := statsMode(p.Mode, p.Mods) != statsMode(a.Mode, mods)
	player := p.rankPlayer()
	s.hub.mu.Unlock()

	var stats modeStats
	if statsChanged {
		mode := statsMode(a.Mode, mods)
		if p.impersonated() {
			s.syncBanchoModeOnce(ctx, p.UserID, *p.BanchoUserID, int16(mode))
		}
		if stats, err = s.loadStats(ctx, player, mode); err != nil {
			return err
		}
	}
	if vanillaChanged {
		if err := s.q.UpdateSessionMode(ctx, sqlc.UpdateSessionModeParams{Token: p.Token, Mode: int16(a.Mode)}); err != nil {
			s.logger.Warn("update session mode", "user_id", p.UserID, "err", err)
		}
	}

	s.hub.mu.Lock()
	p.Action, p.InfoText, p.MapMD5 = a.Action, a.InfoText, a.MapMD5
	p.Mods, p.Mode, p.MapID = mods, a.Mode, a.MapID
	if a.MapID > 0 || a.MapMD5 != "" {
		p.LastMap = bot.Map{ID: a.MapID, MD5: a.MapMD5, Mode: a.Mode, Mods: mods}
	}
	if statsChanged && p.UseBanchoRank != player.UseBanchoRank {
		s.hub.mu.Unlock()
		s.syncUserRank(ctx, p.UserID)
		return nil
	}
	if statsChanged {
		p.Stats = stats
	}
	if !p.restricted() {
		pkt := p.statsPacket()
		for _, o := range s.hub.byToken {
			o.enqueue(pkt)
		}
	}
	s.hub.mu.Unlock()
	return nil
}

func cleanMessage(text string) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxMessageRunes {
		text = string([]rune(text)[:maxMessageRunes]) + "... (truncated)"
	}
	return text
}

func (s *Server) silencedLocked(p *PlayerSession) bool { return p.SilenceEnd.After(s.now()) }

func (s *Server) handlePublicMessage(ctx context.Context, p *PlayerSession, payload []byte) error {
	r := protocol.NewReader(payload)
	m := protocol.ReadMessage(r)
	if r.Err() != nil {
		return r.Err()
	}
	text := cleanMessage(m.Text)
	if text == "" {
		return nil
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	c := s.hub.channels[m.Recipient]
	if c == nil || s.silencedLocked(p) {
		return nil
	}
	if _, joined := p.JoinedChannels[c.Name]; !joined || !canAccess(p.Privileges, c.WritePriv) {
		return nil
	}
	if bot.Recognizes(text) {
		s.botReplyLocked(ctx, p, text)
		return nil
	}
	pkt := protocol.SendMessage(protocol.Message{Sender: p.Name, Text: text, Recipient: c.Name, SenderID: p.UserID})
	for id := range c.Members {
		for _, o := range s.hub.byUserID[id] {
			if _, joined := o.JoinedChannels[c.Name]; joined && o != p {
				o.enqueue(pkt)
			}
		}
	}
	return nil
}

func (s *Server) handlePrivateMessage(ctx context.Context, p *PlayerSession, payload []byte) error {
	r := protocol.NewReader(payload)
	m := protocol.ReadMessage(r)
	if r.Err() != nil {
		return r.Err()
	}
	text := cleanMessage(m.Text)
	if text == "" {
		return nil
	}
	targetSafe := auth.SafeName(m.Recipient)

	s.hub.mu.Lock()
	if s.silencedLocked(p) {
		s.hub.mu.Unlock()
		return nil
	}
	if targetSafe == s.chatBot.SafeName {
		defer s.hub.mu.Unlock()
		s.botReplyLocked(ctx, p, text)
		return nil
	}
	var targets []*PlayerSession
	for _, ss := range s.hub.byUserID {
		if ss[0].SafeName == targetSafe {
			targets = ss
			break
		}
	}
	if targets != nil {
		defer s.hub.mu.Unlock()
		target := targets[0]
		if target.UserID == p.UserID {
			return nil
		}
		if _, friend := target.Friends[p.UserID]; target.BlockNonFriendDMs && !friend {
			p.enqueue(protocol.UserDMBlocked(target.Name))
			return nil
		}
		pkt := protocol.SendMessage(protocol.Message{Sender: p.Name, Text: text, Recipient: target.Name, SenderID: p.UserID})
		away := ""
		for _, o := range targets {
			o.enqueue(pkt)
			away = cmp.Or(away, o.AwayMessage)
		}
		if away != "" {
			p.enqueue(protocol.SendMessage(protocol.Message{Sender: target.Name, Text: away, Recipient: p.Name, SenderID: target.UserID}))
		}
		return nil
	}
	s.hub.mu.Unlock()

	user, err := s.q.GetUserBySafeName(ctx, targetSafe)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get dm recipient: %w", err)
	}
	if user.ID == p.UserID {
		return nil
	}
	if _, err := s.q.CreateDirectMessage(ctx, sqlc.CreateDirectMessageParams{FromID: p.UserID, ToID: user.ID, Msg: text}); err != nil {
		return fmt.Errorf("store offline dm: %w", err)
	}
	return nil
}

func readString(payload []byte) (string, error) {
	r := protocol.NewReader(payload)
	v := r.String()
	return v, r.Err()
}

func readI32(payload []byte) (int32, error) {
	r := protocol.NewReader(payload)
	v := r.I32()
	return v, r.Err()
}

func (s *Server) handleChannelJoin(_ context.Context, p *PlayerSession, payload []byte) error {
	name, err := readString(payload)
	if err != nil {
		return err
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	c := s.hub.channels[name]
	if c == nil || !canAccess(p.Privileges, c.ReadPriv) {
		return nil
	}
	// Auto-joined channels are already joined; still confirm so the client opens the tab.
	p.enqueue(protocol.ChannelJoinSuccess(name))
	if _, joined := p.JoinedChannels[name]; joined {
		return nil
	}
	p.JoinedChannels[name] = struct{}{}
	if _, member := c.Members[p.UserID]; !member {
		c.Members[p.UserID] = struct{}{}
		s.hub.broadcastChannelInfoLocked(c)
	}
	return nil
}

func (s *Server) handleChannelPart(_ context.Context, p *PlayerSession, payload []byte) error {
	name, err := readString(payload)
	if err != nil {
		return err
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	c := s.hub.channels[name]
	if c == nil {
		return nil
	}
	if _, joined := p.JoinedChannels[name]; !joined {
		return nil
	}
	s.hub.partLocked(p, c)
	return nil
}

func (s *Server) handleLogout(ctx context.Context, p *PlayerSession, _ []byte) error {
	s.hub.mu.Lock()
	if s.now().Sub(p.LoginTime) < logoutGrace {
		s.hub.mu.Unlock()
		return nil
	}
	s.hub.removeLocked(p)
	s.hub.mu.Unlock()
	if err := s.q.DeleteSession(ctx, p.Token); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	s.logger.Info("logout", "user_id", p.UserID)
	return nil
}

// handleRequestStatusUpdate re-reads the player's stats, which osu! (score
// submission) changes outside this process.
func (s *Server) handleRequestStatusUpdate(ctx context.Context, p *PlayerSession, _ []byte) error {
	s.hub.mu.Lock()
	mode := statsMode(p.Mode, p.Mods)
	player := p.rankPlayer()
	s.hub.mu.Unlock()
	stats, err := s.loadStats(ctx, player, mode)
	if err != nil {
		return err
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	p.Stats = stats
	p.enqueue(p.statsPacket())
	return nil
}

func (s *Server) handleFriendAdd(ctx context.Context, p *PlayerSession, payload []byte) error {
	id, err := readI32(payload)
	if err != nil || id == p.UserID {
		return err
	}
	if _, err := s.q.GetUserByID(ctx, id); err != nil {
		if isNoRows(err) {
			return nil
		}
		return fmt.Errorf("get friend: %w", err)
	}
	if err := s.q.AddFriend(ctx, sqlc.AddFriendParams{UserID: p.UserID, FriendID: id}); err != nil {
		return fmt.Errorf("add friend: %w", err)
	}
	s.hub.mu.Lock()
	p.Friends[id] = struct{}{}
	s.hub.mu.Unlock()
	return nil
}

func (s *Server) handleFriendRemove(ctx context.Context, p *PlayerSession, payload []byte) error {
	id, err := readI32(payload)
	if err != nil {
		return err
	}
	if err := s.q.RemoveFriend(ctx, sqlc.RemoveFriendParams{UserID: p.UserID, FriendID: id}); err != nil {
		return fmt.Errorf("remove friend: %w", err)
	}
	s.hub.mu.Lock()
	delete(p.Friends, id)
	s.hub.mu.Unlock()
	return nil
}

func (s *Server) handleReceiveUpdates(_ context.Context, p *PlayerSession, payload []byte) error {
	v, err := readI32(payload)
	if err != nil {
		return err
	}
	if v < 0 || v > 2 {
		return fmt.Errorf("bad presence filter %d", v)
	}
	s.hub.mu.Lock()
	p.PresenceFilter = v
	s.hub.mu.Unlock()
	return nil
}

func (s *Server) handleSetAwayMessage(_ context.Context, p *PlayerSession, payload []byte) error {
	r := protocol.NewReader(payload)
	m := protocol.ReadMessage(r)
	if r.Err() != nil {
		return r.Err()
	}
	s.hub.mu.Lock()
	p.AwayMessage = m.Text
	s.hub.mu.Unlock()
	return nil
}

// enqueueUsers sends build(o) for each requested online, unrestricted user other than p.
func (s *Server) enqueueUsers(p *PlayerSession, ids []int32, build func(*PlayerSession) []byte) {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	for _, id := range ids {
		if id == s.chatBot.UserID {
			p.enqueue(build(s.chatBot))
			continue
		}
		if ss := s.hub.byUserID[id]; ss != nil && id != p.UserID && !ss[0].restricted() {
			p.enqueue(build(ss[0]))
		}
	}
}

func (s *Server) handleUserStatsRequest(_ context.Context, p *PlayerSession, payload []byte) error {
	r := protocol.NewReader(payload)
	ids := r.I32List()
	if r.Err() != nil {
		return r.Err()
	}
	s.enqueueUsers(p, ids, (*PlayerSession).statsPacket)
	return nil
}

func (s *Server) handleUserPresenceRequest(_ context.Context, p *PlayerSession, payload []byte) error {
	r := protocol.NewReader(payload)
	ids := r.I32List()
	if r.Err() != nil {
		return r.Err()
	}
	s.enqueueUsers(p, ids, (*PlayerSession).presencePacket)
	return nil
}

func (s *Server) handleUserPresenceRequestAll(_ context.Context, p *PlayerSession, _ []byte) error {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	p.enqueue(s.chatBot.presencePacket())
	for _, o := range s.hub.sessionsLocked() {
		if o.UserID != p.UserID && !o.restricted() {
			p.enqueue(o.presencePacket())
		}
	}
	return nil
}

func (s *Server) handleToggleBlockNonFriendDMs(_ context.Context, p *PlayerSession, payload []byte) error {
	v, err := readI32(payload)
	if err != nil {
		return err
	}
	s.hub.mu.Lock()
	p.BlockNonFriendDMs = v != 0
	s.hub.mu.Unlock()
	return nil
}
