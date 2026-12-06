package mania

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
)

// hitCircleGenerator ports HitCirclePatternGenerator.
type hitCircleGenerator struct {
	generator
	stairType   patternType
	convertType patternType
}

func newHitCircleGenerator(c *converter, h *beatmap.HitObject, previousTime float64, previousPosition beatmap.Vec2, density float64, lastStair patternType) *hitCircleGenerator {
	g := &hitCircleGenerator{generator: newGenerator(c, h), stairType: lastStair}

	timingPoint := c.bm.TimingPointAt(h.StartTime)
	effectPoint := c.bm.EffectPointAt(h.StartTime)

	positionSeparation := h.Position.Sub(previousPosition).Len()
	timeSeparation := h.StartTime - previousTime

	switch {
	case timeSeparation <= 80:
		g.convertType |= ptForceNotStack | ptKeepSingle
	case timeSeparation <= 95:
		g.convertType |= ptForceNotStack | ptKeepSingle | lastStair
	case timeSeparation <= 105:
		g.convertType |= ptForceNotStack | ptLowProbability
	case timeSeparation <= 125:
		g.convertType |= ptForceNotStack
	case timeSeparation <= 135 && positionSeparation < 20:
		g.convertType |= ptCycle | ptKeepSingle
	case timeSeparation <= 150 && positionSeparation < 20:
		g.convertType |= ptForceStack | ptLowProbability
	case positionSeparation < 20 && density >= timingPoint.BeatLength/2.5:
		g.convertType |= ptReverse | ptLowProbability
	case density < timingPoint.BeatLength/2.5 || effectPoint.KiaiMode:
	default:
		g.convertType |= ptLowProbability
	}

	if !g.convertType.has(ptKeepSingle) {
		if hasSample(h.Samples, beatmap.SampleFinish) && g.totalColumns != 8 {
			g.convertType |= ptMirror
		} else if hasSample(h.Samples, beatmap.SampleClap) {
			g.convertType |= ptGathered
		}
	}
	return g
}

func (g *hitCircleGenerator) generate() *pattern {
	p := g.generateCore()
	for _, obj := range p.objects {
		if g.convertType.has(ptStair) && obj.column == g.totalColumns-1 {
			g.stairType = ptReverseStair
		}
		if g.convertType.has(ptReverseStair) && obj.column == g.randomStart {
			g.stairType = ptStair
		}
	}
	return p
}

func (g *hitCircleGenerator) generateCore() *pattern {
	p := &pattern{}

	if g.totalColumns == 1 {
		g.addToPattern(p, 0)
		return p
	}

	lastColumn := 0
	if len(g.prev.objects) > 0 {
		lastColumn = g.prev.objects[0].column
	}

	if g.convertType.has(ptReverse) && len(g.prev.objects) > 0 {
		for i := g.randomStart; i < g.totalColumns; i++ {
			if g.prev.columnHasObject(i) {
				g.addToPattern(p, g.randomStart+g.totalColumns-i-1)
			}
		}
		return p
	}

	if g.convertType.has(ptCycle) && len(g.prev.objects) == 1 &&
		(g.totalColumns != 8 || lastColumn != 0) &&
		(g.totalColumns%2 == 0 || lastColumn != g.totalColumns/2) {
		g.addToPattern(p, g.randomStart+g.totalColumns-lastColumn-1)
		return p
	}

	if g.convertType.has(ptForceStack) && len(g.prev.objects) > 0 {
		for i := g.randomStart; i < g.totalColumns; i++ {
			if g.prev.columnHasObject(i) {
				g.addToPattern(p, i)
			}
		}
		return p
	}

	if len(g.prev.objects) == 1 {
		if g.convertType.has(ptStair) {
			targetColumn := lastColumn + 1
			if targetColumn == g.totalColumns {
				targetColumn = g.randomStart
			}
			g.addToPattern(p, targetColumn)
			return p
		}

		if g.convertType.has(ptReverseStair) {
			targetColumn := lastColumn - 1
			if targetColumn == g.randomStart-1 {
				targetColumn = g.totalColumns - 1
			}
			g.addToPattern(p, targetColumn)
			return p
		}
	}

	if g.convertType.has(ptKeepSingle) {
		return g.generateRandomNotes(1)
	}

	cd := g.conversionDifficulty()

	if g.convertType.has(ptMirror) {
		switch {
		case cd > 6.5:
			return g.generateRandomPatternWithMirrored(0.12, 0.38, 0.12)
		case cd > 4:
			return g.generateRandomPatternWithMirrored(0.12, 0.17, 0)
		}
		return g.generateRandomPatternWithMirrored(0.12, 0, 0)
	}

	lowProbability := g.convertType.has(ptLowProbability)
	switch {
	case cd > 6.5:
		if lowProbability {
			return g.generateRandomPattern(0.78, 0.42, 0, 0)
		}
		return g.generateRandomPattern(1, 0.62, 0, 0)
	case cd > 4:
		if lowProbability {
			return g.generateRandomPattern(0.35, 0.08, 0, 0)
		}
		return g.generateRandomPattern(0.52, 0.15, 0, 0)
	case cd > 2:
		if lowProbability {
			return g.generateRandomPattern(0.18, 0, 0, 0)
		}
		return g.generateRandomPattern(0.45, 0, 0, 0)
	}
	return g.generateRandomPattern(0, 0, 0, 0)
}

func (g *hitCircleGenerator) generateRandomNotes(noteCount int) *pattern {
	p := &pattern{}

	allowStacking := !g.convertType.has(ptForceNotStack)
	if !allowStacking {
		noteCount = min(noteCount, g.totalColumns-g.randomStart-g.prev.columnWithObjects())
	}

	getNextColumn := func(last int) int {
		if g.convertType.has(ptGathered) {
			last++
			if last == g.totalColumns {
				last = g.randomStart
			}
			return last
		}
		return g.getRandomColumn(g.randomStart, g.totalColumns)
	}

	nextColumn := g.getColumn(g.hitObject.Position.X, true)
	for range max(noteCount, 0) {
		if allowStacking {
			nextColumn = g.findAvailableColumn(nextColumn, findOpts{next: getNextColumn}, p)
		} else {
			nextColumn = g.findAvailableColumn(nextColumn, findOpts{next: getNextColumn}, p, g.prev)
		}
		g.addToPattern(p, nextColumn)
	}
	return p
}

func (g *hitCircleGenerator) hasSpecialColumn() bool {
	return hasSample(g.hitObject.Samples, beatmap.SampleClap) && hasSample(g.hitObject.Samples, beatmap.SampleFinish)
}

func (g *hitCircleGenerator) generateRandomPattern(p2, p3, p4, p5 float64) *pattern {
	p := &pattern{}
	p.addPattern(g.generateRandomNotes(g.getRandomNoteCountFor(p2, p3, p4, p5)))
	if g.randomStart > 0 && g.hasSpecialColumn() {
		g.addToPattern(p, 0)
	}
	return p
}

func (g *hitCircleGenerator) generateRandomPatternWithMirrored(centreProbability, p2, p3 float64) *pattern {
	if g.convertType.has(ptForceNotStack) {
		return g.generateRandomPattern(0.5+p2/2, p2, (p2+p3)/2, p3)
	}

	p := &pattern{}

	noteCount, addToCentre := g.getRandomNoteCountMirrored(centreProbability, p2, p3)

	columnLimit := g.totalColumns
	if columnLimit%2 != 0 {
		columnLimit--
	}
	columnLimit /= 2
	nextColumn := g.getRandomColumn(g.randomStart, columnLimit)

	for range noteCount {
		nextColumn = g.findAvailableColumnIn(nextColumn, g.randomStart, columnLimit, findOpts{}, p)
		g.addToPattern(p, nextColumn)
		g.addToPattern(p, g.randomStart+g.totalColumns-nextColumn-1)
	}

	if addToCentre {
		g.addToPattern(p, g.totalColumns/2)
	}
	if g.randomStart > 0 && g.hasSpecialColumn() {
		g.addToPattern(p, 0)
	}
	return p
}

func (g *hitCircleGenerator) getRandomNoteCountFor(p2, p3, p4, p5 float64) int {
	switch g.totalColumns {
	case 2:
		p2, p3, p4, p5 = 0, 0, 0, 0
	case 3:
		p2 = math.Min(p2, 0.1)
		p3, p4, p5 = 0, 0, 0
	case 4:
		p2 = math.Min(p2, 0.23)
		p3 = math.Min(p3, 0.04)
		p4, p5 = 0, 0
	case 5:
		p3 = math.Min(p3, 0.15)
		p4 = math.Min(p4, 0.03)
		p5 = 0
	}

	if hasSample(g.hitObject.Samples, beatmap.SampleClap) {
		p2 = 1
	}

	return g.getRandomNoteCount(p2, p3, p4, p5, 0)
}

func (g *hitCircleGenerator) getRandomNoteCountMirrored(centreProbability, p2, p3 float64) (int, bool) {
	switch g.totalColumns {
	case 2:
		centreProbability, p2, p3 = 0, 0, 0
	case 3:
		centreProbability = math.Min(centreProbability, 0.03)
		p2, p3 = 0, 0
	case 4:
		centreProbability = 0
		// Stable requires rngValue > x, which is an inverse-probability; convert to and from it around the scaling.
		p2 = 1 - math.Max((1-p2)*2, 0.8)
		p3 = 0
	case 5:
		centreProbability = math.Min(centreProbability, 0.03)
		p3 = 0
	case 6:
		centreProbability = 0
		p2 = 1 - math.Max((1-p2)*2, 0.5)
		p3 = 1 - math.Max((1-p3)*2, 0.85)
	}

	// Stable allowed values above 1 (a negative probability).
	p2 = clampF64(p2, 0, 1)
	p3 = clampF64(p3, 0, 1)

	centreVal := g.random.NextDouble()
	noteCount := g.getRandomNoteCount(p2, p3, 0, 0, 0)

	addToCentre := g.totalColumns%2 != 0 && noteCount != 3 && centreVal > 1-centreProbability
	return noteCount, addToCentre
}

func (g *hitCircleGenerator) addToPattern(p *pattern, column int) {
	p.add(&hitObject{startTime: g.hitObject.StartTime, column: column})
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
