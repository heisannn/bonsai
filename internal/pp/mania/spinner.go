package mania

import "github.com/heisannn/bonsai/internal/pp/beatmap"

// spinnerGenerator ports SpinnerPatternGenerator.
type spinnerGenerator struct {
	generator
	endTime     int
	convertType patternType
}

func newSpinnerGenerator(c *converter, h *beatmap.HitObject) *spinnerGenerator {
	g := &spinnerGenerator{generator: newGenerator(c, h), endTime: saturatingInt(h.EndTime)}
	if g.prev.columnWithObjects() != g.totalColumns {
		g.convertType = ptForceNotStack
	}
	return g
}

func (g *spinnerGenerator) generate() *pattern {
	p := &pattern{}
	duration := float64(g.endTime) - g.hitObject.StartTime
	generateHold := duration >= 100

	switch {
	case g.totalColumns == 8 && hasSample(g.hitObject.Samples, beatmap.SampleFinish) && duration < 1000:
		g.addToPattern(p, 0, generateHold)
	case g.totalColumns == 8:
		g.addToPattern(p, g.randomColumn(g.randomStart), generateHold)
	default:
		g.addToPattern(p, g.randomColumn(0), generateHold)
	}
	return p
}

func (g *spinnerGenerator) randomColumn(lower int) int {
	initial := g.getRandomColumn(lower, g.totalColumns)
	if g.convertType&ptForceNotStack > 0 {
		return g.findAvailableColumnIn(initial, lower, g.totalColumns, findOpts{}, g.prev)
	}
	return g.findAvailableColumnIn(initial, lower, g.totalColumns, findOpts{})
}

func (g *spinnerGenerator) addToPattern(p *pattern, column int, hold bool) {
	if hold {
		p.add(&hitObject{startTime: g.hitObject.StartTime, duration: float64(g.endTime) - g.hitObject.StartTime, hold: true, column: column})
		return
	}
	p.add(&hitObject{startTime: g.hitObject.StartTime, column: column})
}
