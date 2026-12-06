// Package mods holds the osu!stable mod bitmask and the mod-independent
// difficulty helpers shared by every ruleset's calculator.
package mods

// Mods is the osu!stable mod bitmask as sent by the client and stored on scores.
type Mods uint32

const (
	NF   Mods = 1 << 0
	EZ   Mods = 1 << 1
	TD   Mods = 1 << 2
	HD   Mods = 1 << 3
	HR   Mods = 1 << 4
	SD   Mods = 1 << 5
	DT   Mods = 1 << 6
	RX   Mods = 1 << 7
	HT   Mods = 1 << 8
	NC   Mods = 1 << 9
	FL   Mods = 1 << 10
	AT   Mods = 1 << 11
	SO   Mods = 1 << 12
	AP   Mods = 1 << 13
	PF   Mods = 1 << 14
	Key4 Mods = 1 << 15
	Key5 Mods = 1 << 16
	Key6 Mods = 1 << 17
	Key7 Mods = 1 << 18
	Key8 Mods = 1 << 19
	FI   Mods = 1 << 20
	RD   Mods = 1 << 21
	CN   Mods = 1 << 22
	TP   Mods = 1 << 23
	Key9 Mods = 1 << 24
	CP   Mods = 1 << 25
	Key1 Mods = 1 << 26
	Key3 Mods = 1 << 27
	Key2 Mods = 1 << 28
	V2   Mods = 1 << 29
	MR   Mods = 1 << 30

	// Classic is not a stable bit. It marks lazer's "Classic" mod, which every
	// score converted from stable implicitly carries; calculators that branch on
	// it (e.g. osu! slider head accuracy) read it from here.
	Classic Mods = 1 << 31
)

// Has reports whether every bit of m is set.
func (x Mods) Has(m Mods) bool { return x&m == m }

// HasAny reports whether at least one bit of m is set.
func (x Mods) HasAny(m Mods) bool { return x&m != 0 }

// ClockRate is the playback rate the rate-adjust mods impose.
func (x Mods) ClockRate() float64 {
	switch {
	case x.HasAny(DT | NC):
		return 1.5
	case x.Has(HT):
		return 0.75
	default:
		return 1
	}
}

// Go may fuse a*b+c into one FMA instruction on arm64; .NET never does. Every
// product feeding an addition is wrapped in float64() to force rounding and
// keep results bit-identical with osu!lazer.

// DifficultyRange maps a 0-10 difficulty value onto [min, max] with mid at 5,
// as IBeatmapDifficultyInfo.DifficultyRange does.
func DifficultyRange(difficulty, min, mid, max float64) float64 {
	if difficulty > 5 {
		return mid + float64((max-mid)*difficultyRatio(difficulty))
	}
	if difficulty < 5 {
		return mid + float64((mid-min)*difficultyRatio(difficulty))
	}
	return mid
}

// DifficultyRangeInt is DifficultyRange truncated toward zero like a C# (int) cast.
func DifficultyRangeInt(difficulty, min, mid, max float64) int {
	return int(DifficultyRange(difficulty, min, mid, max))
}

// InverseDifficultyRange inverts DifficultyRange: given a mapped value it returns the 0-10 difficulty.
func InverseDifficultyRange(value, diff0, diff5, diff10 float64) float64 {
	if sign(value-diff5) == sign(diff10-diff5) {
		return float64((value-diff5)/(diff10-diff5)*5) + 5
	}
	return float64((value-diff5)/(diff5-diff0)*5) + 5
}

func difficultyRatio(difficulty float64) float64 { return (difficulty - 5) / 5 }

func sign(v float64) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}
