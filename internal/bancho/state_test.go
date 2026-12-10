package bancho

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/heisannn/bonsai/internal/bancho/protocol"
)

func TestInternalState(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	action := new(protocol.Writer).U8(2).String("Artist - Title [Hard]").String("0123456789abcdef0123456789abcdef").U32(0).U8(1).I32(77)
	h.poll(bob, clientPacket(protocol.PacketChangeAction, action))
	h.poll(alice)
	h.srv.hub.mu.Lock()
	h.srv.hub.matches[12] = &MatchState{ID: 12, Name: "b", InProgress: true, MapName: "A - B [C]", HostID: 3, HostName: "Alice"}
	h.srv.hub.matches[3] = &MatchState{ID: 3, Name: "a", MapName: "X - Y [Z]", HostID: 4, HostName: "Bob Smith"}
	h.srv.hub.mu.Unlock()

	rec := h.do(http.MethodGet, "/internal/state", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got StateSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := StateSnapshot{
		Online: []OnlineSessionSnapshot{
			{UserID: 3},
			{UserID: 4, Action: 2, InfoText: "Artist - Title [Hard]", Mode: 1, MapID: 77},
		},
		Matches: []MatchSnapshot{
			{ID: 3, Name: "a", MapName: "X - Y [Z]", HostID: 4, HostName: "Bob Smith"},
			{ID: 12, Name: "b", InProgress: true, MapName: "A - B [C]", HostID: 3, HostName: "Alice"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestInternalStateEmptyListsAreArrays(t *testing.T) {
	h := newHarness(t)
	rec := h.do(http.MethodGet, "/internal/state", nil, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"online\":[],\"matches\":[]}\n" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
}
