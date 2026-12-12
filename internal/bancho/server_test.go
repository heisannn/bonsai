package bancho

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

const testPassword = "hunter22"

var testHash = sync.OnceValue(func() string {
	h, err := auth.HashPasswordPlain(testPassword)
	if err != nil {
		panic(err)
	}
	return h
})

// fakeQuerier implements the queries bancho uses; anything else panics via
// the nil embedded interface.
type fakeQuerier struct {
	sqlc.Querier

	mu       sync.Mutex
	users    map[int32]sqlc.User
	stats    map[[2]int32]sqlc.UserStat // by (user, mode)
	friends  map[int32][]int32
	dms      []sqlc.DirectMessage
	sessions map[uuid.UUID]sqlc.BanchoSession
	touched  int

	modeUpdates []sqlc.UpdateSessionModeParams

	bancho banchoTables // impersonation tables; see impersonation_test.go
}

func newFakeQuerier() *fakeQuerier {
	return &fakeQuerier{
		users:    map[int32]sqlc.User{},
		stats:    map[[2]int32]sqlc.UserStat{},
		friends:  map[int32][]int32{},
		sessions: map[uuid.UUID]sqlc.BanchoSession{},
	}
}

func (f *fakeQuerier) addUser(id int32, name string, privs auth.Privileges, country string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[id] = sqlc.User{ID: id, Name: name, SafeName: auth.SafeName(name), PwBcrypt: testHash(), Privileges: int32(privs), Country: country}
}

func (f *fakeQuerier) ListChannels(context.Context) ([]sqlc.Channel, error) {
	return []sqlc.Channel{
		{Name: "#announce", Topic: "News", AutoJoin: true, ReadPriv: 1, WritePriv: 16},
		{Name: "#lobby", Topic: "Lobby", AutoJoin: false, ReadPriv: 1, WritePriv: 1},
		{Name: "#osu", Topic: "General", AutoJoin: true, ReadPriv: 1, WritePriv: 1},
	}, nil
}

func (f *fakeQuerier) GetUserBySafeName(_ context.Context, safe string) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if u.SafeName == safe {
			return u, nil
		}
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (f *fakeQuerier) GetUserByID(_ context.Context, id int32) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.users[id]; ok {
		return u, nil
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (f *fakeQuerier) UpdateUserCountry(_ context.Context, arg sqlc.UpdateUserCountryParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[arg.ID]
	u.Country = arg.Country
	f.users[arg.ID] = u
	return nil
}

func (f *fakeQuerier) UpdateUserPrivileges(_ context.Context, arg sqlc.UpdateUserPrivilegesParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[arg.ID]
	u.Privileges = arg.Privileges
	f.users[arg.ID] = u
	return nil
}

func (f *fakeQuerier) DeleteSessionsByUser(_ context.Context, userID int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for t, s := range f.sessions {
		if s.UserID == userID {
			delete(f.sessions, t)
		}
	}
	return nil
}

func (f *fakeQuerier) CreateSession(_ context.Context, arg sqlc.CreateSessionParams) (sqlc.BanchoSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := sqlc.BanchoSession{Token: arg.Token, UserID: arg.UserID, ClientVersion: arg.ClientVersion, ClientHash: arg.ClientHash,
		Country: arg.Country, Latitude: arg.Latitude, Longitude: arg.Longitude}
	f.sessions[arg.Token] = s
	return s, nil
}

func (f *fakeQuerier) DeleteSession(_ context.Context, token uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, token)
	return nil
}

func (f *fakeQuerier) TouchSession(_ context.Context, token uuid.UUID) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.touched++
	if _, ok := f.sessions[token]; !ok {
		return 0, nil
	}
	return 1, nil
}

func (f *fakeQuerier) UpdateSessionMode(_ context.Context, arg sqlc.UpdateSessionModeParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modeUpdates = append(f.modeUpdates, arg)
	if s, ok := f.sessions[arg.Token]; ok {
		s.Mode = arg.Mode
		f.sessions[arg.Token] = s
	}
	return nil
}

func (f *fakeQuerier) setPrivileges(id int32, privs auth.Privileges) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[id]
	u.Privileges = int32(privs)
	f.users[id] = u
}

func (f *fakeQuerier) GetUserStats(_ context.Context, arg sqlc.GetUserStatsParams) (sqlc.UserStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stats[[2]int32{arg.UserID, int32(arg.Mode)}]; ok {
		return s, nil
	}
	return sqlc.UserStat{}, pgx.ErrNoRows
}

func (f *fakeQuerier) GetGlobalRank(_ context.Context, arg sqlc.GetGlobalRankParams) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.stats[[2]int32{arg.UserID, int32(arg.Mode)}]; ok && s.Pp > 0 {
		return 1, nil
	}
	return 0, nil
}

func (f *fakeQuerier) ListFriendIDs(_ context.Context, userID int32) ([]int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.friends[userID]), nil
}

func (f *fakeQuerier) AddFriend(_ context.Context, arg sqlc.AddFriendParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Contains(f.friends[arg.UserID], arg.FriendID) {
		f.friends[arg.UserID] = append(f.friends[arg.UserID], arg.FriendID)
	}
	return nil
}

func (f *fakeQuerier) RemoveFriend(_ context.Context, arg sqlc.RemoveFriendParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.friends[arg.UserID] = slices.DeleteFunc(f.friends[arg.UserID], func(id int32) bool { return id == arg.FriendID })
	return nil
}

func (f *fakeQuerier) CreateDirectMessage(_ context.Context, arg sqlc.CreateDirectMessageParams) (sqlc.DirectMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := sqlc.DirectMessage{ID: int64(len(f.dms) + 1), FromID: arg.FromID, ToID: arg.ToID, Msg: arg.Msg,
		CreatedAt: time.Date(2024, 1, 1, 12, 34, 0, 0, time.UTC)}
	f.dms = append(f.dms, m)
	return m, nil
}

func (f *fakeQuerier) ListUnreadDirectMessages(_ context.Context, toID int32) ([]sqlc.ListUnreadDirectMessagesRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.ListUnreadDirectMessagesRow
	for _, m := range f.dms {
		if m.ToID == toID && !m.Read {
			out = append(out, sqlc.ListUnreadDirectMessagesRow{DirectMessage: m, FromName: f.users[m.FromID].Name})
		}
	}
	return out, nil
}

func (f *fakeQuerier) MarkAllDirectMessagesRead(_ context.Context, toID int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.dms {
		if f.dms[i].ToID == toID {
			f.dms[i].Read = true
		}
	}
	return nil
}

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type harness struct {
	t     *testing.T
	q     *fakeQuerier
	srv   *Server
	e     *echo.Echo
	clock *testClock
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	q := newFakeQuerier()
	q.addUser(3, "Alice", auth.PrivUnrestricted|auth.PrivVerified, "JP")
	q.addUser(4, "Bob Smith", auth.PrivUnrestricted|auth.PrivVerified, "US")
	q.addUser(5, "Restricted", auth.PrivVerified, "XX")
	q.addUser(7, "Referee", auth.PrivUnrestricted|auth.PrivVerified|auth.PrivSupporter, "KR")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := NewServer(q, config.Config{Domain: "example.test", WelcomeMessage: "hi!", MenuIconURL: "https://i", MenuIconOnclickURL: "https://o"}, logger, nil)
	clock := &testClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	srv.now = clock.now
	if err := srv.LoadChannels(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	Register(e, srv)
	return &harness{t: t, q: q, srv: srv, e: e, clock: clock}
}

func (h *harness) do(method, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("User-Agent", "osu!")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.e.ServeHTTP(rec, req)
	return rec
}

const testClientInfo = "b20231030|9|0|0a1b:00-15-5D-01-02-03.:1f2e:9a8b:aa11:|0"

func loginBody(name, password, clientInfo string) []byte {
	return []byte(name + "\n" + auth.MD5Hex(password) + "\n" + clientInfo + "\n")
}

func (h *harness) login(name string, headers map[string]string) (string, []protocol.Frame) {
	h.t.Helper()
	rec := h.do(http.MethodPost, "/", loginBody(name, testPassword, testClientInfo), headers)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("login status %d: %s", rec.Code, rec.Body)
	}
	return rec.Header().Get("cho-token"), frames(h.t, rec.Body.Bytes())
}

func (h *harness) mustLogin(name string) string {
	h.t.Helper()
	token, _ := h.login(name, nil)
	if _, err := uuid.Parse(token); err != nil {
		h.t.Fatalf("login %s: cho-token %q", name, token)
	}
	return token
}

func (h *harness) poll(token string, pkts ...[]byte) []protocol.Frame {
	h.t.Helper()
	rec := h.do(http.MethodPost, "/", bytes.Join(pkts, nil), map[string]string{"osu-token": token})
	if rec.Code != http.StatusOK {
		h.t.Fatalf("poll status %d: %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("cho-token") != "" {
		h.t.Fatal("poll response must not carry cho-token")
	}
	return frames(h.t, rec.Body.Bytes())
}

func frames(t *testing.T, b []byte) []protocol.Frame {
	t.Helper()
	fs, err := protocol.ReadFrames(b)
	if err != nil {
		t.Fatalf("response frames: %v", err)
	}
	return fs
}

func ids(fs []protocol.Frame) []uint16 {
	out := make([]uint16, len(fs))
	for i, f := range fs {
		out[i] = f.ID
	}
	return out
}

func find(fs []protocol.Frame, id uint16) []protocol.Frame {
	var out []protocol.Frame
	for _, f := range fs {
		if f.ID == id {
			out = append(out, f)
		}
	}
	return out
}

func messages(fs []protocol.Frame) []protocol.Message {
	var out []protocol.Message
	for _, f := range find(fs, protocol.ServerSendMessage) {
		out = append(out, protocol.ReadMessage(protocol.NewReader(f.Payload)))
	}
	return out
}

func clientPacket(id uint16, w *protocol.Writer) []byte {
	if w == nil {
		return protocol.Packet(id, nil)
	}
	return protocol.Packet(id, w.Bytes())
}

func msgPayload(text, recipient string) *protocol.Writer {
	return new(protocol.Writer).String("").String(text).String(recipient).I32(0)
}

func TestPostBanchoRejectsWrongUserAgent(t *testing.T) {
	h := newHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("x"))
	req.Header.Set("User-Agent", "Mozilla/5.0")
	rec := httptest.NewRecorder()
	h.e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Detail []struct {
			Loc  []any  `json:"loc"`
			Type string `json:"type"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Detail) != 1 || body.Detail[0].Loc[0] != "header" || body.Detail[0].Loc[1] != "User-Agent" {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestLoginFailures(t *testing.T) {
	restart := []uint16{protocol.ServerUserID, protocol.ServerNotification}
	cases := []struct {
		name, body, token string
		want              []uint16
	}{
		{"unknown user", string(loginBody("nobody", testPassword, testClientInfo)), "incorrect-credentials", []uint16{protocol.ServerNotification, protocol.ServerUserID}},
		{"wrong password", string(loginBody("alice", "nope", testClientInfo)), "incorrect-credentials", []uint16{protocol.ServerNotification, protocol.ServerUserID}},
		{"two lines", "alice\nabc\n", "invalid-request", restart},
		{"bad version", string(loginBody("alice", testPassword, "2023|9|0|a:b.:c:d:e:|0")), "invalid-request", restart},
		{"bad offset", string(loginBody("alice", testPassword, "b20231030|x|0|a:b.:c:d:e:|0")), "invalid-request", restart},
		{"adapters without dot", string(loginBody("alice", testPassword, "b20231030|9|0|a:b:c:d:e:|0")), "invalid-adapters", restart},
		{"empty adapters", string(loginBody("alice", testPassword, "b20231030|9|0|a:.:c:d:e:|0")), "empty-adapters", restart},
		{"tourney without supporter", string(loginBody("alice", testPassword, "b20231030tourney|9|0|a:b.:c:d:e:|0")), "no", []uint16{protocol.ServerUserID}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			rec := h.do(http.MethodPost, "/", []byte(c.body), nil)
			if rec.Code != http.StatusOK || rec.Header().Get("cho-token") != c.token {
				t.Fatalf("status=%d token=%q", rec.Code, rec.Header().Get("cho-token"))
			}
			if rec.Header().Get("process-time") == "" {
				t.Fatal("missing process-time")
			}
			fs := frames(t, rec.Body.Bytes())
			if !slices.Equal(ids(fs), c.want) {
				t.Fatalf("packets = %v, want %v", ids(fs), c.want)
			}
			uid := protocol.NewReader(find(fs, protocol.ServerUserID)[0].Payload).I32()
			if uid != -1 {
				t.Fatalf("user id = %d", uid)
			}
		})
	}
}

func TestLoginWineAdapters(t *testing.T) {
	h := newHarness(t)
	rec := h.do(http.MethodPost, "/", loginBody("alice", testPassword, "b20231030.2cuttingedge|9|0|a:runningunderwine:c:d:e:|0"), nil)
	if _, err := uuid.Parse(rec.Header().Get("cho-token")); err != nil {
		t.Fatalf("token = %q", rec.Header().Get("cho-token"))
	}
}

func TestLoginSuccessSequence(t *testing.T) {
	h := newHarness(t)
	h.q.stats[[2]int32{3, 0}] = sqlc.UserStat{UserID: 3, Mode: 0, RankedScore: 100, TotalScore: 200, Pp: 70000, Plays: 5, Accuracy: 98.5}
	token, fs := h.login("alice", nil)
	if _, err := uuid.Parse(token); err != nil {
		t.Fatalf("token = %q", token)
	}
	want := []uint16{
		protocol.ServerProtocolVersion, protocol.ServerUserID, protocol.ServerPrivileges, protocol.ServerNotification,
		protocol.ServerChannelInfo, protocol.ServerChannelInfo, protocol.ServerChannelInfoEnd, protocol.ServerMainMenuIcon,
		protocol.ServerFriendsList, protocol.ServerSilenceEnd, protocol.ServerUserPresence, protocol.ServerUserStats,
		protocol.ServerUserPresence, protocol.ServerUserStats,
	}
	if !slices.Equal(ids(fs), want) {
		t.Fatalf("packets = %v\nwant      %v", ids(fs), want)
	}
	if v := protocol.NewReader(fs[0].Payload).I32(); v != 19 {
		t.Fatalf("protocol version = %d", v)
	}
	if v := protocol.NewReader(fs[1].Payload).I32(); v != 3 {
		t.Fatalf("user id = %d", v)
	}
	if v := protocol.NewReader(fs[2].Payload).I32(); v != auth.ClientPlayer|auth.ClientSupporter {
		t.Fatalf("privileges = %d", v)
	}
	// #lobby is not auto-joined; the rest come sorted.
	if n := protocol.NewReader(fs[4].Payload).String(); n != "#announce" {
		t.Fatalf("first channel = %q", n)
	}
	r := protocol.NewReader(fs[10].Payload)
	if r.I32() != 3 || r.String() != "Alice" || r.U8() != 9+24 || r.U8() != protocol.CountryCode("JP") {
		t.Fatal("own presence mismatch")
	}
	r = protocol.NewReader(fs[11].Payload)
	r.I32()
	r.U8()
	_ = r.String()
	_ = r.String()
	r.I32()
	r.U8()
	r.I32()
	if ranked, acc := r.I64(), r.F32(); ranked != 70000 || acc < 0.984 || acc > 0.986 {
		t.Fatalf("stats ranked=%d acc=%f", ranked, acc)
	}
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	if len(h.q.sessions) != 1 {
		t.Fatalf("sessions = %d", len(h.q.sessions))
	}
}

func TestLoginAnnouncesToOthers(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	_, fs := h.login("bob smith", nil)
	if n := len(find(fs, protocol.ServerUserPresence)); n != 3 {
		t.Fatalf("bob sees %d presences", n)
	}
	got := h.poll(alice)
	if len(find(got, protocol.ServerUserPresence)) != 1 || len(find(got, protocol.ServerUserStats)) != 1 {
		t.Fatalf("alice queue = %v", ids(got))
	}
	if uid := protocol.NewReader(find(got, protocol.ServerUserPresence)[0].Payload).I32(); uid != 4 {
		t.Fatalf("announced %d", uid)
	}
	// Queue is drained.
	if got := h.poll(alice); len(got) != 0 {
		t.Fatalf("second poll = %v", ids(got))
	}
}

func TestRestrictedLogin(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	_, fs := h.login("restricted", nil)
	if fs[len(fs)-1].ID != protocol.ServerAccountRestricted {
		t.Fatalf("packets = %v", ids(fs))
	}
	if len(find(fs, protocol.ServerChannelInfo)) != 0 {
		t.Fatal("restricted user should not see channels it cannot read")
	}
	if got := h.poll(alice); len(find(got, protocol.ServerUserPresence)) != 0 {
		t.Fatalf("restricted login leaked to others: %v", ids(got))
	}
}

func TestLoginLocationHeaders(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"cloudflare", map[string]string{"CF-IPCountry": "de", "CF-IPLatitude": "52.5", "CF-IPLongitude": "13.4"}, "DE"},
		{"x headers", map[string]string{"X-Country-Code": "GB", "X-Latitude": "51.5", "X-Longitude": "-0.1"}, "GB"},
		{"incomplete trio falls back", map[string]string{"CF-IPCountry": "DE"}, "JP"},
		{"unknown country falls back", map[string]string{"CF-IPCountry": "T1", "CF-IPLatitude": "1", "CF-IPLongitude": "1"}, "JP"},
		{"bad latitude falls back", map[string]string{"CF-IPCountry": "DE", "CF-IPLatitude": "north", "CF-IPLongitude": "1"}, "JP"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			token, _ := h.login("alice", c.headers)
			h.q.mu.Lock()
			defer h.q.mu.Unlock()
			if got := h.q.sessions[uuid.MustParse(token)].Country; got != c.want {
				t.Fatalf("country = %q, want %q", got, c.want)
			}
		})
	}
}

func TestLoginUpdatesUnknownCountry(t *testing.T) {
	h := newHarness(t)
	h.q.addUser(6, "Nomad", auth.PrivUnrestricted, "XX")
	h.login("nomad", map[string]string{"CF-IPCountry": "FR", "CF-IPLatitude": "48.8", "CF-IPLongitude": "2.3"})
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	u := h.q.users[6]
	if u.Country != "FR" || !auth.Privileges(u.Privileges).Has(auth.PrivVerified) {
		t.Fatalf("user = %+v", u)
	}
}

func TestAlreadyLoggedIn(t *testing.T) {
	h := newHarness(t)
	first := h.mustLogin("alice")
	token, fs := h.login("alice", nil)
	if token != "user-already-logged-in" || !slices.Equal(ids(fs), []uint16{protocol.ServerUserID, protocol.ServerNotification}) {
		t.Fatalf("token=%q packets=%v", token, ids(fs))
	}

	h.clock.advance(reloginGrace)
	second := h.mustLogin("alice")
	if second == first {
		t.Fatal("token reused")
	}
	if got := h.poll(first); !slices.Equal(ids(got), []uint16{protocol.ServerNotification, protocol.ServerRestart}) {
		t.Fatalf("old token poll = %v", ids(got))
	}
}

func TestPollUnknownToken(t *testing.T) {
	h := newHarness(t)
	rec := h.do(http.MethodPost, "/", nil, map[string]string{"osu-token": uuid.NewString()})
	if rec.Code != http.StatusOK || rec.Header().Get("cho-token") != "" {
		t.Fatalf("status=%d token=%q", rec.Code, rec.Header().Get("cho-token"))
	}
	want := append(protocol.Notification("Server has restarted."), protocol.Restart(0)...)
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatalf("body = % x", rec.Body.Bytes())
	}
}

func TestPollMalformedBodyDoesNotFail(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	body := append(clientPacket(protocol.PacketRequestStatusUpdate, nil), 1, 2, 3)
	got := h.poll(alice, body)
	if !slices.Equal(ids(got), []uint16{protocol.ServerUserStats}) {
		t.Fatalf("packets = %v", ids(got))
	}
	// Bad payload for a known packet is skipped; unknown packets are ignored.
	got = h.poll(alice, clientPacket(protocol.PacketChannelJoin, new(protocol.Writer).U8(0x0C)), clientPacket(200, new(protocol.Writer).I32(1)))
	if len(got) != 0 {
		t.Fatalf("packets = %v", ids(got))
	}
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	if h.q.touched != 2 {
		t.Fatalf("touched = %d", h.q.touched)
	}
}

func TestPublicChat(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.poll(alice)

	join := clientPacket(protocol.PacketChannelJoin, new(protocol.Writer).String("#osu"))
	// #osu is auto-joined at login, so an explicit join only confirms it.
	got := h.poll(alice, join)
	if !slices.Equal(ids(got), []uint16{protocol.ServerChannelJoinSucc}) {
		t.Fatalf("join = %v", ids(got))
	}
	h.poll(bob, join)
	h.poll(alice)

	got = h.poll(bob, clientPacket(protocol.PacketSendPublicMessage, msgPayload("  hello  ", "#osu")))
	if len(messages(got)) != 0 {
		t.Fatal("sender received own message")
	}
	msgs := messages(h.poll(alice))
	if len(msgs) != 1 || msgs[0] != (protocol.Message{Sender: "Bob Smith", Text: "hello", Recipient: "#osu", SenderID: 4}) {
		t.Fatalf("alice got %+v", msgs)
	}

	// #announce needs moderator to write.
	h.poll(alice, clientPacket(protocol.PacketChannelJoin, new(protocol.Writer).String("#announce")))
	h.poll(bob, clientPacket(protocol.PacketChannelJoin, new(protocol.Writer).String("#announce")))
	h.poll(alice)
	h.poll(bob, clientPacket(protocol.PacketSendPublicMessage, msgPayload("news", "#announce")))
	if msgs := messages(h.poll(alice)); len(msgs) != 0 {
		t.Fatalf("unprivileged announce delivered: %+v", msgs)
	}

	// After parting, bob no longer reaches #osu.
	got = h.poll(bob, clientPacket(protocol.PacketChannelPart, new(protocol.Writer).String("#osu")))
	if len(find(got, protocol.ServerChannelInfo)) != 1 {
		t.Fatalf("part = %v", ids(got))
	}
	h.poll(alice)
	h.poll(bob, clientPacket(protocol.PacketSendPublicMessage, msgPayload("gone", "#osu")))
	if msgs := messages(h.poll(alice)); len(msgs) != 0 {
		t.Fatalf("message after part delivered: %+v", msgs)
	}
}

func TestRestrictedPacketsAreFiltered(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	r := h.mustLogin("restricted")
	h.poll(alice)
	// SEND_PRIVATE_MESSAGE is not allowed while restricted; REQUEST_STATUS_UPDATE is.
	got := h.poll(r, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("hey", "Alice")),
		clientPacket(protocol.PacketRequestStatusUpdate, nil))
	if !slices.Equal(ids(got), []uint16{protocol.ServerUserStats}) {
		t.Fatalf("restricted poll = %v", ids(got))
	}
	if msgs := messages(h.poll(alice)); len(msgs) != 0 {
		t.Fatalf("restricted DM delivered: %+v", msgs)
	}
}

func TestPrivateMessages(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.poll(alice)

	h.poll(alice, clientPacket(protocol.PacketSetAwayMessage, msgPayload("brb", "")))
	got := h.poll(bob, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("hi alice", "Alice")))
	if msgs := messages(got); len(msgs) != 1 || msgs[0].Text != "brb" || msgs[0].Sender != "Alice" {
		t.Fatalf("away reply = %+v", msgs)
	}
	if msgs := messages(h.poll(alice)); len(msgs) != 1 || msgs[0].Text != "hi alice" || msgs[0].Recipient != "Alice" {
		t.Fatalf("alice got %+v", msgs)
	}

	// Blocking non-friends: bob is refused until alice adds him.
	h.poll(alice, clientPacket(protocol.PacketToggleBlockNonFriendDMs, new(protocol.Writer).I32(1)))
	got = h.poll(bob, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("again", "alice")))
	if len(find(got, protocol.ServerUserDMBlocked)) != 1 {
		t.Fatalf("expected DM blocked, got %v", ids(got))
	}
	h.poll(alice, clientPacket(protocol.PacketFriendAdd, new(protocol.Writer).I32(4)))
	h.poll(bob, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("friends now", "alice")))
	if msgs := messages(h.poll(alice)); len(msgs) != 1 || msgs[0].Text != "friends now" {
		t.Fatalf("alice got %+v", msgs)
	}
	h.q.mu.Lock()
	friends := slices.Clone(h.q.friends[3])
	h.q.mu.Unlock()
	if !slices.Equal(friends, []int32{4}) {
		t.Fatalf("friends = %v", friends)
	}
	h.poll(alice, clientPacket(protocol.PacketFriendRemove, new(protocol.Writer).I32(4)))
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	if len(h.q.friends[3]) != 0 {
		t.Fatalf("friends after remove = %v", h.q.friends[3])
	}
	if len(h.q.dms) != 0 {
		t.Fatalf("online DMs should not be stored: %+v", h.q.dms)
	}
}

func TestOfflineMessagesDeliveredAtLogin(t *testing.T) {
	h := newHarness(t)
	bob := h.mustLogin("bob smith")
	h.poll(bob, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("first", "Alice")),
		clientPacket(protocol.PacketSendPrivateMessage, msgPayload("second", "alice")),
		clientPacket(protocol.PacketSendPrivateMessage, msgPayload("ghost", "nobody")))

	_, fs := h.login("alice", nil)
	msgs := messages(fs)
	want := []string{"Unread messages", "[Mon Jan 01 @ 12:34PM] first", "[Mon Jan 01 @ 12:34PM] second"}
	if len(msgs) != len(want) {
		t.Fatalf("messages = %+v", msgs)
	}
	for i, m := range msgs {
		if m.Text != want[i] || m.Sender != "Bob Smith" || m.SenderID != 4 || m.Recipient != "Alice" {
			t.Fatalf("message %d = %+v", i, m)
		}
	}
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	for _, m := range h.q.dms {
		if !m.Read {
			t.Fatalf("message not marked read: %+v", m)
		}
	}
}

func TestChangeActionBroadcastsStats(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.poll(alice)
	h.q.mu.Lock()
	h.q.stats[[2]int32{4, 1}] = sqlc.UserStat{UserID: 4, Mode: 1, Pp: 500, RankedScore: 42}
	h.q.mu.Unlock()

	action := new(protocol.Writer).U8(2).String("Artist - Title").String("md5").U32(8).U8(1).I32(77)
	got := h.poll(bob, clientPacket(protocol.PacketChangeAction, action))
	if len(find(got, protocol.ServerUserStats)) != 1 {
		t.Fatalf("bob = %v", ids(got))
	}
	stats := find(h.poll(alice), protocol.ServerUserStats)
	if len(stats) != 1 {
		t.Fatal("alice did not receive stats")
	}
	r := protocol.NewReader(stats[0].Payload)
	if r.I32() != 4 || r.U8() != 2 || r.String() != "Artist - Title" || r.String() != "md5" || r.I32() != 8 || r.U8() != 1 || r.I32() != 77 || r.I64() != 42 {
		t.Fatal("stats payload mismatch")
	}
}

func TestPresenceAndStatsRequests(t *testing.T) {
	h := newHarness(t)
	alice, _ := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.mustLogin("restricted")
	h.poll(alice)

	list := new(protocol.Writer).I32List([]int32{3, 4, 5, 99})
	if got := h.poll(alice, clientPacket(protocol.PacketUserStatsRequest, list)); !slices.Equal(ids(got), []uint16{protocol.ServerUserStats}) {
		t.Fatalf("stats request = %v", ids(got))
	}
	if got := h.poll(alice, clientPacket(protocol.PacketUserPresenceRequest, list)); !slices.Equal(ids(got), []uint16{protocol.ServerUserPresence}) {
		t.Fatalf("presence request = %v", ids(got))
	}
	if got := h.poll(alice, clientPacket(protocol.PacketUserPresenceRequestAll, new(protocol.Writer).I32(0))); !slices.Equal(ids(got), []uint16{protocol.ServerUserPresence, protocol.ServerUserPresence}) {
		t.Fatalf("presence all = %v", ids(got))
	}
	if got := h.poll(alice, clientPacket(protocol.PacketPing, nil), clientPacket(protocol.PacketReceiveUpdates, new(protocol.Writer).I32(1))); len(got) != 0 {
		t.Fatalf("ping = %v", ids(got))
	}
}

func TestLogout(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.poll(alice)
	logout := clientPacket(protocol.PacketLogout, new(protocol.Writer).I32(0))

	h.poll(bob, logout) // within a second of login: ignored
	if got := h.poll(alice); len(got) != 0 {
		t.Fatalf("early logout leaked: %v", ids(got))
	}

	h.clock.advance(2 * time.Second)
	h.poll(bob, logout)
	got := h.poll(alice)
	if !slices.Equal(logouts(got), []int32{4}) || channelCount(t, got, "#osu") != 1 {
		t.Fatalf("alice = %v", ids(got))
	}
	if got := h.poll(bob); !slices.Equal(ids(got), []uint16{protocol.ServerNotification, protocol.ServerRestart}) {
		t.Fatalf("bob after logout = %v", ids(got))
	}
}

func TestSweepStale(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	h.clock.advance(time.Minute)
	bob := h.mustLogin("bob smith")
	h.srv.SweepStale(context.Background(), 30*time.Second)
	if got := h.poll(alice); find(got, protocol.ServerRestart) == nil {
		t.Fatalf("alice should be swept: %v", ids(got))
	}
	if got := h.poll(bob); !slices.Equal(logouts(got), []int32{3}) || channelCount(t, got, "#osu") != 1 {
		t.Fatalf("bob = %v", ids(got))
	}
}

func TestStatusPages(t *testing.T) {
	h := newHarness(t)
	h.mustLogin("alice")
	h.srv.hub.mu.Lock()
	h.srv.hub.matches[12] = &MatchState{ID: 12, Name: "a <game>", InProgress: true, MapName: "A - B [C]", HostID: 3, HostName: "Alice"}
	h.srv.hub.matches[3] = &MatchState{ID: 3, Name: "other", MapName: "X - Y [Z]", HostID: 4, HostName: "Bob"}
	h.srv.hub.mu.Unlock()

	cases := []struct {
		path string
		want []string
	}{
		{"/", []string{"\n<!DOCTYPE html>", "1 online players", "2 matches", "packets handled (16)", "CHANGE_ACTION (0)\n", "TOGGLE_BLOCK_NON_FRIEND_DMS (99)\n", "</body>\n</html>"}},
		{"/online", []string{`<a href="/">back</a>` + "\nusers:\n(3): alice\nbots:\n</body>\n</html>"}},
		{"/matches", []string{"matches:\nidle    ( 3): other\n-- beatmap: X - Y [Z]\n-- host   : <4> Bob\nongoing (12): a &lt;game&gt;\n"}},
	}
	for _, c := range cases {
		rec := h.do(http.MethodGet, c.path, nil, nil)
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || rec.Header().Get("process-time") == "" {
			t.Fatalf("%s: status=%d headers=%v", c.path, rec.Code, rec.Header())
		}
		for _, w := range c.want {
			if !strings.Contains(rec.Body.String(), w) {
				t.Errorf("%s: missing %q in\n%s", c.path, w, rec.Body)
			}
		}
	}
}

func TestConcurrentPolls(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	join := clientPacket(protocol.PacketChannelJoin, new(protocol.Writer).String("#osu"))
	h.poll(alice, join)
	h.poll(bob, join)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			tok := alice
			if i%2 == 0 {
				tok = bob
			}
			h.poll(tok, clientPacket(protocol.PacketSendPublicMessage, msgPayload("spam", "#osu")),
				clientPacket(protocol.PacketUserPresenceRequestAll, nil))
		})
		wg.Go(func() { h.do(http.MethodGet, "/online", nil, nil) })
	}
	wg.Wait()
}

func TestSweeperStopsOnShutdown(t *testing.T) {
	q := newFakeQuerier()
	s := NewServer(q, config.Default(), slog.New(slog.DiscardHandler), nil)
	q.addUser(1, "idle", auth.PrivUnrestricted, "JP")
	tok := uuid.New()
	p := &PlayerSession{Token: tok, UserID: 1, LastSeen: time.Now().Add(-time.Hour)}
	s.hub.mu.Lock()
	s.hub.addLocked(p)
	s.hub.mu.Unlock()

	s.StartSweeper(time.Millisecond, time.Minute)
	s.StartSweeper(time.Millisecond, time.Minute)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.hub.mu.Lock()
		_, live := s.hub.byToken[tok]
		s.hub.mu.Unlock()
		if !live {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sweeper never removed the idle session")
		}
		time.Sleep(time.Millisecond)
	}

	done := make(chan struct{})
	go func() {
		s.Shutdown()
		s.Shutdown()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not return")
	}
}

type statsView struct {
	UserID int32
	Mods   int32
	Mode   uint8
	Ranked int64
	PP     uint16
}

func readStats(t *testing.T, f protocol.Frame) statsView {
	t.Helper()
	r := protocol.NewReader(f.Payload)
	var v statsView
	v.UserID = r.I32()
	r.U8()
	_ = r.String()
	_ = r.String()
	v.Mods = r.I32()
	v.Mode = r.U8()
	r.I32()
	v.Ranked = r.I64()
	r.F32()
	r.I32()
	r.I64()
	r.I32()
	v.PP = r.U16()
	if r.Err() != nil {
		t.Fatalf("stats payload: %v", r.Err())
	}
	return v
}

func channelCount(t *testing.T, fs []protocol.Frame, name string) int {
	t.Helper()
	for _, f := range find(fs, protocol.ServerChannelInfo) {
		r := protocol.NewReader(f.Payload)
		if r.String() == name {
			_ = r.String()
			return int(r.U16())
		}
	}
	t.Fatalf("no CHANNEL_INFO for %s in %v", name, ids(fs))
	return 0
}

func logouts(fs []protocol.Frame) []int32 {
	var out []int32
	for _, f := range find(fs, protocol.ServerUserLogout) {
		out = append(out, protocol.NewReader(f.Payload).I32())
	}
	return out
}

// Finding 1: stats changed by score submission are picked up on request.
func TestRequestStatusUpdateReloadsStats(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	h.q.mu.Lock()
	h.q.stats[[2]int32{3, 0}] = sqlc.UserStat{UserID: 3, Mode: 0, RankedScore: 5, Pp: 321}
	h.q.mu.Unlock()
	got := find(h.poll(alice, clientPacket(protocol.PacketRequestStatusUpdate, nil)), protocol.ServerUserStats)
	if len(got) != 1 {
		t.Fatalf("stats packets = %d", len(got))
	}
	if v := readStats(t, got[0]); v.PP != 321 || v.Ranked != 5 {
		t.Fatalf("stats = %+v", v)
	}
}

// Finding 1: a restriction written by the osu! service applies on the next poll.
func TestPollAppliesExternalRestriction(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.poll(alice)
	h.poll(bob)

	h.q.setPrivileges(3, auth.PrivVerified)
	got := h.poll(alice, clientPacket(protocol.PacketSendPublicMessage, msgPayload("cheater", "#osu")))
	if len(find(got, protocol.ServerAccountRestricted)) != 1 {
		t.Fatalf("alice = %v", ids(got))
	}
	if len(find(got, protocol.ServerChannelKick)) != 2 {
		t.Fatalf("alice should be kicked from #announce and #osu: %v", ids(got))
	}
	bobSees := h.poll(bob)
	if msgs := messages(bobSees); len(msgs) != 0 {
		t.Fatalf("restricted message delivered: %+v", msgs)
	}
	if !slices.Equal(logouts(bobSees), []int32{3}) {
		t.Fatalf("bob = %v", ids(bobSees))
	}
	if n := channelCount(t, bobSees, "#osu"); n != 1 {
		t.Fatalf("#osu count = %d", n)
	}
	// Restriction is announced once.
	if got := h.poll(alice); len(find(got, protocol.ServerAccountRestricted)) != 0 {
		t.Fatalf("second poll = %v", ids(got))
	}
}

// Finding 1: a session row deleted by the osu! service ends the Bancho session.
func TestPollRevokedSession(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.poll(bob)

	h.q.mu.Lock()
	delete(h.q.sessions, uuid.MustParse(alice))
	h.q.mu.Unlock()
	restart := []uint16{protocol.ServerNotification, protocol.ServerRestart}
	if got := h.poll(alice, clientPacket(protocol.PacketSendPublicMessage, msgPayload("hi", "#osu"))); !slices.Equal(ids(got), restart) {
		t.Fatalf("alice = %v", ids(got))
	}
	bobSees := h.poll(bob)
	if len(messages(bobSees)) != 0 || !slices.Equal(logouts(bobSees), []int32{3}) {
		t.Fatalf("bob = %v", ids(bobSees))
	}
	if got := h.poll(alice); !slices.Equal(ids(got), restart) {
		t.Fatalf("alice again = %v", ids(got))
	}
}

// Finding 2: auto-join channels count the player and accept chat without CHANNEL_JOIN.
func TestAutoJoinChannels(t *testing.T) {
	h := newHarness(t)
	alice, fs := h.login("alice", nil)
	if n := channelCount(t, fs, "#osu"); n != 1 {
		t.Fatalf("alice sees #osu count %d", n)
	}
	bob, fs := h.login("bob smith", nil)
	if n := channelCount(t, fs, "#osu"); n != 2 {
		t.Fatalf("bob sees #osu count %d", n)
	}
	if n := channelCount(t, h.poll(alice), "#osu"); n != 2 {
		t.Fatalf("alice update #osu count %d", n)
	}
	h.poll(bob, clientPacket(protocol.PacketSendPublicMessage, msgPayload("hello", "#osu")))
	if msgs := messages(h.poll(alice)); len(msgs) != 1 || msgs[0].Text != "hello" || msgs[0].Recipient != "#osu" {
		t.Fatalf("alice got %+v", msgs)
	}
}

func TestStatsMode(t *testing.T) {
	cases := []struct {
		mode uint8
		mods int32
		want uint8
	}{
		{0, 0, 0}, {1, 64, 1}, {0, 128, 4}, {2, 128, 6}, {3, 128, 3},
		{0, 8192, 8}, {1, 8192, 1}, {0, 128 | 8192, 4},
	}
	for _, c := range cases {
		if got := statsMode(c.mode, c.mods); got != c.want {
			t.Errorf("statsMode(%d, %d) = %d, want %d", c.mode, c.mods, got, c.want)
		}
	}
}

func changeAction(mods uint32, mode uint8) []byte {
	return clientPacket(protocol.PacketChangeAction, new(protocol.Writer).U8(0).String("").String("").U32(mods).U8(mode).I32(0))
}

// Finding 5: toggling relax without changing the vanilla mode switches to RX stats.
func TestChangeActionRelaxStats(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	h.q.mu.Lock()
	h.q.stats[[2]int32{3, 4}] = sqlc.UserStat{UserID: 3, Mode: 4, RankedScore: 9, Pp: 900}
	h.q.mu.Unlock()

	got := find(h.poll(alice, changeAction(128, 0)), protocol.ServerUserStats)
	if len(got) != 1 {
		t.Fatal("no stats")
	}
	if v := readStats(t, got[0]); v.PP != 900 || v.Mode != 0 || v.Mods != 128 {
		t.Fatalf("relax stats = %+v", v)
	}
	got = find(h.poll(alice, changeAction(0, 0)), protocol.ServerUserStats)
	if v := readStats(t, got[0]); v.PP != 0 {
		t.Fatalf("vanilla stats = %+v", v)
	}
}

// Finding 12: the session's vanilla mode is persisted for the osu! service.
func TestChangeActionPersistsSessionMode(t *testing.T) {
	h := newHarness(t)
	alice := h.mustLogin("alice")
	tok := uuid.MustParse(alice)
	h.poll(alice, changeAction(128, 0)) // relax only: vanilla mode unchanged
	h.poll(alice, changeAction(0, 3))
	h.poll(alice, changeAction(64, 3))
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	want := []sqlc.UpdateSessionModeParams{{Token: tok, Mode: 3}}
	if !slices.Equal(h.q.modeUpdates, want) {
		t.Fatalf("mode updates = %+v", h.q.modeUpdates)
	}
	if m := h.q.sessions[tok].Mode; m != 3 {
		t.Fatalf("session mode = %d", m)
	}
}

// Finding 9: header problems get Bancho's answers instead of a binder 400.
func TestPostBanchoHeaders(t *testing.T) {
	h := newHarness(t)
	rec := h.do(http.MethodPost, "/", nil, map[string]string{"osu-token": "not-a-uuid"})
	if rec.Code != http.StatusOK || rec.Header().Get("cho-token") != "" || rec.Header().Get("process-time") == "" {
		t.Fatalf("status=%d headers=%v", rec.Code, rec.Header())
	}
	if !bytes.Equal(rec.Body.Bytes(), restartPackets()) {
		t.Fatalf("body = % x", rec.Body.Bytes())
	}

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("x"))
	req.Header.Del("User-Agent")
	rec = httptest.NewRecorder()
	h.e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || rec.Header().Get("process-time") == "" {
		t.Fatalf("missing UA: status=%d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"User-Agent"`) {
		t.Fatalf("missing UA body = %s", rec.Body)
	}
}

const tourneyClientInfo = "b20231030tourney|9|0|0a1b:00-15-5D-01-02-03.:1f2e:9a8b:aa11:|0"

func (h *harness) tourneyLogin(name string) string {
	h.t.Helper()
	rec := h.do(http.MethodPost, "/", loginBody(name, testPassword, tourneyClientInfo), nil)
	token := rec.Header().Get("cho-token")
	if _, err := uuid.Parse(token); err != nil {
		h.t.Fatalf("tourney login %s: cho-token %q", name, token)
	}
	return token
}

// Finding 13: tourney clients hold concurrent sessions for one user.
func TestTourneyConcurrentLogins(t *testing.T) {
	h := newHarness(t)
	bob := h.mustLogin("bob smith")
	t1 := h.tourneyLogin("referee")
	t2 := h.tourneyLogin("referee")
	normal := h.mustLogin("referee") // a normal client may sit beside tourney ones
	if t1 == t2 || t1 == normal {
		t.Fatal("tokens reused")
	}
	h.q.mu.Lock()
	if len(h.q.sessions) != 4 {
		t.Fatalf("db sessions = %d", len(h.q.sessions))
	}
	h.q.mu.Unlock()

	// Bob sees each logged-in player once in the online list.
	rec := h.do(http.MethodGet, "/online", nil, nil)
	if c := strings.Count(rec.Body.String(), "(7): referee"); c != 1 {
		t.Fatalf("/online lists referee %d times:\n%s", c, rec.Body)
	}
	_, fs := h.login("alice", nil)
	if n := len(find(fs, protocol.ServerUserPresence)); n != 4 {
		t.Fatalf("alice sees %d presences", n)
	}
	h.poll(t1)
	h.poll(t2)
	h.poll(normal)
	h.poll(bob)

	// DMs and channel messages reach every session; polls drain independently.
	h.poll(bob, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("gl", "Referee")),
		clientPacket(protocol.PacketSendPublicMessage, msgPayload("hi all", "#osu")))
	for _, tok := range []string{t1, t2, normal} {
		if msgs := messages(h.poll(tok)); len(msgs) != 2 {
			t.Fatalf("session %s got %+v", tok, msgs)
		}
		if got := h.poll(tok); len(got) != 0 {
			t.Fatalf("session %s second poll = %v", tok, ids(got))
		}
	}

	// Logging out one tourney client keeps the others and the user online.
	h.clock.advance(2 * time.Second)
	h.poll(t1, clientPacket(protocol.PacketLogout, new(protocol.Writer).I32(0)))
	if got := h.poll(t1); !slices.Equal(ids(got), []uint16{protocol.ServerNotification, protocol.ServerRestart}) {
		t.Fatalf("t1 after logout = %v", ids(got))
	}
	if got := h.poll(bob); len(logouts(got)) != 0 {
		t.Fatalf("bob saw logout while referee still online: %v", ids(got))
	}
	h.poll(bob, clientPacket(protocol.PacketSendPublicMessage, msgPayload("still here?", "#osu")))
	if msgs := messages(h.poll(t2)); len(msgs) != 1 {
		t.Fatalf("t2 got %+v", msgs)
	}
	h.q.mu.Lock()
	_, t1Row := h.q.sessions[uuid.MustParse(t1)]
	_, t2Row := h.q.sessions[uuid.MustParse(t2)]
	h.q.mu.Unlock()
	if t1Row || !t2Row {
		t.Fatalf("db rows t1=%v t2=%v", t1Row, t2Row)
	}

	// Last sessions gone: now everyone hears the logout once.
	h.poll(t2, clientPacket(protocol.PacketLogout, new(protocol.Writer).I32(0)))
	if got := h.poll(bob); len(logouts(got)) != 0 {
		t.Fatalf("logout before last session: %v", ids(got))
	}
	h.poll(normal, clientPacket(protocol.PacketLogout, new(protocol.Writer).I32(0)))
	if got := logouts(h.poll(bob)); !slices.Equal(got, []int32{7}) {
		t.Fatalf("bob logouts = %v", got)
	}
}

// Finding 13: a stale normal session is replaced without touching tourney sessions.
func TestReloginKeepsTourneySessions(t *testing.T) {
	h := newHarness(t)
	tour := h.tourneyLogin("referee")
	first := h.mustLogin("referee")
	if tok, _ := h.login("referee", nil); tok != "user-already-logged-in" {
		t.Fatalf("token = %q", tok)
	}
	h.clock.advance(reloginGrace)
	h.poll(tour)
	second := h.mustLogin("referee")
	h.q.mu.Lock()
	_, firstRow := h.q.sessions[uuid.MustParse(first)]
	_, tourRow := h.q.sessions[uuid.MustParse(tour)]
	_, secondRow := h.q.sessions[uuid.MustParse(second)]
	h.q.mu.Unlock()
	if firstRow || !tourRow || !secondRow {
		t.Fatalf("rows first=%v tour=%v second=%v", firstRow, tourRow, secondRow)
	}
	if got := h.poll(tour); find(got, protocol.ServerRestart) != nil {
		t.Fatalf("tourney session dropped: %v", ids(got))
	}
}
