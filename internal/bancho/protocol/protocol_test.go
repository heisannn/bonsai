package protocol

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestReadFrames(t *testing.T) {
	var b bytes.Buffer
	WritePacket(&b, PacketPing, nil)
	WritePacket(&b, PacketChannelJoin, new(Writer).String("#osu").Bytes())
	// Unknown packet with a payload is still sliced by its length.
	WritePacket(&b, 999, []byte{1, 2, 3})
	frames, err := ReadFrames(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 || frames[0].ID != PacketPing || len(frames[0].Payload) != 0 ||
		frames[1].ID != PacketChannelJoin || frames[2].ID != 999 || !bytes.Equal(frames[2].Payload, []byte{1, 2, 3}) {
		t.Fatalf("frames = %+v", frames)
	}
	if got := NewReader(frames[1].Payload).String(); got != "#osu" {
		t.Fatalf("channel = %q", got)
	}
}

func TestReadFramesIgnoresCompressionByte(t *testing.T) {
	data := []byte{4, 0, 1, 0, 0, 0, 0}
	frames, err := ReadFrames(data)
	if err != nil || len(frames) != 1 || frames[0].ID != 4 {
		t.Fatalf("frames=%v err=%v", frames, err)
	}
}

func TestReadFramesTruncated(t *testing.T) {
	good := Packet(PacketPing, nil)
	cases := map[string][]byte{
		"short header":  append(bytes.Clone(good), 1, 0, 0),
		"short payload": append(bytes.Clone(good), Packet(PacketChannelJoin, []byte{0x0B, 3, 'a', 'b', 'c'})[:9]...),
		"huge length":   append(bytes.Clone(good), 1, 0, 0, 0xff, 0xff, 0xff, 0xff),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			frames, err := ReadFrames(data)
			if !errors.Is(err, ErrTruncated) {
				t.Fatalf("err = %v", err)
			}
			if len(frames) != 1 || frames[0].ID != PacketPing {
				t.Fatalf("frames before the bad one = %+v", frames)
			}
		})
	}
}

func TestPrimitivesRoundTrip(t *testing.T) {
	long := strings.Repeat("あ", 100) // 300 bytes: two-byte ULEB128
	w := new(Writer).I8(-5).U8(250).I16(-300).U16(60000).I32(-70000).U32(4000000000).
		I64(-1 << 40).F32(1.5).String("").String("hello").String(long).I32List([]int32{1, -2, 3})
	r := NewReader(w.Bytes())
	if r.I8() != -5 || r.U8() != 250 || r.I16() != -300 || r.U16() != 60000 || r.I32() != -70000 ||
		r.U32() != 4000000000 || r.I64() != -1<<40 || r.F32() != 1.5 {
		t.Fatal("numeric round trip failed")
	}
	if r.String() != "" || r.String() != "hello" || r.String() != long {
		t.Fatal("string round trip failed")
	}
	if l := r.I32List(); len(l) != 3 || l[0] != 1 || l[1] != -2 || l[2] != 3 {
		t.Fatalf("list = %v", l)
	}
	if r.Err() != nil || r.Remaining() != 0 {
		t.Fatalf("err=%v remaining=%d", r.Err(), r.Remaining())
	}
}

func TestStringEncoding(t *testing.T) {
	if got := new(Writer).String("").Bytes(); !bytes.Equal(got, []byte{0x00}) {
		t.Fatalf("empty = % x", got)
	}
	if got := new(Writer).String("ab").Bytes(); !bytes.Equal(got, []byte{0x0B, 2, 'a', 'b'}) {
		t.Fatalf("ab = % x", got)
	}
	got := new(Writer).String(strings.Repeat("x", 200)).Bytes()
	if !bytes.Equal(got[:3], []byte{0x0B, 0xC8, 0x01}) {
		t.Fatalf("200-byte header = % x", got[:3])
	}
}

func TestReaderErrorsAreSticky(t *testing.T) {
	cases := map[string][]byte{
		"short i32":      {1, 2},
		"bad prefix":     {0x0C},
		"string overrun": {0x0B, 10, 'a'},
		"list overrun":   {5, 0, 1, 0, 0, 0},
		"uleb overflow":  {0x0B, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			r := NewReader(data)
			switch name {
			case "short i32":
				r.I32()
			case "list overrun":
				r.I32List()
			default:
				_ = r.String()
			}
			if r.Err() == nil {
				t.Fatal("expected error")
			}
			if r.I32() != 0 || r.Err() == nil {
				t.Fatal("error not sticky")
			}
		})
	}
}

func TestFixedPackets(t *testing.T) {
	cases := map[string]struct {
		got, want []byte
	}{
		"protocol version": {ProtocolVersion(), []byte{0x4B, 0, 0, 4, 0, 0, 0, 19, 0, 0, 0}},
		"user id -1":       {UserID(-1), []byte{5, 0, 0, 4, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}},
		"restart 0":        {Restart(0), []byte{0x56, 0, 0, 4, 0, 0, 0, 0, 0, 0, 0}},
		"pong":             {Pong(), []byte{8, 0, 0, 0, 0, 0, 0}},
		"user logout":      {UserLogout(3), []byte{12, 0, 0, 5, 0, 0, 0, 3, 0, 0, 0, 0}},
		"channel info end": {ChannelInfoEnd(), []byte{89, 0, 0, 0, 0, 0, 0}},
		"notification":     {Notification("hi"), []byte{24, 0, 0, 4, 0, 0, 0, 0x0B, 2, 'h', 'i'}},
		"menu icon":        {MainMenuIcon("a", "b"), []byte{76, 0, 0, 5, 0, 0, 0, 0x0B, 3, 'a', '|', 'b'}},
	}
	for name, c := range cases {
		if !bytes.Equal(c.got, c.want) {
			t.Errorf("%s = % x, want % x", name, c.got, c.want)
		}
	}
}

func decodeOne(t *testing.T, pkt []byte, id uint16) *Reader {
	t.Helper()
	frames, err := ReadFrames(pkt)
	if err != nil || len(frames) != 1 || frames[0].ID != id {
		t.Fatalf("frames=%v err=%v", frames, err)
	}
	return NewReader(frames[0].Payload)
}

func TestStatsPPOverflow(t *testing.T) {
	for _, c := range []struct {
		pp         int32
		wantRanked int64
		wantPP     uint16
	}{
		{pp: 1234, wantRanked: 999, wantPP: 1234},
		{pp: 65535, wantRanked: 999, wantPP: 65535},
		{pp: 70000, wantRanked: 70000, wantPP: 0},
	} {
		r := decodeOne(t, Stats(UserStats{UserID: 3, Action: 2, InfoText: "x", Mods: 64, Mode: 1, MapID: 7,
			RankedScore: 999, Accuracy: 0.5, PlayCount: 10, TotalScore: 5000, Rank: 4, PP: c.pp}), ServerUserStats)
		if r.I32() != 3 || r.U8() != 2 || r.String() != "x" || r.String() != "" || r.I32() != 64 || r.U8() != 1 || r.I32() != 7 {
			t.Fatal("stats header mismatch")
		}
		ranked, acc, plays, total, rank, pp := r.I64(), r.F32(), r.I32(), r.I64(), r.I32(), r.U16()
		if ranked != c.wantRanked || pp != c.wantPP || acc != 0.5 || plays != 10 || total != 5000 || rank != 4 || r.Remaining() != 0 {
			t.Fatalf("pp=%d: ranked=%d pp=%d", c.pp, ranked, pp)
		}
	}
}

func TestPresence(t *testing.T) {
	r := decodeOne(t, Presence(UserPresence{UserID: 3, Name: "bob", UTCOffset: -5, CountryCode: CountryCode("jp"),
		BanchoPrivileges: 5, Mode: 2, Longitude: 139.5, Latitude: 35.5, Rank: 12}), ServerUserPresence)
	if r.I32() != 3 || r.String() != "bob" || r.U8() != 19 || r.U8() != 111 || r.U8() != 5|2<<5 ||
		r.F32() != 139.5 || r.F32() != 35.5 || r.I32() != 12 || r.Remaining() != 0 {
		t.Fatal("presence mismatch")
	}
}

func TestMessageRoundTrip(t *testing.T) {
	m := Message{Sender: "a", Text: "hello", Recipient: "#osu", SenderID: 9}
	r := decodeOne(t, SendMessage(m), ServerSendMessage)
	if got := ReadMessage(r); got != m || r.Err() != nil {
		t.Fatalf("got %+v", got)
	}
	r = decodeOne(t, UserDMBlocked("bob"), ServerUserDMBlocked)
	if got := ReadMessage(r); got != (Message{Recipient: "bob"}) {
		t.Fatalf("dm blocked = %+v", got)
	}
}

func TestReadChangeAction(t *testing.T) {
	p := new(Writer).U8(2).String("Artist - Title").String("abc").U32(72).U8(3).I32(1234).Bytes()
	a, err := ReadChangeAction(p)
	if err != nil || a != (ChangeAction{Action: 2, InfoText: "Artist - Title", MapMD5: "abc", Mods: 72, Mode: 3, MapID: 1234}) {
		t.Fatalf("a=%+v err=%v", a, err)
	}
	if _, err := ReadChangeAction(p[:5]); err == nil {
		t.Fatal("expected error on truncated payload")
	}
}

func TestChannelAndFriends(t *testing.T) {
	r := decodeOne(t, ChannelInfo("#osu", "topic", 3), ServerChannelInfo)
	if r.String() != "#osu" || r.String() != "topic" || r.U16() != 3 || r.Remaining() != 0 {
		t.Fatal("channel info mismatch")
	}
	r = decodeOne(t, FriendsList([]int32{4, 5}), ServerFriendsList)
	if l := r.I32List(); len(l) != 2 || l[0] != 4 || l[1] != 5 {
		t.Fatalf("friends = %v", l)
	}
}

func TestCountryCode(t *testing.T) {
	for iso, want := range map[string]uint8{"oo": 0, "JP": 111, "us": 225, "XX": 244, "GB": 77, "DE": 56, "MF": 252, "T1": 0, "": 0} {
		if got := CountryCode(iso); got != want {
			t.Errorf("CountryCode(%q) = %d, want %d", iso, got, want)
		}
	}
	if len(osuCountries) != 253 {
		t.Fatalf("table has %d entries", len(osuCountries))
	}
	if KnownCountry("T1") || !KnownCountry("jp") {
		t.Fatal("KnownCountry mismatch")
	}
}
