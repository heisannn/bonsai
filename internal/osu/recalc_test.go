package osu

import (
	"cmp"
	"context"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/heisannn/bonsai/internal/db/sqlc"
	ppcalc "github.com/heisannn/bonsai/internal/pp"
	ppmods "github.com/heisannn/bonsai/internal/pp/mods"
)

func (f *fakeDB) beatmapStatuses() map[string]sqlc.Beatmap {
	out := map[string]sqlc.Beatmap{}
	for _, bm := range f.maps {
		out[bm.Md5] = bm
	}
	return out
}

func (f *fakeDB) ListScoresForRecalc(_ context.Context, p sqlc.ListScoresForRecalcParams) ([]sqlc.ListScoresForRecalcRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps := f.beatmapStatuses()
	var out []sqlc.ListScoresForRecalcRow
	for _, sc := range f.scores {
		bm, ok := maps[sc.MapMd5]
		if !ok || !sc.Passed || !hasLeaderboard(bm.Status) || p.OnlyZero && sc.Pp != 0 ||
			p.UserID != nil && sc.UserID != *p.UserID || p.Mode != nil && sc.Mode != *p.Mode {
			continue
		}
		out = append(out, sqlc.ListScoresForRecalcRow{Score: sc, Beatmap: bm})
	}
	slices.SortFunc(out, func(a, b sqlc.ListScoresForRecalcRow) int {
		if a.Score.MapMd5 != b.Score.MapMd5 {
			return strings.Compare(a.Score.MapMd5, b.Score.MapMd5)
		}
		return int(a.Score.ID - b.Score.ID)
	})
	return out, nil
}

func (f *fakeDB) ListScoresForBestRecalc(_ context.Context, p sqlc.ListScoresForBestRecalcParams) ([]sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps := f.beatmapStatuses()
	var out []sqlc.Score
	for _, sc := range f.scores {
		bm, ok := maps[sc.MapMd5]
		if !ok || !sc.Passed || sc.Mode < 4 || !hasLeaderboard(bm.Status) ||
			p.UserID != nil && sc.UserID != *p.UserID || p.Mode != nil && sc.Mode != *p.Mode {
			continue
		}
		out = append(out, sc)
	}
	slices.SortFunc(out, func(a, b sqlc.Score) int {
		switch {
		case a.UserID != b.UserID:
			return int(a.UserID - b.UserID)
		case a.MapMd5 != b.MapMd5:
			return strings.Compare(a.MapMd5, b.MapMd5)
		case a.Mode != b.Mode:
			return int(a.Mode - b.Mode)
		}
		return int(a.ID - b.ID)
	})
	return out, nil
}

func (f *fakeDB) UpdateScorePP(_ context.Context, p sqlc.UpdateScorePPParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.scores {
		if f.scores[i].ID == p.ID {
			f.scores[i].Pp = p.Pp
			f.scores[i].PpCalculated = p.PpCalculated
		}
	}
	return nil
}

func (f *fakeDB) UpdateScoreStatus(_ context.Context, p sqlc.UpdateScoreStatusParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.scores {
		if f.scores[i].ID == p.ID {
			f.scores[i].Status = p.Status
		}
	}
	return nil
}

func (f *fakeDB) ListUserStatsForRecalc(_ context.Context, p sqlc.ListUserStatsForRecalcParams) ([]sqlc.ListUserStatsForRecalcRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.ListUserStatsForRecalcRow
	for _, st := range f.stats {
		if p.UserID != nil && st.UserID != *p.UserID || p.Mode != nil && st.Mode != *p.Mode {
			continue
		}
		out = append(out, sqlc.ListUserStatsForRecalcRow{UserStat: st, User: f.users[st.UserID]})
	}
	slices.SortFunc(out, func(a, b sqlc.ListUserStatsForRecalcRow) int {
		if a.UserStat.UserID != b.UserStat.UserID {
			return int(a.UserStat.UserID - b.UserStat.UserID)
		}
		return int(a.UserStat.Mode - b.UserStat.Mode)
	})
	return out, nil
}

func (f *fakeDB) UpdateUserStatsPP(_ context.Context, p sqlc.UpdateUserStatsPPParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := [2]int32{p.UserID, int32(p.Mode)}
	if st, ok := f.stats[k]; ok {
		st.Pp, st.Accuracy, st.BanchoRank = p.Pp, p.Accuracy, p.BanchoRank
		f.stats[k] = st
	}
	return nil
}

func (f *fakeDB) addScore(sc sqlc.Score) sqlc.Score {
	f.mu.Lock()
	defer f.mu.Unlock()
	sc.ID = int64(len(f.scores) + 1)
	f.scores = append(f.scores, sc)
	return sc
}

func (f *fakeDB) snapshot() ([]sqlc.Score, map[[2]int32]sqlc.UserStat) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.scores), maps.Clone(f.stats)
}

func (f *fakeDB) score(id int64) sqlc.Score {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scores[slices.IndexFunc(f.scores, func(sc sqlc.Score) bool { return sc.ID == id })]
}

// storedScore is a passing best score as an older bonsai stored it: 0pp.
func storedScore(userID int32, bm sqlc.Beatmap, mode int16, mods int32, combo int32, hits [6]int32, score int64) sqlc.Score {
	sub := submission{modeVN: int(mode % 4), n300: hits[0], n100: hits[1], n50: hits[2], ngeki: hits[3], nkatu: hits[4], nmiss: hits[5]}
	return sqlc.Score{MapMd5: bm.Md5, UserID: userID, Mode: mode, Score: score, Accuracy: sub.accuracy(),
		MaxCombo: combo, Mods: mods, N300: hits[0], N100: hits[1], N50: hits[2], Ngeki: hits[3], Nkatu: hits[4],
		Nmiss: hits[5], Grade: "A", Passed: true, Status: scoreBest}
}

func wantPP(t *testing.T, raw []byte, sc sqlc.Score) float64 {
	t.Helper()
	res, err := ppcalc.CalculatePerformance(raw, ppcalc.ScoreParams{
		Mode: int(sc.Mode % 4), Mods: ppmods.Mods(uint32(sc.Mods)) | ppmods.Classic, MaxCombo: int(sc.MaxCombo),
		N300: int(sc.N300), N100: int(sc.N100), N50: int(sc.N50), NGeki: int(sc.Ngeki), NKatu: int(sc.Nkatu),
		NMiss: int(sc.Nmiss), LegacyTotalScore: sc.Score,
	})
	if err != nil || res.Total <= 0 {
		t.Fatalf("score %d: pp %v, %v", sc.ID, res.Total, err)
	}
	return res.Total
}

func recalc(t *testing.T, h *harness, opts RecalcOptions) RecalcReport {
	t.Helper()
	r, err := h.srv.Recalculate(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// lifetimeStats are the counters a live submission owns.
var lifetimeStats = sqlc.UserStat{UserID: 1001, TotalScore: 9_000_000, RankedScore: 7_000_000, Plays: 42,
	Playtime: 3600, MaxCombo: 999, TotalHits: 12345, XhCount: 1, XCount: 2, ShCount: 3, SCount: 4, ACount: 5}

func TestRecalculateAllModes(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	raws := map[string][]byte{}
	var ids []int64
	for _, tc := range []struct{ golden, name string }{
		{"osu", "osu/diffcalc-test NM CL legacy-choke"},
		{"taiko", "taiko/diffcalc-test NM CL 98FC"},
		{"catch", "catch/diffcalc-test NM CL choke"},
		{"mania", "mania/diffcalc-test NM CL 98FC"},
	} {
		g := loadPPGolden(t, tc.golden, tc.name)
		bm, raw := addPPMap(t, h, int32(9800+g.Mode), g.MapFile, int16(g.Mode))
		srv.serve(bm.ID, raw)
		raws[bm.Md5] = raw
		s := g.Score
		hits := [6]int32{int32(s.N300), int32(s.N100), int32(s.N50), int32(s.NGeki), int32(s.NKatu), int32(s.NMiss)}
		score := max(s.LegacyTotalScore, 1_000_000)
		// One parsed beatmap serves every mod combination on it.
		for i, mods := range []int32{int32(g.Mods), int32(ppmods.HD | ppmods.HR), int32(ppmods.DT)} {
			sc := storedScore(1001, bm, int16(g.Mode), mods, int32(s.Combo), hits, score)
			if i > 0 {
				sc.Status = scoreSubmitted
			}
			ids = append(ids, h.db.addScore(sc).ID)
		}
		st := lifetimeStats
		st.Mode = int16(g.Mode)
		h.db.stats[[2]int32{1001, int32(g.Mode)}] = st
	}

	r := recalc(t, h, RecalcOptions{})
	if r != (RecalcReport{BeatmapsProcessed: 4, ScoresScanned: 12, ScoresUpdated: 12, StatsUpdated: 4}) {
		t.Fatalf("report %+v", r)
	}
	for _, id := range ids {
		sc := h.db.score(id)
		if want := wantPP(t, raws[sc.MapMd5], sc); sc.Pp != want {
			t.Errorf("score %d mode %d mods %d: pp %v, want %v", id, sc.Mode, sc.Mods, sc.Pp, want)
		}
	}
	for mode := range int16(4) {
		best, _ := h.db.ListUserPPScores(t.Context(), sqlc.ListUserPPScoresParams{UserID: 1001, Mode: mode, MaxRows: 1000})
		wantAcc, wantPP := weightedAccPP(best)
		got := h.db.stats[[2]int32{1001, int32(mode)}]
		want := lifetimeStats
		want.Mode, want.Pp, want.Accuracy = mode, wantPP, wantAcc
		if got != want || got.Pp == 0 {
			t.Errorf("mode %d stats %+v, want %+v", mode, got, want)
		}
	}

	if again := recalc(t, h, RecalcOptions{Workers: 1}); again != (RecalcReport{BeatmapsProcessed: 4, ScoresScanned: 12}) {
		t.Fatalf("second run %+v", again)
	}
}

// relaxScenario stores two relax plays from when relax scores had 0pp: the
// first has the higher score and so stayed best, the second is worth more pp.
func relaxScenario(t *testing.T) (h *harness, first, second sqlc.Score) {
	t.Helper()
	srv := newOSUFileServer(t)
	h = newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9900, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)
	rx := int32(ppmods.RX)
	first = storedScore(1001, bm, 4, rx, 40, [6]int32{90, 20, 10, 0, 0, 4}, 900_000)
	second = storedScore(1001, bm, 4, rx, 160, [6]int32{120, 4, 0, 0, 0, 0}, 300_000)
	second.Status = scoreSubmitted
	first, second = h.db.addScore(first), h.db.addScore(second)
	st := lifetimeStats
	st.Mode = 4
	h.db.stats[[2]int32{1001, 4}] = st
	if wantPP(t, raw, second) <= wantPP(t, raw, first) {
		t.Fatal("scenario: second play must be worth more pp")
	}
	return h, first, second
}

func TestRecalculatePromotesRelaxBestByPP(t *testing.T) {
	h, first, second := relaxScenario(t)

	r := recalc(t, h, RecalcOptions{})
	if r != (RecalcReport{BeatmapsProcessed: 1, ScoresScanned: 2, ScoresUpdated: 2, BestStatusUpdated: 2, StatsUpdated: 1}) {
		t.Fatalf("report %+v", r)
	}
	first, second = h.db.score(first.ID), h.db.score(second.ID)
	if second.Status != scoreBest || first.Status != scoreSubmitted {
		t.Fatalf("statuses first %d second %d", first.Status, second.Status)
	}
	wantAcc, wantPP := weightedAccPP([]sqlc.Score{second, first})
	if st := h.db.stats[[2]int32{1001, 4}]; st.Pp != wantPP || st.Accuracy != wantAcc || st.Pp == 0 {
		t.Fatalf("stats %+v, want pp %d acc %v", st, wantPP, wantAcc)
	}
	if again := recalc(t, h, RecalcOptions{}); again != (RecalcReport{BeatmapsProcessed: 1, ScoresScanned: 2}) {
		t.Fatalf("second run %+v", again)
	}
}

func TestRecalculateDryRun(t *testing.T) {
	for _, current := range []bool{false, true} {
		h, first, second := relaxScenario(t)
		if current {
			// The simulated pp updates should leave these stats unchanged.
			second.Pp = wantPP(t, mustRead(t, "maps/osu/diffcalc-test.osu"), second)
			st := h.db.stats[[2]int32{1001, 4}]
			st.Accuracy, st.Pp = weightedAccPP([]sqlc.Score{second, first})
			h.db.stats[[2]int32{1001, 4}] = st
		}
		scores, stats := h.db.snapshot()

		dry := recalc(t, h, RecalcOptions{DryRun: true})
		if gotScores, gotStats := h.db.snapshot(); !slices.Equal(gotScores, scores) || !maps.Equal(gotStats, stats) {
			t.Fatal("dry run wrote to the database")
		}
		real := recalc(t, h, RecalcOptions{})
		if dry != real || dry.ScoresUpdated != 2 || dry.BestStatusUpdated != 2 || (dry.StatsUpdated == 0) != current {
			t.Fatalf("current stats %v: dry run %+v, real run %+v", current, dry, real)
		}
		if h.db.score(first.ID).Status != scoreSubmitted {
			t.Fatal("real run did not demote the old best")
		}
	}
}

func TestRecalculateRelaxTieKeepsEarlierPlay(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9940, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)
	play := storedScore(1001, bm, 4, int32(ppmods.RX), 160, [6]int32{120, 4, 0, 0, 0, 0}, 300_000)
	play.Status = scoreSubmitted
	earlier := h.db.addScore(play)
	play.Status = scoreBest
	later := h.db.addScore(play)

	if r := recalc(t, h, RecalcOptions{}); r.BestStatusUpdated != 2 {
		t.Fatalf("report %+v", r)
	}
	if h.db.score(earlier.ID).Status != scoreBest || h.db.score(later.ID).Status != scoreSubmitted {
		t.Fatalf("tie: earlier %d later %d", h.db.score(earlier.ID).Status, h.db.score(later.ID).Status)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(ppTestdata, path))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRecalculateOnlyZero(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9910, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)
	hits := [6]int32{120, 4, 0, 0, 0, 0}
	zero := h.db.addScore(storedScore(1001, bm, 0, 0, 160, hits, 300_000))
	stale := storedScore(2, bm, 0, 0, 160, hits, 300_000)
	stale.Pp = 123
	stale = h.db.addScore(stale)

	if r := recalc(t, h, RecalcOptions{OnlyZero: true}); r.ScoresScanned != 1 || r.ScoresUpdated != 1 {
		t.Fatalf("report %+v", r)
	}
	if got := h.db.score(zero.ID).Pp; got != wantPP(t, raw, zero) {
		t.Errorf("zero pp score now %v", got)
	}
	if got := h.db.score(stale.ID).Pp; got != 123 {
		t.Errorf("score with pp rewritten to %v", got)
	}
}

func TestRecalculateSkipsUnrankedFailedAndMissingMaps(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	hits := [6]int32{120, 4, 0, 0, 0, 0}
	ranked, raw := addPPMap(t, h, 9920, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(ranked.ID, raw)
	missing, _ := addPPMap(t, h, 9921, "maps/taiko/diffcalc-test.osu", 1)
	pending, pendingRaw := addPPMap(t, h, 9922, "maps/catch/diffcalc-test.osu", 2)
	h.db.maps[len(h.db.maps)-1].Status = statusPending
	srv.serve(pending.ID, pendingRaw)

	ok := h.db.addScore(storedScore(1001, ranked, 0, 0, 160, hits, 300_000))
	failed := storedScore(1001, ranked, 0, 0, 160, hits, 300_000)
	failed.Passed, failed.Status = false, scoreFailed
	failed = h.db.addScore(failed)
	kept := storedScore(1001, missing, 1, 0, 100, [6]int32{100, 0, 0, 0, 0, 0}, 300_000)
	kept.Pp = 50
	kept = h.db.addScore(kept)
	unranked := h.db.addScore(storedScore(1001, pending, 2, 0, 100, [6]int32{100, 0, 0, 0, 0, 0}, 300_000))

	r := recalc(t, h, RecalcOptions{})
	if r.BeatmapsProcessed != 1 || r.BeatmapsFailed != 1 || r.ScoresScanned != 2 || r.ScoresUpdated != 1 {
		t.Fatalf("report %+v", r)
	}
	if got := h.db.score(ok.ID).Pp; got != wantPP(t, raw, ok) {
		t.Errorf("ranked score pp %v", got)
	}
	for _, sc := range []sqlc.Score{failed, kept, unranked} {
		if got := h.db.score(sc.ID).Pp; got != sc.Pp {
			t.Errorf("score %d pp changed %v -> %v", sc.ID, sc.Pp, got)
		}
	}
	if n := srv.requests(pending.ID); n != 0 {
		t.Errorf("downloaded pending map %d times", n)
	}
}

func TestRecalculateFilters(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9930, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)
	hits := [6]int32{120, 4, 0, 0, 0, 0}
	mine := h.db.addScore(storedScore(1001, bm, 0, 0, 160, hits, 300_000))
	other := h.db.addScore(storedScore(2, bm, 0, 0, 160, hits, 300_000))
	rx := h.db.addScore(storedScore(1001, bm, 4, int32(ppmods.RX), 160, hits, 300_000))

	user, mode := int32(1001), int16(0)
	if r := recalc(t, h, RecalcOptions{UserID: &user, Mode: &mode}); r.ScoresScanned != 1 || r.ScoresUpdated != 1 {
		t.Fatalf("report %+v", r)
	}
	if h.db.score(mine.ID).Pp == 0 || h.db.score(other.ID).Pp != 0 || h.db.score(rx.ID).Pp != 0 {
		t.Fatal("filters not applied")
	}
}

func TestRecalculateImpersonatedUser(t *testing.T) {
	h, _ := impersonationHarness(t)
	bm, raw := addPPMap(t, h, 9700, "maps/osu/diffcalc-test.osu", 0)
	dir := filepath.Join(h.cfg.DataDir, "osu")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "9700.osu"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	sc := h.db.addScore(storedScore(heartzID, bm, 0, 0, 160, [6]int32{120, 4, 0, 0, 0, 0}, 300_000))
	before := h.db.stats[[2]int32{heartzID, 0}]

	user := heartzID
	if r := recalc(t, h, RecalcOptions{UserID: &user}); r.ScoresUpdated != 1 || r.StatsUpdated != 1 || r.StatsFailed != 0 {
		t.Fatalf("report %+v", r)
	}
	pps := []float64{wantPP(t, raw, sc), 500, 400}
	slices.SortFunc(pps, func(a, b float64) int { return cmp.Compare(b, a) })
	want := 14120.0
	for i, p := range pps {
		want += p * math.Pow(0.95, float64(i))
	}
	st := h.db.stats[[2]int32{heartzID, 0}]
	if st.Pp != int32(math.Round(want)) || st.BanchoRank >= before.BanchoRank || st.Accuracy == before.Accuracy {
		t.Fatalf("stats %+v, want pp %v and a better rank than %d", st, math.Round(want), before.BanchoRank)
	}
	if st.Plays != before.Plays || st.RankedScore != before.RankedScore || st.TotalScore != before.TotalScore {
		t.Fatalf("lifetime counters changed: %+v -> %+v", before, st)
	}
	if again := recalc(t, h, RecalcOptions{UserID: &user}); again.ScoresUpdated != 0 || again.StatsUpdated != 0 {
		t.Fatalf("second run %+v", again)
	}
}
