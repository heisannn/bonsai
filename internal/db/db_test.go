package db_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/heisannn/bonsai/internal/db"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// Set BONSAI_TEST_DATABASE_URL to an empty, disposable database to run these.
func openTestDB(t *testing.T) *sqlc.Queries {
	t.Helper()
	url := os.Getenv("BONSAI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("BONSAI_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() { errs <- db.Migrate(ctx, pool) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Migrate: %v", err)
		}
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("repeat Migrate: %v", err)
	}
	migrations, err := db.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(migrations) {
		t.Fatalf("schema_migrations has %d rows, want %d", n, len(migrations))
	}
	return sqlc.New(pool)
}

func TestQueries(t *testing.T) {
	q := openTestDB(t)
	ctx := context.Background()

	chans, err := q.ListChannels(ctx)
	if err != nil || len(chans) < 3 {
		t.Fatalf("ListChannels = %v, %v", chans, err)
	}

	name := "tester_" + uuid.NewString()[:8]
	u, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Name: name, SafeName: name, Email: name + "@example.com", PwBcrypt: "x", Privileges: 1, Country: "JP",
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.HideOfficialLeaderboard {
		t.Fatal("official leaderboard should default to enabled")
	}
	for _, want := range []bool{true, false} {
		hidden, err := q.ToggleOfficialLeaderboard(ctx, u.ID)
		if err != nil || hidden != want {
			t.Fatalf("toggle = %v, %v, want %v", hidden, err, want)
		}
		saved, err := q.GetUserBySafeName(ctx, name)
		if err != nil || saved.HideOfficialLeaderboard != want {
			t.Fatalf("saved hidden = %v, %v", saved.HideOfficialLeaderboard, err)
		}
	}
	if u.UseBanchoRank {
		t.Fatal("pseudo-Bancho rank should default to disabled")
	}
	for _, want := range []bool{true, false} {
		enabled, err := q.ToggleBanchoRank(ctx, u.ID)
		if err != nil || enabled != want {
			t.Fatalf("toggle bancho rank = %v, %v, want %v", enabled, err, want)
		}
		saved, err := q.GetUserBySafeName(ctx, name)
		if err != nil || saved.UseBanchoRank != want {
			t.Fatalf("saved use_bancho_rank = %v, %v", saved.UseBanchoRank, err)
		}
	}
	if err := q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: u.ID, Modes: []int16{0, 1, 2, 3}}); err != nil {
		t.Fatal(err)
	}
	stats, err := q.ListUserStats(ctx, u.ID)
	if err != nil || len(stats) != 4 {
		t.Fatalf("ListUserStats = %d rows, %v", len(stats), err)
	}
	if ok, err := q.EmailExists(ctx, name+"@EXAMPLE.com"); err != nil || !ok {
		t.Fatalf("EmailExists = %v, %v", ok, err)
	}

	tok := uuid.New()
	if _, err := q.CreateSession(ctx, sqlc.CreateSessionParams{Token: tok, UserID: u.ID, Country: "JP"}); err != nil {
		t.Fatal(err)
	}
	if s, err := q.GetSession(ctx, tok); err != nil || s.UserID != u.ID {
		t.Fatalf("GetSession = %+v, %v", s, err)
	}

	md5 := uuid.NewString()[:32]
	md5 = (md5 + "00000000000000000000000000000000")[:32]
	sc, err := q.CreateScore(ctx, sqlc.CreateScoreParams{MapMd5: md5, UserID: u.ID, Mode: 0, Score: 1000, Grade: "A", Passed: true, Status: 2})
	if err != nil {
		t.Fatal(err)
	}
	board, err := q.ListMapLeaderboard(ctx, sqlc.ListMapLeaderboardParams{MapMd5: md5, Mode: 0, ViewerID: u.ID, MaxRows: 50})
	if err != nil || len(board) != 1 || board[0].Score.ID != sc.ID {
		t.Fatalf("ListMapLeaderboard = %+v, %v", board, err)
	}
	country := "US"
	board, err = q.ListMapLeaderboard(ctx, sqlc.ListMapLeaderboardParams{MapMd5: md5, Mode: 0, Country: &country, MaxRows: 50})
	if err != nil || len(board) != 0 {
		t.Fatalf("country-filtered ListMapLeaderboard = %+v, %v", board, err)
	}
	if r, err := q.GetScoreRank(ctx, sqlc.GetScoreRankParams{MapMd5: md5, Mode: 0, Score: 1000}); err != nil || r != 1 {
		t.Fatalf("GetScoreRank = %d, %v", r, err)
	}
}

func TestImpersonationQueries(t *testing.T) {
	q := openTestDB(t)
	ctx := context.Background()

	safe := "bancho_" + uuid.NewString()[:8]
	bancho := int32(777)
	u, err := q.CreateImpersonationUser(ctx, sqlc.CreateImpersonationUserParams{
		Name: "Heartz", SafeName: safe, Email: safe + "@impersonate.invalid", PwBcrypt: "x", Privileges: 7,
		Country: "JP", BanchoUserID: &bancho,
	})
	if err != nil || u.BanchoUserID == nil || *u.BanchoUserID != 777 {
		t.Fatalf("CreateImpersonationUser = %+v, %v", u, err)
	}
	renamed := int32(778)
	u, err = q.UpdateImpersonationUser(ctx, sqlc.UpdateImpersonationUserParams{ID: u.ID, Name: "Heartz2", Country: "KR", BanchoUserID: &renamed})
	if err != nil || u.Name != "Heartz2" || *u.BanchoUserID != 778 || u.Country != "KR" {
		t.Fatalf("UpdateImpersonationUser = %+v, %v", u, err)
	}

	if err := q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: u.ID, Modes: []int16{0}}); err != nil {
		t.Fatal(err)
	}
	if err := q.UpdateUserStats(ctx, sqlc.UpdateUserStatsParams{UserID: u.ID, Mode: 0, Pp: 15000, BanchoRank: 5000}); err != nil {
		t.Fatal(err)
	}
	if st, err := q.GetUserStats(ctx, sqlc.GetUserStatsParams{UserID: u.ID, Mode: 0}); err != nil || st.BanchoRank != 5000 {
		t.Fatalf("GetUserStats = %+v, %v", st, err)
	}

	for range 2 { // the upsert converges
		if err := q.UpsertBanchoUserStats(ctx, sqlc.UpsertBanchoUserStatsParams{UserID: u.ID, Mode: 0, BasePp: 15000, BonusPp: 100, BaseRank: 5000}); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := q.GetBanchoUserStats(ctx, sqlc.GetBanchoUserStatsParams{UserID: u.ID, Mode: 0}); err != nil || st.BaseRank != 5000 || st.BonusPp != 100 {
		t.Fatalf("GetBanchoUserStats = %+v, %v", st, err)
	}

	md5 := "0123456789abcdef0123456789abcdef"
	for _, s := range []sqlc.InsertBanchoBestScoreParams{
		{UserID: u.ID, Mode: 0, BanchoScoreID: 1, BeatmapID: 10, MapMd5: md5, Score: 100, Pp: 300, Grade: "S"},
		{UserID: u.ID, Mode: 0, BanchoScoreID: 2, BeatmapID: 11, MapMd5: "", Score: 50, Pp: 500, Grade: "A"},
		{UserID: u.ID, Mode: 0, BanchoScoreID: 2, BeatmapID: 11, MapMd5: "", Score: 50, Pp: 400, Grade: "A"}, // same id: updates
	} {
		if err := q.InsertBanchoBestScore(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	best, err := q.ListBanchoBestScores(ctx, sqlc.ListBanchoBestScoresParams{UserID: u.ID, Mode: 0})
	if err != nil || len(best) != 2 || best[0].Pp != 400 || best[1].Pp != 300 {
		t.Fatalf("ListBanchoBestScores = %+v, %v", best, err)
	}
	if b, err := q.GetBanchoBestScoreByMap(ctx, sqlc.GetBanchoBestScoreByMapParams{UserID: u.ID, MapMd5: md5, Mode: 0}); err != nil || b.BanchoScoreID != 1 {
		t.Fatalf("GetBanchoBestScoreByMap = %+v, %v", b, err)
	}
	if err := q.DeleteBanchoBestScores(ctx, sqlc.DeleteBanchoBestScoresParams{UserID: u.ID, Mode: 0}); err != nil {
		t.Fatal(err)
	}
	if best, err := q.ListBanchoBestScores(ctx, sqlc.ListBanchoBestScoresParams{UserID: u.ID, Mode: 0}); err != nil || len(best) != 0 {
		t.Fatalf("after delete = %+v, %v", best, err)
	}
}

func TestWebAPIQueries(t *testing.T) {
	q := openTestDB(t)
	ctx := context.Background()

	newUser := func(country string, bancho *int32) sqlc.User {
		t.Helper()
		name := "web_" + uuid.NewString()[:8]
		u, err := q.CreateImpersonationUser(ctx, sqlc.CreateImpersonationUserParams{
			Name: name, SafeName: name, Email: name + "@example.com", PwBcrypt: "x", Privileges: 1, Country: country,
			BanchoUserID: bancho,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.CreateUserStats(ctx, sqlc.CreateUserStatsParams{UserID: u.ID, Modes: []int16{8}}); err != nil {
			t.Fatal(err)
		}
		return u
	}
	bancho := int32(4242)
	local, zero, imp := newUser("ZZ", nil), newUser("ZZ", nil), newUser("ZZ", &bancho)
	if err := q.UpdateUserStats(ctx, sqlc.UpdateUserStatsParams{UserID: local.ID, Mode: 8, Pp: 100, RankedScore: 10}); err != nil {
		t.Fatal(err)
	}
	if err := q.UpdateUserStats(ctx, sqlc.UpdateUserStatsParams{UserID: imp.ID, Mode: 8, Pp: 900, RankedScore: 90}); err != nil {
		t.Fatal(err)
	}
	country := "ZZ"
	byPP, err := q.ListLeaderboardByPP(ctx, sqlc.ListLeaderboardByPPParams{Mode: 8, Country: &country, MaxRows: 50})
	if err != nil || len(byPP) != 1 || byPP[0].User.ID != local.ID {
		t.Fatalf("ListLeaderboardByPP = %+v, %v", byPP, err)
	}
	if n, err := q.CountLeaderboardByPP(ctx, sqlc.CountLeaderboardByPPParams{Mode: 8, Country: &country}); err != nil || n != 1 {
		t.Fatalf("CountLeaderboardByPP = %d, %v", n, err)
	}
	byScore, err := q.ListLeaderboardByScore(ctx, sqlc.ListLeaderboardByScoreParams{Mode: 8, Country: &country, MaxRows: 50})
	if err != nil || len(byScore) != 1 || byScore[0].User.ID != local.ID {
		t.Fatalf("ListLeaderboardByScore = %+v (zero-score user %d), %v", byScore, zero.ID, err)
	}
	if n, err := q.CountLeaderboardByScore(ctx, sqlc.CountLeaderboardByScoreParams{Mode: 8, Country: &country}); err != nil || n != 1 {
		t.Fatalf("CountLeaderboardByScore = %d, %v", n, err)
	}

	setID := int32(900000 + local.ID)
	if err := q.UpsertBeatmapset(ctx, sqlc.UpsertBeatmapsetParams{ID: setID, Artist: "a", Title: "t", Creator: "c"}); err != nil {
		t.Fatal(err)
	}
	md5 := (uuid.NewString() + "00000000")[:32]
	if err := q.UpsertBeatmap(ctx, sqlc.UpsertBeatmapParams{ID: setID, SetID: setID, Md5: md5, Filename: "f.osu", Version: "v", Status: 2}); err != nil {
		t.Fatal(err)
	}
	if maps, err := q.ListBeatmapsByMD5s(ctx, []string{md5, "missing"}); err != nil || len(maps) != 1 || maps[0].ID != setID {
		t.Fatalf("ListBeatmapsByMD5s = %+v, %v", maps, err)
	}
	if maps, err := q.ListBeatmapsByIDs(ctx, []int32{setID}); err != nil || len(maps) != 1 {
		t.Fatalf("ListBeatmapsByIDs = %+v, %v", maps, err)
	}
	if maps, err := q.ListBeatmapsBySetIDs(ctx, []int32{setID}); err != nil || len(maps) != 1 {
		t.Fatalf("ListBeatmapsBySetIDs = %+v, %v", maps, err)
	}
	if sets, err := q.ListBeatmapsetsByIDs(ctx, []int32{setID, -1}); err != nil || len(sets) != 1 {
		t.Fatalf("ListBeatmapsetsByIDs = %+v, %v", sets, err)
	}
	if _, err := q.AddFavourite(ctx, sqlc.AddFavouriteParams{UserID: local.ID, SetID: setID}); err != nil {
		t.Fatal(err)
	}
	if favs, err := q.CountFavouritesBySetIDs(ctx, []int32{setID}); err != nil || len(favs) != 1 || favs[0].Favourites != 1 {
		t.Fatalf("CountFavouritesBySetIDs = %+v, %v", favs, err)
	}
	if err := q.UpsertRating(ctx, sqlc.UpsertRatingParams{UserID: local.ID, MapMd5: md5, Rating: 8}); err != nil {
		t.Fatal(err)
	}
	if r, err := q.ListBeatmapsetRatings(ctx, []int32{setID}); err != nil || len(r) != 1 || r[0].AvgRating != 8 {
		t.Fatalf("ListBeatmapsetRatings = %+v, %v", r, err)
	}

	for _, s := range []sqlc.CreateScoreParams{
		{MapMd5: md5, UserID: local.ID, Mode: 0, Score: 1000, Pp: 10, PpCalculated: true, Grade: "A", Passed: true, Status: 2},
		{MapMd5: md5, UserID: imp.ID, Mode: 0, Score: 5000, Pp: 50, PpCalculated: true, Grade: "S", Passed: true, Status: 2},
	} {
		if _, err := q.CreateScore(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	board, err := q.ListWebMapLeaderboard(ctx, sqlc.ListWebMapLeaderboardParams{MapMd5: md5, Mode: 0, MaxRows: 50})
	if err != nil || len(board) != 1 || board[0].User.ID != local.ID {
		t.Fatalf("ListWebMapLeaderboard = %+v, %v", board, err)
	}
	if board, err := q.ListWebMapLeaderboard(ctx, sqlc.ListWebMapLeaderboardParams{MapMd5: md5, Mode: 0, MaxRows: 50, RowOffset: 1}); err != nil || len(board) != 0 {
		t.Fatalf("offset ListWebMapLeaderboard = %+v, %v", board, err)
	}
	if r, err := q.GetWebScoreRank(ctx, sqlc.GetWebScoreRankParams{MapMd5: md5, Mode: 0, Score: 1000}); err != nil || r != 1 {
		t.Fatalf("GetWebScoreRank = %d, %v", r, err)
	}
	// NM has separate score and pp winners. The lower NM play should not
	// displace the score winner at the limit, and HD adds a third record.
	for _, play := range []sqlc.CreateScoreParams{
		{Score: 900, Pp: 30, PpCalculated: true},
		{Score: 800, Pp: 25, PpCalculated: true},
		{Score: 700, Pp: 20, PpCalculated: true, Mods: 8},
		{Score: 1100},
	} {
		play.MapMd5, play.UserID, play.Passed, play.Status = md5, local.ID, true, 1
		if _, err := q.CreateScore(ctx, play); err != nil {
			t.Fatal(err)
		}
	}
	preserved, err := q.ListUserPPScores(ctx, sqlc.ListUserPPScoresParams{UserID: local.ID, MaxRows: 3})
	if err != nil || len(preserved) != 3 || preserved[0].Pp != 30 || preserved[1].Pp != 20 || preserved[2].Pp != 10 {
		t.Fatalf("preserved scores = %+v, %v", preserved, err)
	}
	if best, err := q.ListUserBestScoresWithMaps(ctx, sqlc.ListUserBestScoresWithMapsParams{UserID: local.ID, Mode: 0, MaxRows: 10}); err != nil || len(best) != 1 || best[0].Score.Pp != 30 {
		t.Fatalf("ListUserBestScoresWithMaps = %+v, %v", best, err)
	}

	latest, err := q.CreateScore(ctx, sqlc.CreateScoreParams{MapMd5: md5, UserID: local.ID, Grade: "F", Score: 42})
	if err != nil {
		t.Fatal(err)
	}
	params := sqlc.GetLatestPlayParams{UserID: local.ID}
	if r, err := q.GetLatestPlay(ctx, params); err != nil || r.Score.ID != latest.ID || r.BeatmapID != setID || r.Title != "t" {
		t.Fatalf("latest before update: %+v, %v", r, err)
	}
	if err := q.UpsertBeatmap(ctx, sqlc.UpsertBeatmapParams{ID: setID, SetID: setID, Md5: uuid.NewString()[:32], Filename: "f.osu", Version: "v", Status: 2}); err != nil {
		t.Fatal(err)
	}
	if r, err := q.GetLatestPlay(ctx, params); err != nil || r.Score.ID != latest.ID || r.BeatmapID != 0 || r.Score.Grade != "F" {
		t.Fatalf("latest after update: %+v, %v", r, err)
	}

	// Registration relies on these constraint names to report a lost race.
	for constraint, p := range map[string]sqlc.CreateUserParams{
		"users_safe_name_key": {Name: "x", SafeName: local.SafeName, Email: uuid.NewString() + "@example.com", PwBcrypt: "x"},
		"users_email_key":     {Name: "x", SafeName: uuid.NewString(), Email: local.Email, PwBcrypt: "x"},
	} {
		var pgErr *pgconn.PgError
		if _, err := q.CreateUser(ctx, p); !errors.As(err, &pgErr) || pgErr.Code != "23505" || pgErr.ConstraintName != constraint {
			t.Fatalf("CreateUser duplicate = %v, want %s", err, constraint)
		}
	}
}
