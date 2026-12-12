package bancho

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/bot"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/osufile"
	"github.com/heisannn/bonsai/internal/ranking"
)

// The virtual player has no login token and never counts as an online session.
func newChatBot(name string) *PlayerSession {
	return &PlayerSession{
		UserID:     2_000_000_000,
		Name:       name,
		SafeName:   auth.SafeName(name),
		Privileges: auth.PrivUnrestricted,
		Country:    "XX",
		InfoText:   "DM !help for commands",
	}
}

// botReplyLocked releases the hub during database, network and calculator work.
func (s *Server) botReplyLocked(ctx context.Context, p *PlayerSession, text string) {
	player := bot.Player{ID: p.UserID, StatsMode: int16(statsMode(p.Mode, p.Mods)), Map: p.LastMap, Impersonated: p.impersonated()}
	app := bot.Bot{
		DB: s.q, OfficialAvailable: s.official.Configured(),
		Files: osufile.Store{DataDir: s.cfg.DataDir, BaseURL: s.cfg.OfficialOsuURL, Client: http.DefaultClient, Logger: s.logger},
	}
	reply, err := func() (string, error) {
		s.hub.mu.Unlock()
		defer s.hub.mu.Lock()
		return app.Reply(ctx, player, text)
	}()
	if err != nil {
		s.logger.Warn("bot command failed", "user_id", player.ID, "err", err)
		if reply == "" {
			reply = "Command failed. Please try again later."
		}
	}
	p.enqueue(protocol.SendMessage(protocol.Message{Sender: s.chatBot.Name, SenderID: s.chatBot.UserID, Recipient: p.Name, Text: cleanMessage(reply)}))
	if err == nil && !player.Impersonated && slices.Equal(strings.Fields(strings.ToLower(text)), []string{"!rank", "toggle"}) {
		s.hub.mu.Unlock()
		s.syncUserRank(ctx, player.ID)
		s.hub.mu.Lock()
	}
}

func (s *Server) loadUserModes(ctx context.Context, userID int32, modes map[uint8]struct{}) (sqlc.User, map[uint8]modeStats, error) {
	user, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return user, nil, err
	}
	player := ranking.PlayerFromUser(user)
	loaded := make(map[uint8]modeStats, len(modes))
	for mode := range modes {
		st, err := s.loadStats(ctx, player, mode)
		if err != nil {
			return user, nil, err
		}
		loaded[mode] = st
	}
	return user, loaded, nil
}

func (s *Server) syncUserRank(ctx context.Context, userID int32) {
	s.hub.mu.Lock()
	if s.hub.rankReloading[userID] {
		s.hub.rankDirty[userID] = true
		s.hub.mu.Unlock()
		return
	}
	s.hub.rankReloading[userID] = true
	defer func() {
		delete(s.hub.rankReloading, userID)
		delete(s.hub.rankDirty, userID)
		s.hub.mu.Unlock()
	}()

	for {
		sessions := s.hub.byUserID[userID]
		if len(sessions) == 0 {
			return
		}
		modes := map[uint8]struct{}{}
		for _, o := range sessions {
			modes[statsMode(o.Mode, o.Mods)] = struct{}{}
		}
		s.hub.rankDirty[userID] = false
		s.hub.mu.Unlock()

		user, loaded, err := s.loadUserModes(ctx, userID, modes)

		s.hub.mu.Lock()
		if s.hub.rankDirty[userID] {
			continue
		}
		if err != nil {
			s.logger.Warn("reload rank", "user_id", userID, "err", err)
			return
		}
		sessions = s.hub.byUserID[userID]
		if len(sessions) == 0 {
			return
		}
		missingMode := false
		for _, o := range sessions {
			o.UseBanchoRank = user.UseBanchoRank
			if _, ok := loaded[statsMode(o.Mode, o.Mods)]; !ok {
				missingMode = true
			}
		}
		if missingMode {
			continue
		}
		for _, o := range sessions {
			o.Stats = loaded[statsMode(o.Mode, o.Mods)]
			pkt := o.statsPacket()
			if o.restricted() {
				o.enqueue(pkt)
				continue
			}
			for _, dst := range s.hub.byToken {
				dst.enqueue(pkt)
			}
		}
		return
	}
}
