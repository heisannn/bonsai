// Package ranking resolves which global rank a player shows in a mode.
package ranking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy"
)

// Source says where a global rank comes from.
type Source uint8

const (
	// SourceLocal is the player's rank among bonsai players.
	SourceLocal Source = iota
	// SourceImpersonation is the synced Bancho rank of an impersonation account.
	SourceImpersonation
	// SourceBanchoEstimate is the Bancho rank estimated from bonsai pp.
	SourceBanchoEstimate
)

// Player identifies the account properties that decide how a rank is resolved.
type Player struct {
	ID            int32
	Impersonated  bool
	UseBanchoRank bool
}

// PlayerFromUser projects a database user row into a Player.
func PlayerFromUser(u sqlc.User) Player {
	return Player{ID: u.ID, Impersonated: u.BanchoUserID != nil, UseBanchoRank: u.UseBanchoRank}
}

// SourceFor picks the rank source for player in mode. RX/AP modes have no
// Bancho ranking, so they always rank locally.
func SourceFor(player Player, mode int16, officialConfigured bool) Source {
	if _, vanilla := ppy.ModeName(mode); !vanilla {
		return SourceLocal
	}
	if player.Impersonated {
		return SourceImpersonation
	}
	if player.UseBanchoRank && officialConfigured {
		return SourceBanchoEstimate
	}
	return SourceLocal
}

// GlobalRank returns player's global rank for st.Mode and its source. A
// failed Bancho estimate falls back to the local rank. 0 means unranked.
func GlobalRank(ctx context.Context, q sqlc.Querier, api *ppy.Client, logger *slog.Logger, player Player, st sqlc.UserStat) (int32, Source, error) {
	switch SourceFor(player, st.Mode, api.Configured()) {
	case SourceImpersonation:
		return st.BanchoRank, SourceImpersonation, nil
	case SourceBanchoEstimate:
		if st.Pp <= 0 {
			return 0, SourceBanchoEstimate, nil
		}
		mode, _ := ppy.ModeName(st.Mode)
		rank, err := api.RankForPP(ctx, mode, float64(st.Pp), 0, 0)
		if err == nil {
			return rank, SourceBanchoEstimate, nil
		}
		if logger != nil {
			logger.Warn("estimate bancho rank", "user_id", player.ID, "mode", st.Mode, "err", err)
		}
	}
	rank, err := q.GetGlobalRank(ctx, sqlc.GetGlobalRankParams{UserID: player.ID, Mode: st.Mode})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, SourceLocal, nil
	}
	if err != nil {
		return 0, SourceLocal, fmt.Errorf("get global rank: %w", err)
	}
	return rank, SourceLocal, nil
}
