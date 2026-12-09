package webapi

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
	"time"

	api "github.com/heisannn/bonsai/internal/api/web"
)

// osrReader decodes the .osr layout independently of EncodeOSR.
type osrReader struct {
	t *testing.T
	r *bytes.Reader
}

func (o osrReader) read(v any) {
	o.t.Helper()
	if err := binary.Read(o.r, binary.LittleEndian, v); err != nil {
		o.t.Fatal(err)
	}
}

func (o osrReader) str() string {
	o.t.Helper()
	marker, _ := o.r.ReadByte()
	if marker == 0 {
		return ""
	}
	if marker != 0x0b {
		o.t.Fatalf("string marker = %#x", marker)
	}
	n, err := binary.ReadUvarint(o.r)
	if err != nil {
		o.t.Fatal(err)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(o.r, buf); err != nil {
		o.t.Fatal(err)
	}
	return string(buf)
}

func TestEncodeOSR(t *testing.T) {
	playedAt := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	frames := []byte{0x5d, 0x00, 0x00, 0x20, 0x00}
	long := strings.Repeat("x", 200) // needs a two-byte ULEB128 length
	data := EncodeOSR(OSRHeader{
		Mode: 3, Version: osrVersion, MapMD5: "a5b99395a42bd55bc5eb1d2411cbdf8b", PlayerName: long,
		ReplayMD5: "r", N300: 1, N100: 2, N50: 3, NGeki: 4, NKatu: 5, NMiss: 6, Score: 1234567, MaxCombo: 789,
		Perfect: true, Mods: 72, PlayedAt: playedAt, OnlineScoreID: 1 << 40,
	}, frames)

	o := osrReader{t, bytes.NewReader(data)}
	var mode, perfect uint8
	var version, score, mods, framesLen int32
	var counts [6]uint16
	var combo uint16
	var ticks, onlineID int64
	o.read(&mode)
	o.read(&version)
	mapMD5, player, replay := o.str(), o.str(), o.str()
	o.read(&counts)
	o.read(&score)
	o.read(&combo)
	o.read(&perfect)
	o.read(&mods)
	lifeBar := o.str()
	o.read(&ticks)
	o.read(&framesLen)
	gotFrames := make([]byte, framesLen)
	o.read(gotFrames)
	o.read(&onlineID)

	if o.r.Len() != 0 {
		t.Fatalf("%d trailing bytes", o.r.Len())
	}
	if mode != 3 || version != osrVersion || mapMD5 != "a5b99395a42bd55bc5eb1d2411cbdf8b" || player != long || replay != "r" {
		t.Fatalf("header = %d %d %q %q %q", mode, version, mapMD5, player, replay)
	}
	if counts != [6]uint16{1, 2, 3, 4, 5, 6} || score != 1234567 || combo != 789 || perfect != 1 || mods != 72 {
		t.Fatalf("stats = %v %d %d %d %d", counts, score, combo, perfect, mods)
	}
	if lifeBar != "" {
		t.Fatalf("life bar = %q", lifeBar)
	}
	if want := int64(638505760890000000); ticks != want {
		t.Fatalf("ticks = %d, want %d", ticks, want)
	}
	if !bytes.Equal(gotFrames, frames) || onlineID != 1<<40 {
		t.Fatalf("frames = %x, online id = %d", gotFrames, onlineID)
	}
}

func TestModeTable(t *testing.T) {
	v := func(x api.RulesetVariant) *api.RulesetVariant { return &x }
	for _, tc := range []struct {
		ruleset api.Ruleset
		variant *api.RulesetVariant
		mode    int16
		ok      bool
	}{
		{api.Osu, nil, 0, true},
		{api.Taiko, v(api.Vanilla), 1, true},
		{api.Fruits, nil, 2, true},
		{api.Mania, nil, 3, true},
		{api.Osu, v(api.Relax), 4, true},
		{api.Taiko, v(api.Relax), 5, true},
		{api.Fruits, v(api.Relax), 6, true},
		{api.Mania, v(api.Relax), 7, true},
		{api.Osu, v(api.Autopilot), 8, true},
		{api.Taiko, v(api.Autopilot), 0, false},
		{api.Fruits, v(api.Autopilot), 0, false},
		{api.Mania, v(api.Autopilot), 0, false},
		{api.Ruleset("lazer"), nil, 0, false},
	} {
		mode, ok := toMode(tc.ruleset, tc.variant)
		if mode != tc.mode || ok != tc.ok {
			t.Errorf("toMode(%s, %v) = %d, %v; want %d, %v", tc.ruleset, tc.variant, mode, ok, tc.mode, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		ruleset, id := modeToRuleset(mode)
		if ruleset != tc.ruleset || id != int32(mode%4) {
			t.Errorf("modeToRuleset(%d) = %s, %d", mode, ruleset, id)
		}
	}
}
