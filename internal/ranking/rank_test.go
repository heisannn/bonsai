package ranking

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy"
	"github.com/heisannn/bonsai/internal/ppy/ppytest"
)

const localRank = 7

type fakeQuerier struct {
	sqlc.Querier
	ranked bool
}

func (f fakeQuerier) GetGlobalRank(context.Context, sqlc.GetGlobalRankParams) (int32, error) {
	if !f.ranked {
		return 0, pgx.ErrNoRows
	}
	return localRank, nil
}

func TestGlobalRank(t *testing.T) {
	fake := ppytest.New(t)
	down := ppytest.New(t)
	down.Close()
	native := Player{ID: 1}
	optedIn := Player{ID: 1, UseBanchoRank: true}
	impersonation := Player{ID: 1, Impersonated: true}

	for _, tc := range []struct {
		name    string
		player  Player
		api     *ppy.Client
		st      sqlc.UserStat
		ranked  bool
		want    int32
		source  Source
		fetches bool
	}{
		{"native local", native, fake.Client(), sqlc.UserStat{Pp: 15000}, true, localRank, SourceLocal, false},
		{"native unranked", native, fake.Client(), sqlc.UserStat{Pp: 15000}, false, 0, SourceLocal, false},
		{"estimate top 10k", optedIn, fake.Client(), sqlc.UserStat{Mode: 1, Pp: 15000}, true, 5000, SourceBanchoEstimate, true},
		{"estimate below 10k", optedIn, fake.Client(), sqlc.UserStat{Mode: 3, Pp: 5000}, true, 80000, SourceBanchoEstimate, true},
		{"estimate zero pp", optedIn, fake.Client(), sqlc.UserStat{}, true, 0, SourceBanchoEstimate, false},
		{"unconfigured api", optedIn, ppy.New(config.Config{}, nil, nil, nil), sqlc.UserStat{Pp: 15000}, true, localRank, SourceLocal, false},
		{"nil api", optedIn, nil, sqlc.UserStat{Pp: 15000}, true, localRank, SourceLocal, false},
		{"opted in RX", optedIn, fake.Client(), sqlc.UserStat{Mode: 4, Pp: 15000}, true, localRank, SourceLocal, false},
		{"opted in AP", optedIn, fake.Client(), sqlc.UserStat{Mode: 8, Pp: 15000}, true, localRank, SourceLocal, false},
		{"api error", optedIn, down.Client(), sqlc.UserStat{Pp: 15000}, true, localRank, SourceLocal, false},
		{"impersonation vanilla", impersonation, fake.Client(), sqlc.UserStat{Pp: 15000, BanchoRank: 1234}, true, 1234, SourceImpersonation, false},
		{"impersonation RX", impersonation, fake.Client(), sqlc.UserStat{Mode: 4, Pp: 15000, BanchoRank: 1234}, true, localRank, SourceLocal, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := fake.CountRequests("/rankings/")
			got, source, err := GlobalRank(t.Context(), fakeQuerier{ranked: tc.ranked}, tc.api, nil, tc.player, tc.st)
			if err != nil || got != tc.want || source != tc.source {
				t.Fatalf("GlobalRank = %d, %v, %v; want %d, %v", got, source, err, tc.want, tc.source)
			}
			if tc.fetches && fake.CountRequests("/rankings/") == before {
				t.Fatal("estimate made no ranking request")
			}
			if !tc.fetches && fake.CountRequests("/rankings/") != before {
				t.Fatal("unexpected ranking request")
			}
		})
	}
}
