package bancho

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/officialosu"
	"github.com/heisannn/bonsai/internal/officialosu/officialosutest"
)

type banchoTables struct {
	stats map[[2]int32]sqlc.BanchoUserStat
	best  []sqlc.BanchoBestScore
}

func (f *fakeQuerier) CreateImpersonationUser(_ context.Context, arg sqlc.CreateImpersonationUserParams) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := sqlc.User{ID: int32(100 + len(f.users)), Name: arg.Name, SafeName: arg.SafeName, Email: arg.Email,
		PwBcrypt: arg.PwBcrypt, Privileges: arg.Privileges, Country: arg.Country, BanchoUserID: arg.BanchoUserID}
	f.users[u.ID] = u
	return u, nil
}

func (f *fakeQuerier) UpdateImpersonationUser(_ context.Context, arg sqlc.UpdateImpersonationUserParams) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[arg.ID]
	u.Name, u.Country, u.BanchoUserID = arg.Name, arg.Country, arg.BanchoUserID
	f.users[arg.ID] = u
	return u, nil
}

func (f *fakeQuerier) UpdateUserPassword(_ context.Context, arg sqlc.UpdateUserPasswordParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[arg.ID]
	u.PwBcrypt = arg.PwBcrypt
	f.users[arg.ID] = u
	return nil
}

func (f *fakeQuerier) CreateUserStats(_ context.Context, arg sqlc.CreateUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range arg.Modes {
		k := [2]int32{arg.UserID, int32(m)}
		if _, ok := f.stats[k]; !ok {
			f.stats[k] = sqlc.UserStat{UserID: arg.UserID, Mode: m}
		}
	}
	return nil
}

func (f *fakeQuerier) UpdateUserStats(_ context.Context, p sqlc.UpdateUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stats[[2]int32{p.UserID, int32(p.Mode)}] = sqlc.UserStat{UserID: p.UserID, Mode: p.Mode,
		TotalScore: p.TotalScore, RankedScore: p.RankedScore, Pp: p.Pp, Plays: p.Plays, Playtime: p.Playtime,
		Accuracy: p.Accuracy, MaxCombo: p.MaxCombo, TotalHits: p.TotalHits, XhCount: p.XhCount, XCount: p.XCount,
		ShCount: p.ShCount, SCount: p.SCount, ACount: p.ACount, BanchoRank: p.BanchoRank}
	return nil
}

func (f *fakeQuerier) ListUserBestScores(context.Context, sqlc.ListUserBestScoresParams) ([]sqlc.Score, error) {
	return nil, nil
}

func (f *fakeQuerier) GetBanchoUserStats(_ context.Context, arg sqlc.GetBanchoUserStatsParams) (sqlc.BanchoUserStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.bancho.stats[[2]int32{arg.UserID, int32(arg.Mode)}]; ok {
		return s, nil
	}
	return sqlc.BanchoUserStat{}, pgx.ErrNoRows
}

func (f *fakeQuerier) UpsertBanchoUserStats(_ context.Context, p sqlc.UpsertBanchoUserStatsParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bancho.stats == nil {
		f.bancho.stats = map[[2]int32]sqlc.BanchoUserStat{}
	}
	f.bancho.stats[[2]int32{p.UserID, int32(p.Mode)}] = sqlc.BanchoUserStat{UserID: p.UserID, Mode: p.Mode,
		BasePp: p.BasePp, BonusPp: p.BonusPp, BaseRank: p.BaseRank, BaseAccuracy: p.BaseAccuracy}
	return nil
}

func (f *fakeQuerier) ListBanchoBestScores(_ context.Context, arg sqlc.ListBanchoBestScoresParams) ([]sqlc.BanchoBestScore, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.BanchoBestScore
	for _, s := range f.bancho.best {
		if s.UserID == arg.UserID && s.Mode == arg.Mode {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeQuerier) DeleteBanchoBestScores(_ context.Context, arg sqlc.DeleteBanchoBestScoresParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bancho.best = slices.DeleteFunc(f.bancho.best, func(s sqlc.BanchoBestScore) bool {
		return s.UserID == arg.UserID && s.Mode == arg.Mode
	})
	return nil
}

func (f *fakeQuerier) InsertBanchoBestScore(_ context.Context, p sqlc.InsertBanchoBestScoreParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bancho.best = append(f.bancho.best, sqlc.BanchoBestScore(p))
	return nil
}

// heartzOnBancho is #5000 in osu! (15000pp) and has a separate taiko profile.
func heartzOnBancho() officialosutest.Player {
	return officialosutest.Player{
		User: officialosu.User{ID: 777, Username: "Heartz", CountryCode: "JP"},
		Stats: map[string]officialosu.UserStatistics{
			"osu":   {PP: 15000, GlobalRank: 5000, HitAccuracy: 98.5, RankedScore: 7_000_000, PlayCount: 1234},
			"taiko": {PP: 4321, GlobalRank: 8765, HitAccuracy: 97, RankedScore: 55, PlayCount: 12},
		},
		Best: map[string][]officialosu.Score{
			"osu": {
				officialosutest.Score(1, 101, strings.Repeat("a", 32), 500, 10_000_000, 0.99),
				officialosutest.Score(2, 102, strings.Repeat("b", 32), 400, 9_000_000, 0.98),
			},
			"taiko": {officialosutest.Score(3, 103, strings.Repeat("c", 32), 300, 1_000_000, 0.97)},
		},
	}
}

func newImpersonationHarness(t *testing.T) (*harness, *officialosutest.Server) {
	t.Helper()
	h := newHarness(t)
	fake := officialosutest.New(t, heartzOnBancho())
	h.srv.official = fake.Client()
	return h, fake
}

type fullStats struct {
	UserID   int32
	Mode     uint8
	Ranked   int64
	Accuracy float32
	Plays    int32
	Rank     int32
	PP       uint16
}

func readFullStats(t *testing.T, f protocol.Frame) fullStats {
	t.Helper()
	r := protocol.NewReader(f.Payload)
	var v fullStats
	v.UserID = r.I32()
	r.U8()
	_, _ = r.String(), r.String()
	r.I32()
	v.Mode = r.U8()
	r.I32()
	v.Ranked, v.Accuracy, v.Plays = r.I64(), r.F32(), r.I32()
	r.I64()
	v.Rank, v.PP = r.I32(), r.U16()
	if r.Err() != nil {
		t.Fatalf("stats payload: %v", r.Err())
	}
	return v
}

func readPresence(t *testing.T, f protocol.Frame) (id int32, name string, rank int32) {
	t.Helper()
	r := protocol.NewReader(f.Payload)
	id, name = r.I32(), r.String()
	r.U8()
	r.U8()
	r.U8()
	r.F32()
	r.F32()
	rank = r.I32()
	if r.Err() != nil {
		t.Fatalf("presence payload: %v", r.Err())
	}
	return id, name, rank
}

func (h *harness) userBySafeName(safe string) sqlc.User {
	h.t.Helper()
	u, err := h.q.GetUserBySafeName(context.Background(), safe)
	if err != nil {
		h.t.Fatalf("user %s: %v", safe, err)
	}
	return u
}

func TestImpersonationLogin(t *testing.T) {
	h, fake := newImpersonationHarness(t)
	token, fs := h.login("bancho_Heartz", nil)
	if _, err := uuid.Parse(token); err != nil {
		t.Fatalf("token = %q, packets %v", token, ids(fs))
	}

	u := h.userBySafeName("bancho_heartz")
	privs := auth.Privileges(u.Privileges)
	if u.Name != "Heartz" || u.Country != "JP" || u.BanchoUserID == nil || *u.BanchoUserID != 777 ||
		!privs.Has(auth.PrivUnrestricted|auth.PrivVerified|auth.PrivSupporter) {
		t.Fatalf("user = %+v", u)
	}
	if uid := protocol.NewReader(find(fs, protocol.ServerUserID)[0].Payload).I32(); uid != u.ID {
		t.Fatalf("USER_ID = %d, want %d", uid, u.ID)
	}
	id, name, rank := readPresence(t, find(fs, protocol.ServerUserPresence)[0])
	if id != u.ID || name != "Heartz" || rank != 5000 {
		t.Fatalf("presence = %d %q #%d", id, name, rank)
	}
	st := readFullStats(t, find(fs, protocol.ServerUserStats)[0])
	if st.PP != 15000 || st.Rank != 5000 || st.Ranked != 7_000_000 || st.Plays != 1234 ||
		math.Abs(float64(st.Accuracy)-0.985) > 1e-6 {
		t.Fatalf("stats = %+v", st)
	}
	if n := len(h.q.bancho.best); n != 2 {
		t.Fatalf("synced %d best scores", n)
	}
	if fake.CountRequests("/scores/best") != 1 || fake.CountRequests("/users/Heartz/osu") != 1 {
		t.Fatalf("requests = %v", fake.Requests())
	}
	if w := fake.Writes(); len(w) != 0 {
		t.Fatalf("wrote to osu.ppy.sh: %v", w)
	}
}

func TestImpersonationRelogin(t *testing.T) {
	h, _ := newImpersonationHarness(t)
	h.mustLogin("bancho_heartz")

	// A second client is refused while the first is polling, and its
	// password does not replace the first one's.
	rec := h.do(http.MethodPost, "/", loginBody("Bancho_Heartz", "other password", testClientInfo), nil)
	if rec.Header().Get("cho-token") != "user-already-logged-in" {
		t.Fatalf("second login token = %q", rec.Header().Get("cho-token"))
	}
	u := h.userBySafeName("bancho_heartz")
	if !auth.VerifyPasswordMD5(auth.MD5Hex(testPassword), u.PwBcrypt) {
		t.Fatal("password changed by a refused login")
	}

	// Once that client stops polling, any password logs in again and becomes the account's
	// password for the osu.* endpoints, on the same account.
	h.clock.advance(reloginGrace)
	rec = h.do(http.MethodPost, "/", loginBody("Bancho_Heartz", "other password", testClientInfo), nil)
	if _, err := uuid.Parse(rec.Header().Get("cho-token")); err != nil {
		t.Fatalf("relogin token = %q", rec.Header().Get("cho-token"))
	}
	u2 := h.userBySafeName("bancho_heartz")
	if u2.ID != u.ID || !auth.VerifyPasswordMD5(auth.MD5Hex("other password"), u2.PwBcrypt) {
		t.Fatalf("relogin user = %+v", u2)
	}
}

func TestImpersonationLazySyncOnModeSwitch(t *testing.T) {
	h, fake := newImpersonationHarness(t)
	token := h.mustLogin("bancho_Heartz")
	if fake.CountRequests("/777/taiko") != 0 {
		t.Fatal("taiko synced before the player switched to it")
	}

	got := find(h.poll(token, changeAction(0, 1)), protocol.ServerUserStats)
	if len(got) != 1 {
		t.Fatal("no stats after switching to taiko")
	}
	if st := readFullStats(t, got[0]); st.Mode != 1 || st.PP != 4321 || st.Rank != 8765 || st.Ranked != 55 {
		t.Fatalf("taiko stats = %+v", st)
	}
	if fake.CountRequests("/users/777/taiko?key=id") != 1 || fake.CountRequests("mode=taiko") != 1 {
		t.Fatalf("requests = %v", fake.Requests())
	}

	// Switching back and forth reuses the synced rows.
	h.poll(token, changeAction(0, 0))
	got = find(h.poll(token, changeAction(0, 1)), protocol.ServerUserStats)
	if st := readFullStats(t, got[0]); st.PP != 4321 || st.Rank != 8765 {
		t.Fatalf("taiko stats again = %+v", st)
	}
	if fake.CountRequests("taiko") != 2 {
		t.Fatalf("taiko re-synced: %v", fake.Requests())
	}

	// Relax has no Bancho counterpart: local stats and local rank.
	got = find(h.poll(token, changeAction(uint32(modRelax), 0)), protocol.ServerUserStats)
	if st := readFullStats(t, got[0]); st.PP != 0 || st.Rank != 0 {
		t.Fatalf("relax stats = %+v", st)
	}
	if w := fake.Writes(); len(w) != 0 {
		t.Fatalf("wrote to osu.ppy.sh: %v", w)
	}
}

func TestImpersonationLoginRejected(t *testing.T) {
	cases := []struct {
		name, user, token, notice string
		configured                bool
	}{
		{"unknown bancho user", "bancho_nobody", "bancho-user-not-found", "Bancho user not found: nobody", true},
		{"api not configured", "bancho_Heartz", "impersonation-unavailable", "OSU_API_CLIENT_ID", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, fake := newImpersonationHarness(t)
			if !tc.configured {
				h.srv.official = nil
			}
			rec := h.do(http.MethodPost, "/", loginBody(tc.user, testPassword, testClientInfo), nil)
			if rec.Header().Get("cho-token") != tc.token {
				t.Fatalf("token = %q", rec.Header().Get("cho-token"))
			}
			fs := frames(t, rec.Body.Bytes())
			if !slices.Equal(ids(fs), []uint16{protocol.ServerUserID, protocol.ServerNotification}) {
				t.Fatalf("packets = %v", ids(fs))
			}
			if uid := protocol.NewReader(fs[0].Payload).I32(); uid != -1 {
				t.Fatalf("user id = %d", uid)
			}
			if msg := protocol.NewReader(fs[1].Payload).String(); !strings.Contains(msg, tc.notice) {
				t.Fatalf("notification = %q", msg)
			}
			if _, err := h.q.GetUserBySafeName(context.Background(), auth.SafeName(tc.user)); err == nil {
				t.Fatal("rejected login created an account")
			}
			if w := fake.Writes(); len(w) != 0 {
				t.Fatalf("wrote to osu.ppy.sh: %v", w)
			}
		})
	}
}

func TestImpersonationNameOwnedByRegularAccount(t *testing.T) {
	h, _ := newImpersonationHarness(t)
	h.q.addUser(9, "bancho_Heartz", auth.PrivUnrestricted, "JP")
	rec := h.do(http.MethodPost, "/", loginBody("bancho_Heartz", testPassword, testClientInfo), nil)
	if rec.Header().Get("cho-token") != "incorrect-credentials" {
		t.Fatalf("token = %q", rec.Header().Get("cho-token"))
	}
}
