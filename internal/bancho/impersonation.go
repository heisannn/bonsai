package bancho

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/bot"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/impersonate"
	"github.com/heisannn/bonsai/internal/ppy"
)

var allModes = []int16{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}

const impersonationPrivileges = auth.PrivUnrestricted | auth.PrivVerified | auth.PrivSupporter

func loginRejected(token, msg string) *loginError {
	return &loginError{token, concat(protocol.UserID(-1), protocol.Notification(msg))}
}

func (s *Server) impersonationUser(ctx context.Context, req loginRequest, target string) (
	sqlc.User, *ppy.User, *loginError, error) {
	if !s.official.Configured() {
		return sqlc.User{}, nil, loginRejected("impersonation-unavailable",
			"Bancho impersonation needs OSU_API_CLIENT_ID and OSU_API_CLIENT_SECRET on the server."), nil
	}
	bu, err := s.official.GetUser(ctx, target, ppy.ModeNames[0])
	if errors.Is(err, ppy.ErrNotFound) {
		return sqlc.User{}, nil, loginRejected("bancho-user-not-found", "Bancho user not found: "+target), nil
	}
	if err != nil {
		s.logger.Warn("bancho user lookup failed", "target", target, "err", err)
		return sqlc.User{}, nil, loginRejected("bancho-unavailable", "Could not reach osu.ppy.sh; try again later."), nil
	}

	if name := auth.SafeName(bu.Username); name == s.chatBot.SafeName || name == auth.SafeName(bot.Name) {
		return sqlc.User{}, nil, loginRejected("reserved-name", "That name is reserved for BonsaiBot."), nil
	}
	country := strings.ToUpper(strings.TrimSpace(bu.CountryCode))
	if !protocol.KnownCountry(country) {
		country = "XX"
	}
	safe := impersonate.Prefix + auth.SafeName(bu.Username)
	user, err := s.q.GetUserBySafeName(ctx, safe)
	switch {
	case isNoRows(err):
		hash, err := auth.HashPasswordMD5(req.PasswordMD5)
		if err != nil {
			return sqlc.User{}, nil, nil, fmt.Errorf("hash password: %w", err)
		}
		user, err = s.q.CreateImpersonationUser(ctx, sqlc.CreateImpersonationUserParams{
			Name: bu.Username, SafeName: safe, Email: safe + "@impersonate.invalid", PwBcrypt: hash,
			Privileges: int32(impersonationPrivileges), Country: country, BanchoUserID: &bu.ID,
		})
		if err != nil {
			return sqlc.User{}, nil, nil, fmt.Errorf("create impersonation user: %w", err)
		}
	case err != nil:
		return sqlc.User{}, nil, nil, fmt.Errorf("get user: %w", err)
	case user.BanchoUserID == nil:
		return sqlc.User{}, nil, s.incorrectCredentials(), nil
	default:
		user, err = s.q.UpdateImpersonationUser(ctx, sqlc.UpdateImpersonationUserParams{
			ID: user.ID, Name: bu.Username, Country: country, BanchoUserID: &bu.ID,
		})
		if err != nil {
			return sqlc.User{}, nil, nil, fmt.Errorf("update impersonation user: %w", err)
		}
	}
	if err := s.q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: user.ID, Modes: allModes}); err != nil {
		return sqlc.User{}, nil, nil, fmt.Errorf("create user stats: %w", err)
	}
	return user, &bu, nil, nil
}

func (s *Server) startImpersonation(ctx context.Context, user sqlc.User, passwordMD5 string, bu *ppy.User) error {
	if !auth.VerifyPasswordMD5(passwordMD5, user.PwBcrypt) {
		hash, err := auth.HashPasswordMD5(passwordMD5)
		if err != nil {
			return fmt.Errorf("hash password: %w", err)
		}
		if err := s.q.UpdateUserPassword(ctx, sqlc.UpdateUserPasswordParams{ID: user.ID, PwBcrypt: hash}); err != nil {
			return fmt.Errorf("update password: %w", err)
		}
	}
	if err := impersonate.SyncMode(ctx, s.q, s.official, s.logger, user.ID, bu.ID, 0, bu); err != nil {
		s.logger.Warn("bancho sync failed", "user_id", user.ID, "bancho_user_id", bu.ID, "mode", 0, "err", err)
	}
	return nil
}

func (s *Server) syncBanchoModeOnce(ctx context.Context, userID, banchoUserID int32, mode int16) {
	if _, ok := ppy.ModeName(mode); !ok {
		return
	}
	synced, err := impersonate.HasSynced(ctx, s.q, userID, mode)
	if err == nil && !synced {
		err = impersonate.SyncMode(ctx, s.q, s.official, s.logger, userID, banchoUserID, mode, nil)
	}
	if err != nil {
		s.logger.Warn("bancho sync failed", "user_id", userID, "bancho_user_id", banchoUserID, "mode", mode, "err", err)
	}
}
