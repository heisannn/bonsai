package bancho

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho/protocol"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

func (f *fakeQuerier) ToggleOfficialLeaderboard(_ context.Context, id int32) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[id]
	u.HideOfficialLeaderboard = !u.HideOfficialLeaderboard
	f.users[id] = u
	return u.HideOfficialLeaderboard, nil
}

func TestBotChat(t *testing.T) {
	h := newHarness(t)
	alice, login := h.login("alice", nil)
	presence := protocol.NewReader(find(login, protocol.ServerUserPresence)[1].Payload)
	if presence.I32() != h.srv.chatBot.UserID || presence.String() != "BonsaiBot" {
		t.Fatal("missing bot presence")
	}
	bob := h.mustLogin("bob smith")
	h.poll(alice)
	h.q.stats[[2]int32{3, 0}] = sqlc.UserStat{Pp: 1234, Accuracy: 98.5}
	for _, tc := range []struct{ recipient, text, want string }{
		{"bonsaibot", "!help", "!leaderboard toggle"},
		{"BonsaiBot", "!leaderboard status", "enabled"},
		{"#osu", "!LEADERBOARD  toggle", "disabled"},
		{"BonsaiBot", "!leaderboard status", "disabled"},
		{"BonsaiBot", "!leaderboard toggle extra", "Usage:"},
		{"BonsaiBot", "!leaderboard toggle", "enabled"},
		{"BonsaiBot", "!stats", "1234pp"},
		{"BonsaiBot", "!np", "No beatmap"},
		{"BonsaiBot", "!pp NaN", "Usage:"},
		{"BonsaiBot", "!pp 98.5%", "No beatmap"},
		{"BonsaiBot", "!unknown", "!help"},
	} {
		packet := protocol.PacketSendPrivateMessage
		if tc.recipient == "#osu" {
			packet = protocol.PacketSendPublicMessage
		}
		got := messages(h.poll(alice, clientPacket(packet, msgPayload(tc.text, tc.recipient))))
		if len(got) != 1 || got[0].SenderID != h.srv.chatBot.UserID || got[0].Sender != "BonsaiBot" || got[0].Recipient != "Alice" || !strings.Contains(got[0].Text, tc.want) {
			t.Fatalf("%s: %+v", tc.text, got)
		}
	}
	if got := messages(h.poll(bob)); len(got) != 0 {
		t.Fatalf("leaked command: %+v", got)
	}
	if len(h.q.dms) != 0 {
		t.Fatal("bot command stored as offline DM")
	}
	h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!leaderboard toggle", "Bob Smith")))
	if got := messages(h.poll(bob)); len(got) != 1 || got[0].Sender != "Alice" {
		t.Fatalf("ordinary DM: %+v", got)
	}
	h.poll(alice, clientPacket(protocol.PacketSendPublicMessage, msgPayload("!leaderboard toggle", "#announce")))
	if h.q.users[3].HideOfficialLeaderboard {
		t.Fatal("read-only channel accepted command")
	}
}

func (f *fakeQuerier) GetBeatmapByMD5(_ context.Context, md5 string) (sqlc.Beatmap, error) {
	return sqlc.Beatmap{ID: 77, Md5: md5, Version: "Expert", SetID: 12}, nil
}

func (f *fakeQuerier) GetBeatmapset(_ context.Context, id int32) (sqlc.Beatmapset, error) {
	return sqlc.Beatmapset{ID: id, Artist: "Artist", Title: "Title"}, nil
}

func TestBotLastMap(t *testing.T) {
	h := newHarness(t)
	token := h.mustLogin("alice")
	play := new(protocol.Writer).U8(2).String("Artist - Title").String("md5").U32(8).U8(1).I32(77)
	idle := new(protocol.Writer).U8(0).String("").String("").U32(0).U8(0).I32(0)
	got := messages(h.poll(token, clientPacket(protocol.PacketChangeAction, play), clientPacket(protocol.PacketChangeAction, idle),
		clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!np", "BonsaiBot"))))
	if len(got) != 1 || !strings.Contains(got[0].Text, "Artist - Title] [Expert] +HD | taiko") {
		t.Fatalf("last map: %+v", got)
	}
}

func (f *fakeQuerier) UsernameExists(ctx context.Context, safe string) (bool, error) {
	_, err := f.GetUserBySafeName(ctx, safe)
	if isNoRows(err) {
		return false, nil
	}
	return err == nil, err
}

func TestBotExistingName(t *testing.T) {
	h := newHarness(t)
	h.q.addUser(12, "BonsaiBot", auth.PrivUnrestricted|auth.PrivVerified, "JP")
	if err := h.srv.LoadChannels(t.Context()); err != nil {
		t.Fatal(err)
	}
	owner := h.mustLogin("BonsaiBot")
	alice, login := h.login("alice", nil)
	names := map[string]int32{}
	for _, f := range find(login, protocol.ServerUserPresence) {
		r := protocol.NewReader(f.Payload)
		id := r.I32()
		names[r.String()] = id
	}
	if names["BonsaiBot"] != 12 || names["Bonsai.Bot"] != h.srv.chatBot.UserID {
		t.Fatalf("presences: %v", names)
	}
	h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!leaderboard toggle", "BonsaiBot")))
	if got := messages(h.poll(owner)); len(got) != 1 || got[0].Text != "!leaderboard toggle" || h.q.users[3].HideOfficialLeaderboard {
		t.Fatalf("player DM: %+v", got)
	}
	got := messages(h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!help", "Bonsai.Bot"))))
	if len(got) != 1 || got[0].Sender != "Bonsai.Bot" {
		t.Fatalf("bot reply: %+v", got)
	}
}

func TestBotLogoutBatch(t *testing.T) {
	h := newHarness(t)
	token := h.mustLogin("alice")
	logout := clientPacket(protocol.PacketLogout, new(protocol.Writer).I32(0))
	toggle := clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!leaderboard toggle", "BonsaiBot"))
	h.poll(token, logout, toggle)
	if !h.q.users[3].HideOfficialLeaderboard {
		t.Fatal("early logout interrupted live session")
	}
	h.clock.advance(2 * time.Second)
	got := h.poll(token, logout, toggle)
	if !h.q.users[3].HideOfficialLeaderboard || len(messages(got)) != 0 {
		t.Fatal("command ran after logout")
	}
}

func (f *fakeQuerier) GetLatestPlay(context.Context, sqlc.GetLatestPlayParams) (sqlc.GetLatestPlayRow, error) {
	return sqlc.GetLatestPlayRow{}, pgx.ErrNoRows
}

func TestBotChannelPermissions(t *testing.T) {
	h := newHarness(t)
	alice, bob, restricted := h.mustLogin("alice"), h.mustLogin("bob smith"), h.mustLogin("restricted")
	public := func(text string) []byte {
		return clientPacket(protocol.PacketSendPublicMessage, msgPayload(text, "#osu"))
	}
	for _, cmd := range []string{"!help", "!np", "!recent", "!stats", "!pp 98.5%", "!leaderboard toggle", "!leaderboard status"} {
		got := messages(h.poll(alice, public(cmd)))
		if len(got) != 1 || got[0].Recipient != "Alice" || got[0].Sender != "BonsaiBot" {
			t.Fatalf("%s: %+v", cmd, got)
		}
	}
	if got := messages(h.poll(bob)); len(got) != 0 {
		t.Fatalf("leaked: %+v", got)
	}
	toggle := public("!leaderboard toggle")
	h.poll(alice, clientPacket(protocol.PacketChannelPart, new(protocol.Writer).String("#osu")), toggle)
	if !h.q.users[3].HideOfficialLeaderboard {
		t.Fatal("accepted after leaving channel")
	}
	until := h.clock.now().Add(time.Hour)
	user := h.q.users[4]
	user.SilenceEnd = &until
	h.q.users[4] = user
	for _, token := range []string{bob, restricted} {
		for _, pkt := range [][]byte{toggle, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!leaderboard toggle", "BonsaiBot"))} {
			if got := messages(h.poll(token, pkt)); len(got) != 0 {
				t.Fatalf("unauthorized command: %+v", got)
			}
		}
	}
	if h.q.users[4].HideOfficialLeaderboard || h.q.users[5].HideOfficialLeaderboard {
		t.Fatal("unauthorized settings change")
	}
}
