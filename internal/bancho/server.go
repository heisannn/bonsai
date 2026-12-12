package bancho

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	banchoapi "github.com/heisannn/bonsai/internal/api/bancho"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/bot"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy"
)

const (
	// maxBodyBytes bounds a request body; spectator frame bundles are the largest packets.
	maxBodyBytes = 8 << 20
	// reloginGrace is how recently a session must have polled to block a second login.
	reloginGrace = 10 * time.Second
	// logoutGrace ignores LOGOUT packets right after login (the client sends
	// one while switching servers).
	logoutGrace = time.Second
)

// Server implements banchoapi.ServerInterface.
type Server struct {
	q        sqlc.Querier
	cfg      config.Config
	logger   *slog.Logger
	official *ppy.Client
	hub      *Hub
	chatBot  *PlayerSession
	now      func() time.Time

	sweepMu   sync.Mutex
	stopSweep context.CancelFunc
	sweepWG   sync.WaitGroup
}

var (
	_ banchoapi.ServerInterface = (*Server)(nil)
	_ do.Shutdowner             = (*Server)(nil)
)

// NewServer returns a Server with no channels loaded; call LoadChannels.
// official reads osu.ppy.sh for impersonation logins; nil disables them.
func NewServer(q sqlc.Querier, cfg config.Config, logger *slog.Logger, official *ppy.Client) *Server {
	return &Server{q: q, cfg: cfg, logger: logger, official: official, hub: NewHub(), chatBot: newChatBot(bot.Name), now: time.Now}
}

// Hub exposes the in-memory state.
func (s *Server) Hub() *Hub { return s.hub }

// LoadChannels initializes chat before the server starts accepting logins.
func (s *Server) LoadChannels(ctx context.Context) error {
	// Preserve the existing player's name and DM routing on older installations.
	taken, err := s.q.UsernameExists(ctx, auth.SafeName(bot.Name))
	if err != nil {
		return fmt.Errorf("check bot name: %w", err)
	}
	if taken {
		// Registration disallows dots, so this alias cannot belong to a player.
		s.chatBot = newChatBot("Bonsai.Bot")
	}
	rows, err := s.q.ListChannels(ctx)
	if err != nil {
		return fmt.Errorf("list channels: %w", err)
	}
	chs := make([]ChannelState, 0, len(rows))
	for _, r := range rows {
		chs = append(chs, ChannelState{
			Name:      r.Name,
			Topic:     r.Topic,
			AutoJoin:  r.AutoJoin,
			ReadPriv:  auth.Privileges(r.ReadPriv),
			WritePriv: auth.Privileges(r.WritePriv),
		})
	}
	s.hub.SetChannels(chs)
	return nil
}

// SweepStale logs out sessions that have not polled within maxIdle.
func (s *Server) SweepStale(ctx context.Context, maxIdle time.Duration) {
	cutoff := s.now().Add(-maxIdle)
	var stale []*PlayerSession
	s.hub.mu.Lock()
	for _, p := range s.hub.byToken {
		if p.LastSeen.Before(cutoff) {
			stale = append(stale, p)
			s.hub.removeLocked(p)
		}
	}
	s.hub.mu.Unlock()
	for _, p := range stale {
		if err := s.q.DeleteSession(ctx, p.Token); err != nil {
			s.logger.Warn("delete stale session", "user_id", p.UserID, "err", err)
		}
	}
}

// StartSweeper runs SweepStale every interval until Shutdown. Calls after the
// first are no-ops.
func (s *Server) StartSweeper(interval, maxIdle time.Duration) {
	s.sweepMu.Lock()
	defer s.sweepMu.Unlock()
	if s.stopSweep != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.stopSweep = cancel
	s.sweepWG.Go(func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.SweepStale(ctx, maxIdle)
			}
		}
	})
}

// Shutdown stops the sweeper and waits for it to exit.
func (s *Server) Shutdown() {
	s.sweepMu.Lock()
	if s.stopSweep != nil {
		s.stopSweep()
	}
	s.sweepMu.Unlock()
	s.sweepWG.Wait()
}

func setProcessTime(c *echo.Context, start time.Time) {
	ms := float64(time.Since(start).Microseconds()) / 1000
	c.Response().Header().Set("process-time", fmt.Sprintf("%.2f", ms))
}

func writePackets(c *echo.Context, start time.Time, body []byte) error {
	setProcessTime(c, start)
	return c.Blob(http.StatusOK, "application/octet-stream", body)
}

func concat(pkts ...[]byte) []byte { return bytes.Join(pkts, nil) }

func restartPackets() []byte {
	return concat(protocol.Notification("Server has restarted."), protocol.Restart(0))
}

// Register mounts srv's handlers on e. POST / gets postBanchoHeaderMiddleware
// so header problems get Bancho's answers instead of the generated binder's 400.
func Register(e *echo.Echo, srv *Server) {
	banchoapi.RegisterHandlersWithOptions(e, srv, banchoapi.RegisterHandlersOptions{
		OperationMiddlewares: map[string][]echo.MiddlewareFunc{
			"postBancho": {postBanchoHeaderMiddleware()},
		},
	})
	e.GET("/internal/state", srv.GetInternalState)
}

// postBanchoHeaderMiddleware rejects a User-Agent other than "osu!" with 422,
// and answers an osu-token that is not a UUID (a token from another server)
// with RESTART, like an unknown session.
func postBanchoHeaderMiddleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			start := time.Now()
			if c.Request().Header.Get("User-Agent") != string(banchoapi.PostBanchoParamsUserAgentOsu) {
				return validationError(c, start)
			}
			if raw := c.Request().Header.Get("osu-token"); raw != "" {
				if _, err := uuid.Parse(raw); err != nil {
					return writePackets(c, start, restartPackets())
				}
			}
			return next(c)
		}
	}
}

// PostBancho handles login (no osu-token) and packet exchange (osu-token).
func (s *Server) PostBancho(c *echo.Context, params banchoapi.PostBanchoParams) error {
	start := time.Now()
	body, err := io.ReadAll(http.MaxBytesReader(c.Response(), c.Request().Body, maxBodyBytes))
	if err != nil {
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "request body too large")
	}
	ctx := c.Request().Context()
	if params.OsuToken == nil {
		token, out, err := s.login(ctx, body, params)
		if err != nil {
			return err
		}
		c.Response().Header().Set("cho-token", token)
		return writePackets(c, start, out)
	}
	return writePackets(c, start, s.poll(ctx, *params.OsuToken, body))
}

func validationError(c *echo.Context, start time.Time) error {
	var loc0, loc1 banchoapi.ValidationError_Loc_Item
	_ = loc0.FromValidationErrorLoc0("header")
	_ = loc1.FromValidationErrorLoc0("User-Agent")
	setProcessTime(c, start)
	return c.JSON(http.StatusUnprocessableEntity, banchoapi.ValidationErrorResponse{
		Detail: []banchoapi.ValidationError{{
			Loc:  []banchoapi.ValidationError_Loc_Item{loc0, loc1},
			Msg:  "Input should be 'osu!'",
			Type: "literal_error",
		}},
	})
}

// poll syncs the session with the database, dispatches the client's packets
// and returns its queued output.
func (s *Server) poll(ctx context.Context, token uuid.UUID, body []byte) []byte {
	p := s.hub.get(token)
	if p == nil {
		return restartPackets()
	}
	// The osu! service may revoke the session row; treat that as a logout.
	rows, err := s.q.TouchSession(ctx, p.Token)
	if err != nil {
		s.logger.Warn("touch session", "user_id", p.UserID, "err", err)
	} else if rows == 0 {
		s.hub.remove(p)
		return restartPackets()
	}
	s.refreshUser(ctx, p)

	frames, err := protocol.ReadFrames(body)
	if err != nil {
		s.logger.Warn("malformed packet stream", "user_id", p.UserID, "err", err)
	}
	for _, f := range frames {
		if !s.dispatch(ctx, p, f) {
			break
		}
	}

	s.hub.mu.Lock()
	p.LastSeen = s.now()
	out := bytes.Clone(p.queue.Bytes())
	p.queue.Reset()
	s.hub.mu.Unlock()
	return out
}

// refreshUser reloads privileges and silence, which the osu! service changes
// (e.g. restricting on a bad replay). A newly restricted player is told so,
// leaves channels it can no longer read, and disappears for everyone else.
func (s *Server) refreshUser(ctx context.Context, p *PlayerSession) {
	u, err := s.q.GetUserByID(ctx, p.UserID)
	if err != nil {
		s.logger.Warn("refresh user", "user_id", p.UserID, "err", err)
		return
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	wasRestricted := p.restricted()
	p.Privileges = auth.Privileges(u.Privileges)
	p.UseBanchoRank = u.UseBanchoRank
	if u.SilenceEnd != nil {
		p.SilenceEnd = *u.SilenceEnd
	}
	if wasRestricted || !p.restricted() {
		return
	}
	p.enqueue(protocol.AccountRestricted())
	for name := range p.JoinedChannels {
		if c, ok := s.hub.channels[name]; ok && !canAccess(p.Privileges, c.ReadPriv) {
			s.hub.partLocked(p, c)
			p.enqueue(protocol.ChannelKick(name))
		}
	}
	logout := protocol.UserLogout(p.UserID)
	for _, o := range s.hub.byToken {
		if o.UserID != p.UserID {
			o.enqueue(logout)
		}
	}
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
