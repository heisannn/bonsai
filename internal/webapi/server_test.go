package webapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
	"golang.org/x/crypto/bcrypt"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/ppy/ppytest"
)

type fakeDB struct {
	sqlc.Querier

	mu          sync.Mutex
	users       map[int32]sqlc.User
	stats       map[[2]int32]sqlc.UserStat
	statsModes  map[int32][]int16
	sessions    map[string]sqlc.WebSession
	sets        map[int32]sqlc.Beatmapset
	maps        []sqlc.Beatmap
	scores      []sqlc.Score
	banchoStats map[[2]int32]sqlc.BanchoUserStat
	banchoBest  []sqlc.BanchoBestScore
	friends     map[int32][]int32
	favourites  [][2]int32 // (user, set), oldest first
	comments    []sqlc.Comment
	online      []int32 // users with a recent bancho session
	calls       map[string]int
	createUser  func(sqlc.CreateUserParams) error
}

func (f *fakeDB) count(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[name]++
}

func (f *fakeDB) callCount(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[name]
}

func newFakeDB() *fakeDB {
	return &fakeDB{
		users: map[int32]sqlc.User{}, stats: map[[2]int32]sqlc.UserStat{}, statsModes: map[int32][]int16{},
		sessions: map[string]sqlc.WebSession{}, sets: map[int32]sqlc.Beatmapset{},
		banchoStats: map[[2]int32]sqlc.BanchoUserStat{}, friends: map[int32][]int32{}, calls: map[string]int{},
	}
}

func get[K comparable, V any](f *fakeDB, m map[K]V, k K) (V, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := m[k]
	if !ok {
		return v, pgx.ErrNoRows
	}
	return v, nil
}

func (f *fakeDB) GetUserByID(_ context.Context, id int32) (sqlc.User, error) {
	return get(f, f.users, id)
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

func (f *fakeDB) addUser(u sqlc.User) sqlc.User {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u.ID == 0 {
		for id := range f.users {
			u.ID = max(u.ID, id)
		}
		u.ID++
	}
	if u.SafeName == "" {
		u.SafeName = auth.SafeName(u.Name)
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	f.users[u.ID] = u
	return u
}

func (f *fakeDB) CreateUser(_ context.Context, p sqlc.CreateUserParams) (sqlc.User, error) {
	if f.createUser != nil {
		if err := f.createUser(p); err != nil {
			return sqlc.User{}, err
		}
	}
	return f.addUser(sqlc.User{Name: p.Name, SafeName: p.SafeName, Email: p.Email, PwBcrypt: p.PwBcrypt,
		Privileges: p.Privileges, Country: p.Country}), nil
}

func (f *fakeDB) CreateUserStats(_ context.Context, p sqlc.CreateUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statsModes[p.UserID] = append(f.statsModes[p.UserID], p.Modes...)
	return nil
}

func (f *fakeDB) GetUserStats(_ context.Context, p sqlc.GetUserStatsParams) (sqlc.UserStat, error) {
	f.count("GetUserStats")
	return get(f, f.stats, [2]int32{p.UserID, int32(p.Mode)})
}

func (f *fakeDB) rank(userID int32, mode int16, sameCountry bool) int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	me, ok := f.stats[[2]int32{userID, int32(mode)}]
	if !ok || me.Pp == 0 {
		return 0
	}
	rank := int32(1)
	for k, st := range f.stats {
		u := f.users[k[0]]
		if k[1] == int32(mode) && st.Pp > me.Pp && u.Privileges&1 == 1 && u.BanchoUserID == nil &&
			(!sameCountry || u.Country == f.users[userID].Country) {
			rank++
		}
	}
	return rank
}

func (f *fakeDB) GetGlobalRank(_ context.Context, p sqlc.GetGlobalRankParams) (int32, error) {
	return f.rank(p.UserID, p.Mode, false), nil
}

func (f *fakeDB) GetCountryRank(_ context.Context, p sqlc.GetCountryRankParams) (int32, error) {
	return f.rank(p.UserID, p.Mode, true), nil
}

func (f *fakeDB) GetLatestSessionByUser(_ context.Context, userID int32) (sqlc.BanchoSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if slices.Contains(f.online, userID) {
		return sqlc.BanchoSession{UserID: userID, LastSeenAt: time.Now()}, nil
	}
	return sqlc.BanchoSession{}, pgx.ErrNoRows
}

func (f *fakeDB) GetBanchoUserStats(_ context.Context, p sqlc.GetBanchoUserStatsParams) (sqlc.BanchoUserStat, error) {
	return get(f, f.banchoStats, [2]int32{p.UserID, int32(p.Mode)})
}

func (f *fakeDB) CreateWebSession(_ context.Context, p sqlc.CreateWebSessionParams) (sqlc.WebSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ws := sqlc.WebSession{TokenHash: p.TokenHash, UserID: p.UserID, ExpiresAt: p.ExpiresAt, LastSeenAt: time.Now()}
	f.sessions[string(p.TokenHash)] = ws
	return ws, nil
}

func (f *fakeDB) GetWebSession(_ context.Context, hash []byte) (sqlc.GetWebSessionRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ws, ok := f.sessions[string(hash)]
	if !ok || !ws.ExpiresAt.After(time.Now()) {
		return sqlc.GetWebSessionRow{}, pgx.ErrNoRows
	}
	return sqlc.GetWebSessionRow{WebSession: ws, User: f.users[ws.UserID]}, nil
}

func (f *fakeDB) DeleteWebSession(_ context.Context, hash []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, string(hash))
	return nil
}

func (f *fakeDB) TouchWebSession(_ context.Context, p sqlc.TouchWebSessionParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	ws, ok := f.sessions[string(p.TokenHash)]
	if !ok {
		return nil
	}
	ws.LastSeenAt = time.Now()
	if p.ExpiresAt != nil {
		ws.ExpiresAt = *p.ExpiresAt
	}
	f.sessions[string(p.TokenHash)] = ws
	return nil
}

func (f *fakeDB) DeleteExpiredWebSessions(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for k, ws := range f.sessions {
		if !ws.ExpiresAt.After(time.Now()) {
			delete(f.sessions, k)
			n++
		}
	}
	return n, nil
}

func (f *fakeDB) GetBeatmapset(_ context.Context, id int32) (sqlc.Beatmapset, error) {
	return get(f, f.sets, id)
}

func (f *fakeDB) findMap(match func(sqlc.Beatmap) bool) (sqlc.Beatmap, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i := slices.IndexFunc(f.maps, match); i >= 0 {
		return f.maps[i], nil
	}
	return sqlc.Beatmap{}, pgx.ErrNoRows
}

func (f *fakeDB) GetBeatmapByID(_ context.Context, id int32) (sqlc.Beatmap, error) {
	f.count("GetBeatmapByID")
	return f.findMap(func(b sqlc.Beatmap) bool { return b.ID == id })
}

func (f *fakeDB) GetBeatmapByMD5(_ context.Context, md5 string) (sqlc.Beatmap, error) {
	return f.findMap(func(b sqlc.Beatmap) bool { return b.Md5 == md5 })
}

func (f *fakeDB) filterMaps(name string, keep func(sqlc.Beatmap) bool) []sqlc.Beatmap {
	f.count(name)
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.Beatmap
	for _, b := range f.maps {
		if keep(b) {
			out = append(out, b)
		}
	}
	return out
}

func (f *fakeDB) ListBeatmapsBySetIDs(_ context.Context, ids []int32) ([]sqlc.Beatmap, error) {
	return f.filterMaps("ListBeatmapsBySetIDs", func(b sqlc.Beatmap) bool { return slices.Contains(ids, b.SetID) }), nil
}

func (f *fakeDB) ListBeatmapsByIDs(_ context.Context, ids []int32) ([]sqlc.Beatmap, error) {
	return f.filterMaps("ListBeatmapsByIDs", func(b sqlc.Beatmap) bool { return slices.Contains(ids, b.ID) }), nil
}

func (f *fakeDB) ListBeatmapsByMD5s(_ context.Context, md5s []string) ([]sqlc.Beatmap, error) {
	return f.filterMaps("ListBeatmapsByMD5s", func(b sqlc.Beatmap) bool { return slices.Contains(md5s, b.Md5) }), nil
}

func (f *fakeDB) ListBeatmapsetsByIDs(_ context.Context, ids []int32) ([]sqlc.Beatmapset, error) {
	f.count("ListBeatmapsetsByIDs")
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.Beatmapset
	for _, id := range ids {
		if set, ok := f.sets[id]; ok {
			out = append(out, set)
		}
	}
	return out, nil
}

func (f *fakeDB) CountFavouritesBySetIDs(_ context.Context, ids []int32) ([]sqlc.CountFavouritesBySetIDsRow, error) {
	f.count("CountFavouritesBySetIDs")
	out := make([]sqlc.CountFavouritesBySetIDsRow, len(ids))
	for i, id := range ids {
		out[i] = sqlc.CountFavouritesBySetIDsRow{SetID: id, Favourites: 7 + f.favouriteCount(id)}
	}
	return out, nil
}

func (f *fakeDB) ListBeatmapsetRatings(_ context.Context, ids []int32) ([]sqlc.ListBeatmapsetRatingsRow, error) {
	f.count("ListBeatmapsetRatings")
	var out []sqlc.ListBeatmapsetRatingsRow
	for _, id := range ids {
		if id != 2 {
			out = append(out, sqlc.ListBeatmapsetRatingsRow{SetID: id, AvgRating: 8.5})
		}
	}
	return out, nil
}

func scoreRows[R any](f *fakeDB, keep func(sqlc.Score) bool, less func(a, b sqlc.Score) int, offset, limit int32,
	row func(sqlc.Score, sqlc.Beatmap, sqlc.Beatmapset) R) []R {
	f.mu.Lock()
	defer f.mu.Unlock()
	var picked []sqlc.Score
	for _, sc := range f.scores {
		if keep(sc) {
			picked = append(picked, sc)
		}
	}
	slices.SortStableFunc(picked, less)
	picked = picked[min(int(offset), len(picked)):]
	picked = picked[:min(int(limit), len(picked))]
	out := make([]R, 0, len(picked))
	for _, sc := range picked {
		i := slices.IndexFunc(f.maps, func(b sqlc.Beatmap) bool { return b.Md5 == sc.MapMd5 })
		out = append(out, row(sc, f.maps[i], f.sets[f.maps[i].SetID]))
	}
	return out
}

func byPP(a, b sqlc.Score) int { return cmp.Compare(b.Pp, a.Pp) }

func (f *fakeDB) ListUserBestScoresWithMaps(_ context.Context, p sqlc.ListUserBestScoresWithMapsParams) ([]sqlc.ListUserBestScoresWithMapsRow, error) {
	return scoreRows(f, func(sc sqlc.Score) bool { return sc.UserID == p.UserID && sc.Mode == p.Mode && sc.Status == 2 },
		byPP, p.RowOffset, p.MaxRows,
		func(sc sqlc.Score, b sqlc.Beatmap, _ sqlc.Beatmapset) sqlc.ListUserBestScoresWithMapsRow {
			return sqlc.ListUserBestScoresWithMapsRow{Score: sc, Beatmap: b}
		}), nil
}

func (f *fakeDB) ListUserFirstPlaceScores(_ context.Context, p sqlc.ListUserFirstPlaceScoresParams) ([]sqlc.ListUserFirstPlaceScoresRow, error) {
	return scoreRows(f, func(sc sqlc.Score) bool { return sc.UserID == p.UserID && sc.Mode == p.Mode && sc.Status == 2 },
		byPP, p.RowOffset, p.MaxRows,
		func(sc sqlc.Score, b sqlc.Beatmap, s sqlc.Beatmapset) sqlc.ListUserFirstPlaceScoresRow {
			return sqlc.ListUserFirstPlaceScoresRow{Score: sc, Beatmap: b, Beatmapset: s}
		}), nil
}

func (f *fakeDB) ListUserRecentScores(_ context.Context, p sqlc.ListUserRecentScoresParams) ([]sqlc.ListUserRecentScoresRow, error) {
	return scoreRows(f, func(sc sqlc.Score) bool {
		return sc.UserID == p.UserID && sc.Mode == p.Mode && (p.IncludeFails || sc.Passed)
	}, func(a, b sqlc.Score) int { return b.PlayedAt.Compare(a.PlayedAt) }, p.RowOffset, p.MaxRows,
		func(sc sqlc.Score, b sqlc.Beatmap, s sqlc.Beatmapset) sqlc.ListUserRecentScoresRow {
			return sqlc.ListUserRecentScoresRow{Score: sc, Beatmap: b, Beatmapset: s}
		}), nil
}

func (f *fakeDB) ListBanchoBestScores(_ context.Context, p sqlc.ListBanchoBestScoresParams) ([]sqlc.BanchoBestScore, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.BanchoBestScore
	for _, b := range f.banchoBest {
		if b.UserID == p.UserID && b.Mode == p.Mode {
			out = append(out, b)
		}
	}
	slices.SortStableFunc(out, func(a, b sqlc.BanchoBestScore) int { return cmp.Compare(b.Pp, a.Pp) })
	return out, nil
}

func (f *fakeDB) ListWebMapLeaderboard(_ context.Context, p sqlc.ListWebMapLeaderboardParams) ([]sqlc.ListWebMapLeaderboardRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.ListWebMapLeaderboardRow
	for _, sc := range f.scores {
		u := f.users[sc.UserID]
		if sc.MapMd5 != p.MapMd5 || sc.Mode != p.Mode || sc.Status != 2 || u.BanchoUserID != nil ||
			(u.Privileges&1 == 0 && u.ID != p.ViewerID) ||
			(p.Mods != nil && sc.Mods != *p.Mods) ||
			(p.Country != nil && u.Country != *p.Country) ||
			(p.FriendsOnly && sc.UserID != p.ViewerID && !slices.Contains(f.friends[p.ViewerID], sc.UserID)) {
			continue
		}
		out = append(out, sqlc.ListWebMapLeaderboardRow{Score: sc, User: u})
	}
	slices.SortStableFunc(out, func(a, b sqlc.ListWebMapLeaderboardRow) int { return cmp.Compare(b.Score.Score, a.Score.Score) })
	out = out[min(int(p.RowOffset), len(out)):]
	return out[:min(int(p.MaxRows), len(out))], nil
}

func (f *fakeDB) GetBestScore(_ context.Context, p sqlc.GetBestScoreParams) (sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sc := range f.scores {
		if sc.UserID == p.UserID && sc.MapMd5 == p.MapMd5 && sc.Mode == p.Mode && sc.Status == 2 {
			return sc, nil
		}
	}
	return sqlc.Score{}, pgx.ErrNoRows
}

func (f *fakeDB) GetWebScoreRank(_ context.Context, p sqlc.GetWebScoreRankParams) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rank := int32(1)
	for _, sc := range f.scores {
		u := f.users[sc.UserID]
		if sc.MapMd5 == p.MapMd5 && sc.Mode == p.Mode && sc.Status == 2 && u.Privileges&1 == 1 && u.BanchoUserID == nil &&
			sc.Score > p.Score {
			rank++
		}
	}
	return rank, nil
}

func (f *fakeDB) GetScoreWithDetails(_ context.Context, id int64) (sqlc.GetScoreWithDetailsRow, error) {
	rows := scoreRows(f, func(sc sqlc.Score) bool { return sc.ID == id }, byPP, 0, 1,
		func(sc sqlc.Score, b sqlc.Beatmap, s sqlc.Beatmapset) sqlc.GetScoreWithDetailsRow {
			return sqlc.GetScoreWithDetailsRow{Score: sc, Beatmap: b, Beatmapset: s}
		})
	if len(rows) == 0 {
		return sqlc.GetScoreWithDetailsRow{}, pgx.ErrNoRows
	}
	rows[0].User = f.users[rows[0].Score.UserID]
	return rows[0], nil
}

func (f *fakeDB) leaderboard(mode int16, country *string, byScore bool) []sqlc.ListLeaderboardByPPRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.ListLeaderboardByPPRow
	for k, st := range f.stats {
		u := f.users[k[0]]
		ranked := st.Pp > 0
		if byScore {
			ranked = st.RankedScore > 0
		}
		if k[1] == int32(mode) && ranked && u.Privileges&1 == 1 && u.BanchoUserID == nil && (country == nil || u.Country == *country) {
			out = append(out, sqlc.ListLeaderboardByPPRow{UserStat: st, User: u})
		}
	}
	slices.SortFunc(out, func(a, b sqlc.ListLeaderboardByPPRow) int {
		if byScore {
			return cmp.Or(cmp.Compare(b.UserStat.RankedScore, a.UserStat.RankedScore), cmp.Compare(a.User.ID, b.User.ID))
		}
		return cmp.Or(cmp.Compare(b.UserStat.Pp, a.UserStat.Pp), cmp.Compare(a.User.ID, b.User.ID))
	})
	return out
}

func page2[T any](rows []T, offset, limit int32) []T {
	rows = rows[min(int(offset), len(rows)):]
	return rows[:min(int(limit), len(rows))]
}

func (f *fakeDB) ListLeaderboardByPP(_ context.Context, p sqlc.ListLeaderboardByPPParams) ([]sqlc.ListLeaderboardByPPRow, error) {
	return page2(f.leaderboard(p.Mode, p.Country, false), p.RowOffset, p.MaxRows), nil
}

func (f *fakeDB) CountLeaderboardByPP(_ context.Context, p sqlc.CountLeaderboardByPPParams) (int64, error) {
	return int64(len(f.leaderboard(p.Mode, p.Country, false))), nil
}

func (f *fakeDB) ListLeaderboardByScore(_ context.Context, p sqlc.ListLeaderboardByScoreParams) ([]sqlc.ListLeaderboardByScoreRow, error) {
	var out []sqlc.ListLeaderboardByScoreRow
	for _, r := range page2(f.leaderboard(p.Mode, p.Country, true), p.RowOffset, p.MaxRows) {
		out = append(out, sqlc.ListLeaderboardByScoreRow(r))
	}
	return out, nil
}

func (f *fakeDB) CountLeaderboardByScore(_ context.Context, p sqlc.CountLeaderboardByScoreParams) (int64, error) {
	return int64(len(f.leaderboard(p.Mode, p.Country, true))), nil
}

func (f *fakeDB) SearchUsers(_ context.Context, p sqlc.SearchUsersParams) ([]sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	needle := strings.ToLower(strings.Trim(p.Pattern, "%"))
	var out []sqlc.User
	for _, u := range f.users {
		if u.Privileges&1 == 1 && strings.Contains(strings.ToLower(u.Name), needle) {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b sqlc.User) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (f *fakeDB) SearchBeatmapsets(_ context.Context, p sqlc.SearchBeatmapsetsParams) ([]sqlc.Beatmapset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	needle := strings.ToLower(strings.Trim(p.Pattern, "%"))
	var out []sqlc.Beatmapset
	for _, s := range f.sets {
		if strings.Contains(strings.ToLower(s.Title), needle) || strings.Contains(strings.ToLower(s.Artist), needle) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeDB) GetServerStats(context.Context, time.Time) (sqlc.GetServerStatsRow, error) {
	return sqlc.GetServerStatsRow{RegisteredUsers: 3, TotalScores: 42, OnlineUsers: 1}, nil
}

type harness struct {
	t   *testing.T
	db  *fakeDB
	e   *echo.Echo
	srv *Server
	cfg config.Config

	alice, bob, hidden, imp sqlc.User
	bm                      sqlc.Beatmap
}

const testPassword = "correct horse battery"

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := newFakeDB()
	hash, err := bcrypt.GenerateFromPassword([]byte(auth.MD5Hex(testPassword)), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	unrestricted := int32(auth.PrivUnrestricted | auth.PrivVerified)
	banchoID := int32(124493)
	h := &harness{t: t, db: db, cfg: config.Config{Domain: "example.com", DataDir: t.TempDir()}}
	h.alice = db.addUser(sqlc.User{ID: 3, Name: "Alice", Email: "alice@example.com", PwBcrypt: string(hash), Privileges: unrestricted, Country: "JP"})
	h.bob = db.addUser(sqlc.User{ID: 4, Name: "Bob Smith", Email: "bob@example.com", PwBcrypt: string(hash), Privileges: unrestricted, Country: "US"})
	h.hidden = db.addUser(sqlc.User{ID: 5, Name: "Hidden", Email: "hidden@example.com", PwBcrypt: string(hash), Privileges: int32(auth.PrivVerified), Country: "JP"})
	h.imp = db.addUser(sqlc.User{ID: 6, Name: "bancho_cookiezi", Email: "imp@example.com", PwBcrypt: string(hash),
		Privileges: unrestricted, Country: "KR", BanchoUserID: &banchoID})

	db.stats[[2]int32{3, 0}] = sqlc.UserStat{UserID: 3, Pp: 5000, Accuracy: 98.5, RankedScore: 100, Plays: 10, XhCount: 1}
	db.stats[[2]int32{4, 0}] = sqlc.UserStat{UserID: 4, Pp: 6000, Accuracy: 97, RankedScore: 50}
	db.stats[[2]int32{6, 0}] = sqlc.UserStat{UserID: 6, Pp: 12000, Accuracy: 99, BanchoRank: 42}
	db.banchoStats[[2]int32{6, 0}] = sqlc.BanchoUserStat{UserID: 6, SyncedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}

	db.sets[39804] = sqlc.Beatmapset{ID: 39804, Artist: "xi", Title: "FREEDOM DiVE", Creator: "Nakagawa-Kanon", Status: 2}
	db.sets[1] = sqlc.Beatmapset{ID: 1, Artist: "Kenji Ninuma", Title: "DISCO PRINCE", Creator: "peppy", Status: 2}
	h.bm = sqlc.Beatmap{ID: 129891, SetID: 39804, Md5: "md5-dive", Version: "FOUR DIMENSIONS", Status: 2, Od: 8, Stars: 7.07, LengthSec: 263}
	db.maps = []sqlc.Beatmap{
		h.bm,
		{ID: 75, SetID: 1, Md5: "md5-disco", Version: "Normal", Status: 2},
		{ID: 76, SetID: 1, Md5: "md5-disco-hard", Version: "Hard", Status: 2},
	}
	played := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	db.scores = []sqlc.Score{
		{ID: 100, MapMd5: "md5-dive", UserID: 3, Score: 900, Pp: 300, Accuracy: 98.5, Mods: 8, Grade: "S", Passed: true, Status: 2, N300: 10, PlayedAt: played},
		{ID: 101, MapMd5: "md5-dive", UserID: 4, Score: 1000, Pp: 320, Accuracy: 99, Grade: "S", Passed: true, Status: 2, PlayedAt: played},
		{ID: 102, MapMd5: "md5-dive", UserID: 5, Score: 2000, Pp: 400, Accuracy: 100, Grade: "X", Passed: true, Status: 2, PlayedAt: played},
		{ID: 103, MapMd5: "md5-disco", UserID: 3, Score: 500, Pp: 100, Accuracy: 95, Grade: "A", Passed: true, Status: 2, PlayedAt: played.Add(time.Hour)},
		{ID: 104, MapMd5: "md5-disco", UserID: 3, Score: 50, Accuracy: 40, Grade: "F", Status: 0, PlayedAt: played.Add(2 * time.Hour)},
		{ID: 200, MapMd5: "md5-dive", UserID: 6, Score: 3000, Pp: 700, Accuracy: 99.5, Grade: "S", Passed: true, Status: 2, PlayedAt: played},
		{ID: 201, MapMd5: "md5-disco", UserID: 6, Score: 10, Pp: 50, Accuracy: 90, Grade: "A", Passed: true, Status: 2, PlayedAt: played},
	}
	db.banchoBest = []sqlc.BanchoBestScore{
		{UserID: 6, BanchoScoreID: 9001, BeatmapID: 129891, MapMd5: "md5-dive", Score: 2900, Pp: 650, Accuracy: 99, Grade: "S"},
		{UserID: 6, BanchoScoreID: 9002, BeatmapID: 75, MapMd5: "md5-disco", Score: 900, Pp: 600, Accuracy: 98, Grade: "S"},
		{UserID: 6, BanchoScoreID: 9003, BeatmapID: 555, MapMd5: "md5-unknown", Score: 800, Pp: 500, Accuracy: 97, Grade: "A"},
	}
	db.friends[3] = []int32{5}

	h.srv = NewServer(db, nil, h.cfg, nil)
	h.srv.authRate.Burst = 1000
	h.e = newEcho(h.srv)
	return h
}

func newEcho(srv *Server) *echo.Echo {
	e := echo.New()
	Register(e, srv)
	return e
}

type response struct {
	*httptest.ResponseRecorder
	t *testing.T
}

func (r response) decode(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Body.Bytes(), v); err != nil {
		r.t.Fatalf("decode %s: %v", r.Body, err)
	}
}

func (h *harness) do(method, target, body string, header ...string) response {
	h.t.Helper()
	req := httptest.NewRequestWithContext(h.t.Context(), method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.e.ServeHTTP(rec, req)
	return response{rec, h.t}
}

func (h *harness) mustStatus(r response, want int) {
	h.t.Helper()
	if r.Code != want {
		h.t.Fatalf("status = %d, want %d; body %s", r.Code, want, r.Body)
	}
}

func (h *harness) login(name string) string {
	h.t.Helper()
	r := h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"`+name+`","password":"`+testPassword+`"}`)
	h.mustStatus(r, http.StatusOK)
	for _, c := range r.Result().Cookies() {
		if c.Name == sessionCookie {
			return c.Name + "=" + c.Value
		}
	}
	h.t.Fatal("no session cookie")
	return ""
}

func TestRegisterLoginMeLogout(t *testing.T) {
	h := newHarness(t)

	r := h.do(http.MethodPost, "/api/v2/bonsai/auth/register",
		`{"username":"alice","user_email":"not-an-email","password":"aaaa"}`)
	h.mustStatus(r, http.StatusUnprocessableEntity)
	var formErr api.RegistrationErrorResponse
	r.decode(&formErr)
	u := formErr.FormError.User
	if u.Username == nil || (*u.Username)[0] != auth.MsgUsernameTaken || u.UserEmail == nil ||
		(*u.UserEmail)[0] != auth.MsgEmailSyntax || u.Password == nil {
		t.Fatalf("form errors = %s", r.Body)
	}

	r = h.do(http.MethodPost, "/api/v2/bonsai/auth/register",
		`{"username":"New Player","user_email":"new@example.com","password":"`+testPassword+`"}`)
	h.mustStatus(r, http.StatusCreated)
	var created api.UserExtended
	r.decode(&created)
	if created.Username != "New Player" || created.CountryCode != "XX" || created.AvatarUrl != "https://a.example.com/7" ||
		created.Privileges != int32(auth.PrivUnrestricted|auth.PrivVerified) {
		t.Fatalf("created = %+v", created)
	}
	if got := h.db.statsModes[created.Id]; !slices.Equal(got, allModes) {
		t.Fatalf("stats modes = %v", got)
	}
	var cookie *http.Cookie
	for _, c := range r.Result().Cookies() {
		if c.Name == sessionCookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("cookie = %+v", cookie)
	}
	if _, ok := h.db.sessions[string(hashToken(cookie.Value))]; !ok {
		t.Fatal("session stored without hashing the token")
	}

	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"alice","password":"wrong password"}`), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login", `{"username":"nobody","password":"x"}`), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/login",
		`{"username":"bancho_cookiezi","password":"`+testPassword+`"}`), http.StatusUnauthorized)

	session := h.login("ALICE")
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", ""), http.StatusUnauthorized)
	r = h.do(http.MethodGet, "/api/v2/me", "", "Cookie", session)
	h.mustStatus(r, http.StatusOK)
	var me api.UserExtended
	r.decode(&me)
	if me.Id != h.alice.ID || me.Country.Name != "Japan" || me.Statistics.HitAccuracy != 98.5 ||
		me.Statistics.GlobalRank == nil || *me.Statistics.GlobalRank != 2 || me.Statistics.GradeCounts.Ssh != 1 {
		t.Fatalf("me = %+v", me)
	}

	token := strings.TrimPrefix(session, sessionCookie+"=")
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me/osu?variant=relax", "", "Authorization", "Bearer "+token), http.StatusOK)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me/taiko?variant=autopilot", "", "Cookie", session), http.StatusBadRequest)

	h.mustStatus(h.do(http.MethodPost, "/api/v2/bonsai/auth/logout", ""), http.StatusUnauthorized)
	r = h.do(http.MethodPost, "/api/v2/bonsai/auth/logout", "", "Cookie", session)
	h.mustStatus(r, http.StatusNoContent)
	if c := r.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Fatalf("logout cookies = %+v", c)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/me", "", "Cookie", session), http.StatusUnauthorized)
}

func TestCORS(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodOptions, "/api/v2/me", "",
		"Origin", "http://localhost:5173", "Access-Control-Request-Method", "GET")
	if r.Code != http.StatusNoContent || r.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" ||
		r.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("preflight = %d %v", r.Code, r.Header())
	}
	r = h.do(http.MethodGet, "/api/v2/bonsai/status", "", "Origin", "https://evil.example")
	if got := r.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("foreign origin allowed: %q", got)
	}
}

func TestServerStatus(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodGet, "/api/v2/bonsai/status", "")
	h.mustStatus(r, http.StatusOK)
	var st api.ServerStatus
	r.decode(&st)
	if st != (api.ServerStatus{RegisteredUsers: 3, TotalScores: 42, OnlineUsers: 1}) {
		t.Fatalf("status = %+v", st)
	}
}

func TestRankings(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodGet, "/api/v2/rankings/osu/performance", "")
	h.mustStatus(r, http.StatusOK)
	var got api.Rankings
	r.decode(&got)
	if got.Total != 2 || len(got.Ranking) != 2 || got.Ranking[0].User.Id != h.bob.ID || got.Ranking[1].User.Id != h.alice.ID ||
		*got.Ranking[1].GlobalRank != 2 || got.Ranking[1].HitAccuracy != 98.5 {
		t.Fatalf("performance = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/rankings/osu/score?country=jp&limit=1&page=1", "")
	h.mustStatus(r, http.StatusOK)
	r.decode(&got)
	if got.Total != 1 || len(got.Ranking) != 1 || got.Ranking[0].User.Id != h.alice.ID || *got.Ranking[0].CountryRank != 1 {
		t.Fatalf("score/JP = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/rankings/osu/performance?page=2&limit=1", "")
	h.mustStatus(r, http.StatusOK)
	r.decode(&got)
	if len(got.Ranking) != 1 || got.Ranking[0].User.Id != h.alice.ID {
		t.Fatalf("page 2 = %s", r.Body)
	}

	h.mustStatus(h.do(http.MethodGet, "/api/v2/rankings/osu/charts", ""), http.StatusBadRequest)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/rankings/mania/performance?variant=autopilot", ""), http.StatusBadRequest)
}

func TestGetUser(t *testing.T) {
	h := newHarness(t)
	for _, ref := range []string{"3", "@alice", "@ALICE"} {
		r := h.do(http.MethodGet, "/api/v2/users/"+ref, "")
		h.mustStatus(r, http.StatusOK)
		var u api.UserExtended
		r.decode(&u)
		if u.Id != h.alice.ID || u.BonsaiImpersonation != nil {
			t.Fatalf("%s = %+v", ref, u)
		}
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/999", ""), http.StatusNotFound)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/@nobody", ""), http.StatusNotFound)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/abc", ""), http.StatusNotFound)

	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/5", ""), http.StatusNotFound)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/5", "", "Cookie", h.login("alice")), http.StatusNotFound)
	r := h.do(http.MethodGet, "/api/v2/users/5/osu", "", "Cookie", h.login("hidden"))
	h.mustStatus(r, http.StatusOK)

	r = h.do(http.MethodGet, "/api/v2/users/6/osu", "")
	h.mustStatus(r, http.StatusOK)
	var imp api.UserExtended
	r.decode(&imp)
	info := imp.BonsaiImpersonation
	if info == nil || info.BanchoUserId != 124493 || info.BanchoRank == nil || *info.BanchoRank != 42 ||
		info.SyncedAt == nil || !info.SyncedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) ||
		imp.Statistics.CountryRank != nil {
		t.Fatalf("impersonation = %s", r.Body)
	}
}

func TestGetUserPseudoBanchoRank(t *testing.T) {
	h := newHarness(t)
	fake := ppytest.New(t)
	h.srv.official = fake.Client()
	h.db.stats[[2]int32{3, 4}] = sqlc.UserStat{UserID: 3, Mode: 4, Pp: 15000}
	stats := func(path string) api.UserStatistics {
		t.Helper()
		r := h.do(http.MethodGet, path, "")
		h.mustStatus(r, http.StatusOK)
		var u api.UserExtended
		r.decode(&u)
		return u.Statistics
	}
	rank := func(p *int32) int32 {
		if p == nil {
			return 0
		}
		return *p
	}
	estimatedRank, err := fake.Client().RankForPP(t.Context(), "osu", 5000, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		enabled         bool
		path            string
		global, country int32
	}{
		{false, "/api/v2/users/3/osu", 2, 1},
		{true, "/api/v2/users/3/osu", estimatedRank, 0},
		{true, "/api/v2/users/3/osu?variant=relax", 1, 1},
	} {
		u := h.db.users[3]
		u.UseBanchoRank = tc.enabled
		h.db.users[3] = u
		st := stats(tc.path)
		if rank(st.GlobalRank) != tc.global || rank(st.CountryRank) != tc.country {
			t.Fatalf("%v %s: global %v country %v", tc.enabled, tc.path, rank(st.GlobalRank), rank(st.CountryRank))
		}
	}
}

func TestUserScores(t *testing.T) {
	h := newHarness(t)

	r := h.do(http.MethodGet, "/api/v2/users/3/scores/best?limit=1&offset=1", "")
	h.mustStatus(r, http.StatusOK)
	var scores []api.Score
	r.decode(&scores)
	if len(scores) != 1 || scores[0].Id != 103 || scores[0].Weight == nil || scores[0].Weight.Percentage != 95 ||
		scores[0].Weight.Pp != 95 || scores[0].Beatmap == nil || scores[0].Beatmap.Id != 75 ||
		scores[0].Beatmapset == nil || scores[0].User == nil || scores[0].Accuracy != 0.95 {
		t.Fatalf("best = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/users/3/scores/best", "")
	r.decode(&scores)
	if len(scores) != 2 || scores[0].Id != 100 || len(scores[0].Mods) != 1 || scores[0].Mods[0].Acronym != "HD" ||
		scores[0].Statistics.Great != 10 || !scores[0].HasReplay {
		t.Fatalf("best page 1 = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/users/3/scores/recent", "")
	r.decode(&scores)
	if len(scores) != 2 {
		t.Fatalf("recent = %s", r.Body)
	}
	r = h.do(http.MethodGet, "/api/v2/users/3/scores/recent?include_fails=true", "")
	r.decode(&scores)
	if len(scores) != 3 || scores[0].Id != 104 || scores[0].Passed || scores[0].Pp != nil || len(scores[0].Mods) != 0 {
		t.Fatalf("recent with fails = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/users/@alice/scores/firsts", "")
	h.mustStatus(r, http.StatusOK)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/3/scores/pinned", ""), http.StatusBadRequest)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/users/5/scores/best", ""), http.StatusNotFound)
	r = h.do(http.MethodGet, "/api/v2/users/4/scores/best?mode=taiko", "")
	h.mustStatus(r, http.StatusOK)
	if strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatalf("empty list = %s", r.Body)
	}
}

func TestImpersonationBestMerge(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodGet, "/api/v2/users/6/scores/best", "")
	h.mustStatus(r, http.StatusOK)
	var scores []api.Score
	r.decode(&scores)
	type entry struct {
		id     int64
		source api.ScoreSource
		pp     float64
	}
	var got []entry
	for _, s := range scores {
		got = append(got, entry{s.Id, *s.Source, *s.Pp})
	}
	want := []entry{{200, api.Local, 700}, {9002, api.Bancho, 600}, {9003, api.Bancho, 500}}
	if !slices.Equal(got, want) {
		t.Fatalf("merged = %+v, want %+v", got, want)
	}
	if scores[1].Beatmap == nil || scores[1].Beatmap.Id != 75 || scores[1].Beatmapset == nil || scores[1].HasReplay {
		t.Fatalf("bancho score map = %s", r.Body)
	}
	if scores[2].Beatmap != nil || scores[2].BeatmapId != 555 {
		t.Fatalf("unknown map should have no beatmap: %+v", scores[2])
	}
	if w := scores[2].Weight; w == nil || math.Abs(w.Percentage-90.25) > 1e-9 || math.Abs(w.Pp-451.25) > 1e-9 {
		t.Fatalf("weight = %+v", scores[2].Weight)
	}

	r = h.do(http.MethodGet, "/api/v2/users/6/scores/best?offset=1&limit=1", "")
	r.decode(&scores)
	if len(scores) != 1 || scores[0].Id != 9002 || scores[0].Weight.Percentage != 95 {
		t.Fatalf("merged page = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/users/6/scores/best?variant=relax", "")
	h.mustStatus(r, http.StatusOK)
	if strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatalf("relax = %s", r.Body)
	}
}

func TestBeatmaps(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodGet, "/api/v2/beatmapsets/1", "")
	h.mustStatus(r, http.StatusOK)
	var set api.BeatmapsetExtended
	r.decode(&set)
	if set.Title != "DISCO PRINCE" || len(set.Beatmaps) != 2 || set.FavouriteCount != 7 || set.Rating == nil ||
		*set.Rating != 8.5 || set.Status != 1 || set.Covers.Cover != "https://assets.ppy.sh/beatmaps/1/covers/cover.jpg" ||
		set.PreviewUrl != "https://b.example.com/preview/1.mp3" {
		t.Fatalf("set = %s", r.Body)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/beatmapsets/404", ""), http.StatusNotFound)

	r = h.do(http.MethodGet, "/api/v2/beatmaps/129891", "")
	h.mustStatus(r, http.StatusOK)
	var bm api.BeatmapExtended
	r.decode(&bm)
	if bm.Version != "FOUR DIMENSIONS" || bm.Beatmapset.Id != 39804 || bm.Mode != api.Osu || bm.Accuracy != 8 ||
		bm.TotalLength != 263 {
		t.Fatalf("beatmap = %s", r.Body)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/beatmaps/1", ""), http.StatusNotFound)
}

func TestBeatmapScores(t *testing.T) {
	h := newHarness(t)
	ids := func(r response) []int64 {
		t.Helper()
		h.mustStatus(r, http.StatusOK)
		var got api.BeatmapScores
		r.decode(&got)
		var out []int64
		for _, s := range got.Scores {
			if s.User == nil || s.User.Id != s.UserId {
				t.Fatalf("score without user: %s", r.Body)
			}
			out = append(out, s.Id)
		}
		return out
	}

	if got := ids(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores", "")); !slices.Equal(got, []int64{101, 100}) {
		t.Fatalf("global = %v", got)
	}
	if got := ids(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?offset=1&limit=1", "")); !slices.Equal(got, []int64{100}) {
		t.Fatalf("paged = %v", got)
	}
	if got := ids(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?offset=2147483647&limit=100", "")); len(got) != 0 {
		t.Fatalf("huge offset = %v", got)
	}
	if got := ids(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?mods=hd", "")); !slices.Equal(got, []int64{100}) {
		t.Fatalf("lowercase mods = %v", got)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?mods=XX", ""), http.StatusBadRequest)
	if got := ids(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?mods=HD", "")); !slices.Equal(got, []int64{100}) {
		t.Fatalf("mods = %v", got)
	}
	if got := ids(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?mods=NM&country=us", "")); !slices.Equal(got, []int64{101}) {
		t.Fatalf("NM/US = %v", got)
	}

	h.mustStatus(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?type=country", ""), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?type=friends", ""), http.StatusUnauthorized)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/beatmaps/1/scores", ""), http.StatusNotFound)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?mode=taiko&variant=autopilot", ""), http.StatusBadRequest)

	session := h.login("alice")
	if got := ids(h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores?type=country", "", "Cookie", session)); !slices.Equal(got, []int64{100}) {
		t.Fatalf("country = %v", got)
	}
	r := h.do(http.MethodGet, "/api/v2/beatmaps/129891/scores", "", "Cookie", session)
	h.mustStatus(r, http.StatusOK)
	var got api.BeatmapScores
	r.decode(&got)
	if got.UserScore == nil || got.UserScore.Score.Id != 100 || got.UserScore.Position != 2 {
		t.Fatalf("user_score = %s", r.Body)
	}
}

func TestScoreAndReplay(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodGet, "/api/v2/scores/100", "")
	h.mustStatus(r, http.StatusOK)
	var sc api.Score
	r.decode(&sc)
	if sc.Id != 100 || sc.Accuracy != 0.985 || sc.Beatmap == nil || sc.Beatmapset == nil || sc.User == nil ||
		sc.User.Username != "Alice" || sc.Pp == nil || *sc.Pp != 300 || sc.Rank != "S" {
		t.Fatalf("score = %s", r.Body)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/scores/999", ""), http.StatusNotFound)
	h.mustStatus(h.do(http.MethodGet, "/api/v2/scores/102", ""), http.StatusNotFound)

	h.mustStatus(h.do(http.MethodGet, "/api/v2/scores/100/download", ""), http.StatusNotFound)

	frames := []byte("lzma-frames")
	dir := filepath.Join(h.cfg.DataDir, "replays")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "100.osr"), frames, 0o644); err != nil {
		t.Fatal(err)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/scores/101/download", ""), http.StatusNotFound)

	r = h.do(http.MethodGet, "/api/v2/scores/100/download", "")
	h.mustStatus(r, http.StatusOK)
	if ct := r.Header().Get("Content-Type"); ct != "application/x-osu-replay" {
		t.Fatalf("content type = %q", ct)
	}
	if cd := r.Header().Get("Content-Disposition"); cd != `attachment; filename="replay-osu_129891_100.osr"` {
		t.Fatalf("content disposition = %q", cd)
	}
	s := h.db.scores[0]
	want := EncodeOSR(OSRHeader{
		Mode: 0, Version: osrVersion, MapMD5: "md5-dive", PlayerName: "Alice", ReplayMD5: replayMD5(s, "Alice"),
		N300: 10, Score: 900, Mods: 8, PlayedAt: s.PlayedAt, OnlineScoreID: 100,
	}, frames)
	if !bytes.Equal(r.Body.Bytes(), want) {
		t.Fatalf("replay = %x\nwant %x", r.Body.Bytes(), want)
	}
}

func TestSearch(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodGet, "/api/v2/search?query=bob", "")
	h.mustStatus(r, http.StatusOK)
	var got api.SearchResult
	r.decode(&got)
	if got.User == nil || got.User.Total != 1 || got.User.Data[0].Id != h.bob.ID || got.Beatmapset == nil || got.Beatmapset.Total != 0 {
		t.Fatalf("all = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/search?query=disco&mode=beatmapset", "")
	h.mustStatus(r, http.StatusOK)
	got = api.SearchResult{}
	r.decode(&got)
	if got.User != nil || got.Beatmapset == nil || got.Beatmapset.Total != 1 || len(got.Beatmapset.Data[0].Beatmaps) != 2 {
		t.Fatalf("beatmapset = %s", r.Body)
	}

	r = h.do(http.MethodGet, "/api/v2/search?query=hidden&mode=user", "")
	got = api.SearchResult{}
	r.decode(&got)
	if got.User == nil || got.User.Total != 0 || got.Beatmapset != nil {
		t.Fatalf("restricted user found: %s", r.Body)
	}
	h.mustStatus(h.do(http.MethodGet, "/api/v2/search?mode=forum", ""), http.StatusBadRequest)
}

func TestLikePattern(t *testing.T) {
	for in, want := range map[string]string{
		"cookiezi": "%cookiezi%",
		"100%_ok":  `%100\%\_ok%`,
		`a\b`:      `%a\\b%`,
	} {
		if got := likePattern(in); got != want {
			t.Errorf("likePattern(%q) = %q, want %q", in, got, want)
		}
	}
}
