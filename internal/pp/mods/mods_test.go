package mods

import (
	"math"
	"testing"
)

func TestStableBits(t *testing.T) {
	want := map[Mods]uint32{
		NF: 1, EZ: 2, TD: 4, HD: 8, HR: 16, SD: 32, DT: 64, RX: 128, HT: 256, NC: 512,
		FL: 1024, AT: 2048, SO: 4096, AP: 8192, PF: 16384, Key4: 32768, Key5: 65536,
		Key6: 131072, Key7: 262144, Key8: 524288, FI: 1048576, RD: 2097152, CN: 4194304,
		TP: 8388608, Key9: 16777216, CP: 33554432, Key1: 67108864, Key3: 134217728,
		Key2: 268435456, V2: 536870912, MR: 1073741824,
	}
	for m, v := range want {
		if uint32(m) != v {
			t.Errorf("mod %d: got bit %d want %d", m, uint32(m), v)
		}
	}
}

func TestHas(t *testing.T) {
	m := HD | DT | Classic
	if !m.Has(HD) || !m.Has(HD|DT) || m.Has(HD|HR) {
		t.Error("Has")
	}
	if !m.HasAny(HR|DT) || m.HasAny(HR|EZ) {
		t.Error("HasAny")
	}
	if !m.Has(Classic) {
		t.Error("Classic")
	}
}

func TestClockRate(t *testing.T) {
	for m, want := range map[Mods]float64{0: 1, DT: 1.5, NC: 1.5, NC | DT: 1.5, HT: 0.75, HD | HR: 1} {
		if got := m.ClockRate(); got != want {
			t.Errorf("%d.ClockRate() = %v want %v", m, got, want)
		}
	}
}

func TestDifficultyRange(t *testing.T) {
	cases := []struct{ d, want float64 }{
		{0, 1800}, {5, 1200}, {10, 450}, {9, 600}, {2.5, 1500}, {11, 300},
	}
	for _, c := range cases {
		if got := DifficultyRange(c.d, 1800, 1200, 450); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("DifficultyRange(%v) = %v want %v", c.d, got, c.want)
		}
		if got := InverseDifficultyRange(c.want, 1800, 1200, 450); math.Abs(got-c.d) > 1e-9 {
			t.Errorf("InverseDifficultyRange(%v) = %v want %v", c.want, got, c.d)
		}
	}
	if got := DifficultyRangeInt(9.3, 1800, 1200, 450); got != 554 {
		t.Errorf("DifficultyRangeInt = %d want 554", got)
	}
	if got := DifficultyRangeInt(10, 0, 0, -1.5); got != -1 {
		t.Errorf("DifficultyRangeInt must truncate toward zero: got %d", got)
	}
	if got := DifficultyRangeInt(7.77, 80, 50, 20); got != 33 {
		t.Errorf("DifficultyRangeInt hit window = %d want 33", got)
	}
}
