package bancho

import (
	"context"
	"net/http"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/bot"
	"github.com/heisannn/bonsai/internal/osufile"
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
	player := bot.Player{ID: p.UserID, StatsMode: int16(statsMode(p.Mode, p.Mods)), Map: p.LastMap}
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
}
