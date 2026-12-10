package webapi

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

func TestRankingsUseListOrderWithoutPerRowQueries(t *testing.T) {
	h := newHarness(t)
	carol := h.db.addUser(sqlc.User{Name: "Carol", Privileges: h.alice.Privileges, Country: "JP"})
	h.db.stats[[2]int32{carol.ID, 0}] = sqlc.UserStat{UserID: carol.ID, RankedScore: 75}

	r := h.do(http.MethodGet, "/api/v2/rankings/osu/performance", "")
	h.mustStatus(r, http.StatusOK)
	var got api.Rankings
	r.decode(&got)
	if got.Total != 2 || len(got.Ranking) != 2 || *got.Ranking[0].GlobalRank != 1 || *got.Ranking[1].GlobalRank != 2 ||
		got.Ranking[0].CountryRank != nil {
		t.Fatalf("performance = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/rankings/osu/score", "")
	h.mustStatus(r, http.StatusOK)
	r.decode(&got)
	var order []int32
	for _, e := range got.Ranking {
		order = append(order, e.User.Id)
	}
	if got.Total != 3 || !slices.Equal(order, []int32{h.alice.ID, carol.ID, h.bob.ID}) || *got.Ranking[2].GlobalRank != 3 {
		t.Fatalf("score = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/rankings/osu/score?country=JP&page=2&limit=1", "")
	h.mustStatus(r, http.StatusOK)
	r.decode(&got)
	if got.Total != 2 || len(got.Ranking) != 1 || got.Ranking[0].User.Id != carol.ID ||
		got.Ranking[0].CountryRank == nil || *got.Ranking[0].CountryRank != 2 || got.Ranking[0].GlobalRank != nil {
		t.Fatalf("score/JP page 2 = %s", r.Body)
	}

	if n := h.db.callCount("GetUserStats"); n != 0 {
		t.Fatalf("rankings ran GetUserStats %d times", n)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/rankings/osu/performance?page=2147483647", ""), http.StatusBadRequest)
}

func TestSearchBatchesBeatmapsets(t *testing.T) {
	h := newHarness(t)
	h.db.sets[2] = sqlc.Beatmapset{ID: 2, Artist: "Kenji Ninuma", Title: "DISCO QUEEN", Creator: "peppy", Status: 2}
	r := h.do(http.MethodGet, "/api/v2/search?query=disco&mode=beatmapset", "")
	h.mustStatus(r, http.StatusOK)
	var got api.SearchResult
	r.decode(&got)
	if got.Beatmapset == nil || got.Beatmapset.Total != 2 {
		t.Fatalf("search = %s", r.Body)
	}
	for _, set := range got.Beatmapset.Data {
		switch set.Id {
		case 1:
			if len(set.Beatmaps) != 2 || set.FavouriteCount != 7 || set.Rating == nil || *set.Rating != 8.5 {
				t.Fatalf("set 1 = %+v", set)
			}
		case 2:
			if set.Beatmaps == nil || len(set.Beatmaps) != 0 || set.Rating != nil {
				t.Fatalf("set 2 = %+v", set)
			}
		}
	}
	for _, q := range []string{"ListBeatmapsBySetIDs", "CountFavouritesBySetIDs", "ListBeatmapsetRatings"} {
		if n := h.db.callCount(q); n != 1 {
			t.Fatalf("%s ran %d times, want 1", q, n)
		}
	}
}

func TestImpersonationBestPrefetchesMaps(t *testing.T) {
	h := newHarness(t)
	h.db.banchoBest = append(h.db.banchoBest, sqlc.BanchoBestScore{
		UserID: 6, BanchoScoreID: 9004, BeatmapID: 999, MapMd5: "md5-disco-hard", Score: 1, Pp: 550, Accuracy: 90, Grade: "B",
	})
	r := h.do(http.MethodGet, "/api/v2/users/6/scores/best", "")
	h.mustStatus(r, http.StatusOK)
	var scores []api.Score
	r.decode(&scores)
	var ids []int64
	for _, s := range scores {
		ids = append(ids, s.Id)
	}
	if !slices.Equal(ids, []int64{200, 9002, 9004, 9003}) {
		t.Fatalf("merged = %v", ids)
	}
	if scores[2].Beatmap == nil || scores[2].Beatmap.Id != 76 || scores[2].Beatmapset == nil || scores[2].Beatmapset.Id != 1 {
		t.Fatalf("md5 fallback = %+v", scores[2])
	}
	if scores[0].Beatmapset == nil || scores[0].Beatmapset.Id != 39804 {
		t.Fatalf("local set = %+v", scores[0])
	}
	if n := h.db.callCount("GetBeatmapByID"); n != 0 {
		t.Fatalf("GetBeatmapByID ran %d times", n)
	}
	for _, q := range []string{"ListBeatmapsByIDs", "ListBeatmapsByMD5s", "ListBeatmapsetsByIDs"} {
		if n := h.db.callCount(q); n != 1 {
			t.Fatalf("%s ran %d times, want 1", q, n)
		}
	}
}

func TestBestScoresKeepMapsWithoutSetRow(t *testing.T) {
	h := newHarness(t)
	h.db.maps = append(h.db.maps, sqlc.Beatmap{ID: 77, SetID: 404, Md5: "md5-orphan", Version: "Insane", Status: 2})
	h.db.scores = append(h.db.scores, sqlc.Score{
		ID: 105, MapMd5: "md5-orphan", UserID: 3, Score: 1, Pp: 1000, Accuracy: 99, Grade: "S", Passed: true, Status: 2,
	})
	r := h.do(http.MethodGet, "/api/v2/users/3/scores/best", "")
	h.mustStatus(r, http.StatusOK)
	var scores []api.Score
	r.decode(&scores)
	if len(scores) != 3 || scores[0].Id != 105 || scores[0].Beatmap == nil || scores[0].Beatmap.Id != 77 ||
		scores[0].Beatmapset != nil || scores[1].Beatmapset == nil {
		t.Fatalf("best = %s", r.Body)
	}
}

func TestAuthRateLimit(t *testing.T) {
	h := newHarness(t)
	h.srv.authRate.Burst = 2
	h.e = newEcho(h.srv)
	body := `{"username":"alice","password":"wrong password"}`
	for range 2 {
		h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", body), http.StatusUnauthorized)
	}
	r := h.do(http.MethodPost, "/api/v2/bonsai/auth/login", body)
	h.mustStatus(r, http.StatusTooManyRequests)
	var e api.ErrorResponse
	r.decode(&e)
	if e.Error != "too many requests" {
		t.Fatalf("body = %s", r.Body)
	}
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/register", `{}`), http.StatusTooManyRequests)
	for _, client := range []string{"203.0.113.7", "203.0.113.7", "203.0.113.8"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v2/bonsai/auth/login", strings.NewReader(body))
		req.RemoteAddr = "10.0.0.2:41234"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", client)
		rec := httptest.NewRecorder()
		h.e.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d", client, rec.Code)
		}
	}
}

func TestLoginWithoutAccountChecksDummyHash(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(timingEqualizerHash()))
	if err != nil || cost != bcrypt.DefaultCost {
		t.Fatalf("dummy hash cost = %d, %v", cost, err)
	}
	h := newHarness(t)
	wrong := h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"alice","password":"nope"}`)
	missing := h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"nobody","password":"nope"}`)
	if wrong.Code != missing.Code || wrong.Body.String() != missing.Body.String() {
		t.Fatalf("wrong password %d %s vs missing user %d %s", wrong.Code, wrong.Body, missing.Code, missing.Body)
	}
}

func sessionCookieOf(r response) *http.Cookie {
	for _, c := range r.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	return nil
}

func TestSessionLifecycle(t *testing.T) {
	h := newHarness(t)
	session := h.login("alice")
	hash := string(hashToken(strings.TrimPrefix(session, sessionCookie+"=")))

	r := h.do(http.MethodGet, "/api/v2/me", "", "Cookie", session)
	h.mustStatus(r, http.StatusOK)
	if sessionCookieOf(r) != nil {
		t.Fatal("fresh session re-issued its cookie")
	}

	ws := h.db.sessions[hash]
	ws.ExpiresAt = time.Now().Add(sessionTTL/2 - time.Minute)
	h.db.sessions[hash] = ws
	r = h.do(http.MethodGet, "/api/v2/me", "", "Cookie", session)
	h.mustStatus(r, http.StatusOK)
	if ck := sessionCookieOf(r); ck == nil || ck.MaxAge != int(sessionTTL/time.Second) {
		t.Fatalf("extended cookie = %+v", ck)
	}
	if got := h.db.sessions[hash].ExpiresAt; time.Until(got) < sessionTTL-time.Minute {
		t.Fatalf("expires_at not extended: %v", got)
	}

	ws = h.db.sessions[hash]
	ws.LastSeenAt = time.Now().Add(-2 * touchInterval)
	expires := ws.ExpiresAt
	h.db.sessions[hash] = ws
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", "", "Cookie", session), http.StatusOK)
	if got := h.db.sessions[hash]; time.Since(got.LastSeenAt) > time.Minute || !got.ExpiresAt.Equal(expires) {
		t.Fatalf("touched session = %+v", got)
	}

	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login",
		`{"username":"alice","password":"`+testPassword+`"}`, "Cookie", session), http.StatusOK)
	if _, ok := h.db.sessions[hash]; ok {
		t.Fatal("old session survived re-login")
	}
	if len(h.db.sessions) != 1 {
		t.Fatalf("sessions = %d", len(h.db.sessions))
	}

	h.db.sessions["expired"] = sqlc.WebSession{ExpiresAt: time.Now().Add(-time.Second)}
	if n, err := h.srv.CleanupExpiredSessions(t.Context()); err != nil || n != 1 {
		t.Fatalf("cleanup = %d, %v", n, err)
	}
	j := StartSessionJanitor(h.srv, time.Hour)
	j.Shutdown()
}

func TestLogoutWithBearer(t *testing.T) {
	h := newHarness(t)
	token := strings.TrimPrefix(h.login("alice"), sessionCookie+"=")
	r := h.do(http.MethodPost, "/api/v2/bonsai/auth/logout", "", "Authorization", "Bearer "+token)
	h.mustStatus(r, http.StatusNoContent)
	if len(r.Result().Cookies()) != 0 {
		t.Fatalf("bearer logout set cookies: %+v", r.Result().Cookies())
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", "", "Authorization", "Bearer "+token), http.StatusUnauthorized)
}

func TestAuthCSRFChecks(t *testing.T) {
	h := newHarness(t)
	login := `{"username":"alice","password":"` + testPassword + `"}`
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", login, "Origin", "https://evil.example"), http.StatusForbidden)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", login, "Origin", defaultCORSOrigin), http.StatusOK)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", login, "Content-Type", "text/plain"), http.StatusUnsupportedMediaType)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/register", login, "Content-Type", "application/x-www-form-urlencoded"),
		http.StatusUnsupportedMediaType)
	session := h.login("alice")
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/logout", "", "Cookie", session, "Origin", "https://evil.example"),
		http.StatusForbidden)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", "", "Cookie", session), http.StatusOK)
}

func TestSessionCookieSecureOverride(t *testing.T) {
	h := newHarness(t)
	insecure := false
	h.srv.cfg.CookieSecure = &insecure
	r := h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"alice","password":"`+testPassword+`"}`)
	h.mustStatus(r, http.StatusOK)
	if ck := sessionCookieOf(r); ck == nil || ck.Secure {
		t.Fatalf("cookie = %+v", ck)
	}
}

func TestRegisterRunsInTransaction(t *testing.T) {
	h := newHarness(t)
	var txs int
	h.srv.tx = func(ctx context.Context, fn func(sqlc.Querier) error) error {
		txs++
		return fn(h.db)
	}
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/register",
		`{"username":"New Player","user_email":"new@example.com","password":"`+testPassword+`"}`), http.StatusCreated)
	if txs != 1 {
		t.Fatalf("transactions = %d", txs)
	}
}

func TestRegisterRaceMapsUniqueViolation(t *testing.T) {
	for constraint, check := range map[string]func(api.RegistrationErrorResponse) bool{
		"users_safe_name_key": func(r api.RegistrationErrorResponse) bool {
			u := r.FormError.User
			return u.Username != nil && (*u.Username)[0] == auth.MsgUsernameTaken && u.UserEmail == nil
		},
		"users_email_key": func(r api.RegistrationErrorResponse) bool {
			u := r.FormError.User
			return u.UserEmail != nil && (*u.UserEmail)[0] == auth.MsgEmailTaken && u.Username == nil
		},
	} {
		h := newHarness(t)
		h.db.createUser = func(sqlc.CreateUserParams) error {
			return &pgconn.PgError{Code: "23505", ConstraintName: constraint}
		}
		r := h.do(http.MethodPost, "/api/v2/bonsai/auth/register",
			`{"username":"Racer","user_email":"racer@example.com","password":"`+testPassword+`"}`)
		h.mustStatus(r, http.StatusUnprocessableEntity)
		var body api.RegistrationErrorResponse
		r.decode(&body)
		if !check(body) {
			t.Fatalf("%s: %s", constraint, r.Body)
		}
	}
}

func TestReplayHeaderClampsOutOfRangeCounts(t *testing.T) {
	h := newHarness(t)
	sc := &h.db.scores[0]
	sc.Score, sc.N300, sc.Nmiss, sc.MaxCombo = math.MaxInt32+10, math.MaxUint16+5, -3, 70000
	dir := filepath.Join(h.cfg.DataDir, "replays")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "100.osr"), []byte("f"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := h.do(http.MethodGet, "/api/v2/scores/100/download", "")
	h.mustStatus(r, http.StatusOK)
	want := EncodeOSR(OSRHeader{
		Mode: 0, Version: osrVersion, MapMD5: "md5-dive", PlayerName: "Alice", ReplayMD5: replayMD5(*sc, "Alice"),
		N300: math.MaxUint16, Score: math.MaxInt32, MaxCombo: math.MaxUint16, Mods: 8, PlayedAt: sc.PlayedAt, OnlineScoreID: 100,
	}, []byte("f"))
	if !bytes.Equal(r.Body.Bytes(), want) {
		t.Fatalf("replay = %x\nwant %x", r.Body.Bytes(), want)
	}
}

// The web client calls encodeURIComponent("@name"), so the router must decode
// %40 before the handler sees the "@" prefix.
func TestGetUserByPercentEncodedUsername(t *testing.T) {
	h := newHarness(t)
	for target, want := range map[string]int32{
		"/api/v2/users/%40alice":           h.alice.ID,
		"/api/v2/users/%40Bob%20Smith/osu": h.bob.ID,
	} {
		r := h.do(http.MethodGet, target, "")
		h.mustStatus(r, http.StatusOK)
		var u api.UserExtended
		r.decode(&u)
		if u.Id != want {
			t.Fatalf("%s = %+v, want user %d", target, u, want)
		}
	}
}

// The Vite dev server origin must be allowed by default, with no CORS config.
func TestLoginFromViteDevOrigin(t *testing.T) {
	h := newHarness(t)
	if len(h.cfg.CORSOrigins) != 0 {
		t.Fatalf("harness sets CORSOrigins = %v", h.cfg.CORSOrigins)
	}
	login := `{"username":"alice","password":"` + testPassword + `"}`
	r := h.do(http.MethodPost, "/api/v2/bonsai/auth/login", login, "Origin", "http://localhost:5173")
	h.mustStatus(r, http.StatusOK)
	if got := r.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
	if got := r.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("Access-Control-Allow-Credentials = %q", got)
	}
	if sessionCookieOf(r) == nil {
		t.Fatal("login set no session cookie")
	}
}
