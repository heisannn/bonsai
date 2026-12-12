package osu

import (
	"context"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/osufile"
)

func (s *Server) osuFile(ctx context.Context, bm sqlc.Beatmap) ([]byte, error) {
	store := osufile.Store{DataDir: s.cfg.DataDir, BaseURL: s.cfg.OfficialOsuURL, Client: s.client, Logger: s.logger}
	return store.Read(ctx, bm)
}
