package osu

import (
	"bytes"
	"cmp"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	ppcalc "github.com/heisannn/bonsai/internal/pp"
	ppmods "github.com/heisannn/bonsai/internal/pp/mods"
)

const ppTestdata = "../pp/testdata"

type ppGolden struct {
	Name    string `json:"name"`
	MapFile string `json:"map_file"`
	Mode    int    `json:"mode"`
	Mods    uint32 `json:"mods"`
	Classic bool   `json:"classic"`
	Score   struct {
		Combo            int   `json:"combo"`
		N300             int   `json:"n300"`
		N100             int   `json:"n100"`
		N50              int   `json:"n50"`
		NGeki            int   `json:"ngeki"`
		NKatu            int   `json:"nkatu"`
		NMiss            int   `json:"nmiss"`
		LegacyTotalScore int64 `json:"legacy_total_score"`
	} `json:"score"`
	Performance struct {
		Total float64 `json:"total"`
	} `json:"expected_performance"`
}

func loadPPGolden(t *testing.T, file, name string) ppGolden {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(ppTestdata, "golden", file+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []ppGolden
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Name == name {
			if !c.Classic {
				t.Fatalf("%s: stable scores are Classic", name)
			}
			return c
		}
	}
	t.Fatalf("golden case %q not in %s.json", name, file)
	return ppGolden{}
}

type osuFileServer struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	hits  map[string]int
}

func newOSUFileServer(t *testing.T) *osuFileServer {
	t.Helper()
	o := &osuFileServer{files: map[string][]byte{}, hits: map[string]int{}}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.hits[r.URL.Path]++
		data, ok := o.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *osuFileServer) serve(id int32, data []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.files["/osu/"+strconv.Itoa(int(id))] = data
}

func (o *osuFileServer) requests(id int32) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.hits["/osu/"+strconv.Itoa(int(id))]
}

func newPPHarness(t *testing.T, official string) *harness {
	t.Helper()
	return newHarnessWithClient(t, nil, &http.Client{Transport: testTransport{allowOsuFiles: true}},
		func(c *config.Config) { c.OfficialOsuURL = official })
}

func md5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

func addPPMap(t *testing.T, h *harness, id int32, path string, mode int16) (sqlc.Beatmap, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(ppTestdata, path))
	if err != nil {
		t.Fatal(err)
	}
	bm := sqlc.Beatmap{ID: id, SetID: 39804, Md5: md5Hex(raw), Filename: filepath.Base(path),
		Version: path, Mode: mode, Status: statusRanked}
	h.db.maps = append(h.db.maps, bm)
	return bm, raw
}

func responseField(t *testing.T, body, chart, key string) string {
	t.Helper()
	_, section, ok := strings.Cut(body, "chartId:"+chart+"|")
	if !ok {
		t.Fatalf("no %s chart in %q", chart, body)
	}
	for f := range strings.SplitSeq(section, "|") {
		if v, ok := strings.CutPrefix(f, key+":"); ok {
			return v
		}
	}
	t.Fatalf("no %s in %s chart of %q", key, chart, body)
	return ""
}

func TestSubmitScorePP(t *testing.T) {
	replay := bytes.Repeat([]byte{0x5d}, 64)
	for _, tc := range []struct {
		golden, name string
	}{
		{"osu", "osu/diffcalc-test NM CL legacy-choke"},
		{"taiko", "taiko/diffcalc-test NM CL 98FC"},
		{"catch", "catch/diffcalc-test NM CL choke"},
		{"mania", "mania/diffcalc-test NM CL 98FC"},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			g := loadPPGolden(t, tc.golden, tc.name)
			srv := newOSUFileServer(t)
			h := newPPHarness(t, srv.URL)
			id := int32(9000 + g.Mode)
			bm, raw := addPPMap(t, h, id, g.MapFile, int16(g.Mode))
			srv.serve(id, raw)

			s := g.Score
			score := s.LegacyTotalScore
			if score == 0 {
				score = 1_000_000
			}
			rec := h.do(submitRequest(t, scoreSubmission{
				md5: bm.Md5, user: "cookiezi", grade: "A", passed: "True", replay: replay,
				mods: int(g.Mods), mode: g.Mode, combo: s.Combo, score: score,
				hits: fmt.Sprintf("%d:%d:%d:%d:%d:%d", s.N300, s.N100, s.N50, s.NGeki, s.NKatu, s.NMiss),
			}))
			if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "beatmapId:") {
				t.Fatalf("submit: %d %q", rec.Code, rec.Body.String())
			}

			want, err := ppcalc.CalculatePerformance(raw, ppcalc.ScoreParams{
				Mode: g.Mode, Mods: ppmods.Mods(g.Mods) | ppmods.Classic, MaxCombo: s.Combo,
				N300: s.N300, N100: s.N100, N50: s.N50, NGeki: s.NGeki, NKatu: s.NKatu, NMiss: s.NMiss,
				LegacyTotalScore: score,
			})
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(want.Total-g.Performance.Total) > 1e-7*math.Max(1, g.Performance.Total) {
				t.Fatalf("calculator pp %v, golden %v", want.Total, g.Performance.Total)
			}

			sc := h.db.scores[0]
			if sc.Pp != want.Total || sc.Pp == 0 || int(sc.Mode) != g.Mode {
				t.Fatalf("stored pp %v mode %d, want %v mode %d", sc.Pp, sc.Mode, want.Total, g.Mode)
			}
			wantBeatmapPP := strconv.FormatInt(int64(math.Round(want.Total)), 10)
			if got := responseField(t, rec.Body.String(), "beatmap", "ppAfter"); got != wantBeatmapPP {
				t.Errorf("beatmap ppAfter %q, want %q", got, wantBeatmapPP)
			}
			_, wantStatsPP := weightedAccPP([]sqlc.Score{sc})
			st := h.db.stats[[2]int32{1001, int32(g.Mode)}]
			if st.Pp != wantStatsPP || st.Pp == 0 {
				t.Errorf("user_stats pp %d, want %d", st.Pp, wantStatsPP)
			}
			if got := responseField(t, rec.Body.String(), "overall", "ppAfter"); got != strconv.Itoa(int(wantStatsPP)) {
				t.Errorf("overall ppAfter %q, want %d", got, wantStatsPP)
			}
		})
	}
}

func TestSubmitScorePPCachesOsuFile(t *testing.T) {
	replay := bytes.Repeat([]byte{0x5d}, 64)
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9100, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)

	submit := func() float64 {
		t.Helper()
		rec := h.do(submitRequest(t, scoreSubmission{md5: bm.Md5, user: "cookiezi", grade: "S", passed: "True",
			replay: replay, hits: "120:4:0:0:0:0", combo: 160, score: 300_000}))
		if rec.Code != http.StatusOK {
			t.Fatalf("submit: %d %q", rec.Code, rec.Body.String())
		}
		return h.db.scores[len(h.db.scores)-1].Pp
	}

	first := submit()
	if first == 0 || srv.requests(bm.ID) != 1 {
		t.Fatalf("first pp %v, requests %d", first, srv.requests(bm.ID))
	}
	cached, err := os.ReadFile(filepath.Join(h.cfg.DataDir, "osu", "9100.osu"))
	if err != nil || !bytes.Equal(cached, raw) {
		t.Fatalf("cache not written: %v", err)
	}
	if second := submit(); second != first || srv.requests(bm.ID) != 1 {
		t.Fatalf("second pp %v (first %v), requests %d", second, first, srv.requests(bm.ID))
	}

	if err := os.WriteFile(filepath.Join(h.cfg.DataDir, "osu", "9100.osu"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if third := submit(); third != first || srv.requests(bm.ID) != 2 {
		t.Fatalf("stale cache: pp %v, requests %d", third, srv.requests(bm.ID))
	}
}

func TestSubmitScorePPFallsBackToZero(t *testing.T) {
	replay := bytes.Repeat([]byte{0x5d}, 64)
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)

	mismatch, raw := addPPMap(t, h, 9200, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(mismatch.ID, append(bytes.Clone(raw), '\n'))
	missing, _ := addPPMap(t, h, 9201, "maps/taiko/diffcalc-test.osu", 1)

	for _, tc := range []struct {
		name string
		bm   sqlc.Beatmap
		mode int
	}{{"md5 mismatch", mismatch, 0}, {"404", missing, 1}} {
		rec := h.do(submitRequest(t, scoreSubmission{md5: tc.bm.Md5, user: "cookiezi", grade: "S", passed: "True",
			replay: replay, mode: tc.mode, hits: "100:0:0:0:0:0", combo: 100}))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "beatmapId:") {
			t.Fatalf("%s: %d %q", tc.name, rec.Code, rec.Body.String())
		}
		if sc := h.db.scores[len(h.db.scores)-1]; sc.Pp != 0 || sc.Status != scoreBest {
			t.Fatalf("%s: score %+v", tc.name, sc)
		}
		if got := responseField(t, rec.Body.String(), "beatmap", "ppAfter"); got != "" {
			t.Fatalf("%s: ppAfter %q", tc.name, got)
		}
	}
	if _, err := os.Stat(filepath.Join(h.cfg.DataDir, "osu", "9200.osu")); !os.IsNotExist(err) {
		t.Fatalf("mismatched .osu was cached: %v", err)
	}
	if srv.requests(missing.ID) != 1 {
		t.Fatalf("404 requests %d", srv.requests(missing.ID))
	}
}

func TestSubmitScoreFailedPlayHasNoPP(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9300, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)
	expect(t, h.do(submitRequest(t, scoreSubmission{md5: bm.Md5, user: "cookiezi", grade: "F", passed: "False",
		replay: bytes.Repeat([]byte{0x5d}, 64), hits: "50:0:0:0:0:3", combo: 40})), http.StatusOK, "error: no")
	if h.db.scores[0].Pp != 0 || srv.requests(bm.ID) != 0 {
		t.Fatalf("failed play pp %v, requests %d", h.db.scores[0].Pp, srv.requests(bm.ID))
	}
}

func submitPP(t *testing.T, h *harness, s scoreSubmission) sqlc.Score {
	t.Helper()
	s.passed, s.replay = "True", bytes.Repeat([]byte{0x5d}, 64)
	if s.user == "" {
		s.user = "cookiezi"
	}
	if s.grade == "" {
		s.grade = "S"
	}
	rec := h.do(submitRequest(t, s))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "beatmapId:") {
		t.Fatalf("submit %+v: %d %q", s, rec.Code, rec.Body.String())
	}
	return h.db.scores[len(h.db.scores)-1]
}

func TestSubmitScorePPRejectsImpossibleCounts(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9400, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)

	if sc := submitPP(t, h, scoreSubmission{md5: bm.Md5, hits: "120:4:0:0:0:0", combo: 160}); sc.Pp == 0 {
		t.Fatal("valid score has no pp")
	}
	for _, tc := range []struct {
		name  string
		hits  string
		combo int
	}{
		{"negative count", "120:4:0:0:0:-1", 160},
		{"negative combo", "120:4:0:0:0:0", -1},
		{"no judgements", "0:0:0:0:0:0", 0},
		{"more hits than objects", "100000:0:0:0:0:0", 160},
		{"combo above max", "120:4:0:0:0:0", 100000},
	} {
		if sc := submitPP(t, h, scoreSubmission{md5: bm.Md5, hits: tc.hits, combo: tc.combo}); sc.Pp != 0 {
			t.Errorf("%s: pp %v", tc.name, sc.Pp)
		}
	}
}

func TestSubmitScorePPUnrankedBeatmap(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9500, "maps/osu/diffcalc-test.osu", 0)
	h.db.maps[len(h.db.maps)-1].Status = statusPending
	srv.serve(bm.ID, raw)

	if sc := submitPP(t, h, scoreSubmission{md5: bm.Md5, hits: "120:4:0:0:0:0", combo: 160}); sc.Pp != 0 {
		t.Fatalf("pending map pp %v", sc.Pp)
	}
	if n := srv.requests(bm.ID); n != 0 {
		t.Fatalf("downloaded .osu for a pending map %d times", n)
	}
}

func TestSubmitScorePPUnrankedMods(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9600, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)

	for name, m := range map[string]ppmods.Mods{"AT": ppmods.AT, "CN": ppmods.CN, "TP": ppmods.TP,
		"V2": ppmods.V2, "RD": ppmods.RD, "HDV2": ppmods.HD | ppmods.V2} {
		if sc := submitPP(t, h, scoreSubmission{md5: bm.Md5, hits: "120:4:0:0:0:0", combo: 160, mods: int(m)}); sc.Pp != 0 {
			t.Errorf("%s: pp %v", name, sc.Pp)
		}
	}
	for name, m := range map[string]ppmods.Mods{"HD": ppmods.HD, "RX": ppmods.RX, "AP": ppmods.AP} {
		if sc := submitPP(t, h, scoreSubmission{md5: bm.Md5, hits: "120:4:0:0:0:0", combo: 160, mods: int(m)}); sc.Pp == 0 {
			t.Errorf("%s: no pp", name)
		}
	}
}

func TestSubmitScorePPImpersonatedMergesBanchoStats(t *testing.T) {
	h, fake := impersonationHarness(t)
	bm, raw := addPPMap(t, h, 9700, "maps/osu/diffcalc-test.osu", 0)
	// The fake osu.ppy.sh serves no .osu files; seed the cache instead.
	dir := filepath.Join(h.cfg.DataDir, "osu")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "9700.osu"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	sc := submitPP(t, h, scoreSubmission{md5: bm.Md5, user: "bancho_Heartz", hits: "120:4:0:0:0:0", combo: 160})
	if sc.Pp <= 0 || sc.Status != scoreBest {
		t.Fatalf("score %+v", sc)
	}
	pps := []float64{sc.Pp, 500, 400}
	slices.SortFunc(pps, func(a, b float64) int { return cmp.Compare(b, a) })
	want := 14120.0
	for i, p := range pps {
		want += p * math.Pow(0.95, float64(i))
	}
	if st := h.db.stats[[2]int32{heartzID, 0}]; st.Pp != int32(math.Round(want)) || st.BanchoRank >= 5000 {
		t.Fatalf("stats pp %d rank %d, want pp %v", st.Pp, st.BanchoRank, math.Round(want))
	}
	if fake.CountRequests("/rankings/osu/performance") == 0 {
		t.Fatal("rank was not looked up")
	}
}

func TestVanillaLeaderboardAndPerformanceBests(t *testing.T) {
	srv := newOSUFileServer(t)
	h := newPPHarness(t, srv.URL)
	bm, raw := addPPMap(t, h, 9800, "maps/osu/diffcalc-test.osu", 0)
	srv.serve(bm.ID, raw)

	low := scoreSubmission{md5: bm.Md5, score: 900000, hits: "90:20:10:0:0:4", combo: 40, grade: "A"}
	first := submitPP(t, h, low)
	best := submitPP(t, h, scoreSubmission{md5: bm.Md5, score: 300000, hits: "120:4:0:0:0:0", combo: 160})
	if best.Status != scoreSubmitted || best.Pp <= first.Pp {
		t.Fatalf("expected lower score with higher pp, got %+v after %+v", best, first)
	}
	wantAcc, wantPP := weightedAccPP([]sqlc.Score{best, first})
	check := func(ranked int64) {
		t.Helper()
		st := h.db.stats[[2]int32{1001, 0}]
		if st.Pp != wantPP || st.Accuracy != wantAcc || st.RankedScore != ranked || st.ACount != 1 || st.SCount != 0 {
			t.Fatalf("stats %+v, want %dpp, accuracy %v, ranked score %d and one A", st, wantPP, wantAcc, ranked)
		}
	}
	check(first.Score)
	low.score = 950000
	last := submitPP(t, h, low)
	if last.Status != scoreBest || last.Pp >= best.Pp {
		t.Fatalf("expected new leaderboard best with lower pp, got %+v", last)
	}
	check(last.Score)
	for _, dry := range []bool{true, false} {
		if r := recalc(t, h, RecalcOptions{DryRun: dry}); r.StatsUpdated != 0 || r.BestStatusUpdated != 0 {
			t.Fatalf("dry run %v changed bests: %+v", dry, r)
		}
		check(last.Score)
	}
}

func TestPreservedScoreBonus(t *testing.T) {
	score := func(id int64, m ppmods.Mods, points int64, pp float64) sqlc.Score {
		return sqlc.Score{ID: id, MapMd5: "a", Mods: int32(m), Score: points, Pp: pp, PpCalculated: true, Accuracy: 99}
	}
	other := score(8, 0, 100, 50)
	other.MapMd5, other.Accuracy = "b", 90
	missing := score(9, 0, 999, 0)
	missing.PpCalculated = false
	rows := []sqlc.Score{
		score(1, 0, 900, 190), score(2, 0, 800, 200), score(3, 0, 700, 180),
		score(4, ppmods.HD, 800, 160), score(5, ppmods.HD, 800, 160),
		score(6, ppmods.NC, 700, 140), score(7, ppmods.NC|ppmods.DT, 600, 130),
		other, missing, score(10, ppmods.PF, 50, 0), score(11, ppmods.PF|ppmods.SD, 40, 0),
	}
	slices.Reverse(rows)
	got := preservedScores(rows, 1000)
	var ids []int64
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	if !slices.Equal(ids, []int64{2, 1, 4, 6, 8, 10}) {
		t.Fatalf("preserved IDs %v", ids)
	}
	acc, pp := weightedAccPP(got)
	want := int32(math.Round(200 + 50*0.95 + (1250.0/3)*(1-math.Pow(0.995, 6))))
	if pp != want || math.Abs(acc-(99+90*0.95)/1.95) > 1e-9 {
		t.Fatalf("pp %d, want %d, accuracy %v", pp, want, acc)
	}
	if limited := preservedScores(rows, 3); len(limited) != 3 || limited[2].ID != 4 {
		t.Fatalf("limit applied before preservation: %+v", limited)
	}
}
