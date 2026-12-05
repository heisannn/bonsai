package bancho

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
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

// dispatch runs one packet. Unknown packets are skipped; handler errors are
// logged so one bad packet does not drop the rest of the request.
func (s *Server) dispatch(ctx context.Context, p *PlayerSession, f protocol.Frame) {
	spec, ok := packetTable[f.ID]
	if !ok {
		return
	}
	s.hub.mu.Lock()
	allowed := spec.restricted || !p.restricted()
	s.hub.mu.Unlock()
	if !allowed {
		return
	}
	if err := spec.handle(s, ctx, p, f.Payload); err != nil {
		s.logger.Warn("packet handler", "packet", protocol.ClientPacketNames[f.ID], "user_id", p.UserID, "err", err)
	}
}

func (s *Server) handleChangeAction(ctx context.Context, p *PlayerSession, payload []byte) error {
	a, err := protocol.ReadChangeAction(payload)
	if err != nil {
		return err
	}
	s.hub.mu.Lock()
	modeChanged := p.Mode != a.Mode
	s.hub.mu.Unlock()

	var stats modeStats
	if modeChanged {
		if stats, err = s.loadStats(ctx, p.UserID, a.Mode); err != nil {
			return err
		}
	}

	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	p.Action, p.InfoText, p.MapMD5 = a.Action, a.InfoText, a.MapMD5
	p.Mods, p.Mode, p.MapID = int32(a.Mods), a.Mode, a.MapID
	if modeChanged {
		p.Stats = stats
	}
	if !p.restricted() {
		pkt := p.statsPacket()
		for _, o := range s.hub.byUserID {
			o.enqueue(pkt)
		}
	}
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

func (s *Server) handlePublicMessage(_ context.Context, p *PlayerSession, payload []byte) error {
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
	if _, joined := c.Members[p.UserID]; !joined || !canAccess(p.Privileges, c.WritePriv) {
		return nil
	}
	pkt := protocol.SendMessage(protocol.Message{Sender: p.Name, Text: text, Recipient: c.Name, SenderID: p.UserID})
	for id := range c.Members {
		if o := s.hub.byUserID[id]; o != nil && o != p {
			o.enqueue(pkt)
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
	var target *PlayerSession
	for _, o := range s.hub.byUserID {
		if o.SafeName == targetSafe {
			target = o
			break
		}
	}
	if target != nil {
		defer s.hub.mu.Unlock()
		if target == p {
			return nil
		}
		if _, friend := target.Friends[p.UserID]; target.BlockNonFriendDMs && !friend {
			p.enqueue(protocol.UserDMBlocked(target.Name))
			return nil
		}
		target.enqueue(protocol.SendMessage(protocol.Message{Sender: p.Name, Text: text, Recipient: target.Name, SenderID: p.UserID}))
		if target.AwayMessage != "" {
			p.enqueue(protocol.SendMessage(protocol.Message{Sender: target.Name, Text: target.AwayMessage, Recipient: p.Name, SenderID: target.UserID}))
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
	if _, joined := c.Members[p.UserID]; joined {
		return nil
	}
	c.Members[p.UserID] = struct{}{}
	p.JoinedChannels[name] = struct{}{}
	p.enqueue(protocol.ChannelJoinSuccess(name))
	s.hub.broadcastChannelInfoLocked(c)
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
	if _, joined := c.Members[p.UserID]; !joined {
		return nil
	}
	delete(c.Members, p.UserID)
	delete(p.JoinedChannels, name)
	s.hub.broadcastChannelInfoLocked(c)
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

func (s *Server) handleRequestStatusUpdate(_ context.Context, p *PlayerSession, _ []byte) error {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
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
		if o := s.hub.byUserID[id]; o != nil && o != p && !o.restricted() {
			p.enqueue(build(o))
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
	for _, o := range s.hub.sessionsLocked() {
		if o != p && !o.restricted() {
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
