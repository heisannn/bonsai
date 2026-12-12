package osu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy/ppytest"
)

func (f *fakeDB) GetBanchoUserStats(_ context.Context, p sqlc.GetBanchoUserStatsParams) (sqlc.BanchoUserStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.banchoStats[[2]int32{p.UserID, int32(p.Mode)}]; ok {
		return st, nil
	}
	return sqlc.BanchoUserStat{}, pgx.ErrNoRows
}

func (f *fakeDB) ListBanchoBestScores(_ context.Context, p sqlc.ListBanchoBestScoresParams) ([]sqlc.BanchoBestScore, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.BanchoBestScore
	for _, sc := range f.banchoBest {
		if sc.UserID == p.UserID && sc.Mode == p.Mode {
			out = append(out, sc)
		}
	}
	return out, nil
}

func (f *fakeDB) GetBanchoBestScoreByMap(_ context.Context, p sqlc.GetBanchoBestScoreByMapParams) (sqlc.BanchoBestScore, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sc := range f.banchoBest {
		if sc.UserID == p.UserID && sc.MapMd5 == p.MapMd5 && sc.Mode == p.Mode {
			return sc, nil
		}
	}
	return sqlc.BanchoBestScore{}, pgx.ErrNoRows
}

const (
	heartzID     int32 = 50
	heartzBancho int32 = 777
	rankedMD5          = "33333333333333333333333333333333"
)

// impersonationHarness adds "bancho_Heartz" playing as Bancho's Heartz:
// 15000pp at #5000, whose synced top plays are 500pp and 400pp (880pp
// weighted, so 14120pp is bonus). osu.ppy.sh is a fake that records requests.
func impersonationHarness(t *testing.T) (*harness, *ppytest.Server) {
	t.Helper()
	fake := ppytest.New(t)
	h := newHarness(t, fake.Configure)
	f := h.db
	bancho := heartzBancho
	u := f.users[1001]
	u.ID, u.Name, u.SafeName, u.Email = heartzID, "Heartz", "bancho_heartz", "bancho_heartz@impersonate.invalid"
	u.Privileges = int32(auth.PrivUnrestricted | auth.PrivVerified | auth.PrivSupporter)
	u.BanchoUserID = &bancho
	f.users[heartzID] = u
	f.sessions[heartzID] = sqlc.BanchoSession{UserID: heartzID, LastSeenAt: time.Now()}
	f.stats[[2]int32{heartzID, 0}] = sqlc.UserStat{UserID: heartzID, Mode: 0, Pp: 15000, BanchoRank: 5000,
		Accuracy: 98.5, Plays: 1234, RankedScore: 7_000_000, TotalScore: 9_000_000}
	f.banchoStats = map[[2]int32]sqlc.BanchoUserStat{{heartzID, 0}: {UserID: heartzID, Mode: 0,
		BasePp: 15000, BonusPp: 14120, BaseRank: 5000, BaseAccuracy: 98.5}}
	f.banchoBest = []sqlc.BanchoBestScore{
		{UserID: heartzID, Mode: 0, BanchoScoreID: 1, BeatmapID: 1, MapMd5: strings.Repeat("1", 32), Score: 9, Pp: 500, Accuracy: 99},
		{UserID: heartzID, Mode: 0, BanchoScoreID: 2, BeatmapID: 2, MapMd5: strings.Repeat("2", 32), Score: 9, Pp: 400, Accuracy: 98},
	}
	f.maps = append(f.maps, sqlc.Beatmap{ID: 3, SetID: 39804, Md5: rankedMD5, Filename: "ranked.osu", Version: "Ranked", Status: 2})
	return h, fake
}

// overallChart returns the "Overall Ranking" chart fields of a submission response.
func overallChart(t *testing.T, body string) map[string]string {
	t.Helper()
	_, overall, ok := strings.Cut(body, "chartId:overall|")
	if !ok {
		t.Fatalf("no overall chart in %q", body)
	}
	out := map[string]string{}
	for _, kv := range strings.Split(overall, "|") {
		if k, v, ok := strings.Cut(kv, ":"); ok {
			out[k] = v
		}
	}
	return out
}

func TestSubmitScoreImpersonatedWithoutPPKeepsBanchoStats(t *testing.T) {
	h, fake := impersonationHarness(t)
	rec := h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "bancho_Heartz", grade: "S", passed: "True",
		replay: bytes.Repeat([]byte{1}, 64)}))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %q", rec.Code, rec.Body.String())
	}
	chart := overallChart(t, rec.Body.String())
	if chart["rankBefore"] != "5000" || chart["rankAfter"] != "5000" || chart["ppBefore"] != "15000" || chart["ppAfter"] != "15000" {
		t.Fatalf("chart = %v", chart)
	}
	st := h.db.stats[[2]int32{heartzID, 0}]
	if st.Pp != 15000 || st.BanchoRank != 5000 || st.Accuracy != 98.5 || st.Plays != 1235 {
		t.Fatalf("stats = %+v", st)
	}
	if len(h.db.scores) != 1 || h.db.scores[0].UserID != heartzID {
		t.Fatalf("score not stored locally: %+v", h.db.scores)
	}
	if n := fake.CountRequests("/rankings/"); n != 0 {
		t.Fatalf("%d ranking requests for unchanged pp", n)
	}
	if w := fake.Writes(); len(w) != 0 {
		t.Fatalf("wrote to osu.ppy.sh: %v", w)
	}
}

func TestSubmitScoreImpersonatedMergesLocalTopPlay(t *testing.T) {
	h, fake := impersonationHarness(t)
	h.db.scores = []sqlc.Score{{ID: 99, MapMd5: rankedMD5, UserID: heartzID, Mode: 0, Score: 1, Pp: 600, PpCalculated: true, Accuracy: 100, Passed: true, Status: scoreSubmitted, Grade: "X"}}

	rec := h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "bancho_Heartz", grade: "S", passed: "True",
		replay: bytes.Repeat([]byte{1}, 64)}))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %q", rec.Code, rec.Body.String())
	}
	// 600 + 500·0.95 + 400·0.95² + 14120 bonus = 15556pp, which the fake
	// ranking (rank r has 20000-r pp) places at #4444.
	chart := overallChart(t, rec.Body.String())
	if chart["rankBefore"] != "5000" || chart["rankAfter"] != "4444" || chart["ppBefore"] != "15000" ||
		chart["ppAfter"] != "15556" || chart["accuracyAfter"] != "99.03" {
		t.Fatalf("chart = %v", chart)
	}
	if st := h.db.stats[[2]int32{heartzID, 0}]; st.Pp != 15556 || st.BanchoRank != 4444 {
		t.Fatalf("stats = %+v", st)
	}
	if fake.CountRequests("/rankings/osu/performance") == 0 {
		t.Fatal("rank was not looked up")
	}
	if w := fake.Writes(); len(w) != 0 {
		t.Fatalf("wrote to osu.ppy.sh: %v", w)
	}

	// A later play that does not beat the best keeps the merged stats.
	h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "bancho_Heartz", grade: "A", passed: "True",
		replay: bytes.Repeat([]byte{1}, 64), score: 1000}))
	if st := h.db.stats[[2]int32{heartzID, 0}]; st.Pp != 15556 || st.BanchoRank != 4444 {
		t.Fatalf("stats after a worse play = %+v", st)
	}
}

func impersonatedScoresURL(md5 string) string {
	return strings.Replace(scoresURL(md5, mapFilename, ""), "us=cookiezi", "us=bancho_Heartz", 1)
}

func TestGetScoresShowsBanchoPersonalBest(t *testing.T) {
	h, _ := impersonationHarness(t)
	played := time.Unix(1700000000, 0)
	h.db.banchoBest = append(h.db.banchoBest, sqlc.BanchoBestScore{UserID: heartzID, Mode: 0, BanchoScoreID: 4242,
		BeatmapID: 129891, MapMd5: mapMD5, Score: 70_000_000, Pp: 700, Accuracy: 99.5, MaxCombo: 2385,
		N300: 2010, N100: 3, Mods: 24, Grade: "XH", Perfect: true, PlayedAt: played})
	h.db.scores = []sqlc.Score{
		{ID: 1, MapMd5: mapMD5, UserID: 1001, Score: 52310021, Status: 2, PlayedAt: played},
		{ID: 2, MapMd5: mapMD5, UserID: heartzID, Score: 1000, Status: 2, PlayedAt: played, Grade: "D"},
	}

	body := h.get(impersonatedScoresURL(mapMD5)).Body.String()
	lines := strings.Split(body, "\n")
	// The synced Bancho score beats the local one and ranks first; it has no replay.
	if want := "4242|Heartz|70000000|2385|0|3|2010|0|0|0|1|24|50|1|1700000000|0"; lines[4] != want {
		t.Fatalf("personal best\n got %q\nwant %q\nbody %q", lines[4], want, body)
	}

	info := httptest.NewRequest(http.MethodPost, "/web/osu-getbeatmapinfo.php?u=bancho_Heartz&h="+testPwMD5,
		strings.NewReader(fmt.Sprintf(`{"Filenames":[%q],"Ids":[]}`, mapFilename)))
	expect(t, h.do(info), http.StatusOK, "0|129891|39804|"+mapMD5+"|1|XH|N|N|N")

	user := h.db.users[heartzID]
	user.HideOfficialLeaderboard = true
	h.db.users[heartzID] = user
	lines = strings.Split(h.get(impersonatedScoresURL(mapMD5)).Body.String(), "\n")
	if !strings.HasPrefix(lines[4], "2|Heartz|1000|") {
		t.Fatalf("hidden official PB: %q", lines[4])
	}
	h.db.scores[1].Status = 1
	lines = strings.Split(h.get(impersonatedScoresURL(mapMD5)).Body.String(), "\n")
	if lines[4] != "" {
		t.Fatalf("expected empty PB, got %q", lines[4])
	}
	h.db.scores[1].Status = 2
	user.HideOfficialLeaderboard = false
	h.db.users[heartzID] = user

	// A better local play takes over, with its replay.
	h.db.scores[1].Score = 80_000_000
	lines = strings.Split(h.get(impersonatedScoresURL(mapMD5)).Body.String(), "\n")
	if !strings.HasPrefix(lines[4], "2|Heartz|80000000|") || !strings.HasSuffix(lines[4], "|1") {
		t.Fatalf("local personal best = %q", lines[4])
	}
}

func TestRegisterAccountRejectsImpersonationNames(t *testing.T) {
	h := newHarness(t)
	rec := h.do(registerRequest(url.Values{
		"user[username]":   {"bancho_Heartz"},
		"user[user_email]": {"heartz@example.com"},
		"user[password]":   {"Tr0ub4dor&3"},
		"check":            {"0"},
	}))
	var body map[string]map[string]map[string][]string
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if got := body["form_error"]["user"]["username"]; !slices.Equal(got, []string{auth.MsgUsernameBanned}) {
		t.Fatalf("username errors = %v", got)
	}
	if _, err := h.db.GetUserBySafeName(context.Background(), "bancho_heartz"); err == nil {
		t.Fatal("account created")
	}
}

func TestImpersonatedAuthByPresenceName(t *testing.T) {
	h, _ := impersonationHarness(t)
	h.db.scores = []sqlc.Score{{ID: 1, MapMd5: mapMD5, UserID: 1001, Score: 52310021, Status: 2, PlayedAt: time.Unix(1700000000, 0)}}

	// Real osu! stable clients send the Bancho presence name ("Heartz") instead of "bancho_Heartz".
	u := strings.Replace(scoresURL(mapMD5, mapFilename, ""), "us=cookiezi", "us=Heartz", 1)
	rec := h.get(u)
	if rec.Code != http.StatusOK {
		t.Fatalf("GetScores with presence name = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "cookiezi|52310021") {
		t.Fatalf("unexpected leaderboard body: %q", rec.Body.String())
	}
}

func TestSubmitScorePseudoBanchoRank(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			fake := ppytest.New(t)
			h := newHarness(t, fake.Configure)
			u := h.db.users[1001]
			u.UseBanchoRank = enabled
			h.db.users[1001] = u
			h.db.maps = append(h.db.maps, sqlc.Beatmap{ID: 3, SetID: 39804, Md5: rankedMD5, Filename: "ranked.osu", Version: "Ranked", Status: 2})
			h.db.scores = []sqlc.Score{{ID: 99, MapMd5: rankedMD5, UserID: 1001, Mode: 0, Score: 1, Pp: 15000, PpCalculated: true, Passed: true, Accuracy: 100, Status: 2, Grade: "X"}}
			h.db.stats[[2]int32{1001, 0}] = sqlc.UserStat{UserID: 1001, Mode: 0, Pp: 15000, Accuracy: 100, Plays: 1}

			rec := h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "S", passed: "True",
				replay: bytes.Repeat([]byte{1}, 64)}))
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d %q", rec.Code, rec.Body.String())
			}
			chart := overallChart(t, rec.Body.String())
			if n := fake.CountRequests("/rankings/"); (n > 0) != enabled {
				t.Fatalf("%d ranking requests", n)
			}
			wantBefore, wantAfter := "1", "1"
			if enabled {
				beforeRank, err := fake.Client().RankForPP(t.Context(), "osu", 15000, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				afterRank, err := fake.Client().RankForPP(t.Context(), "osu", float64(mustAtoi(t, chart["ppAfter"])), 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				wantBefore, wantAfter = fmt.Sprint(beforeRank), fmt.Sprint(afterRank)
			}
			if chart["ppBefore"] != "15000" || chart["rankBefore"] != wantBefore || chart["rankAfter"] != wantAfter {
				t.Fatalf("chart = %v", chart)
			}
		})
	}
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
