package db_test

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"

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
