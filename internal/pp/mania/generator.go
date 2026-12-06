package mania

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
)

type conversionError string

func (e conversionError) Error() string { return string(e) }

const errNotEnoughColumns conversionError = "there were not enough columns to complete conversion"

// generator holds the LegacyPatternGenerator state every pattern generator shares.
type generator struct {
	conv         *converter
	random       *beatmap.LegacyRandom
	hitObject    *beatmap.HitObject
	prev         *pattern
	totalColumns int
	randomStart  int
}

func newGenerator(c *converter, h *beatmap.HitObject) generator {
	g := generator{
		conv:         c,
		random:       c.random,
		hitObject:    h,
		prev:         c.lastPattern,
		totalColumns: c.totalColumns(),
	}
	if g.totalColumns == 8 {
		g.randomStart = 1
	}
	return g
}

// getColumn maps an x position onto a column with float arithmetic, as osu! does.
func (g *generator) getColumn(position float32, allowSpecial bool) int {
	if allowSpecial && g.totalColumns == 8 {
		const localXDivisor = float32(512.0 / 7)
		return clampInt(floorToInt(position/localXDivisor), 0, 6) + 1
	}
	localXDivisor := float32(512) / float32(g.totalColumns)
	return clampInt(floorToInt(position/localXDivisor), 0, g.totalColumns-1)
}

func (g *generator) getRandomNoteCount(p2, p3, p4, p5, p6 float64) int {
	for _, p := range [...]float64{p2, p3, p4, p5, p6} {
		if p < 0 || p > 1 {
			panic(conversionError("note count probability out of range"))
		}
	}
	val := g.random.NextDouble()
	switch {
	case val >= 1-p6:
		return 6
	case val >= 1-p5:
		return 5
	case val >= 1-p4:
		return 4
	case val >= 1-p3:
		return 3
	case val >= 1-p2:
		return 2
	}
	return 1
}

func (g *generator) conversionDifficulty() float64 { return g.conv.conversionDifficulty() }

func (g *generator) getRandomColumn(lower, upper int) int {
	return int(g.random.NextRange(int32(lower), int32(upper)))
}

// findOpts are FindAvailableColumn's optional nextColumn and validation arguments.
type findOpts struct {
	next       func(int) int
	validation func(int) bool
}

func (g *generator) findAvailableColumn(initial int, o findOpts, patterns ...*pattern) int {
	return g.findAvailableColumnIn(initial, g.randomStart, g.totalColumns, o, patterns...)
}

func (g *generator) findAvailableColumnIn(initial, lower, upper int, o findOpts, patterns ...*pattern) int {
	next := o.next
	if next == nil {
		next = func(int) int { return g.getRandomColumn(lower, upper) }
	}
	isValid := func(column int) bool {
		if o.validation != nil && !o.validation(column) {
			return false
		}
		for _, p := range patterns {
			if p.columnHasObject(column) {
				return false
			}
		}
		return true
	}

	if isValid(initial) {
		return initial
	}

	hasValidColumns := false
	for i := lower; i < upper; i++ {
		hasValidColumns = isValid(i)
		if hasValidColumns {
			break
		}
	}
	if !hasValidColumns {
		panic(errNotEnoughColumns)
	}

	for {
		initial = next(initial)
		if isValid(initial) {
			return initial
		}
	}
}

func hasSample(samples []beatmap.Sample, names ...string) bool {
	for _, s := range samples {
		for _, n := range names {
			if s.Name == n {
				return true
			}
		}
	}
	return false
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

// floorToInt is (int)MathF.Floor(x) with .NET's saturating conversion.
func floorToInt(x float32) int { return saturatingInt(math.Floor(float64(x))) }

// saturatingInt is a C# (int) cast of a double on .NET 9+: truncating, saturating, NaN to 0.
func saturatingInt(v float64) int {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	}
	return int(v)
}
