package impersonate_test

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/impersonate"
	"github.com/heisannn/bonsai/internal/officialosu"
	"github.com/heisannn/bonsai/internal/officialosu/officialosutest"
)

func TestParseUsername(t *testing.T) {
	for _, tc := range []struct {
		raw, target string
		ok          bool
	}{
		{"bancho_Heartz", "Heartz", true},
		{"  BANCHO_Heartz ", "Heartz", true},
		{"Bancho_Some Player", "Some Player", true},
		{"bancho_", "", false},
		{"bancho_   ", "", false},
		{"Heartz", "", false},
		{"banch_Heartz", "", false},
		{"xbancho_Heartz", "", false},
	} {
		target, ok := impersonate.ParseUsername(tc.raw)
		if target != tc.target || ok != tc.ok {
			t.Errorf("ParseUsername(%q) = %q, %v; want %q, %v", tc.raw, target, ok, tc.target, tc.ok)
		}
	}
}

func TestWeighted(t *testing.T) {
	scores := []impersonate.BestScore{{PP: 100, AccuracyPercent: 100}, {PP: 100, AccuracyPercent: 90}}
	if got := impersonate.WeightedPP(scores); math.Abs(got-195) > 1e-9 {
		t.Fatalf("WeightedPP = %v", got)
	}
	if got, want := impersonate.WeightedAccuracy(scores), (100+90*0.95)/1.95; math.Abs(got-want) > 1e-9 {
		t.Fatalf("WeightedAccuracy = %v, want %v", got, want)
	}
	if impersonate.WeightedAccuracy(nil) != 0 {
		t.Fatal("empty accuracy")
	}
}

func TestMergeBestScores(t *testing.T) {
	bancho := []impersonate.BestScore{
		{MapMD5: "a", PP: 500, Score: 1},
		{MapMD5: "b", PP: 400, Score: 1},
		{BeatmapID: 7, PP: 300, Score: 1},
	}

	t.Run("local scores without pp are ignored", func(t *testing.T) {
		merged, local := impersonate.MergeBestScores(bancho, []impersonate.BestScore{{MapMD5: "z", PP: 0, AccuracyPercent: 10, IsLocal: true}})
		if local || len(merged) != 3 {
			t.Fatalf("merged = %+v, local = %v", merged, local)
		}
	})

	t.Run("higher pp on the same map replaces", func(t *testing.T) {
		merged, local := impersonate.MergeBestScores(bancho, []impersonate.BestScore{
			{MapMD5: "a", PP: 550, IsLocal: true},
			{MapMD5: "b", PP: 350, IsLocal: true}, // worse than Bancho's
		})
		pps := []float64{}
		for _, s := range merged {
			pps = append(pps, s.PP)
		}
		if !local || !slices.Equal(pps, []float64{550, 400, 300}) || !merged[0].IsLocal || merged[1].IsLocal {
			t.Fatalf("merged = %+v, local = %v", merged, local)
		}
	})

	t.Run("sorted and capped at 100", func(t *testing.T) {
		var many []impersonate.BestScore
		for i := range 120 {
			many = append(many, impersonate.BestScore{MapMD5: fmt.Sprint("m", i), PP: float64(i + 1)})
		}
		merged, local := impersonate.MergeBestScores(many, []impersonate.BestScore{{MapMD5: "low", PP: 0.5, IsLocal: true}})
		if local || len(merged) != 100 || merged[0].PP != 120 || merged[99].PP != 21 {
			t.Fatalf("len %d first %v last %v local %v", len(merged), merged[0].PP, merged[len(merged)-1].PP, local)
		}
	})

	t.Run("ties break by score", func(t *testing.T) {
		merged, _ := impersonate.MergeBestScores(
			[]impersonate.BestScore{{MapMD5: "a", PP: 100, Score: 5}},
			[]impersonate.BestScore{{MapMD5: "a", PP: 100, Score: 9, IsLocal: true}})
		if len(merged) != 1 || merged[0].Score != 9 {
			t.Fatalf("merged = %+v", merged)
		}
	})
}

// fakeDB is the slice of sqlc.Querier the impersonate package uses.
type fakeDB struct {
	sqlc.Querier

	mu          sync.Mutex
	banchoStats map[[2]int32]sqlc.BanchoUserStat
	banchoBest  []sqlc.BanchoBestScore
	local       []sqlc.Score // best scores on ranked maps
	stats       map[[2]int32]sqlc.UserStat
}

func newFakeDB() *fakeDB {
	return &fakeDB{banchoStats: map[[2]int32]sqlc.BanchoUserStat{}, stats: map[[2]int32]sqlc.UserStat{}}
}

func key(user int32, mode int16) [2]int32 { return [2]int32{user, int32(mode)} }

func (f *fakeDB) ListBanchoBestScores(_ context.Context, p sqlc.ListBanchoBestScoresParams) ([]sqlc.BanchoBestScore, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.BanchoBestScore
	for _, s := range f.banchoBest {
		if s.UserID == p.UserID && s.Mode == p.Mode {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeDB) ListUserBestScores(_ context.Context, p sqlc.ListUserBestScoresParams) ([]sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.Score
	for _, s := range f.local {
		if s.UserID == p.UserID && s.Mode == p.Mode {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeDB) GetBanchoUserStats(_ context.Context, p sqlc.GetBanchoUserStatsParams) (sqlc.BanchoUserStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.banchoStats[key(p.UserID, p.Mode)]; ok {
		return s, nil
	}
	return sqlc.BanchoUserStat{}, pgx.ErrNoRows
}

func (f *fakeDB) UpsertBanchoUserStats(_ context.Context, p sqlc.UpsertBanchoUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.banchoStats[key(p.UserID, p.Mode)] = sqlc.BanchoUserStat{
		UserID: p.UserID, Mode: p.Mode, BasePp: p.BasePp, BonusPp: p.BonusPp, BaseRank: p.BaseRank,
		BaseAccuracy: p.BaseAccuracy, BaseRankedScore: p.BaseRankedScore, BaseTotalScore: p.BaseTotalScore,
		BasePlays: p.BasePlays, BasePlaytime: p.BasePlaytime, BaseMaxCombo: p.BaseMaxCombo,
		BaseTotalHits: p.BaseTotalHits, BaseXhCount: p.BaseXhCount, BaseXCount: p.BaseXCount,
		BaseShCount: p.BaseShCount, BaseSCount: p.BaseSCount, BaseACount: p.BaseACount,
	}
	return nil
}

func (f *fakeDB) DeleteBanchoBestScores(_ context.Context, p sqlc.DeleteBanchoBestScoresParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.banchoBest = slices.DeleteFunc(f.banchoBest, func(s sqlc.BanchoBestScore) bool {
		return s.UserID == p.UserID && s.Mode == p.Mode
	})
	return nil
}

func (f *fakeDB) InsertBanchoBestScore(_ context.Context, p sqlc.InsertBanchoBestScoreParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.banchoBest = append(f.banchoBest, sqlc.BanchoBestScore(p))
	return nil
}

func (f *fakeDB) CreateUserStats(_ context.Context, p sqlc.CreateUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range p.Modes {
		if _, ok := f.stats[key(p.UserID, m)]; !ok {
			f.stats[key(p.UserID, m)] = sqlc.UserStat{UserID: p.UserID, Mode: m}
		}
	}
	return nil
}

func (f *fakeDB) GetUserStats(_ context.Context, p sqlc.GetUserStatsParams) (sqlc.UserStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stats[key(p.UserID, p.Mode)]; ok {
		return s, nil
	}
	return sqlc.UserStat{}, pgx.ErrNoRows
}

func (f *fakeDB) UpdateUserStats(_ context.Context, p sqlc.UpdateUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stats[key(p.UserID, p.Mode)] = sqlc.UserStat{UserID: p.UserID, Mode: p.Mode, TotalScore: p.TotalScore,
		RankedScore: p.RankedScore, Pp: p.Pp, Plays: p.Plays, Playtime: p.Playtime, Accuracy: p.Accuracy,
		MaxCombo: p.MaxCombo, TotalHits: p.TotalHits, XhCount: p.XhCount, XCount: p.XCount, ShCount: p.ShCount,
		SCount: p.SCount, ACount: p.ACount, BanchoRank: p.BanchoRank}
	return nil
}

const (
	localUserID  = 10
	banchoUserID = 777
	md5A         = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	md5B         = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	md5C         = "cccccccccccccccccccccccccccccccc"
	md5D         = "dddddddddddddddddddddddddddddddd"
)

// heartz holds 15000pp, exactly rank #5000 on the fake ranking. Their top
// plays weigh 500 + 400·0.95 + 300·0.95² = 1150.75pp, so 13849.25pp is bonus.
func heartz() officialosutest.Player {
	p := officialosutest.Player{User: officialosu.User{ID: banchoUserID, Username: "Heartz", CountryCode: "JP"}}
	st := officialosu.UserStatistics{PP: 15000, GlobalRank: 5000, HitAccuracy: 98.5, RankedScore: 7_000_000,
		TotalScore: 9_000_000, PlayCount: 1234, PlayTime: 99999, MaximumCombo: 3000, TotalHits: 500000}
	st.GradeCounts.A = 50
	p.Stats = map[string]officialosu.UserStatistics{"osu": st}
	p.Best = map[string][]officialosu.Score{"osu": {
		officialosutest.Score(1, 101, md5A, 500, 10_000_000, 0.99),
		officialosutest.Score(2, 102, md5B, 400, 9_000_000, 0.98),
		officialosutest.Score(3, 103, md5C, 300, 8_000_000, 0.97),
	}}
	return p
}

func sync0(t *testing.T, db *fakeDB, api *officialosu.Client) sqlc.UserStat {
	t.Helper()
	ctx := context.Background()
	if err := impersonate.SyncMode(ctx, db, api, slog.New(slog.DiscardHandler), localUserID, banchoUserID, 0, nil); err != nil {
		t.Fatal(err)
	}
	st, err := db.GetUserStats(ctx, sqlc.GetUserStatsParams{UserID: localUserID, Mode: 0})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSyncModeCopiesBanchoProfile(t *testing.T) {
	fake := officialosutest.New(t, heartz())
	db := newFakeDB()
	db.stats[key(localUserID, 0)] = sqlc.UserStat{UserID: localUserID, Mode: 0, Plays: 2000, TotalScore: 5}

	st := sync0(t, db, fake.Client())
	if st.Pp != 15000 || st.BanchoRank != 5000 || st.Accuracy != 98.5 || st.RankedScore != 7_000_000 || st.ACount != 50 {
		t.Fatalf("stats = %+v", st)
	}
	if st.Plays != 2000 || st.TotalScore != 9_000_000 {
		t.Fatalf("higher counter should win: plays %d total %d", st.Plays, st.TotalScore)
	}
	if len(db.banchoBest) != 3 || db.banchoBest[0].Accuracy != 99 || db.banchoBest[0].MapMd5 != md5A {
		t.Fatalf("best = %+v", db.banchoBest)
	}
	base := db.banchoStats[key(localUserID, 0)]
	if math.Abs(base.BonusPp-13849.25) > 1e-6 || base.BaseRank != 5000 {
		t.Fatalf("base = %+v", base)
	}
	if fake.CountRequests("/rankings/") != 0 {
		t.Fatal("an unchanged profile needs no ranking lookup")
	}
	if w := fake.Writes(); len(w) != 0 {
		t.Fatalf("writes to osu.ppy.sh: %v", w)
	}

	// Resyncing replaces rather than duplicates the best scores.
	sync0(t, db, fake.Client())
	if len(db.banchoBest) != 3 {
		t.Fatalf("resync best = %d", len(db.banchoBest))
	}
}

func TestRecalculate(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.DiscardHandler)
	cases := []struct {
		name     string
		local    []sqlc.Score
		wantPP   float64
		wantRank int32
	}{
		{name: "no local plays keeps Bancho stats", wantPP: 15000, wantRank: 5000},
		{name: "local plays without pp keep Bancho stats",
			local: []sqlc.Score{{MapMd5: md5D, Pp: 0, Accuracy: 50, Score: 1}}, wantPP: 15000, wantRank: 5000},
		// 600 + 500·0.95 + 400·0.95² + 300·0.95³ + 13849.25 = 15542.4625 → first rank with pp ≤ it is #4458.
		{name: "new top play adds pp and improves rank",
			local: []sqlc.Score{{MapMd5: md5D, Pp: 600, Accuracy: 100, Score: 1}}, wantPP: 15542.4625, wantRank: 4458},
		// 550 + 400·0.95 + 300·0.95² + 13849.25 = 15050: the Bancho 500pp on that map no longer counts.
		{name: "beating a Bancho play replaces it",
			local: []sqlc.Score{{MapMd5: md5A, Pp: 550, Accuracy: 100, Score: 1}}, wantPP: 15050, wantRank: 4950},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := officialosutest.New(t, heartz())
			api := fake.Client()
			db := newFakeDB()
			sync0(t, db, api)
			for _, s := range tc.local {
				s.UserID, s.Mode = localUserID, 0
				db.local = append(db.local, s)
			}
			got, err := impersonate.Recalculate(ctx, db, api, logger, localUserID, 0, db.banchoStats[key(localUserID, 0)])
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got.PP-tc.wantPP) > 1e-6 || got.Rank != tc.wantRank {
				t.Fatalf("got %+v, want pp %v rank %d", got, tc.wantPP, tc.wantRank)
			}
			if tc.local == nil || tc.local[0].Pp == 0 {
				if got.AccuracyPercent != 98.5 || fake.CountRequests("/rankings/") != 0 {
					t.Fatalf("unchanged: %+v, ranking calls %d", got, fake.CountRequests("/rankings/"))
				}
			} else if got.AccuracyPercent <= 98 {
				t.Fatalf("a 100%% top play should lift accuracy: %v", got.AccuracyPercent)
			}
			if w := fake.Writes(); len(w) != 0 {
				t.Fatalf("writes to osu.ppy.sh: %v", w)
			}
		})
	}
}

func TestRecalculateKeepsRankWhenAPIFails(t *testing.T) {
	db := newFakeDB()
	db.local = []sqlc.Score{{UserID: localUserID, MapMd5: md5D, Pp: 600, Accuracy: 100}}
	base := sqlc.BanchoUserStat{UserID: localUserID, BasePp: 15000, BaseRank: 5000, BonusPp: 100}
	got, err := impersonate.Recalculate(context.Background(), db, nil, slog.New(slog.DiscardHandler), localUserID, 0, base)
	if err != nil {
		t.Fatal(err)
	}
	if got.Rank != 5000 || got.PP != 700 {
		t.Fatalf("got %+v", got)
	}
}

func TestSyncModeSkipsNonVanillaModes(t *testing.T) {
	fake := officialosutest.New(t, heartz())
	db := newFakeDB()
	if err := impersonate.SyncMode(context.Background(), db, fake.Client(), slog.New(slog.DiscardHandler), localUserID, banchoUserID, 4, nil); err != nil {
		t.Fatal(err)
	}
	if len(fake.Requests()) != 0 || len(db.stats) != 0 {
		t.Fatalf("relax sync touched something: %v %v", fake.Requests(), db.stats)
	}
}

func TestBonusPP(t *testing.T) {
	if got := impersonate.BonusPP(0); got != 0 {
		t.Fatalf("BonusPP(0) = %v, want 0", got)
	}
	if got := impersonate.BonusPP(-5); got != 0 {
		t.Fatalf("BonusPP(-5) = %v, want 0", got)
	}
	want50 := 416.6667 * (1 - math.Pow(0.995, 50))
	if got := impersonate.BonusPP(50); math.Abs(got-want50) > 1e-9 {
		t.Fatalf("BonusPP(50) = %v, want %v", got, want50)
	}
	wantCap := 416.6667 * (1 - math.Pow(0.995, 1000))
	if got := impersonate.BonusPP(1000); math.Abs(got-wantCap) > 1e-9 {
		t.Fatalf("BonusPP(1000) = %v, want %v", got, wantCap)
	}
	if got := impersonate.BonusPP(5000); math.Abs(got-wantCap) > 1e-9 {
		t.Fatalf("BonusPP(5000) = %v, want cap %v", got, wantCap)
	}
}

func TestSyncModeComputesPPAndRankWhenBanchoPPIsZero(t *testing.T) {
	// Inactive Bancho player: statistics.pp and global_rank are 0, but best
	// scores (500, 400, 300 → 1150.75pp) and 50 grade-A scores still exist.
	inactive := heartz()
	st := inactive.Stats["osu"]
	st.PP = 0
	st.GlobalRank = 0
	inactive.Stats["osu"] = st

	fake := officialosutest.New(t, inactive)
	db := newFakeDB()

	wantBonus := impersonate.BonusPP(50)
	wantPP := int32(math.Round(1150.75 + wantBonus))

	got := sync0(t, db, fake.Client())
	if got.Pp != wantPP {
		t.Fatalf("Pp = %d, want %d", got.Pp, wantPP)
	}
	if got.Accuracy != 98.5 {
		t.Fatalf("Accuracy = %v, want 98.5", got.Accuracy)
	}
	if got.BanchoRank <= 0 {
		t.Fatalf("BanchoRank = %d, want > 0", got.BanchoRank)
	}
	if base := db.banchoStats[key(localUserID, 0)]; math.Abs(base.BonusPp-wantBonus) > 1e-6 {
		t.Fatalf("base.BonusPp = %v, want %v", base.BonusPp, wantBonus)
	}
	if fake.CountRequests("/rankings/") == 0 {
		t.Fatal("expected a ranking lookup to estimate rank")
	}

	// When Bancho also reports 0 hit accuracy, fall back to weighted accuracy.
	st.HitAccuracy = 0
	inactive.Stats["osu"] = st
	fake2 := officialosutest.New(t, inactive)
	db2 := newFakeDB()
	got2 := sync0(t, db2, fake2.Client())
	wantAcc := impersonate.WeightedAccuracy([]impersonate.BestScore{
		{PP: 500, AccuracyPercent: 99},
		{PP: 400, AccuracyPercent: 98},
		{PP: 300, AccuracyPercent: 97},
	})
	if got2.Pp != wantPP || math.Abs(got2.Accuracy-wantAcc) > 1e-6 || got2.BanchoRank <= 0 {
		t.Fatalf("got2 = %+v, want pp %d acc %v rank > 0", got2, wantPP, wantAcc)
	}

	// When Bancho reports 0 pp and has no best scores, stay at 0 with no ranking lookup.
	inactive.Best["osu"] = nil
	fake3 := officialosutest.New(t, inactive)
	db3 := newFakeDB()
	got3 := sync0(t, db3, fake3.Client())
	if got3.Pp != 0 || got3.BanchoRank != 0 || fake3.CountRequests("/rankings/") != 0 {
		t.Fatalf("empty best scores: got %+v, ranking calls %d", got3, fake3.CountRequests("/rankings/"))
	}
}
