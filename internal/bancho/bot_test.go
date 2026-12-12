package bancho

import (
	"context"
	"strings"
	"sync"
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

func (f *fakeQuerier) ToggleBanchoRank(_ context.Context, id int32) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[id]
	u.UseBanchoRank = !u.UseBanchoRank
	f.users[id] = u
	return u.UseBanchoRank, nil
}

func TestBotRankToggle(t *testing.T) {
	h, _ := newImpersonationHarness(t)
	h.q.stats[[2]int32{3, 0}] = sqlc.UserStat{UserID: 3, Pp: 15000}
	alice, bob := h.mustLogin("alice"), h.mustLogin("bob smith")
	h.poll(alice)
	for _, tc := range []struct {
		enabled bool
		rank    int32
		reply   string
	}{{true, 5000, "enabled for vanilla modes"}, {false, 1, "disabled"}} {
		got := h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!rank toggle", "BonsaiBot")))
		if m := messages(got); len(m) != 1 || !strings.Contains(m[0].Text, tc.reply) {
			t.Fatalf("reply: %+v", m)
		}
		if h.q.users[3].UseBanchoRank != tc.enabled {
			t.Fatalf("UseBanchoRank = %v", h.q.users[3].UseBanchoRank)
		}
		for _, frames := range [][]protocol.Frame{got, h.poll(bob)} {
			pkts := find(frames, protocol.ServerUserStats)
			if len(pkts) != 1 {
				t.Fatalf("stats packets: %d", len(pkts))
			}
			if st := readFullStats(t, pkts[0]); st.UserID != 3 || st.Rank != tc.rank {
				t.Fatalf("stats: %+v, want rank %d", st, tc.rank)
			}
		}
	}

	heartz, _ := h.login("bancho_Heartz", nil)
	got := h.poll(heartz, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!rank toggle", "BonsaiBot")))
	if m := messages(got); len(m) != 1 || m[0].Text != "Bancho impersonation accounts always use Bancho ranking." {
		t.Fatalf("impersonated reply: %+v", m)
	}
	if h.userBySafeName("bancho_heartz").UseBanchoRank || len(find(got, protocol.ServerUserStats)) != 0 {
		t.Fatal("impersonated toggle changed rank preference")
	}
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

type rankHookQuerier struct {
	sqlc.Querier
	onGetByID  func(id int32)
	onGetStats func(userID int32, mode int16)
}

func (q *rankHookQuerier) GetUserByID(ctx context.Context, id int32) (sqlc.User, error) {
	if q.onGetByID != nil {
		q.onGetByID(id)
	}
	return q.Querier.GetUserByID(ctx, id)
}

func (q *rankHookQuerier) GetUserStats(ctx context.Context, arg sqlc.GetUserStatsParams) (sqlc.UserStat, error) {
	if q.onGetStats != nil {
		q.onGetStats(arg.UserID, arg.Mode)
	}
	return q.Querier.GetUserStats(ctx, arg)
}

func TestBotRankToggleTourneyMultiSession(t *testing.T) {
	h, _ := newImpersonationHarness(t)
	const refID = 7
	h.q.stats[[2]int32{refID, 0}] = sqlc.UserStat{UserID: refID, Mode: 0, Pp: 15000}

	normal := h.mustLogin("referee")
	tour := h.tourneyLogin("referee")
	bob := h.mustLogin("bob smith")
	h.poll(normal)
	h.poll(tour)
	h.poll(bob)

	got := h.poll(tour, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!rank toggle", "BonsaiBot")))
	if m := messages(got); len(m) != 1 || !strings.Contains(m[0].Text, "enabled") {
		t.Fatalf("unexpected bot reply: %+v", m)
	}
	h.poll(bob)

	req := clientPacket(protocol.PacketUserStatsRequest, new(protocol.Writer).I32List([]int32{refID}))
	pkts := find(h.poll(bob, req), protocol.ServerUserStats)
	if len(pkts) != 1 || readFullStats(t, pkts[0]).Rank != 5000 {
		t.Fatalf("USER_STATS_REQUEST after tourney toggle = %d pkts, rank %d", len(pkts), readFullStats(t, pkts[0]).Rank)
	}

	play := new(protocol.Writer).U8(2).String("Artist - Title").String("md5").U32(0).U8(0).I32(1)
	h.poll(normal, clientPacket(protocol.PacketChangeAction, play))
	pkts = find(h.poll(bob), protocol.ServerUserStats)
	if len(pkts) != 1 || readFullStats(t, pkts[0]).Rank != 5000 {
		t.Fatalf("normal session ChangeAction broadcast = %d pkts, rank %d", len(pkts), readFullStats(t, pkts[0]).Rank)
	}
}

func TestBotRankToggleModeSwitchRace(t *testing.T) {
	h, _ := newImpersonationHarness(t)
	h.q.stats[[2]int32{3, 0}] = sqlc.UserStat{UserID: 3, Mode: 0, Pp: 15000}
	h.q.stats[[2]int32{3, 1}] = sqlc.UserStat{UserID: 3, Mode: 1, Pp: 15000}

	alice := h.mustLogin("alice")
	bob := h.mustLogin("bob smith")
	h.poll(alice)
	h.poll(bob)

	poll2Started := make(chan struct{})
	poll2Done := make(chan struct{})
	toggleInReload := make(chan struct{})
	var mu sync.Mutex
	getUserCalls := 0
	var onceRefresh, onceReload sync.Once

	h.srv.q = &rankHookQuerier{
		Querier: h.q,
		onGetByID: func(id int32) {
			if id != 3 {
				return
			}
			mu.Lock()
			getUserCalls++
			n := getUserCalls
			mu.Unlock()
			if n == 3 {
				onceReload.Do(func() {
					close(toggleInReload)
					<-poll2Done
				})
			}
		},
		onGetStats: func(userID int32, mode int16) {
			if userID == 3 && mode == 1 {
				onceRefresh.Do(func() {
					close(poll2Started)
					<-toggleInReload
				})
			}
		},
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		toTaiko := new(protocol.Writer).U8(0).String("").String("").U32(0).U8(1).I32(0)
		h.poll(alice, clientPacket(protocol.PacketChangeAction, toTaiko))
		close(poll2Done)
	}()
	<-poll2Started
	go func() {
		defer wg.Done()
		h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!rank toggle", "BonsaiBot")))
	}()
	wg.Wait()
	h.poll(bob)

	req := clientPacket(protocol.PacketUserStatsRequest, new(protocol.Writer).I32List([]int32{3}))
	pkts := find(h.poll(bob, req), protocol.ServerUserStats)
	if len(pkts) != 1 {
		t.Fatalf("expected 1 stats packet, got %d", len(pkts))
	}
	st := readFullStats(t, pkts[0])
	if st.Mode != 1 || st.Rank != 5000 {
		t.Fatalf("after !rank toggle + Taiko switch: mode=%d rank=%d, want mode=1 rank=5000", st.Mode, st.Rank)
	}
}

func TestBotRankToggleLogoutRace(t *testing.T) {
	h, _ := newImpersonationHarness(t)
	h.q.stats[[2]int32{3, 0}] = sqlc.UserStat{UserID: 3, Mode: 0, Pp: 15000}

	alice := h.mustLogin("alice")
	bob := h.mustLogin("bob smith")
	h.poll(alice)
	h.poll(bob)
	h.clock.advance(2 * time.Second)

	inReload := make(chan struct{})
	loggedOut := make(chan struct{})
	var once sync.Once

	h.srv.q = &rankHookQuerier{
		Querier: h.q,
		onGetStats: func(userID int32, mode int16) {
			if userID == 3 && mode == 0 {
				once.Do(func() {
					close(inReload)
					<-loggedOut
				})
			}
		},
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!rank toggle", "BonsaiBot")))
	}()

	<-inReload
	h.poll(alice, clientPacket(protocol.PacketLogout, new(protocol.Writer).I32(0)))
	close(loggedOut)
	wg.Wait()

	bobFrames := h.poll(bob)
	logoutIdx, statsIdx := -1, -1
	for i, f := range bobFrames {
		switch f.ID {
		case protocol.ServerUserLogout:
			logoutIdx = i
		case protocol.ServerUserStats:
			if readFullStats(t, f).UserID == 3 {
				statsIdx = i
			}
		}
	}
	if logoutIdx == -1 || statsIdx > logoutIdx {
		t.Fatalf("logoutIdx=%d statsIdx=%d", logoutIdx, statsIdx)
	}
}

func TestBotRankToggleOutOfOrderRace(t *testing.T) {
	h, _ := newImpersonationHarness(t)
	h.q.stats[[2]int32{3, 0}] = sqlc.UserStat{UserID: 3, Mode: 0, Pp: 15000}

	alice := h.mustLogin("alice")
	bob := h.mustLogin("bob smith")
	h.poll(alice)
	h.poll(bob)

	toggle1Reloading := make(chan struct{})
	toggle2Done := make(chan struct{})
	var mu sync.Mutex
	statsCalls := 0

	h.srv.q = &rankHookQuerier{
		Querier: h.q,
		onGetStats: func(userID int32, mode int16) {
			if userID != 3 || mode != 0 {
				return
			}
			mu.Lock()
			statsCalls++
			n := statsCalls
			mu.Unlock()
			if n == 1 {
				close(toggle1Reloading)
				<-toggle2Done
			}
		},
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!rank toggle", "BonsaiBot")))
	}()

	<-toggle1Reloading
	h.poll(alice, clientPacket(protocol.PacketSendPrivateMessage, msgPayload("!rank toggle", "BonsaiBot")))
	close(toggle2Done)
	wg.Wait()
	h.poll(bob)

	req := clientPacket(protocol.PacketUserStatsRequest, new(protocol.Writer).I32List([]int32{3}))
	pkts := find(h.poll(bob, req), protocol.ServerUserStats)
	if len(pkts) != 1 || readFullStats(t, pkts[0]).Rank != 1 {
		t.Fatalf("after 2 toggles: %d pkts, rank=%d, want 1", len(pkts), readFullStats(t, pkts[0]).Rank)
	}
}
