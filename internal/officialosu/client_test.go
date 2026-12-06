package officialosu

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/heisannn/bonsai/internal/config"
)

// fakeBancho is a fake osu.ppy.sh. Its performance ranking gives rank r
// exactly 20000-r pp, so page 200 ends at rank 10,000 with 10,000 pp.
type fakeBancho struct {
	*httptest.Server
	t *testing.T

	mu         sync.Mutex
	tokenCalls int
	calls      []string // GET request URIs
	writes     []string // anything other than GET /api/v2 or POST /oauth/token
	force401   int
}

func newFakeBancho(t *testing.T) *fakeBancho {
	f := &fakeBancho{t: t}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeBancho) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/oauth/token" && r.Method == http.MethodPost {
		_ = r.ParseForm()
		if r.FormValue("grant_type") != "client_credentials" || r.FormValue("scope") != "public" {
			f.t.Errorf("oauth form = %v", r.Form)
		}
		f.tokenCalls++
		fmt.Fprintf(w, `{"token_type":"Bearer","expires_in":86400,"access_token":"tok-%d"}`, f.tokenCalls)
		return
	}
	if r.Method != http.MethodGet {
		f.writes = append(f.writes, r.Method+" "+r.URL.RequestURI())
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.force401 > 0 {
		f.force401--
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") != fmt.Sprintf("Bearer tok-%d", f.tokenCalls) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.calls = append(f.calls, r.URL.RequestURI())
	switch {
	case r.URL.Path == "/api/v2/users/Heartz/osu" && r.URL.Query().Get("key") == "username",
		r.URL.Path == "/api/v2/users/777/osu" && r.URL.Query().Get("key") == "id":
		fmt.Fprint(w, `{"id":777,"username":"Heartz","country_code":"JP","statistics":{
			"pp":12345.6,"global_rank":321,"hit_accuracy":98.76,"ranked_score":1000,"total_score":5000,
			"play_count":42,"play_time":3600,"maximum_combo":2000,"total_hits":99999,
			"grade_counts":{"ss":1,"ssh":2,"s":3,"sh":4,"a":5}}}`)
	case r.URL.Path == "/api/v2/users/777/scores/best":
		q := r.URL.Query()
		if q.Get("mode") != "taiko" || q.Get("limit") != "100" || q.Get("legacy_only") != "1" {
			f.t.Errorf("best scores query = %v", q)
		}
		fmt.Fprint(w, `[{"id":9001,"user_id":777,"score":1234567,"pp":456.7,"accuracy":0.9876,"max_combo":800,
			"perfect":true,"mods":["HD","NC"],"rank":"SH","created_at":"2024-01-02T03:04:05Z",
			"statistics":{"count_300":700,"count_100":3,"count_50":0,"count_miss":0,"count_katu":null,"count_geki":1},
			"beatmap":{"id":55,"checksum":"0123456789abcdef0123456789abcdef"}}]`)
	case r.URL.Path == "/api/v2/scores/taiko/9001/download":
		w.Header().Set("Content-Type", "application/x-osu-replay")
		w.Write([]byte("\x01osr\x00bytes"))
	case r.URL.Path == "/api/v2/rankings/osu/performance":
		page, err := strconv.Atoi(r.URL.Query().Get("cursor[page]"))
		if err != nil || page < 1 || page > rankingLastPage {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"ranking":[`)
		for i := range rankingPageSize {
			rank := (page-1)*rankingPageSize + i + 1
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `{"pp":%d,"global_rank":%d,"user":{"id":%d,"username":"p%d"}}`, 20000-rank, rank, rank, rank)
		}
		fmt.Fprint(w, `]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeBancho) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls
	f.calls = nil
	return c
}

func newTestClient(f *fakeBancho, store *fakeStore) *Client {
	cfg := config.Config{OfficialOsuURL: f.URL, OsuAPIClientID: "42", OsuAPIClientSecret: "secret"}
	if store == nil {
		return New(cfg, nil, nil, nil)
	}
	return New(cfg, nil, store, nil)
}

type fakeStore struct {
	mu   sync.Mutex
	data map[string][]byte
	ttl  map[string]time.Duration
}

func (s *fakeStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[key]
	return v, ok, nil
}

func (s *fakeStore) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	s.ttl[key] = ttl
	return nil
}

func TestConfigured(t *testing.T) {
	var nilClient *Client
	if nilClient.Configured() {
		t.Fatal("nil client is configured")
	}
	if New(config.Config{OfficialOsuURL: "https://osu.ppy.sh"}, nil, nil, nil).Configured() {
		t.Fatal("client without credentials is configured")
	}
	if _, err := nilClient.Get(context.Background(), "/me"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil client Get err = %v", err)
	}
}

func TestGetRefreshesRevokedToken(t *testing.T) {
	f := newFakeBancho(t)
	c := newTestClient(f, nil)
	ctx := context.Background()
	if _, err := c.GetUser(ctx, "Heartz", "osu"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetUser(ctx, "Heartz", "osu"); err != nil {
		t.Fatal(err)
	}
	if f.tokenCalls != 1 {
		t.Fatalf("token reused: tokenCalls = %d", f.tokenCalls)
	}
	f.force401 = 1
	if _, err := c.GetUser(ctx, "Heartz", "osu"); err != nil {
		t.Fatalf("after 401: %v", err)
	}
	if f.tokenCalls != 2 {
		t.Fatalf("tokenCalls after 401 = %d, want 2", f.tokenCalls)
	}
}

func TestGetUser(t *testing.T) {
	f := newFakeBancho(t)
	c := newTestClient(f, nil)
	ctx := context.Background()
	u, err := c.GetUser(ctx, "Heartz", "osu")
	if err != nil {
		t.Fatal(err)
	}
	st := u.Statistics
	if u.ID != 777 || u.Username != "Heartz" || u.CountryCode != "JP" || st.PP != 12345.6 || st.GlobalRank != 321 ||
		st.HitAccuracy != 98.76 || st.PlayCount != 42 || st.GradeCounts.SSH != 2 || st.GradeCounts.A != 5 {
		t.Fatalf("user = %+v", u)
	}
	if byID, err := c.GetUserByID(ctx, 777, "osu"); err != nil || byID.Username != "Heartz" {
		t.Fatalf("by id = %+v, %v", byID, err)
	}
	if _, err := c.GetUser(ctx, "nobody here", "osu"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown user err = %v", err)
	}
	if got := f.takeCalls(); got[len(got)-1] != "/api/v2/users/nobody%20here/osu?key=username" {
		t.Fatalf("calls = %v", got)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes = %v", f.writes)
	}
}

func TestGetUserBestScores(t *testing.T) {
	f := newFakeBancho(t)
	scores, err := newTestClient(f, nil).GetUserBestScores(context.Background(), 777, "taiko", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(scores) != 1 {
		t.Fatalf("scores = %+v", scores)
	}
	sc := scores[0]
	if sc.ID != 9001 || sc.PP != 456.7 || sc.Accuracy != 0.9876 || sc.Rank != "SH" || !sc.Perfect ||
		sc.Beatmap.ID != 55 || sc.Beatmap.Checksum != "0123456789abcdef0123456789abcdef" ||
		sc.Statistics.N300 != 700 || sc.Statistics.Ngeki != 1 || AcronymsToMods(sc.Mods) != 8|64|512 ||
		!time.Time(sc.CreatedAt).Equal(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("score = %+v", sc)
	}
}

func TestRankForPP(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name               string
		target, base       float64
		baseRank, want     int32
		maxCalls, minCalls int
	}{
		{name: "no pp", target: 0, base: 5000, baseRank: 80000, want: 0},
		{name: "unchanged pp keeps synced rank", target: 12345.6, base: 12345.6, baseRank: 321, want: 321},
		{name: "inside top 10k", target: 19000.5, base: 18000, baseRank: 2000, want: 1000, minCalls: 2, maxCalls: 10},
		{name: "tie takes the tied position", target: 15000, base: 14000, baseRank: 6000, want: 5000, minCalls: 2, maxCalls: 10},
		{name: "above #1", target: 25000, base: 18000, baseRank: 2000, want: 1, minCalls: 2, maxCalls: 10},
		{name: "exactly the last entry", target: 10000, base: 9000, baseRank: 20000, want: 10000, minCalls: 2, maxCalls: 10},
		// Anchored at (10000pp, #10000) and (5000pp, #40000): rank ∝ pp^-2.
		{name: "below top 10k passes through own rank", target: 5000.5, base: 5000, baseRank: 40000, want: 39992, minCalls: 1, maxCalls: 1},
		{name: "below top 10k interpolates", target: 7071.0678, base: 5000, baseRank: 40000, want: 20000, minCalls: 1, maxCalls: 1},
		{name: "below top 10k extrapolates", target: 2500, base: 5000, baseRank: 40000, want: 160000, minCalls: 1, maxCalls: 1},
		{name: "just below the last entry", target: 9999.99, base: 5000, baseRank: 40000, want: 10001, minCalls: 1, maxCalls: 1},
		// No usable anchor: rank ∝ pp^-3.
		{name: "fallback without own rank", target: 5000, base: 5000, baseRank: 0, want: 80000, minCalls: 1, maxCalls: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeBancho(t)
			got, err := newTestClient(f, nil).RankForPP(ctx, "osu", tc.target, tc.base, tc.baseRank)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("rank = %d, want %d", got, tc.want)
			}
			if calls := f.takeCalls(); len(calls) < tc.minCalls || len(calls) > tc.maxCalls {
				t.Fatalf("%d calls, want %d..%d: %v", len(calls), tc.minCalls, tc.maxCalls, calls)
			}
		})
	}
}

func TestRankForPPCachesRankingPages(t *testing.T) {
	f := newFakeBancho(t)
	store := &fakeStore{data: map[string][]byte{}, ttl: map[string]time.Duration{}}
	c := newTestClient(f, store)
	ctx := context.Background()
	first, err := c.RankForPP(ctx, "osu", 19000.5, 18000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.takeCalls()) == 0 {
		t.Fatal("first lookup made no requests")
	}
	second, err := c.RankForPP(ctx, "osu", 19000.5, 18000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if calls := f.takeCalls(); len(calls) != 0 || second != first {
		t.Fatalf("cached lookup: rank %d vs %d, calls %v", second, first, calls)
	}
	for key, ttl := range store.ttl {
		if ttl != 15*time.Minute {
			t.Fatalf("%s ttl = %v", key, ttl)
		}
	}
}

func TestRankForPPError(t *testing.T) {
	c := New(config.Config{}, nil, nil, nil)
	if _, err := c.RankForPP(context.Background(), "osu", 100, 50, 10); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetScoreReplay(t *testing.T) {
	f := newFakeBancho(t)
	c := newTestClient(f, nil)
	ctx := context.Background()
	raw, err := c.GetScoreReplay(ctx, "taiko", 9001)
	if err != nil || string(raw) != "\x01osr\x00bytes" {
		t.Fatalf("replay = %q, %v", raw, err)
	}
	if _, err := c.GetScoreReplay(ctx, "osu", 404); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing replay err = %v", err)
	}
	want := []string{"/api/v2/scores/taiko/9001/download", "/api/v2/scores/osu/404/download"}
	if got := f.takeCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls = %v", got)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes = %v", f.writes)
	}
}
