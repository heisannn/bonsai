package osu

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/osu/rijndael"
	"github.com/heisannn/bonsai/internal/ppy"
)

// fakeDB is an in-memory sqlc.Querier. Queries the tests do not expect hit
// the nil embedded interface and panic.
type fakeDB struct {
	sqlc.Querier

	mu          sync.Mutex
	users       map[int32]sqlc.User
	sessions    map[int32]sqlc.BanchoSession
	sets        map[int32]sqlc.Beatmapset
	maps        []sqlc.Beatmap
	scores      []sqlc.Score
	stats       map[[2]int32]sqlc.UserStat
	friends     map[int32][]int32
	favourites  map[int32][]int32
	ratings     map[string]map[int32]int16
	comments    []sqlc.Comment
	statsModes  []int16
	dmReads     []sqlc.MarkDirectMessagesReadParams
	replayViews int
	banchoStats map[[2]int32]sqlc.BanchoUserStat
	banchoBest  []sqlc.BanchoBestScore
}

func newFakeDB() *fakeDB {
	return &fakeDB{
		users:      map[int32]sqlc.User{},
		sessions:   map[int32]sqlc.BanchoSession{},
		sets:       map[int32]sqlc.Beatmapset{},
		stats:      map[[2]int32]sqlc.UserStat{},
		friends:    map[int32][]int32{},
		favourites: map[int32][]int32{},
		ratings:    map[string]map[int32]int16{},
	}
}

func (f *fakeDB) GetUserBySafeName(_ context.Context, safe string) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if u.SafeName == safe {
			return u, nil
		}
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (f *fakeDB) GetUserByID(_ context.Context, id int32) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.users[id]; ok {
		return u, nil
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (f *fakeDB) GetLatestSessionByUser(_ context.Context, id int32) (sqlc.BanchoSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.sessions[id]; ok {
		return s, nil
	}
	return sqlc.BanchoSession{}, pgx.ErrNoRows
}

func (f *fakeDB) DeleteSessionsByUser(_ context.Context, id int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, id)
	return nil
}

func (f *fakeDB) UsernameExists(ctx context.Context, safe string) (bool, error) {
	_, err := f.GetUserBySafeName(ctx, safe)
	return err == nil, nil
}

func (f *fakeDB) EmailExists(_ context.Context, email string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Email, email) {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeDB) CreateUser(_ context.Context, p sqlc.CreateUserParams) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := sqlc.User{ID: int32(len(f.users) + 5000), Name: p.Name, SafeName: p.SafeName, Email: p.Email,
		PwBcrypt: p.PwBcrypt, Privileges: p.Privileges, Country: p.Country}
	f.users[u.ID] = u
	return u, nil
}

func (f *fakeDB) CreateUserStats(_ context.Context, p sqlc.CreateUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statsModes = p.Modes
	for _, m := range p.Modes {
		k := [2]int32{p.UserID, int32(m)}
		if _, ok := f.stats[k]; !ok {
			f.stats[k] = sqlc.UserStat{UserID: p.UserID, Mode: m}
		}
	}
	return nil
}

func (f *fakeDB) UpdateUserPrivileges(_ context.Context, p sqlc.UpdateUserPrivilegesParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[p.ID]
	u.Privileges = p.Privileges
	f.users[p.ID] = u
	return nil
}

func (f *fakeDB) ListFriendIDs(_ context.Context, id int32) ([]int32, error) {
	return f.friends[id], nil
}

func (f *fakeDB) ListFavouriteSetIDs(_ context.Context, id int32) ([]int32, error) {
	return f.favourites[id], nil
}

func (f *fakeDB) AddFavourite(_ context.Context, p sqlc.AddFavouriteParams) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if slices.Contains(f.favourites[p.UserID], p.SetID) {
		return 0, nil
	}
	f.favourites[p.UserID] = append(f.favourites[p.UserID], p.SetID)
	return 1, nil
}

func (f *fakeDB) MarkDirectMessagesRead(_ context.Context, p sqlc.MarkDirectMessagesReadParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dmReads = append(f.dmReads, p)
	return nil
}

func (f *fakeDB) CreateComment(_ context.Context, p sqlc.CreateCommentParams) (sqlc.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cm := sqlc.Comment{ID: int64(len(f.comments) + 1), TargetID: p.TargetID, TargetType: p.TargetType,
		UserID: p.UserID, TimeMs: p.TimeMs, Comment: p.Comment, Colour: p.Colour}
	f.comments = append(f.comments, cm)
	return cm, nil
}

func (f *fakeDB) ListComments(_ context.Context, p sqlc.ListCommentsParams) ([]sqlc.ListCommentsRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []sqlc.ListCommentsRow
	for _, cm := range f.comments {
		want := map[string]int64{"replay": p.ScoreID, "map": p.MapID, "song": p.SetID}[cm.TargetType]
		if cm.TargetID == want {
			u := f.users[cm.UserID]
			rows = append(rows, sqlc.ListCommentsRow{Comment: cm, UserName: u.Name, UserPrivileges: u.Privileges})
		}
	}
	return rows, nil
}

func (f *fakeDB) GetBeatmapByMD5(_ context.Context, md5 string) (sqlc.Beatmap, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, bm := range f.maps {
		if bm.Md5 == md5 {
			return bm, nil
		}
	}
	return sqlc.Beatmap{}, pgx.ErrNoRows
}

func (f *fakeDB) GetBeatmapByID(_ context.Context, id int32) (sqlc.Beatmap, error) {
	for _, bm := range f.maps {
		if bm.ID == id {
			return bm, nil
		}
	}
	return sqlc.Beatmap{}, pgx.ErrNoRows
}

func (f *fakeDB) GetBeatmapByFilename(_ context.Context, name string) (sqlc.Beatmap, error) {
	for _, bm := range f.maps {
		if bm.Filename == name {
			return bm, nil
		}
	}
	return sqlc.Beatmap{}, pgx.ErrNoRows
}

func (f *fakeDB) ListBeatmapsByFilenames(_ context.Context, names []string) ([]sqlc.Beatmap, error) {
	var out []sqlc.Beatmap
	for _, bm := range f.maps {
		if slices.Contains(names, bm.Filename) {
			out = append(out, bm)
		}
	}
	return out, nil
}

func (f *fakeDB) GetBeatmapset(_ context.Context, id int32) (sqlc.Beatmapset, error) {
	if s, ok := f.sets[id]; ok {
		return s, nil
	}
	return sqlc.Beatmapset{}, pgx.ErrNoRows
}

func (f *fakeDB) IncrementBeatmapPlays(_ context.Context, p sqlc.IncrementBeatmapPlaysParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.maps {
		if f.maps[i].Md5 == p.Md5 {
			f.maps[i].Plays++
			if p.Passed {
				f.maps[i].Passes++
			}
		}
	}
	return nil
}

func (f *fakeDB) GetAverageRating(_ context.Context, md5 string) (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var sum, n float64
	for _, r := range f.ratings[md5] {
		sum += float64(r)
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return sum / n, nil
}

func (f *fakeDB) HasRated(_ context.Context, p sqlc.HasRatedParams) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.ratings[p.MapMd5][p.UserID]
	return ok, nil
}

func (f *fakeDB) UpsertRating(_ context.Context, p sqlc.UpsertRatingParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ratings[p.MapMd5] == nil {
		f.ratings[p.MapMd5] = map[int32]int16{}
	}
	f.ratings[p.MapMd5][p.UserID] = p.Rating
	return nil
}

func (f *fakeDB) unrestricted(id int32) bool {
	return auth.Privileges(f.users[id].Privileges).Has(auth.PrivUnrestricted)
}

func (f *fakeDB) ListMapLeaderboard(_ context.Context, p sqlc.ListMapLeaderboardParams) ([]sqlc.ListMapLeaderboardRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []sqlc.ListMapLeaderboardRow
	for _, sc := range f.scores {
		u := f.users[sc.UserID]
		if sc.MapMd5 != p.MapMd5 || sc.Mode != p.Mode || sc.Status != 2 || !f.unrestricted(sc.UserID) && sc.UserID != p.ViewerID {
			continue
		}
		if p.Mods != nil && sc.Mods != *p.Mods || p.Country != nil && u.Country != *p.Country {
			continue
		}
		if p.FriendsOnly && sc.UserID != p.ViewerID && !slices.Contains(f.friends[p.ViewerID], sc.UserID) {
			continue
		}
		rows = append(rows, sqlc.ListMapLeaderboardRow{Score: sc, UserName: u.Name, UserCountry: u.Country})
	}
	slices.SortFunc(rows, func(a, b sqlc.ListMapLeaderboardRow) int { return int(b.Score.Score - a.Score.Score) })
	return rows[:min(len(rows), int(p.MaxRows))], nil
}

func (f *fakeDB) GetBestScore(_ context.Context, p sqlc.GetBestScoreParams) (sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sc := range slices.Backward(f.scores) {
		if sc.UserID == p.UserID && sc.MapMd5 == p.MapMd5 && sc.Mode == p.Mode && sc.Status == 2 {
			return sc, nil
		}
	}
	return sqlc.Score{}, pgx.ErrNoRows
}

func (f *fakeDB) GetScore(_ context.Context, id int64) (sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sc := range f.scores {
		if sc.ID == id {
			return sc, nil
		}
	}
	return sqlc.Score{}, pgx.ErrNoRows
}

func (f *fakeDB) GetScoreRank(_ context.Context, p sqlc.GetScoreRankParams) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rank := int32(1)
	for _, sc := range f.scores {
		if sc.MapMd5 == p.MapMd5 && sc.Mode == p.Mode && sc.Status == 2 && f.unrestricted(sc.UserID) && sc.Score > p.Score {
			rank++
		}
	}
	return rank, nil
}

func (f *fakeDB) DemoteBestScores(_ context.Context, p sqlc.DemoteBestScoresParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, sc := range f.scores {
		if sc.UserID == p.UserID && sc.MapMd5 == p.MapMd5 && sc.Mode == p.Mode && sc.Status == 2 {
			f.scores[i].Status = 1
		}
	}
	return nil
}

func (f *fakeDB) CreateScore(_ context.Context, p sqlc.CreateScoreParams) (sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sc := sqlc.Score{ID: int64(len(f.scores) + 1_000_000), MapMd5: p.MapMd5, UserID: p.UserID, Mode: p.Mode,
		Score: p.Score, Pp: p.Pp, Accuracy: p.Accuracy, MaxCombo: p.MaxCombo, Mods: p.Mods, N300: p.N300,
		N100: p.N100, N50: p.N50, Nmiss: p.Nmiss, Nkatu: p.Nkatu, Ngeki: p.Ngeki, Grade: p.Grade,
		Perfect: p.Perfect, Passed: p.Passed, Status: p.Status, ClientFlags: p.ClientFlags,
		OnlineChecksum: p.OnlineChecksum, PlayedAt: time.Now()}
	f.scores = append(f.scores, sc)
	return sc, nil
}

func (f *fakeDB) ListUserBestScores(_ context.Context, p sqlc.ListUserBestScoresParams) ([]sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	status := map[string]int16{}
	for _, bm := range f.maps {
		status[bm.Md5] = bm.Status
	}
	var out []sqlc.Score
	for _, sc := range f.scores {
		if st := status[sc.MapMd5]; sc.UserID == p.UserID && sc.Mode == p.Mode && sc.Status == 2 && (st == 2 || st == 3) {
			out = append(out, sc)
		}
	}
	slices.SortStableFunc(out, func(a, b sqlc.Score) int { return cmp.Compare(b.Pp, a.Pp) })
	return out[:min(len(out), int(p.MaxRows))], nil
}

func (f *fakeDB) ScoreExistsByChecksum(_ context.Context, sum string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.scores, func(sc sqlc.Score) bool { return sum != "" && sc.OnlineChecksum == sum }), nil
}

func (f *fakeDB) UpsertBeatmapset(_ context.Context, p sqlc.UpsertBeatmapsetParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets[p.ID] = sqlc.Beatmapset(p)
	return nil
}

func (f *fakeDB) UpsertBeatmap(_ context.Context, p sqlc.UpsertBeatmapParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	bm := sqlc.Beatmap{ID: p.ID, SetID: p.SetID, Md5: p.Md5, Filename: p.Filename, Version: p.Version, Mode: p.Mode,
		Status: p.Status, Cs: p.Cs, Od: p.Od, Ar: p.Ar, Hp: p.Hp, Stars: p.Stars, Bpm: p.Bpm, LengthSec: p.LengthSec,
		LastUpdate: p.LastUpdate}
	if i := slices.IndexFunc(f.maps, func(m sqlc.Beatmap) bool { return m.ID == p.ID }); i >= 0 {
		bm.Plays, bm.Passes = f.maps[i].Plays, f.maps[i].Passes
		f.maps[i] = bm
		return nil
	}
	f.maps = append(f.maps, bm)
	return nil
}

func (f *fakeDB) GetUserStats(_ context.Context, p sqlc.GetUserStatsParams) (sqlc.UserStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.stats[[2]int32{p.UserID, int32(p.Mode)}]; ok {
		return st, nil
	}
	return sqlc.UserStat{}, pgx.ErrNoRows
}

func (f *fakeDB) UpdateUserStats(_ context.Context, p sqlc.UpdateUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stats[[2]int32{p.UserID, int32(p.Mode)}] = sqlc.UserStat{UserID: p.UserID, Mode: p.Mode,
		TotalScore: p.TotalScore, RankedScore: p.RankedScore, Pp: p.Pp, Plays: p.Plays, Playtime: p.Playtime,
		Accuracy: p.Accuracy, MaxCombo: p.MaxCombo, TotalHits: p.TotalHits, XhCount: p.XhCount,
		XCount: p.XCount, ShCount: p.ShCount, SCount: p.SCount, ACount: p.ACount, BanchoRank: p.BanchoRank}
	return nil
}

func (f *fakeDB) GetGlobalRank(_ context.Context, p sqlc.GetGlobalRankParams) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st := f.stats[[2]int32{p.UserID, int32(p.Mode)}]; st.Pp > 0 {
		return 1, nil
	}
	return 0, nil
}

func (f *fakeDB) IncrementReplayViews(context.Context, sqlc.IncrementReplayViewsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replayViews++
	return nil
}

const (
	testPassword = "correct horse"
	mapMD5       = "a5b99395a42bd55bc5eb1d2411cbdf8b"
	mapFilename  = "xi - FREEDOM DiVE (Nakagawa-Kanon) [FOUR DIMENSIONS].osu"
)

var testPwMD5 = auth.MD5Hex(testPassword)

type harness struct {
	t   *testing.T
	db  *fakeDB
	cfg config.Config
	e   *echo.Echo
	srv *Server
}

func newHarness(t *testing.T, mutate ...func(*config.Config)) *harness {
	t.Helper()
	return newHarnessWithStore(t, nil, mutate...)
}

func newHarnessWithStore(t *testing.T, store cache.Store, mutate ...func(*config.Config)) *harness {
	t.Helper()
	return newHarnessWithClient(t, store, &http.Client{Transport: testTransport{}}, mutate...)
}

type testTransport struct{ allowOsuFiles bool }

func (tr testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if host := r.URL.Hostname(); host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return nil, fmt.Errorf("test transport: refusing non-loopback request to %s", r.URL)
	}
	if !tr.allowOsuFiles && strings.HasPrefix(r.URL.Path, "/osu/") {
		return nil, fmt.Errorf("test transport: .osu downloads disabled: %s", r.URL)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func newHarnessWithClient(t *testing.T, store cache.Store, client *http.Client, mutate ...func(*config.Config)) *harness {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPwMD5), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeDB()
	now := time.Now()
	for _, u := range []sqlc.User{
		{ID: 1001, Name: "cookiezi", Country: "KR", Privileges: int32(auth.PrivUnrestricted)},
		{ID: 2, Name: "peppy", Country: "AU", Privileges: int32(auth.PrivUnrestricted | auth.PrivSupporter)},
		{ID: 3, Name: "Offline Guy", Country: "JP", Privileges: int32(auth.PrivUnrestricted)},
		{ID: 4, Name: "restricted", Country: "JP"},
	} {
		u.SafeName = auth.SafeName(u.Name)
		u.Email = u.SafeName + "@example.com"
		u.PwBcrypt = string(hash)
		f.users[u.ID] = u
	}
	f.sessions[1001] = sqlc.BanchoSession{UserID: 1001, LastSeenAt: now}
	f.sessions[2] = sqlc.BanchoSession{UserID: 2, LastSeenAt: now}
	f.sessions[3] = sqlc.BanchoSession{UserID: 3, LastSeenAt: now.Add(-time.Hour)}
	f.friends[1001] = []int32{3, 2}
	f.sets[39804] = sqlc.Beatmapset{ID: 39804, Artist: "xi", Title: "FREEDOM DiVE", Creator: "Nakagawa-Kanon",
		Status: 2, LastUpdate: time.Date(2014, 5, 18, 15, 41, 48, 0, time.UTC)}
	f.maps = []sqlc.Beatmap{
		{ID: 129891, SetID: 39804, Md5: mapMD5, Filename: mapFilename, Version: "FOUR DIMENSIONS", Status: 2,
			Plays: 10, Passes: 4, LastUpdate: time.Date(2014, 5, 18, 15, 41, 48, 0, time.UTC)},
		{ID: 129892, SetID: 39804, Md5: strings.Repeat("b", 32), Filename: "pending.osu", Version: "Pending", Status: 0},
	}

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Domain = "example.com"
	cfg.MirrorBeatmapURL = "" // tests opt in to an httptest mirror
	for _, m := range mutate {
		m(&cfg)
	}
	e := echo.New()
	logger := slog.New(slog.DiscardHandler)
	srv := NewServer(f, cfg, client, logger, store, ppy.New(cfg, nil, store, logger))
	Register(e, srv)
	return &harness{t: t, db: f, cfg: cfg, e: e, srv: srv}
}

func (h *harness) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.e.ServeHTTP(rec, req)
	return rec
}

func (h *harness) get(target string) *httptest.ResponseRecorder {
	return h.do(httptest.NewRequest(http.MethodGet, target, nil))
}

func authQuery(user string) string {
	return fmt.Sprintf("u=%s&h=%s", url.QueryEscape(user), testPwMD5)
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, code int, body string) {
	t.Helper()
	if rec.Code != code || rec.Body.String() != body {
		t.Fatalf("got %d %q, want %d %q", rec.Code, rec.Body.String(), code, body)
	}
}

type part struct {
	name, filename string
	data           []byte
}

func multipartRequest(t *testing.T, target string, parts []part) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		hdr := textproto.MIMEHeader{}
		if p.filename != "" {
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, p.name, p.filename))
			hdr.Set("Content-Type", "application/octet-stream")
		} else {
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q`, p.name))
		}
		pw, err := w.CreatePart(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pw.Write(p.data); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	req := httptest.NewRequest(http.MethodPost, target, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req
}

func pngBytes() []byte {
	b := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, []byte("chunks...")...)
	return append(b, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82)
}

func TestGetScreenshot(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.cfg.DataDir, "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aB3_x-Yz.png"), pngBytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.cfg.DataDir, "secret.png"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := h.get("/ss/aB3_x-Yz.png")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pngBytes()) || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("got %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	notFound := `{"status":"Screenshot not found."}`
	for _, path := range []string{"/ss/missing1.png", "/ss/aB3_x-Yz.jpg", "/ss/aB3_x-Yz.gif", "/ss/..%2Fsecret.png"} {
		rec := h.get(path)
		if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != notFound {
			t.Errorf("%s: got %d %q", path, rec.Code, rec.Body.String())
		}
	}
}

func TestUploadScreenshot(t *testing.T) {
	h := newHarness(t)
	upload := func(user string, img []byte) *httptest.ResponseRecorder {
		return h.do(multipartRequest(t, "/web/osu-screenshot.php", []part{
			{name: "u", data: []byte(user)}, {name: "p", data: []byte(testPwMD5)}, {name: "v", data: []byte("1")},
			{name: "ss", filename: "ss.png", data: img},
		}))
	}

	rec := upload("cookiezi", pngBytes())
	if rec.Code != http.StatusOK || !regexp.MustCompile(`^[A-Za-z0-9_-]{8}\.png$`).MatchString(rec.Body.String()) {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	saved, err := os.ReadFile(filepath.Join(h.cfg.DataDir, "screenshots", rec.Body.String()))
	if err != nil || !bytes.Equal(saved, pngBytes()) {
		t.Fatalf("saved file: %v", err)
	}
	if got := h.get("/ss/" + rec.Body.String()); got.Code != http.StatusOK {
		t.Fatalf("fetch uploaded screenshot: %d", got.Code)
	}

	jfif := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}, []byte("JFIF\x00rest")...)
	if rec := upload("cookiezi", jfif); rec.Code != http.StatusOK || !strings.HasSuffix(rec.Body.String(), ".jpeg") {
		t.Fatalf("jpeg: got %d %q", rec.Code, rec.Body.String())
	}
	exif := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x10}, []byte("Exif\x00rest")...)
	expect(t, upload("cookiezi", exif), http.StatusBadRequest, "Invalid file type")
	expect(t, upload("cookiezi", make([]byte, maxScreenshotSize+1)), http.StatusBadRequest, "Screenshot file too large.")
	expect(t, upload("Offline Guy", pngBytes()), http.StatusUnauthorized, "")
}

func registerRequest(form url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-For", "203.0.113.10")
	req.Header.Set("X-Real-IP", "203.0.113.10")
	return req
}

func TestRegisterAccount(t *testing.T) {
	h := newHarness(t)
	form := url.Values{
		"user[username]":   {"new player"},
		"user[user_email]": {"new@example.com"},
		"user[password]":   {"Tr0ub4dor&3"},
		"check":            {"1"},
	}
	expect(t, h.do(registerRequest(form)), http.StatusOK, "ok")
	if _, err := h.db.GetUserBySafeName(context.Background(), "new_player"); err == nil {
		t.Fatal("check=1 created the account")
	}

	form.Set("check", "0")
	expect(t, h.do(registerRequest(form)), http.StatusOK, "ok")
	u, err := h.db.GetUserBySafeName(context.Background(), "new_player")
	if err != nil {
		t.Fatal("check=0 did not create the account")
	}
	if !auth.VerifyPasswordMD5(auth.MD5Hex("Tr0ub4dor&3"), u.PwBcrypt) || u.Name != "new player" {
		t.Fatalf("stored user %+v", u)
	}
	if !slices.Equal(h.db.statsModes, allModes) || len(allModes) != 12 {
		t.Fatalf("stats modes %v", h.db.statsModes)
	}

	rec := h.do(registerRequest(url.Values{
		"user[username]":   {"cookiezi"},
		"user[user_email]": {"new@example.com"},
		"user[password]":   {"aaaa"},
		"check":            {"1"},
	}))
	var body map[string]map[string]map[string][]string
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	user := body["form_error"]["user"]
	if !slices.Equal(user["username"], []string{auth.MsgUsernameBanned}) ||
		!slices.Equal(user["user_email"], []string{auth.MsgEmailTaken}) ||
		!slices.Equal(user["password"], []string{auth.MsgPasswordLength + "\n" + auth.MsgPasswordUnique}) {
		t.Fatalf("form errors %v", user)
	}

	h = newHarness(t, func(c *config.Config) { c.DisallowIngameRegistration = true })
	rec = h.do(registerRequest(form))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msgRegistrationDisabled) {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestGetFriendsAndAuth(t *testing.T) {
	h := newHarness(t)
	expect(t, h.get("/web/osu-getfriends.php?"+authQuery("cookiezi")), http.StatusOK, "3\n2")
	expect(t, h.get("/web/osu-getfriends.php?"+authQuery("peppy")), http.StatusOK, "")
	// The client URL-encodes names on top of the query encoding.
	expect(t, h.get("/web/osu-getfriends.php?u=Offline%2520Guy&h="+testPwMD5), http.StatusUnauthorized, "")
	expect(t, h.get("/web/osu-getfriends.php?u=nobody&h="+testPwMD5), http.StatusUnauthorized, "")
	expect(t, h.get("/web/osu-getfriends.php?u=cookiezi&h="+auth.MD5Hex("wrong")), http.StatusUnauthorized, "")
	expect(t, h.get("/web/osu-getfriends.php?u=restricted&h="+testPwMD5), http.StatusUnauthorized, "")
}

func TestFavouritesAndMarkAsRead(t *testing.T) {
	h := newHarness(t)
	expect(t, h.get("/web/osu-addfavourite.php?a=39804&"+authQuery("cookiezi")), http.StatusOK, "Added favourite!")
	expect(t, h.get("/web/osu-addfavourite.php?a=39804&"+authQuery("cookiezi")), http.StatusOK, "You've already favourited this beatmap!")
	expect(t, h.get("/web/osu-getfavourites.php?"+authQuery("cookiezi")), http.StatusOK, "39804")

	expect(t, h.get("/web/osu-markasread.php?channel=peppy&"+authQuery("cookiezi")), http.StatusOK, "")
	expect(t, h.get("/web/osu-markasread.php?channel=ghost&"+authQuery("cookiezi")), http.StatusOK, "")
	if want := []sqlc.MarkDirectMessagesReadParams{{ToID: 1001, FromID: 2}}; !slices.Equal(h.db.dmReads, want) {
		t.Fatalf("dm reads %v", h.db.dmReads)
	}
}

func TestComments(t *testing.T) {
	h := newHarness(t)
	post := func(form url.Values) *httptest.ResponseRecorder {
		form.Set("u", "peppy")
		form.Set("p", testPwMD5)
		form.Set("b", "129891")
		form.Set("s", "39804")
		form.Set("r", "55")
		form.Set("m", "0")
		req := httptest.NewRequest(http.MethodPost, "/web/osu-comment.php", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return h.do(req)
	}
	expect(t, post(url.Values{"a": {"post"}, "target": {"map"}, "starttime": {"12345"}, "comment": {"nice jump"}, "f": {"FF0000"}}), http.StatusOK, "")
	expect(t, post(url.Values{"a": {"post"}, "target": {"replay"}, "starttime": {"30210"}, "comment": {"wow"}}), http.StatusOK, "")
	expect(t, post(url.Values{"a": {"get"}}), http.StatusOK, "12345.0\tmap\tsupporter|FF0000\tnice jump\n30210.0\treplay\tsupporter\twow")
}

func TestRedirectsAndDownloads(t *testing.T) {
	h := newHarness(t)
	for path, want := range map[string]string{
		"/d/39804n":                     "https://catboy.best/d/39804?n=0",
		"/d/39804":                      "https://catboy.best/d/39804?n=1",
		"/beatmapsets/39804":            "https://osu.ppy.sh/beatmapsets/39804",
		"/beatmapsets/39804/discussion": "https://osu.ppy.sh/beatmapsets/39804/discussion",
		"/web/maps/xi%20-%20a.osu":      "https://osu.ppy.sh/web/maps/xi%20-%20a.osu",
	} {
		rec := h.get(path)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != want {
			t.Errorf("%s: got %d %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	rec := h.do(httptest.NewRequest(http.MethodPost, "/difficulty-rating", nil))
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "https://osu.ppy.sh/difficulty-rating" {
		t.Errorf("difficulty-rating: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	req := httptest.NewRequest(http.MethodGet, "/web/maps/a.osu", nil)
	req.Host = "osu.ppy.sh"
	expect(t, h.do(req), http.StatusOK, "bancho.py only supports the -devserver connection method")

	h = newHarness(t, func(c *config.Config) { c.RedirectOsuURLs = false })
	if rec := h.get("/beatmaps/129891"); rec.Code != http.StatusNotFound {
		t.Errorf("redirects disabled: got %d", rec.Code)
	}
}

func TestSeasonalAndMisc(t *testing.T) {
	h := newHarness(t)
	if rec := h.get("/web/osu-getseasonal.php"); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("seasonal: %d %q", rec.Code, rec.Body.String())
	}
	h = newHarness(t, func(c *config.Config) { c.SeasonalBGs = []string{"https://a/b.png"} })
	if rec := h.get("/web/osu-getseasonal.php"); strings.TrimSpace(rec.Body.String()) != `["https://a/b.png"]` {
		t.Fatalf("seasonal: %q", rec.Body.String())
	}
	expect(t, h.get("/web/check-updates.php?action=check&stream=stable40"), http.StatusOK, "")
	expect(t, h.get("/web/bancho_connect.php?v=b20210520"), http.StatusOK, "")
}

func TestLastfm(t *testing.T) {
	h := newHarness(t)
	q := "/web/lastfm.php?action=np&us=cookiezi&ha=" + testPwMD5 + "&b="
	expect(t, h.get(q+"129891"), http.StatusOK, "-3")
	expect(t, h.get(q+"a16384"), http.StatusOK, "")
	expect(t, h.get(q+fmt.Sprint("a", lastfmHQFile)), http.StatusOK, "-3")
	if auth.Privileges(h.db.users[1001].Privileges).Has(auth.PrivUnrestricted) {
		t.Fatal("HQ_FILE did not restrict the player")
	}
	if _, online := h.db.sessions[1001]; online {
		t.Fatal("HQ_FILE did not log the player out")
	}
}

func TestRateBeatmap(t *testing.T) {
	h := newHarness(t)
	base := "/web/osu-rate.php?u=cookiezi&p=" + testPwMD5 + "&c="
	expect(t, h.get(base+mapMD5), http.StatusOK, "ok")
	expect(t, h.get(base+strings.Repeat("b", 32)), http.StatusOK, "not ranked")
	expect(t, h.get(base+strings.Repeat("c", 32)), http.StatusOK, "no exist")
	expect(t, h.get(base+mapMD5+"&v=9"), http.StatusOK, "alreadyvoted\n9.0")
	expect(t, h.get(base+mapMD5), http.StatusOK, "alreadyvoted\n9.0")
	expect(t, h.get("/web/osu-rate.php?u=cookiezi&p="+auth.MD5Hex("x")+"&c="+mapMD5), http.StatusUnauthorized, "auth fail")
}

func TestGetBeatmapInfo(t *testing.T) {
	h := newHarness(t)
	h.db.scores = append(h.db.scores, sqlc.Score{ID: 1, MapMd5: mapMD5, UserID: 1001, Mode: 0, Status: 2, Grade: "SH"})
	body := fmt.Sprintf(`{"Filenames":["unknown.osu",%q,"pending.osu"],"Ids":[]}`, mapFilename)
	req := httptest.NewRequest(http.MethodPost, "/web/osu-getbeatmapinfo.php?"+authQuery("cookiezi"), strings.NewReader(body))
	expect(t, h.do(req), http.StatusOK,
		"1|129891|39804|"+mapMD5+"|1|SH|N|N|N\n2|129892|39804|"+strings.Repeat("b", 32)+"|0|N|N|N|N")

	req = httptest.NewRequest(http.MethodPost, "/web/osu-getbeatmapinfo.php?"+authQuery("cookiezi"), strings.NewReader(`{"Filenames":[]}`))
	expect(t, h.do(req), http.StatusBadRequest, "")
}

func scoresURL(md5, filename string, extra string) string {
	q := url.Values{
		"us": {"cookiezi"}, "ha": {testPwMD5}, "s": {"0"}, "vv": {"4"}, "v": {"1"}, "c": {md5},
		"f": {filename}, "m": {"0"}, "i": {"39804"}, "mods": {"0"}, "h": {""}, "a": {"0"},
	}
	return "/web/osu-osz2-getscores.php?" + q.Encode() + extra
}

func TestGetScores(t *testing.T) {
	h := newHarness(t)
	played := time.Unix(1717171717, 0)
	h.db.scores = []sqlc.Score{
		{ID: 1048576, MapMd5: mapMD5, UserID: 1001, Score: 52310021, MaxCombo: 2385, N100: 12, N300: 2001,
			Nkatu: 8, Ngeki: 301, Perfect: true, Mods: 72, Status: 2, PlayedAt: played},
		{ID: 1000001, MapMd5: mapMD5, UserID: 2, Score: 61203112, MaxCombo: 2385, N100: 3, N300: 2012,
			Nkatu: 2, Ngeki: 310, Perfect: true, Mods: 72, Status: 2, PlayedAt: time.Unix(1700000000, 0)},
		{ID: 7, MapMd5: mapMD5, UserID: 4, Score: 99999999, Status: 2, PlayedAt: played}, // restricted
	}
	h.db.ratings[mapMD5] = map[int32]int16{1: 8, 2: 9}

	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK,
		"2|false|129891|39804|2|0|\n0\nxi - FREEDOM DiVE [FOUR DIMENSIONS]\n8.5\n"+
			"1048576|cookiezi|52310021|2385|0|12|2001|0|8|301|1|72|1001|2|1717171717|1\n"+
			"1000001|peppy|61203112|2385|0|3|2012|0|2|310|1|72|2|1|1700000000|1\n"+
			"1048576|cookiezi|52310021|2385|0|12|2001|0|8|301|1|72|1001|2|1717171717|1")

	// Relax moves the request to mode 4, which has no scores.
	expect(t, h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "mods=0", "mods=128", 1)), http.StatusOK,
		"2|false|129891|39804|0|0|\n0\nxi - FREEDOM DiVE [FOUR DIMENSIONS]\n8.5\n\n")
	// The friends leaderboard keeps the viewer and their friends only.
	h.db.friends[1001] = nil
	expect(t, h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "v=1", "v=3", 1)), http.StatusOK,
		"2|false|129891|39804|1|0|\n0\nxi - FREEDOM DiVE [FOUR DIMENSIONS]\n8.5\n"+
			"1048576|cookiezi|52310021|2385|0|12|2001|0|8|301|1|72|1001|2|1717171717|1\n"+
			"1048576|cookiezi|52310021|2385|0|12|2001|0|8|301|1|72|1001|1|1717171717|1")

	expect(t, h.get(scoresURL(strings.Repeat("c", 32), "unknown.osu", "")), http.StatusOK, "-1|false")
	expect(t, h.get(scoresURL(strings.Repeat("c", 32), mapFilename, "")), http.StatusOK, "1|false")
	expect(t, h.get(scoresURL(strings.Repeat("b", 32), "pending.osu", "")), http.StatusOK, "0|false")

	h.db.scores = nil
	h.db.ratings = map[string]map[int32]int16{}
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK,
		"2|false|129891|39804|0|0|\n0\nxi - FREEDOM DiVE [FOUR DIMENSIONS]\n0.0\n\n")
	expect(t, h.get("/web/osu-osz2-getscores.php?us=cookiezi&ha="+auth.MD5Hex("x")+"&s=0&vv=4&v=1&c="+mapMD5+"&f=a&m=0&i=1&mods=0&h=&a=0"),
		http.StatusUnauthorized, "")
}

func TestLeaderboardMode(t *testing.T) {
	for _, tc := range []struct {
		mode     int
		mods     int32
		wantMode int16
		wantMods int32
	}{
		{0, modRelax, 4, modRelax},
		{3, modRelax, 3, 0},
		{0, modAutopilot, 8, modAutopilot},
		{1, modAutopilot, 1, 0},
		{0, modRelax | modAutopilot, 4, modRelax | modAutopilot},
	} {
		if m, mods := leaderboardMode(tc.mode, tc.mods); m != tc.wantMode || mods != tc.wantMods {
			t.Errorf("leaderboardMode(%d, %d) = %d, %d", tc.mode, tc.mods, m, mods)
		}
	}
}

type scoreSubmission struct {
	md5, user, grade, passed string
	mods                     int
	replay                   []byte
	password                 string
	checksum                 string // random when empty
	hits                     string // n300:n100:n50:ngeki:nkatu:nmiss
	score                    int64
	combo                    int
	mode                     int
}

func submitRequest(t *testing.T, s scoreSubmission) *http.Request {
	t.Helper()
	osuver := "20210520"
	key := []byte("osu!-scoreburgr---------" + osuver)
	iv := make([]byte, 32)
	rand.Read(iv)
	if s.checksum == "" {
		s.checksum = rand.Text()
	}
	if s.hits == "" {
		s.hits = "2001:12:0:301:8:0"
	}
	if s.score == 0 {
		s.score = 52310021
	}
	if s.combo == 0 {
		s.combo = 2385
	}
	data := fmt.Sprintf("%s:%s :%s:%s:%d:%d:True:%s:%d:%s:%d:240101120000:%s  ",
		s.md5, s.user, s.checksum, s.hits, s.score, s.combo, s.grade, s.mods, s.passed, s.mode, osuver)
	enc := func(b []byte) []byte {
		ct, err := rijndael.EncryptCBC(key, iv, b)
		if err != nil {
			t.Fatal(err)
		}
		return []byte(base64.StdEncoding.EncodeToString(ct))
	}
	pw := s.password
	if pw == "" {
		pw = testPwMD5
	}
	req := multipartRequest(t, "/web/osu-submit-modular-selector.php", []part{
		{name: "x", data: []byte("0")},
		{name: "ft", data: []byte("0")},
		{name: "fs", data: []byte("AAAA")},
		{name: "bmk", data: []byte(s.md5)},
		{name: "iv", data: []byte(base64.StdEncoding.EncodeToString(iv))},
		{name: "c1", data: []byte("a|b")},
		{name: "st", data: []byte("254000")},
		{name: "pass", data: []byte(pw)},
		{name: "osuver", data: []byte(osuver)},
		{name: "s", data: enc([]byte("clienthash"))},
		{name: "score", data: enc([]byte(data))},
		{name: "score", filename: "replay", data: s.replay},
	})
	req.Header.Set("token", "anything")
	return req
}

func TestSubmitScore(t *testing.T) {
	h := newHarness(t)
	replay := bytes.Repeat([]byte{0x5d}, 64)

	rec := h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "sh", mods: 72, passed: "True", replay: replay}))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %q", rec.Code, rec.Body.String())
	}
	sc := h.db.scores[0]
	if sc.Status != 2 || sc.Grade != "SH" || sc.Mode != 0 || sc.Score != 52310021 || sc.UserID != 1001 || sc.ClientFlags != 2 {
		t.Fatalf("stored score %+v", sc)
	}
	wantAcc := 100 * (300*2001.0 + 100*12) / (300 * 2013.0)
	if sc.Accuracy != wantAcc {
		t.Fatalf("accuracy %v, want %v", sc.Accuracy, wantAcc)
	}
	want := fmt.Sprintf("beatmapId:129891|beatmapSetId:39804|beatmapPlaycount:11|beatmapPasscount:5|approvedDate:2014-05-18 15:41:48\n"+
		"chartId:beatmap|chartUrl:https://osu.example.com/s/39804|chartName:Beatmap Ranking|"+
		"rankBefore:|rankAfter:1|rankedScoreBefore:|rankedScoreAfter:52310021|totalScoreBefore:|totalScoreAfter:52310021|"+
		"maxComboBefore:|maxComboAfter:2385|accuracyBefore:|accuracyAfter:99.6|ppBefore:|ppAfter:|onlineScoreId:%d\n"+
		"chartId:overall|chartUrl:https://example.com/u/1001|chartName:Overall Ranking|"+
		"rankBefore:|rankAfter:1|rankedScoreBefore:|rankedScoreAfter:52310021|totalScoreBefore:|totalScoreAfter:52310021|"+
		"maxComboBefore:|maxComboAfter:2385|accuracyBefore:|accuracyAfter:99.6|ppBefore:|ppAfter:2|achievements-new:", sc.ID)
	if rec.Body.String() != want {
		t.Fatalf("chart\n got %q\nwant %q", rec.Body.String(), want)
	}
	saved, err := os.ReadFile(filepath.Join(h.cfg.DataDir, "replays", fmt.Sprintf("%d.osr", sc.ID)))
	if err != nil || !bytes.Equal(saved, replay) {
		t.Fatalf("replay not saved: %v", err)
	}
	st := h.db.stats[[2]int32{1001, 0}]
	if st.Plays != 1 || st.Playtime != 254 || st.RankedScore != 52310021 || st.ShCount != 1 || st.TotalHits != 2013 {
		t.Fatalf("stats %+v", st)
	}

	// Replay viewing: peppy watches cookiezi's replay.
	rp := h.get(fmt.Sprintf("/web/osu-getreplay.php?m=0&c=%d&%s", sc.ID, authQuery("peppy")))
	if rp.Code != http.StatusOK || !bytes.Equal(rp.Body.Bytes(), replay) || h.db.replayViews != 1 {
		t.Fatalf("getreplay: %d views=%d", rp.Code, h.db.replayViews)
	}
	if rp := h.get("/web/osu-getreplay.php?m=0&c=424242&" + authQuery("peppy")); rp.Code != http.StatusNotFound {
		t.Fatalf("missing replay: %d", rp.Code)
	}

	// A worse pass is stored as submitted, keeping the first as best.
	rec = h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "A", passed: "True", replay: replay}))
	if rec.Code != http.StatusOK || h.db.scores[1].Status != 1 || h.db.scores[0].Status != 2 {
		t.Fatalf("second pass: %d statuses %d %d", rec.Code, h.db.scores[0].Status, h.db.scores[1].Status)
	}

	expect(t, h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "F", passed: "False", replay: replay})),
		http.StatusOK, "error: no")
	if h.db.scores[2].Status != 0 {
		t.Fatalf("failed play status %d", h.db.scores[2].Status)
	}
	if h.db.maps[0].Plays != 13 || h.db.maps[0].Passes != 6 {
		t.Fatalf("beatmap plays %d passes %d", h.db.maps[0].Plays, h.db.maps[0].Passes)
	}

	expect(t, h.do(submitRequest(t, scoreSubmission{md5: strings.Repeat("c", 32), user: "nobody", grade: "S", passed: "True", replay: replay})),
		http.StatusOK, "error: beatmap")
	expect(t, h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "S", passed: "True", replay: replay, password: auth.MD5Hex("x")})),
		http.StatusOK, "")

	// Relax + autopilot: autopilot wins for submission.
	h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "peppy", grade: "S", mods: int(modRelax | modAutopilot), passed: "True", replay: replay}))
	if last := h.db.scores[len(h.db.scores)-1]; last.Mode != 8 {
		t.Fatalf("RX+AP mode %d", last.Mode)
	}

	// A short replay on a pass restricts the player and is not saved.
	h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "peppy", grade: "S", passed: "True", replay: []byte("tiny")}))
	if auth.Privileges(h.db.users[2].Privileges).Has(auth.PrivUnrestricted) {
		t.Fatal("short replay did not restrict the player")
	}
}

func TestSubmitScoreMalformed(t *testing.T) {
	h := newHarness(t)
	req := multipartRequest(t, "/web/osu-submit-modular-selector.php", []part{{name: "score", data: []byte("x")}})
	req.Header.Set("token", "x")
	expect(t, h.do(req), http.StatusOK, "")
}

func TestDirectSearch(t *testing.T) {
	var gotQuery url.Values
	fail := false
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`[
		  {"SetID":39804,"Artist":"x|i","Title":"FREEDOM DiVE","Creator":"Nakagawa-Kanon","RankedStatus":1,
		   "LastUpdate":"2014-05-18T15:41:48","HasVideo":false,"ChildrenBeatmaps":[
		     {"DifficultyRating":7.04,"DiffName":"FOUR DIMENSIONS","CS":4,"OD":8,"AR":9,"HP":6,"Mode":0},
		     {"DifficultyRating":4.2,"DiffName":"Normal","CS":4,"OD":5,"AR":6,"HP":5,"Mode":0}]},
		  {"SetID":1,"Artist":"a","Title":"b","Creator":"c","RankedStatus":1,"LastUpdate":"","HasVideo":true,"ChildrenBeatmaps":null}
		]`))
	}))
	defer mirror.Close()
	h := newHarness(t, func(c *config.Config) { c.MirrorSearchURL = mirror.URL + "/api/search" })

	expect(t, h.get("/web/osu-search.php?r=0&q=FREEDOM+DiVE&m=-1&p=2&"+authQuery("cookiezi")), http.StatusOK,
		"2\n39804.osz|xIi|FREEDOM DiVE|Nakagawa-Kanon|1|10.0|2014-05-18T15:41:48|39804|0|0|0|0|0|"+
			"[4.20⭐] Normal {cs: 4 / od: 5 / ar: 6 / hp: 5}@0,[7.04⭐] FOUR DIMENSIONS {cs: 4 / od: 8 / ar: 9 / hp: 6}@0")
	if gotQuery.Get("query") != "FREEDOM DiVE" || gotQuery.Get("offset") != "200" || gotQuery.Get("amount") != "100" ||
		gotQuery.Get("status") != "1" || gotQuery.Has("mode") {
		t.Fatalf("mirror query %v", gotQuery)
	}

	h.get("/web/osu-search.php?r=4&q=Newest&m=3&p=0&" + authQuery("cookiezi"))
	if gotQuery.Has("query") || gotQuery.Has("status") || gotQuery.Get("mode") != "3" {
		t.Fatalf("mirror query %v", gotQuery)
	}

	fail = true
	expect(t, h.get("/web/osu-search.php?r=4&q=x&m=-1&p=0&"+authQuery("cookiezi")), http.StatusOK,
		"-1\nFailed to retrieve data from the beatmap mirror.")
	expect(t, h.get("/web/osu-search.php?r=4&q=x&m=-1&p=0&u=cookiezi&h="+auth.MD5Hex("x")), http.StatusUnauthorized, "")
}

func TestDirectSearchSet(t *testing.T) {
	h := newHarness(t)
	want := "39804.osz|xi|FREEDOM DiVE|Nakagawa-Kanon|2|10.0|2014-05-18 15:41:48|39804|0|0|0|0|0"
	expect(t, h.get("/web/osu-search-set.php?s=39804&"+authQuery("cookiezi")), http.StatusOK, want)
	expect(t, h.get("/web/osu-search-set.php?b=129891&"+authQuery("cookiezi")), http.StatusOK, want)
	expect(t, h.get("/web/osu-search-set.php?c="+mapMD5+"&"+authQuery("cookiezi")), http.StatusOK, want)
	expect(t, h.get("/web/osu-search-set.php?b=1&"+authQuery("cookiezi")), http.StatusOK, "")
	expect(t, h.get("/web/osu-search-set.php?"+authQuery("cookiezi")), http.StatusOK, "")
}

// Finding 3: unknown maps are fetched from the mirror and cached.
func TestBeatmapMirrorCache(t *testing.T) {
	v2MD5, v1MD5, nestedMD5 := strings.Repeat("d", 32), strings.Repeat("e", 32), strings.Repeat("f", 32)
	var paths []string
	var agents []string
	down := false
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		agents = append(agents, r.Header.Get("User-Agent"))
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/api/v2/md5/" + v2MD5: // bare v2 beatmap: the set comes from /s/
			fmt.Fprintf(w, `{"id":501,"beatmapset_id":500,"checksum":%q,"version":"Insane","mode_int":0,"status":"ranked",
				"cs":4,"accuracy":8,"ar":9,"drain":6,"difficulty_rating":5.5,"bpm":180,"total_length":120,
				"last_updated":"2020-01-02T03:04:05Z"}`, v2MD5)
		case "/api/v2/s/500":
			fmt.Fprintf(w, `{"id":500,"artist":"a/b","title":"Song?","creator":"mapper","status":1,"video":true,
				"last_updated":"2020-01-02T03:04:05+00:00","beatmaps":[
				{"id":501,"beatmapset_id":500,"checksum":%q,"version":"Insane","mode_int":0,"status":1,"difficulty_rating":5.5},
				{"id":502,"beatmapset_id":500,"checksum":%q,"version":"Normal","mode_int":0,"status":-2}]}`,
				v2MD5, strings.Repeat("9", 32))
		case "/api/v2/md5/" + v1MD5: // osu!direct v1 set
			fmt.Fprintf(w, `{"SetID":600,"Artist":"x","Title":"y","Creator":"z","RankedStatus":4,"HasVideo":false,
				"LastUpdate":"2019-05-06T07:08:09","ChildrenBeatmaps":[
				{"BeatmapID":601,"DiffName":"Hard","FileMD5":%q,"Mode":1,"CS":5,"OD":6,"AR":7,"HP":8,
				 "DifficultyRating":4.4,"BPM":150,"TotalLength":90}]}`, v1MD5)
		case "/api/v2/b/701": // v2 beatmap with its set nested
			fmt.Fprintf(w, `{"id":701,"beatmapset_id":700,"checksum":%q,"version":"Extra","mode_int":3,"status":2,
				"beatmapset":{"id":700,"artist":"n","title":"t","creator":"c","status":2,"video":false,
				"last_updated":"2018-01-01T00:00:00Z"}}`, nestedMD5)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mirror.Close()
	h := newHarness(t, func(c *config.Config) { c.MirrorBeatmapURL = mirror.URL + "/api/v2" })

	expect(t, h.get(scoresURL(v2MD5, "whatever.osu", "")), http.StatusOK,
		"2|false|501|500|0|0|\n0\na/b - Song? [Insane]\n0.0\n\n")
	if !slices.Equal(paths, []string{"/api/v2/md5/" + v2MD5, "/api/v2/s/500"}) || agents[0] != "bonsai" {
		t.Fatalf("mirror requests %v %v", paths, agents)
	}
	set := h.db.sets[500]
	if set.Artist != "a/b" || set.Status != statusRanked || !set.HasVideo || !set.LastUpdate.Equal(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("cached set %+v", set)
	}
	bm, _ := h.db.GetBeatmapByMD5(context.Background(), v2MD5)
	if bm.Filename != "ab - Song (mapper) [Insane].osu" || bm.Stars != 5.5 || bm.Status != statusRanked {
		t.Fatalf("cached beatmap %+v", bm)
	}
	if sib, _ := h.db.GetBeatmapByID(context.Background(), 502); sib.Status != statusPending {
		t.Fatalf("graveyard sibling %+v", sib)
	}
	// Cached: the second request does not hit the mirror.
	h.get(scoresURL(v2MD5, "whatever.osu", ""))
	if len(paths) != 2 {
		t.Fatalf("cached map refetched: %v", paths)
	}

	// Score submission on an osu!direct-shaped (v1) loved map.
	replay := bytes.Repeat([]byte{0x5d}, 64)
	rec := h.do(submitRequest(t, scoreSubmission{md5: v1MD5, user: "cookiezi", grade: "S", passed: "True", replay: replay}))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "beatmapId:601|beatmapSetId:600|") {
		t.Fatalf("submit: %d %q", rec.Code, rec.Body.String())
	}
	if bm, _ := h.db.GetBeatmapByID(context.Background(), 601); bm.Status != statusLoved || bm.Mode != 1 || bm.Od != 6 ||
		!bm.LastUpdate.Equal(time.Date(2019, 5, 6, 7, 8, 9, 0, time.UTC)) {
		t.Fatalf("v1 beatmap %+v", bm)
	}

	expect(t, h.get("/web/osu-search-set.php?b=701&"+authQuery("cookiezi")), http.StatusOK,
		"700.osz|n|t|c|3|10.0|2018-01-01 00:00:00|700|0|0|0|0|0")
	expect(t, h.get("/web/osu-rate.php?u=cookiezi&p="+testPwMD5+"&c="+nestedMD5), http.StatusOK, "ok")

	// An unreachable mirror means "unknown map", never a server error.
	down = true
	expect(t, h.get(scoresURL(strings.Repeat("c", 32), "unknown.osu", "")), http.StatusOK, "-1|false")
	expect(t, h.do(submitRequest(t, scoreSubmission{md5: strings.Repeat("c", 32), user: "cookiezi", grade: "S", passed: "True", replay: replay})),
		http.StatusOK, "error: beatmap")
	expect(t, h.get("/web/osu-search-set.php?s=999&"+authQuery("cookiezi")), http.StatusOK, "")
}

func TestBeatmapOfficialAPICache(t *testing.T) {
	md5A := strings.Repeat("a", 32)
	md5B := strings.Repeat("8", 32)
	md5C := strings.Repeat("7", 32)
	md5D := strings.Repeat("6", 32)

	var (
		tokenCalls int
		apiCalls   []string
		mirrorHits int
		activeTok  string
		force401   bool
		down       bool
	)

	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mirrorHits++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mirror.Close()

	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if r.Method != http.MethodPost {
				t.Errorf("oauth method = %s", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse oauth form: %v", err)
			}
			if r.FormValue("client_id") != "42" || r.FormValue("client_secret") != "top-secret" ||
				r.FormValue("grant_type") != "client_credentials" || r.FormValue("scope") != "public" {
				t.Errorf("unexpected oauth form: %v", r.Form)
			}
			tokenCalls++
			activeTok = fmt.Sprintf("tok-%d", tokenCalls)
			fmt.Fprintf(w, `{"token_type":"Bearer","expires_in":86400,"access_token":%q}`, activeTok)
			return
		}
		if force401 {
			force401 = false
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+activeTok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		apiCalls = append(apiCalls, r.URL.RequestURI())
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		switch r.URL.RequestURI() {
		case "/api/v2/beatmaps/lookup?checksum=" + md5A:
			// Official /beatmaps/lookup includes beatmapset metadata without sibling beatmaps.
			fmt.Fprintf(w, `{"id":801,"beatmapset_id":800,"checksum":%q,"version":"Insane","mode_int":0,"status":"ranked",
				"cs":4,"accuracy":8,"ar":9,"drain":6,"difficulty_rating":5.2,"bpm":175,"total_length":110,
				"last_updated":"2021-02-03T04:05:06Z",
				"beatmapset":{"id":800,"artist":"Artist","title":"Title","creator":"Mapper","status":"ranked","video":true,"last_updated":"2021-02-03T04:05:06Z"}}`, md5A)
		case "/api/v2/beatmapsets/800":
			fmt.Fprintf(w, `{"id":800,"artist":"Artist","title":"Title","creator":"Mapper","status":"ranked","video":true,
				"last_updated":"2021-02-03T04:05:06Z","beatmaps":[
				{"id":801,"beatmapset_id":800,"checksum":%q,"version":"Insane","mode_int":0,"status":"ranked","difficulty_rating":5.2},
				{"id":802,"beatmapset_id":800,"checksum":%q,"version":"Hard","mode_int":0,"status":"ranked","difficulty_rating":3.8}]}`,
				md5A, md5B)
		case "/api/v2/beatmaps/lookup?id=901":
			fmt.Fprintf(w, `{"id":901,"beatmapset_id":900,"checksum":%q,"version":"Extra","mode_int":0,"status":"loved",
				"last_updated":"2022-01-01T00:00:00Z",
				"beatmapset":{"id":900,"artist":"Art2","title":"Song2","creator":"Map2","status":"loved","video":false,"last_updated":"2022-01-01T00:00:00Z"}}`, md5C)
		case "/api/v2/beatmapsets/900":
			fmt.Fprintf(w, `{"id":900,"artist":"Art2","title":"Song2","creator":"Map2","status":"loved","video":false,
				"last_updated":"2022-01-01T00:00:00Z","beatmaps":[
				{"id":901,"beatmapset_id":900,"checksum":%q,"version":"Extra","mode_int":0,"status":"loved"}]}`, md5C)
		case "/api/v2/beatmapsets/950":
			fmt.Fprintf(w, `{"id":950,"artist":"Art3","title":"Song3","creator":"Map3","status":"approved","video":false,
				"last_updated":"2023-03-04T05:06:07Z","beatmaps":[
				{"id":951,"beatmapset_id":950,"checksum":%q,"version":"Normal","mode_int":0,"status":"approved"}]}`, md5D)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer official.Close()

	h := newHarness(t, func(c *config.Config) {
		c.OfficialOsuURL = official.URL
		c.OsuAPIClientID = "42"
		c.OsuAPIClientSecret = "top-secret"
		c.MirrorBeatmapURL = mirror.URL + "/api/v2"
	})

	// MD5 lookup fetches /beatmaps/lookup?checksum=... and follows up with /beatmapsets/800.
	expect(t, h.get(scoresURL(md5A, "whatever.osu", "")), http.StatusOK,
		"2|false|801|800|0|0|\n0\nArtist - Title [Insane]\n0.0\n\n")
	if tokenCalls != 1 {
		t.Fatalf("tokenCalls = %d, want 1", tokenCalls)
	}
	// The ranked map's leaderboard is requested from Bancho too; its 404 falls back to the empty local board.
	if !slices.Equal(apiCalls, []string{"/api/v2/beatmaps/lookup?checksum=" + md5A, "/api/v2/beatmapsets/800",
		"/api/v2/beatmaps/801/scores?legacy_only=1&mode=osu"}) {
		t.Fatalf("apiCalls = %v", apiCalls)
	}
	// Sibling difficulty from /beatmapsets/800 is cached too.
	if sib, err := h.db.GetBeatmapByMD5(context.Background(), md5B); err != nil || sib.ID != 802 {
		t.Fatalf("sibling beatmap = %+v, err = %v", sib, err)
	}

	// Beatmap ID lookup reuses cached token.
	expect(t, h.get("/web/osu-search-set.php?b=901&"+authQuery("cookiezi")), http.StatusOK,
		"900.osz|Art2|Song2|Map2|5|10.0|2022-01-01 00:00:00|900|0|0|0|0|0")
	if tokenCalls != 1 {
		t.Fatalf("token was not reused: tokenCalls = %d", tokenCalls)
	}

	// Revoked/expired token (401) triggers a single refresh and retry.
	force401 = true
	expect(t, h.get("/web/osu-search-set.php?s=950&"+authQuery("cookiezi")), http.StatusOK,
		"950.osz|Art3|Song3|Map3|3|10.0|2023-03-04 05:06:07|950|0|0|0|0|0")
	if tokenCalls != 2 {
		t.Fatalf("tokenCalls after 401 = %d, want 2", tokenCalls)
	}

	// Unreachable official API returns unknown map without falling back to mirror.
	down = true
	expect(t, h.get(scoresURL(strings.Repeat("5", 32), "unknown.osu", "")), http.StatusOK, "-1|false")
	if mirrorHits != 0 {
		t.Fatalf("mirrorHits = %d, want 0", mirrorHits)
	}
}

// officialScoresServer serves canned /api/v2/beatmaps/{id}/scores responses
// and records every scores request URI.
type officialScoresServer struct {
	*httptest.Server
	mu           sync.Mutex
	calls        []string
	status       int
	body         string
	replays      map[string][]byte
	replayStatus int
}

func newOfficialScoresServer(t *testing.T, body string) *officialScoresServer {
	o := &officialScoresServer{status: http.StatusOK, body: body, replayStatus: http.StatusNotFound}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			fmt.Fprint(w, `{"token_type":"Bearer","expires_in":86400,"access_token":"tok"}`)
			return
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/api/v2/scores/") && strings.HasSuffix(r.URL.Path, "/download") {
			o.calls = append(o.calls, r.URL.RequestURI())
			if osr, ok := o.replays[r.URL.Path]; ok {
				w.Header().Set("Content-Type", "application/x-osu-replay")
				_, _ = w.Write(osr)
				return
			}
			w.WriteHeader(o.replayStatus)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/scores") {
			t.Errorf("unexpected official request %s", r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
			return
		}
		o.calls = append(o.calls, r.URL.RequestURI())
		w.WriteHeader(o.status)
		fmt.Fprint(w, o.body)
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *officialScoresServer) takeCalls() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	calls := o.calls
	o.calls = nil
	return calls
}

const officialScoresBody = `{"scores":[
	{"id":4567890123456,"user_id":124493,"score":132408001,"max_combo":2385,"perfect":true,"replay":true,
	 "mods":["HD","NC","PF"],"created_at":"2024-05-31T16:08:37Z",
	 "statistics":{"count_50":0,"count_100":3,"count_300":1980,"count_miss":0,"count_katu":null,"count_geki":null},
	 "user":{"id":124493,"username":"Cookiezi"}},
	{"id":3000000001,"user_id":2,"score":50000000,"max_combo":2000,"perfect":false,"replay":false,
	 "mods":[],"created_at":"2023-01-02T03:04:05+09:00",
	 "statistics":{"count_50":1,"count_100":20,"count_300":1900,"count_miss":2,"count_katu":5,"count_geki":250},
	 "user":null}]}`

const (
	officialLine1 = "4567890123456|Cookiezi|132408001|2385|0|3|1980|0|0|0|1|17000|124493|1|1717171717|1"
	officialLine2 = "3000000001||50000000|2000|1|20|1900|2|5|250|0|0|2|2|1672596245|0"
	scoresHeader  = "\n0\nxi - FREEDOM DiVE [FOUR DIMENSIONS]\n0.0\n"
)

func officialHarness(t *testing.T, body string) (*harness, *officialScoresServer) {
	return officialHarnessWithStore(t, body, nil)
}

func officialHarnessWithStore(t *testing.T, body string, store cache.Store) (*harness, *officialScoresServer) {
	o := newOfficialScoresServer(t, body)
	h := newHarnessWithStore(t, store, func(c *config.Config) {
		c.OfficialOsuURL = o.URL
		c.OsuAPIClientID = "42"
		c.OsuAPIClientSecret = "top-secret"
	})
	return h, o
}

func TestGetScoresOfficial(t *testing.T) {
	h, o := officialHarness(t, officialScoresBody)
	const scoresPath = "/api/v2/beatmaps/129891/scores?"

	// HD|NC|PF from Bancho becomes HD|DT|NC|SD|PF (8|64|512|32|16384 = 17000).
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK,
		"2|false|129891|39804|2|0|"+scoresHeader+"\n"+officialLine1+"\n"+officialLine2)
	if got := o.takeCalls(); !slices.Equal(got, []string{scoresPath + "legacy_only=1&mode=osu"}) {
		t.Fatalf("calls = %v", got)
	}

	// Mod leaderboard: nomod asks for NM; NC drops the implied DT.
	h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "v=1", "v=2", 1))
	h.get(strings.NewReplacer("v=1", "v=2", "mods=0", "mods=584").Replace(scoresURL(mapMD5, mapFilename, "")))
	want := []string{
		scoresPath + "legacy_only=1&mode=osu&mods%5B%5D=NM",
		scoresPath + "legacy_only=1&mode=osu&mods%5B%5D=HD&mods%5B%5D=NC",
	}
	if got := o.takeCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}

	// Taiko maps to the "taiko" ruleset.
	h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "m=0", "m=1", 1))
	if got := o.takeCalls(); !slices.Equal(got, []string{scoresPath + "legacy_only=1&mode=taiko"}) {
		t.Fatalf("calls = %v", got)
	}

	// The local personal best is ranked against the official scores.
	h.db.scores = []sqlc.Score{{ID: 77, MapMd5: mapMD5, UserID: 1001, Score: 60000000, MaxCombo: 1500,
		N300: 1800, Mods: 8, Status: 2, PlayedAt: time.Unix(1717000000, 0)}}
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK,
		"2|false|129891|39804|2|0|"+scoresHeader+
			"77|cookiezi|60000000|1500|0|0|1800|0|0|0|0|8|1001|2|1717000000|1\n"+officialLine1+"\n"+officialLine2)
	o.takeCalls()

	// s=1 skips the leaderboard entirely.
	expect(t, h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "&s=0", "&s=1", 1)), http.StatusOK,
		"2|false|129891|39804|0|0|"+scoresHeader+"\n")
	if got := o.takeCalls(); len(got) != 0 {
		t.Fatalf("s=1 called official: %v", got)
	}
}

func TestGetScoresOfficialStaysLocal(t *testing.T) {
	h, o := officialHarness(t, officialScoresBody)
	local := "77|cookiezi|60000000|1500|0|0|1800|0|0|0|0|0|1001|%d|1717000000|1"
	h.db.scores = []sqlc.Score{{ID: 77, MapMd5: mapMD5, UserID: 1001, Score: 60000000, MaxCombo: 1500,
		N300: 1800, Status: 2, PlayedAt: time.Unix(1717000000, 0)}}
	localBoard := "2|false|129891|39804|1|0|" + scoresHeader + fmt.Sprintf(local, 1) + "\n" + fmt.Sprintf(local, 1)

	u := h.db.users[1001]
	u.HideOfficialLeaderboard = true
	h.db.users[1001] = u
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK, localBoard)
	u.HideOfficialLeaderboard = false
	h.db.users[1001] = u

	// Friends and country need a user token, so they stay local.
	for _, v := range []string{"v=3", "v=4"} {
		expect(t, h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "v=1", v, 1)), http.StatusOK, localBoard)
	}
	// Relax and Autopilot have no official leaderboard.
	for _, mods := range []string{"mods=128", "mods=8192"} {
		expect(t, h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "mods=0", mods, 1)), http.StatusOK,
			"2|false|129891|39804|0|0|"+scoresHeader+"\n")
	}
	if got := o.takeCalls(); len(got) != 0 {
		t.Fatalf("official called: %v", got)
	}

	// An official API failure falls back to the local leaderboard.
	o.status = http.StatusBadGateway
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK, localBoard)
	if got := o.takeCalls(); len(got) != 1 {
		t.Fatalf("calls = %v", got)
	}
	// So does a malformed body.
	o.status, o.body = http.StatusOK, "not json"
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK, localBoard)
}

func TestParseOfficialScoresCaps(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"scores":[`)
	for i := range leaderboardSize + 5 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":%d,"user_id":1,"score":1,"mods":[],"statistics":{}}`, i)
	}
	b.WriteString("]}")
	entries, err := parseOfficialScores([]byte(b.String()))
	if err != nil || len(entries) != leaderboardSize {
		t.Fatalf("len = %d, err = %v", len(entries), err)
	}
	// Missing created_at formats as 0, not time.Time{}.Unix() (-62135596800).
	if got := formatScoreLine(entries[0], 1); got != "0||1|0|0|0|0|0|0|0|0|0|1|1|0|0" {
		t.Fatalf("zero timestamp line = %q", got)
	}
}

// Finding 4: a resubmitted play (same online checksum) is ignored.
func TestSubmitScoreDuplicate(t *testing.T) {
	h := newHarness(t)
	replay := bytes.Repeat([]byte{0x5d}, 64)
	sub := scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "S", passed: "True", replay: replay, checksum: "0123abcd"}
	if rec := h.do(submitRequest(t, sub)); rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "beatmapId:") {
		t.Fatalf("first: %d %q", rec.Code, rec.Body.String())
	}
	expect(t, h.do(submitRequest(t, sub)), http.StatusOK, "error: no")
	if len(h.db.scores) != 1 || h.db.scores[0].OnlineChecksum != "0123abcd" {
		t.Fatalf("scores %+v", h.db.scores)
	}
	if st := h.db.stats[[2]int32{1001, 0}]; st.Plays != 1 || st.TotalScore != 52310021 || st.SCount != 1 || h.db.maps[0].Plays != 11 {
		t.Fatalf("stats double counted: %+v plays=%d", st, h.db.maps[0].Plays)
	}
}

// Finding 6: passes on unranked maps leave accuracy and ranked score alone.
func TestSubmitScoreUnrankedDoesNotAffectProfile(t *testing.T) {
	h := newHarness(t)
	replay := bytes.Repeat([]byte{0x5d}, 64)
	h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "S", passed: "True", replay: replay}))
	ranked := h.db.stats[[2]int32{1001, 0}]

	h.db.maps = append(h.db.maps, sqlc.Beatmap{ID: 3, SetID: 39804, Md5: strings.Repeat("7", 32), Filename: "loved.osu", Status: statusLoved})
	for _, md5 := range []string{strings.Repeat("b", 32), strings.Repeat("7", 32)} { // pending, loved
		rec := h.do(submitRequest(t, scoreSubmission{md5: md5, user: "cookiezi", grade: "C", passed: "True", replay: replay,
			hits: "100:400:300:0:0:50", score: 777}))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %q", md5, rec.Code, rec.Body.String())
		}
	}
	st := h.db.stats[[2]int32{1001, 0}]
	if st.Accuracy != ranked.Accuracy || st.RankedScore != 52310021 || st.TotalScore != 52310021+2*777 {
		t.Fatalf("stats %+v, ranked-only %+v", st, ranked)
	}
}

// Finding 7: vanilla bests are by score even when the old best has pp.
func TestSubmitScoreBestByModeOrdering(t *testing.T) {
	h := newHarness(t)
	replay := bytes.Repeat([]byte{0x5d}, 64)
	h.db.scores = []sqlc.Score{
		{ID: 1, MapMd5: mapMD5, UserID: 1001, Mode: 0, Score: 1_000_000, Pp: 200, Status: 2},
		{ID: 2, MapMd5: mapMD5, UserID: 1001, Mode: 4, Score: 1_000_000, Pp: 200, Status: 2},
	}
	h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "S", passed: "True", replay: replay, score: 5_000_000}))
	if got := h.db.scores[2]; got.Mode != 0 || got.Status != 2 || h.db.scores[0].Status != 1 {
		t.Fatalf("vanilla: new %+v, old status %d", got, h.db.scores[0].Status)
	}
	// Relax ranks by pp; a 0pp play does not replace a 200pp best.
	h.do(submitRequest(t, scoreSubmission{md5: mapMD5, user: "cookiezi", grade: "S", passed: "True", replay: replay,
		score: 5_000_000, mods: int(modRelax)}))
	if got := h.db.scores[3]; got.Mode != 4 || got.Status != 1 || h.db.scores[1].Status != 2 {
		t.Fatalf("relax: new %+v, old status %d", got, h.db.scores[1].Status)
	}
}

// Finding 8: a restricted player still sees their own score.
func TestGetScoresRestrictedViewer(t *testing.T) {
	h := newHarness(t)
	h.db.sessions[4] = sqlc.BanchoSession{UserID: 4, LastSeenAt: time.Now()}
	played := time.Unix(1717171717, 0)
	h.db.scores = []sqlc.Score{
		{ID: 10, MapMd5: mapMD5, UserID: 2, Score: 600, Status: 2, PlayedAt: played},
		{ID: 11, MapMd5: mapMD5, UserID: 4, Score: 500, Status: 2, PlayedAt: played},
	}
	q := strings.Replace(scoresURL(mapMD5, mapFilename, ""), "us=cookiezi", "us=restricted", 1)
	expect(t, h.get(q), http.StatusOK,
		"2|false|129891|39804|2|0|\n0\nxi - FREEDOM DiVE [FOUR DIMENSIONS]\n0.0\n"+
			"11|restricted|500|0|0|0|0|0|0|0|0|0|4|2|1717171717|1\n"+
			"10|peppy|600|0|0|0|0|0|0|0|0|0|2|1|1717171717|1\n"+
			"11|restricted|500|0|0|0|0|0|0|0|0|0|4|2|1717171717|1")
	// Others do not see the restricted score.
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK,
		"2|false|129891|39804|1|0|\n0\nxi - FREEDOM DiVE [FOUR DIMENSIONS]\n0.0\n\n"+
			"10|peppy|600|0|0|0|0|0|0|0|0|0|2|1|1717171717|1")
}

// Finding 10: only supporters may colour comments.
func TestCommentColourSupporterOnly(t *testing.T) {
	h := newHarness(t)
	for _, user := range []string{"cookiezi", "peppy"} {
		form := url.Values{"u": {user}, "p": {testPwMD5}, "b": {"129891"}, "s": {"39804"}, "r": {"0"},
			"a": {"post"}, "target": {"map"}, "starttime": {"1"}, "comment": {"hi"}, "f": {"FF0000"}}
		req := httptest.NewRequest(http.MethodPost, "/web/osu-comment.php", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		expect(t, h.do(req), http.StatusOK, "")
	}
	if h.db.comments[0].Colour != "" || h.db.comments[1].Colour != "FF0000" {
		t.Fatalf("colours %q %q", h.db.comments[0].Colour, h.db.comments[1].Colour)
	}
}

// Finding 11: sets with an empty difficulty list are skipped.
func TestDirectSearchEmptyChildren(t *testing.T) {
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"SetID":1,"Artist":"a","Title":"b","Creator":"c","RankedStatus":1,"LastUpdate":"","HasVideo":false,"ChildrenBeatmaps":[]}]`))
	}))
	defer mirror.Close()
	h := newHarness(t, func(c *config.Config) { c.MirrorSearchURL = mirror.URL })
	expect(t, h.get("/web/osu-search.php?r=4&q=x&m=-1&p=0&"+authQuery("cookiezi")), http.StatusOK, "1")
}

func TestDirectSearchOfficial(t *testing.T) {
	var (
		gotQuery   url.Values
		down       bool
		cursor     = `"next"`
		mirrorHits int
	)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mirrorHits++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mirror.Close()
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			fmt.Fprint(w, `{"token_type":"Bearer","expires_in":86400,"access_token":"tok"}`)
			return
		}
		if r.URL.Path != "/api/v2/beatmapsets/search" {
			t.Errorf("unexpected official request %s", r.URL.RequestURI())
		}
		gotQuery = r.URL.Query()
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprintf(w, `{"beatmapsets":[
		  {"id":39804,"artist":"x|i","title":"FREEDOM DiVE","creator":"Nakagawa-Kanon","ranked":1,"status":"ranked",
		   "last_updated":"2014-05-18T15:41:48+00:00","video":false,"beatmaps":[
		     {"difficulty_rating":7.04,"version":"FOUR|DIMENSIONS","cs":4,"accuracy":8,"ar":9,"drain":6,"mode_int":0},
		     {"difficulty_rating":4.2,"version":"Normal","cs":4,"accuracy":5,"ar":6,"drain":5.5,"mode_int":0}]},
		  {"id":2,"artist":"a","title":"b","creator":"c","status":"graveyard","last_updated":"2020-01-01T00:00:00+00:00",
		   "video":true,"beatmaps":[{"difficulty_rating":1,"version":"Easy","cs":2,"accuracy":3,"ar":4,"drain":5,"mode_int":1}]},
		  {"id":3,"artist":"a","title":"b","creator":"c","ranked":4,"status":"loved","last_updated":"","video":false,"beatmaps":[]}
		],"cursor_string":%s}`, cursor)
	}))
	defer official.Close()
	h := newHarness(t, func(c *config.Config) {
		c.OfficialOsuURL = official.URL
		c.OsuAPIClientID = "42"
		c.OsuAPIClientSecret = "top-secret"
		c.MirrorSearchURL = mirror.URL
	})
	search := func(query string) *httptest.ResponseRecorder {
		return h.get("/web/osu-search.php?" + query + "&" + authQuery("cookiezi"))
	}

	sets := "39804.osz|xIi|FREEDOM DiVE|Nakagawa-Kanon|1|10.0|2014-05-18T15:41:48+00:00|39804|0|0|0|0|0|" +
		"[4.20⭐] Normal {cs: 4 / od: 5 / ar: 6 / hp: 5.5}@0,[7.04⭐] FOURIDIMENSIONS {cs: 4 / od: 8 / ar: 9 / hp: 6}@0\n" +
		"2.osz|a|b|c|-2|10.0|2020-01-01T00:00:00+00:00|2|0|1|0|0|0|[1.00⭐] Easy {cs: 2 / od: 3 / ar: 4 / hp: 5}@1"
	expect(t, search("r=0&q=FREEDOM+DiVE&m=-1&p=2"), http.StatusOK, "101\n"+sets)
	want := url.Values{"nsfw": {"true"}, "q": {"FREEDOM DiVE"}, "s": {"ranked"}, "page": {"3"}}
	if !reflect.DeepEqual(gotQuery, want) {
		t.Fatalf("query = %v, want %v", gotQuery, want)
	}

	search("r=4&q=x&m=-1&p=-1")
	if gotQuery.Get("page") != "1" {
		t.Fatalf("negative page: query = %v", gotQuery)
	}

	for r, s := range map[int]string{0: "ranked", 2: "pending", 3: "qualified", 4: "any", 5: "graveyard", 7: "ranked", 8: "loved"} {
		search(fmt.Sprintf("r=%d&q=x&m=-1&p=0", r))
		if gotQuery.Get("s") != s {
			t.Errorf("r=%d: s = %q, want %q", r, gotQuery.Get("s"), s)
		}
	}
	for m := range 4 {
		search(fmt.Sprintf("r=4&q=x&m=%d&p=0", m))
		if gotQuery.Get("m") != strconv.Itoa(m) || gotQuery.Get("page") != "1" {
			t.Errorf("m=%d: query %v", m, gotQuery)
		}
	}
	for q, sort := range map[string]string{"Newest": "", "Top%2BRated": "rating_desc", "Most%2BPlayed": "plays_desc"} {
		search("r=4&q=" + q + "&m=-1&p=0")
		if gotQuery.Has("q") || gotQuery.Get("sort") != sort || gotQuery.Has("sort") != (sort != "") {
			t.Errorf("q=%s: query %v", q, gotQuery)
		}
	}

	cursor = "null"
	expect(t, search("r=4&q=x&m=-1&p=0"), http.StatusOK, "3\n"+sets)
	cursor = `""`
	expect(t, search("r=4&q=x&m=-1&p=0"), http.StatusOK, "3\n"+sets)

	down = true
	expect(t, search("r=4&q=x&m=-1&p=0"), http.StatusOK, "-1\nFailed to retrieve data from osu!.")
	if mirrorHits != 0 {
		t.Fatalf("mirrorHits = %d, want 0", mirrorHits)
	}
	expect(t, h.get("/web/osu-search.php?r=4&q=x&m=-1&p=0&u=cookiezi&h="+auth.MD5Hex("x")), http.StatusUnauthorized, "")
}

// Finding 12: grades are reported for the player's selected mode.
func TestGetBeatmapInfoUsesSessionMode(t *testing.T) {
	h := newHarness(t)
	h.db.scores = []sqlc.Score{
		{ID: 1, MapMd5: mapMD5, UserID: 1001, Mode: 0, Status: 2, Grade: "SH"},
		{ID: 2, MapMd5: mapMD5, UserID: 1001, Mode: 1, Status: 2, Grade: "A"},
	}
	info := func() *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"Filenames":[%q],"Ids":[]}`, mapFilename)
		return h.do(httptest.NewRequest(http.MethodPost, "/web/osu-getbeatmapinfo.php?"+authQuery("cookiezi"), strings.NewReader(body)))
	}
	sess := h.db.sessions[1001]
	sess.Mode = 1 // taiko convert of an osu! map
	h.db.sessions[1001] = sess
	expect(t, info(), http.StatusOK, "0|129891|39804|"+mapMD5+"|1|N|A|N|N")

	sess.Mode = 7 // out of range falls back to osu!
	h.db.sessions[1001] = sess
	expect(t, info(), http.StatusOK, "0|129891|39804|"+mapMD5+"|1|SH|N|N|N")
}

// fakeStore is an in-memory cache.Store that records TTLs and can inject errors.
type fakeStore struct {
	mu     sync.Mutex
	data   map[string][]byte
	ttls   map[string]time.Duration
	getErr error
	setErr error
	sets   int
}

func newFakeStore() *fakeStore {
	return &fakeStore{data: map[string][]byte{}, ttls: map[string]time.Duration{}}
}

func (f *fakeStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, false, f.getErr
	}
	v, ok := f.data[key]
	return v, ok, nil
}

func (f *fakeStore) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets++
	if f.setErr != nil {
		return f.setErr
	}
	f.data[key] = value
	f.ttls[key] = ttl
	return nil
}

func TestGetScoresOfficialCached(t *testing.T) {
	store := newFakeStore()
	h, o := officialHarnessWithStore(t, officialScoresBody, store)
	want := "2|false|129891|39804|2|0|" + scoresHeader + "\n" + officialLine1 + "\n" + officialLine2
	const key = officialLeaderboardCachePrefix + "/beatmaps/129891/scores?legacy_only=1&mode=osu"

	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK, want)
	if got := o.takeCalls(); len(got) != 1 {
		t.Fatalf("calls = %v", got)
	}
	if string(store.data[key]) != officialScoresBody || store.ttls[key] != 60*time.Second {
		t.Fatalf("cached %q ttl %v; keys %v", store.data[key], store.ttls[key], store.ttls)
	}

	// A hit serves the identical leaderboard without touching the API.
	expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK, want)
	if got := o.takeCalls(); len(got) != 0 {
		t.Fatalf("cache hit called official: %v", got)
	}

	// Mode and mod filters use their own keys.
	h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "m=0", "m=1", 1))
	h.get(strings.Replace(scoresURL(mapMD5, mapFilename, ""), "v=1", "v=2", 1))
	h.get(strings.NewReplacer("v=1", "v=2", "mods=0", "mods=584").Replace(scoresURL(mapMD5, mapFilename, "")))
	if got := o.takeCalls(); len(got) != 3 {
		t.Fatalf("calls = %v", got)
	}
	if len(store.data) != 4 {
		t.Fatalf("keys = %v", store.ttls)
	}
}

func TestGetScoresOfficialCacheFailures(t *testing.T) {
	want := "2|false|129891|39804|2|0|" + scoresHeader + "\n" + officialLine1 + "\n" + officialLine2
	const key = officialLeaderboardCachePrefix + "/beatmaps/129891/scores?legacy_only=1&mode=osu"

	t.Run("get and set errors", func(t *testing.T) {
		store := newFakeStore()
		store.getErr, store.setErr = errors.New("get down"), errors.New("set down")
		h, o := officialHarnessWithStore(t, officialScoresBody, store)
		for range 2 {
			expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK, want)
		}
		if got := o.takeCalls(); len(got) != 2 || store.sets != 2 {
			t.Fatalf("calls = %v, sets = %d", got, store.sets)
		}
	})

	t.Run("corrupt entry", func(t *testing.T) {
		store := newFakeStore()
		store.data[key] = []byte("garbage")
		h, o := officialHarnessWithStore(t, officialScoresBody, store)
		expect(t, h.get(scoresURL(mapMD5, mapFilename, "")), http.StatusOK, want)
		if got := o.takeCalls(); len(got) != 1 {
			t.Fatalf("calls = %v", got)
		}
		if string(store.data[key]) != officialScoresBody {
			t.Fatalf("corrupt entry not replaced: %q", store.data[key])
		}
	})

	t.Run("malformed API response not cached", func(t *testing.T) {
		store := newFakeStore()
		h, o := officialHarnessWithStore(t, "not json", store)
		h.db.scores = []sqlc.Score{{ID: 77, MapMd5: mapMD5, UserID: 1001, Score: 60000000, Status: 2,
			PlayedAt: time.Unix(1717000000, 0)}}
		if rec := h.get(scoresURL(mapMD5, mapFilename, "")); rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if got := o.takeCalls(); len(got) != 1 || store.sets != 0 || len(store.data) != 0 {
			t.Fatalf("calls = %v, sets = %d, data = %v", got, store.sets, store.data)
		}
	})
}

func TestDownloadBeatmapsetOfficial(t *testing.T) {
	const cdn = "https://bm.ppy.sh/39804.osz?signature=abc"
	var (
		mirrorHits, officialHits int
		status                   int
		location                 string
		gotReq                   *http.Request
	)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mirrorHits++ }))
	defer mirror.Close()
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		officialHits++
		gotReq = r
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(status)
	}))
	defer official.Close()
	h := newHarness(t, func(c *config.Config) {
		c.OsuSessionCookie = "sess"
		c.OfficialOsuURL = official.URL
		c.MirrorDownloadURL = mirror.URL + "/d"
	})

	for _, tc := range []struct {
		name, path, wantQuery string
		status                int
		location              string
		wantCode              int
		wantLocation          string
	}{
		{"with video", "/d/39804", "", http.StatusFound, cdn, http.StatusFound, cdn},
		{"no video", "/d/39804n", "noVideo=1", http.StatusFound, cdn, http.StatusFound, cdn},
		{"not found", "/d/39804", "", http.StatusNotFound, "", http.StatusNotFound, ""},
		{"rate limited", "/d/39804", "", http.StatusTooManyRequests, "", http.StatusTooManyRequests, ""},
		{"expired session", "/d/39804", "", http.StatusFound, official.URL + "/beatmapsets/39804", http.StatusBadGateway, ""},
		{"home redirect", "/d/39804", "", http.StatusFound, official.URL + "/home", http.StatusBadGateway, ""},
		{"non-http scheme", "/d/39804", "", http.StatusFound, "ftp://bm.ppy.sh/39804.osz", http.StatusBadGateway, ""},
		{"relative location", "/d/39804", "", http.StatusFound, "/files/39804.osz", http.StatusBadGateway, ""},
		{"unauthorized", "/d/39804", "", http.StatusUnauthorized, "", http.StatusBadGateway, ""},
		{"server error", "/d/39804", "", http.StatusInternalServerError, "", http.StatusBadGateway, ""},
	} {
		status, location, gotReq = tc.status, tc.location, nil
		rec := h.get(tc.path)
		if rec.Code != tc.wantCode || rec.Header().Get("Location") != tc.wantLocation {
			t.Errorf("%s: got %d %q, want %d %q", tc.name, rec.Code, rec.Header().Get("Location"), tc.wantCode, tc.wantLocation)
		}
		if gotReq == nil {
			t.Errorf("%s: osu-web was not called", tc.name)
			continue
		}
		if gotReq.URL.Path != "/beatmapsets/39804/download" || gotReq.URL.RawQuery != tc.wantQuery {
			t.Errorf("%s: requested %s", tc.name, gotReq.URL.RequestURI())
		}
		if ck, err := gotReq.Cookie("osu_session"); err != nil || ck.Value != "sess" {
			t.Errorf("%s: osu_session cookie = %v, %v", tc.name, ck, err)
		}
		if ref := gotReq.Header.Get("Referer"); ref != official.URL+"/beatmapsets/39804" {
			t.Errorf("%s: Referer = %q", tc.name, ref)
		}
	}

	officialHits = 0
	for _, path := range []string{"/d/abc", "/d/0", "/d/n"} {
		if rec := h.get(path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", path, rec.Code)
		}
	}
	if officialHits != 0 || mirrorHits != 0 {
		t.Errorf("officialHits = %d, mirrorHits = %d, want 0", officialHits, mirrorHits)
	}
}

func TestDownloadBeatmapsetOfficialCached(t *testing.T) {
	const (
		cdnVideo   = "https://bm.ppy.sh/39804.osz?signature=vid"
		cdnNoVideo = "https://bm.ppy.sh/39804.osz?signature=novid"
	)
	var hits int
	status := http.StatusFound
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if status != http.StatusFound {
			w.WriteHeader(status)
			return
		}
		loc := cdnVideo
		if r.URL.Query().Get("noVideo") == "1" {
			loc = cdnNoVideo
		}
		w.Header().Set("Location", loc)
		w.WriteHeader(http.StatusFound)
	}))
	defer official.Close()

	store := newFakeStore()
	h := newHarnessWithClient(t, store, nil, func(c *config.Config) {
		c.OsuSessionCookie = "sess"
		c.OfficialOsuURL = official.URL
	})

	rec := h.get("/d/39804")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != cdnVideo || hits != 1 {
		t.Fatalf("first: %d %q hits=%d", rec.Code, rec.Header().Get("Location"), hits)
	}
	const keyVideo = officialDownloadCachePrefix + "39804:false"
	if string(store.data[keyVideo]) != cdnVideo || store.ttls[keyVideo] != officialDownloadTTL {
		t.Fatalf("cached %q ttl %v", store.data[keyVideo], store.ttls[keyVideo])
	}

	// Second hit serves from cache without calling osu-web.
	rec = h.get("/d/39804")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != cdnVideo || hits != 1 {
		t.Fatalf("cached hit: %d %q hits=%d", rec.Code, rec.Header().Get("Location"), hits)
	}

	// noVideo uses a distinct cache key.
	rec = h.get("/d/39804n")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != cdnNoVideo || hits != 2 {
		t.Fatalf("noVideo: %d %q hits=%d", rec.Code, rec.Header().Get("Location"), hits)
	}

	// Errors are not cached.
	status = http.StatusTooManyRequests
	if rec := h.get("/d/99999"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("error: %d", rec.Code)
	}
	if _, ok := store.data[officialDownloadCachePrefix+"99999:false"]; ok {
		t.Fatal("error response was cached")
	}

	// Corrupt cache entry falls through to osu-web.
	status = http.StatusFound
	store.data[keyVideo] = []byte("/relative")
	rec = h.get("/d/39804")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != cdnVideo || hits != 4 {
		t.Fatalf("corrupt fallback: %d %q hits=%d", rec.Code, rec.Header().Get("Location"), hits)
	}
}

func osrString(v string) []byte {
	if v == "" {
		return []byte{0x00}
	}
	return append(binary.AppendUvarint([]byte{0x0b}, uint64(len(v))), v...)
}

func buildOSR(player, lifeBar string, frames []byte, lengthOverride *int32) []byte {
	const onlineScoreIDTrailer uint64 = 4567890123456
	b := []byte{0}
	b = binary.LittleEndian.AppendUint32(b, 20240101)
	b = append(b, osrString(mapMD5)...)
	b = append(b, osrString(player)...)
	b = append(b, osrString(strings.Repeat("f", 32))...)
	for _, n := range []uint16{1980, 3, 0, 300, 10, 0} {
		b = binary.LittleEndian.AppendUint16(b, n)
	}
	b = binary.LittleEndian.AppendUint32(b, 132408001)
	b = binary.LittleEndian.AppendUint16(b, 2385)
	b = append(b, 1)
	b = binary.LittleEndian.AppendUint32(b, 17000)
	b = append(b, osrString(lifeBar)...)
	b = binary.LittleEndian.AppendUint64(b, 638500000000000000)
	n := int32(len(frames))
	if lengthOverride != nil {
		n = *lengthOverride
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	b = append(b, frames...)
	return binary.LittleEndian.AppendUint64(b, onlineScoreIDTrailer)
}

func TestExtractOSRReplayData(t *testing.T) {
	frames := []byte("\x5d\x00\x00\x20\x00lzma frames")
	twoByteULEBLifeBar := strings.Repeat("0|1,", 100)
	for name, osr := range map[string][]byte{
		"empty strings": buildOSR("", "", frames, nil),
		"long life bar": buildOSR("Cookiezi", twoByteULEBLifeBar, frames, nil),
	} {
		got, err := extractOSRReplayData(osr)
		if err != nil || !bytes.Equal(got, frames) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}

	valid := buildOSR("Cookiezi", "", frames, nil)
	zero, negative, oversized := int32(0), int32(-5), int32(len(frames)+9)
	badTag := slices.Clone(valid)
	badTag[5] = 0x0c
	badULEB := append(slices.Clone(valid[:5]), 0x0b, 0x80, 0x80)
	overflowULEB := append(slices.Clone(valid[:5]), append([]byte{0x0b}, bytes.Repeat([]byte{0xff}, 11)...)...)
	hugeString := append(slices.Clone(valid[:5]), binary.AppendUvarint([]byte{0x0b}, 1<<40)...)
	cases := map[string][]byte{
		"empty":            nil,
		"header only":      valid[:5],
		"bad string tag":   badTag,
		"truncated ULEB":   badULEB,
		"overflowing ULEB": overflowULEB,
		"huge string":      hugeString,
		"zero length":      buildOSR("Cookiezi", "", nil, &zero),
		"negative length":  buildOSR("Cookiezi", "", frames, &negative),
		"oversized length": buildOSR("Cookiezi", "", frames, &oversized),
	}
	headerLen := len(valid) - len(frames) - 8
	for _, cut := range []int{headerLen - 1, headerLen - 4, headerLen + 1} {
		cases[fmt.Sprintf("truncated at %d", cut)] = valid[:cut]
	}
	for name, osr := range cases {
		if got, err := extractOSRReplayData(osr); err == nil {
			t.Errorf("%s: got %q, want error", name, got)
		}
	}
}

func TestGetReplayOfficial(t *testing.T) {
	const scoreID = 4567890123456
	frames := []byte("\x5d\x00\x00\x20\x00official frames")
	dlPath := fmt.Sprintf("/api/v2/scores/taiko/%d/download", scoreID)
	replayURL := func(mode int, id int64) string {
		return fmt.Sprintf("/web/osu-getreplay.php?m=%d&c=%d&%s", mode, id, authQuery("peppy"))
	}

	h, o := officialHarness(t, officialScoresBody)
	o.replays = map[string][]byte{dlPath: buildOSR("Cookiezi", "0|1,", frames, nil)}

	t.Run("downloads and caches frames", func(t *testing.T) {
		for range 2 {
			rec := h.get(replayURL(1, scoreID))
			if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), frames) {
				t.Fatalf("got %d %q", rec.Code, rec.Body.String())
			}
		}
		if got := o.takeCalls(); !slices.Equal(got, []string{dlPath}) {
			t.Fatalf("calls = %v, want one download", got)
		}
		cached, err := os.ReadFile(filepath.Join(h.cfg.DataDir, "replays", "official", fmt.Sprintf("taiko_%d.osr", scoreID)))
		if err != nil || !bytes.Equal(cached, frames) {
			t.Fatalf("cached = %q, %v", cached, err)
		}
		if h.db.replayViews != 0 {
			t.Fatalf("replayViews = %d", h.db.replayViews)
		}
	})

	t.Run("empty cache file is refetched", func(t *testing.T) {
		cachePath := filepath.Join(h.cfg.DataDir, "replays", "official", fmt.Sprintf("taiko_%d.osr", scoreID))
		if err := os.WriteFile(cachePath, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		rec := h.get(replayURL(1, scoreID))
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), frames) {
			t.Fatalf("got %d %q", rec.Code, rec.Body.String())
		}
		if got := o.takeCalls(); !slices.Equal(got, []string{dlPath}) {
			t.Fatalf("calls = %v, want refetch", got)
		}
	})

	t.Run("bancho failures and bad ids return 404", func(t *testing.T) {
		o.replays["/api/v2/scores/osu/555/download"] = []byte("not an osr")
		expect(t, h.get(replayURL(0, 404)), http.StatusNotFound, "")
		expect(t, h.get(replayURL(0, 555)), http.StatusNotFound, "")
		o.replayStatus = http.StatusBadGateway
		expect(t, h.get(replayURL(0, 502)), http.StatusNotFound, "")
		want := []string{"/api/v2/scores/osu/404/download", "/api/v2/scores/osu/555/download", "/api/v2/scores/osu/502/download"}
		if got := o.takeCalls(); !slices.Equal(got, want) {
			t.Fatalf("calls = %v, want %v", got, want)
		}
		expect(t, h.get(replayURL(0, 0)), http.StatusNotFound, "")
		expect(t, h.get(replayURL(0, -3)), http.StatusNotFound, "")
		if got := o.takeCalls(); len(got) != 0 {
			t.Fatalf("non-positive id called Bancho: %v", got)
		}
		if entries, _ := os.ReadDir(filepath.Join(h.cfg.DataDir, "replays", "official")); len(entries) != 1 {
			t.Fatalf("official cache has %d entries, want 1", len(entries))
		}
	})

	t.Run("local score skips bancho", func(t *testing.T) {
		local := []byte("local frames")
		h.db.scores = []sqlc.Score{{ID: 77, MapMd5: mapMD5, UserID: 1001, Status: 2}}
		if err := os.MkdirAll(filepath.Join(h.cfg.DataDir, "replays"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h.cfg.DataDir, "replays", "77.osr"), local, 0o644); err != nil {
			t.Fatal(err)
		}
		if rec := h.get(replayURL(0, 77)); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), local) || h.db.replayViews != 1 {
			t.Fatalf("local: %d %q views=%d", rec.Code, rec.Body.String(), h.db.replayViews)
		}
		if got := o.takeCalls(); len(got) != 0 {
			t.Fatalf("local replay called Bancho: %v", got)
		}
	})

	t.Run("unconfigured official api returns 404", func(t *testing.T) {
		plain := newHarness(t)
		expect(t, plain.get(replayURL(1, scoreID)), http.StatusNotFound, "")
	})
}
