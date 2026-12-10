package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/bancho"
)

func liveState() bancho.StateSnapshot {
	return bancho.StateSnapshot{
		Online: []bancho.OnlineSessionSnapshot{
			{UserID: 3, Action: 11, InfoText: "A - B [C]", Mode: 0, MapID: 1},
			{UserID: 4, Action: 2, InfoText: "xi - FREEDOM DiVE [FOUR DIMENSIONS]", Mode: 1, MapID: 129891},
			{UserID: 5},
			{UserID: 999, Action: 200},
		},
		Matches: []bancho.MatchSnapshot{
			{ID: 1, Name: "casual", MapName: "A - B [C]", HostID: 3, HostName: "Alice"},
			{ID: 7, Name: "tourney", InProgress: true, MapName: "X - Y [Z]", HostID: 4, HostName: "Bob Smith"},
		},
	}
}

func TestOnlineUsersFromBancho(t *testing.T) {
	h := newHarness(t)
	h.srv.bancho = fakeBancho{state: liveState()}
	r := h.do(http.MethodGet, "/api/v2/bonsai/online", "")
	h.mustStatus(r, http.StatusOK)
	var got api.OnlineUsersResponse
	r.decode(&got)
	if got.Total != 2 || len(got.Users) != 2 {
		t.Fatalf("online = %+v", got)
	}
	alice, bob := got.Users[0], got.Users[1]
	if alice.User.Id != 3 || alice.Action != "multiplaying" || alice.Mode != api.Osu || !alice.User.IsOnline {
		t.Fatalf("alice = %+v", alice)
	}
	if bob.User.Id != 4 || bob.Action != "playing" || bob.Mode != api.Taiko || bob.MapId != 129891 ||
		bob.InfoText != "xi - FREEDOM DiVE [FOUR DIMENSIONS]" {
		t.Fatalf("bob = %+v", bob)
	}

	// A restricted user sees themselves.
	got = api.OnlineUsersResponse{}
	h.do(http.MethodGet, "/api/v2/bonsai/online", "", "Cookie", h.sessionFor(h.hidden)).decode(&got)
	if got.Total != 3 || got.Users[2].User.Id != 5 || got.Users[2].Action != "idle" {
		t.Fatalf("online as hidden = %+v", got)
	}
}

func TestOnlineUsersFallsBackToDatabase(t *testing.T) {
	for name, fetcher := range map[string]banchoStateFetcher{
		"unconfigured": nil,
		"unreachable":  fakeBancho{err: errors.New("connection refused")},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.srv.bancho = fetcher
			h.db.online = []int32{4, 3, 5}
			var got api.OnlineUsersResponse
			r := h.do(http.MethodGet, "/api/v2/bonsai/online", "")
			h.mustStatus(r, http.StatusOK)
			r.decode(&got)
			if got.Total != 2 || got.Users[0].User.Id != 3 || got.Users[1].User.Id != 4 ||
				got.Users[0].Action != "idle" || got.Users[0].Mode != api.Osu || !got.Users[0].User.IsOnline {
				t.Fatalf("online = %+v", got)
			}
		})
	}
}

func TestMatches(t *testing.T) {
	h := newHarness(t)
	r := h.do(http.MethodGet, "/api/v2/bonsai/matches", "")
	h.mustStatus(r, http.StatusOK)
	if r.Body.String() != "{\"matches\":[],\"total\":0}\n" {
		t.Fatalf("unconfigured = %s", r.Body)
	}

	h.srv.bancho = fakeBancho{err: errors.New("timeout")}
	r = h.do(http.MethodGet, "/api/v2/bonsai/matches", "")
	h.mustStatus(r, http.StatusOK)
	if r.Body.String() != "{\"matches\":[],\"total\":0}\n" {
		t.Fatalf("unreachable = %s", r.Body)
	}

	h.srv.bancho = fakeBancho{state: liveState()}
	var got api.MatchesResponse
	h.do(http.MethodGet, "/api/v2/bonsai/matches", "").decode(&got)
	want := api.MatchSummary{Id: 7, Name: "tourney", InProgress: true, MapName: "X - Y [Z]", HostId: 4, HostName: "Bob Smith"}
	if got.Total != 2 || len(got.Matches) != 2 || got.Matches[0].Id != 1 || got.Matches[1] != want {
		t.Fatalf("matches = %+v", got)
	}
}

func TestServerStatusCountsLiveMatches(t *testing.T) {
	h := newHarness(t)
	h.srv.bancho = fakeBancho{state: liveState()}
	var st api.ServerStatus
	h.do(http.MethodGet, "/api/v2/bonsai/status", "").decode(&st)
	if st != (api.ServerStatus{RegisteredUsers: 3, TotalScores: 42, OnlineUsers: 1, ActiveMatches: 2}) {
		t.Fatalf("status = %+v", st)
	}
	h.srv.bancho = fakeBancho{err: errors.New("down")}
	st = api.ServerStatus{}
	h.do(http.MethodGet, "/api/v2/bonsai/status", "").decode(&st)
	if st.ActiveMatches != 0 || st.RegisteredUsers != 3 {
		t.Fatalf("status without bancho = %+v", st)
	}
}

func TestHTTPBanchoStateReadsBanchoServer(t *testing.T) {
	hub := bancho.NewHub()
	var status int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/state" {
			http.NotFound(w, r)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		if err := json.NewEncoder(w).Encode(hub.Snapshot()); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(ts.Close)

	status = http.StatusOK
	st, err := newHTTPBanchoState(ts.URL + "/").FetchState(t.Context())
	if err != nil || st.Online == nil || st.Matches == nil || len(st.Online)+len(st.Matches) != 0 {
		t.Fatalf("state = %+v, err = %v", st, err)
	}
	status = http.StatusInternalServerError
	if _, err := newHTTPBanchoState(ts.URL).FetchState(t.Context()); err == nil {
		t.Fatal("non-200 must be an error")
	}
}

func TestActionName(t *testing.T) {
	for in, want := range map[uint8]string{0: "idle", 1: "afk", 9: "paused", 12: "osu_direct", 13: "idle", 255: "idle"} {
		if got := actionName(in); got != want {
			t.Errorf("actionName(%d) = %q, want %q", in, got, want)
		}
	}
}
