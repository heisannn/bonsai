package mania

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
)

// sliderGenerator ports SliderPatternGenerator.
type sliderGenerator struct {
	generator
	startTime       int
	endTime         int
	segmentDuration int
	spanCount       int
	convertType     patternType
}

func newSliderGenerator(c *converter, h *beatmap.HitObject) *sliderGenerator {
	g := &sliderGenerator{generator: newGenerator(c, h)}

	if !c.bm.EffectPointAt(h.StartTime).KiaiMode {
		g.convertType = ptLowProbability
	}

	timingPoint := c.bm.TimingPointAt(h.StartTime)
	beatLength := precisionAdjustedBeatLength(h.Slider.SliderVelocityMultiplier, timingPoint.BeatLength)

	g.spanCount = h.Slider.SpanCount()
	g.startTime = int(math.RoundToEven(h.StartTime))

	distance := 0.0
	if h.Slider.Path.ExpectedDistance != nil {
		distance = *h.Slider.Path.ExpectedDistance
	}

	// This matches stable's calculation.
	g.endTime = saturatingInt(math.Floor(float64(g.startTime) + float64(distance*beatLength*float64(g.spanCount)*0.01/c.bm.Difficulty.SliderMultiplier)))
	g.segmentDuration = (g.endTime - g.startTime) / g.spanCount
	return g
}

// precisionAdjustedBeatLength is LegacyRulesetExtensions.GetPrecisionAdjustedBeatLength for mania.
func precisionAdjustedBeatLength(sliderVelocityMultiplier, beatLength float64) float64 {
	sliderVelocityAsBeatLength := -100 / sliderVelocityMultiplier
	bpmMultiplier := 1.0
	if sliderVelocityAsBeatLength < 0 {
		bpmMultiplier = float64(min(max(float32(-sliderVelocityAsBeatLength), 10), 10000)) / 100.0
	}
	return beatLength * bpmMultiplier
}

func (g *sliderGenerator) generate() []*pattern {
	original := g.generateCore()

	if len(original.objects) == 1 {
		return []*pattern{original}
	}

	intermediate := &pattern{}
	endTimePattern := &pattern{}
	for _, obj := range original.objects {
		if g.endTime != int(math.RoundToEven(obj.endTime())) {
			intermediate.add(obj)
		} else {
			endTimePattern.add(obj)
		}
	}
	return []*pattern{intermediate, endTimePattern}
}

func (g *sliderGenerator) generateCore() *pattern {
	if g.totalColumns == 1 {
		p := &pattern{}
		g.addToPattern(p, 0, g.startTime, g.endTime)
		return p
	}

	if g.spanCount > 1 {
		if g.segmentDuration <= 90 {
			return g.generateRandomHoldNotes(g.startTime, 1)
		}

		if g.segmentDuration <= 120 {
			g.convertType |= ptForceNotStack
			return g.generateRandomNotes(g.startTime, g.spanCount+1)
		}

		if g.segmentDuration <= 160 {
			return g.generateStair(g.startTime)
		}

		if g.segmentDuration <= 200 && g.conversionDifficulty() > 3 {
			return g.generateRandomMultipleNotes(g.startTime)
		}

		duration := float64(g.endTime - g.startTime)
		if duration >= 4000 {
			return g.generateNRandomNotes(g.startTime, 0.23, 0, 0)
		}

		if g.segmentDuration > 400 && g.spanCount < g.totalColumns-1-g.randomStart {
			return g.generateTiledHoldNotes(g.startTime)
		}

		return g.generateHoldAndNormalNotes(g.startTime)
	}

	if g.segmentDuration <= 110 {
		if g.prev.columnWithObjects() < g.totalColumns {
			g.convertType |= ptForceNotStack
		} else {
			g.convertType &^= ptForceNotStack
		}
		n := 2
		if g.segmentDuration < 80 {
			n = 1
		}
		return g.generateRandomNotes(g.startTime, n)
	}

	cd := g.conversionDifficulty()
	lowProbability := g.convertType.has(ptLowProbability)

	switch {
	case cd > 6.5:
		if lowProbability {
			return g.generateNRandomNotes(g.startTime, 0.78, 0.3, 0)
		}
		return g.generateNRandomNotes(g.startTime, 0.85, 0.36, 0.03)
	case cd > 4:
		if lowProbability {
			return g.generateNRandomNotes(g.startTime, 0.43, 0.08, 0)
		}
		return g.generateNRandomNotes(g.startTime, 0.56, 0.18, 0)
	case cd > 2.5:
		if lowProbability {
			return g.generateNRandomNotes(g.startTime, 0.3, 0, 0)
		}
		return g.generateNRandomNotes(g.startTime, 0.37, 0.08, 0)
	}

	if lowProbability {
		return g.generateNRandomNotes(g.startTime, 0.17, 0, 0)
	}
	return g.generateNRandomNotes(g.startTime, 0.27, 0, 0)
}

func (g *sliderGenerator) generateRandomHoldNotes(startTime, noteCount int) *pattern {
	p := &pattern{}

	usableColumns := g.totalColumns - g.randomStart - g.prev.columnWithObjects()
	nextColumn := g.getRandomColumn(g.randomStart, g.totalColumns)

	for i := 0; i < min(usableColumns, noteCount); i++ {
		nextColumn = g.findAvailableColumn(nextColumn, findOpts{}, p, g.prev)
		g.addToPattern(p, nextColumn, startTime, g.endTime)
	}

	// This can't be combined with the above loop due to RNG
	for i := 0; i < noteCount-usableColumns; i++ {
		nextColumn = g.findAvailableColumn(nextColumn, findOpts{}, p)
		g.addToPattern(p, nextColumn, startTime, g.endTime)
	}

	return p
}

func (g *sliderGenerator) generateRandomNotes(startTime, noteCount int) *pattern {
	p := &pattern{}

	nextColumn := g.getColumn(g.hitObject.Position.X, true)
	if g.convertType.has(ptForceNotStack) && g.prev.columnWithObjects() < g.totalColumns {
		nextColumn = g.findAvailableColumn(nextColumn, findOpts{}, g.prev)
	}

	lastColumn := nextColumn
	notLast := func(c int) bool { return c != lastColumn }

	for range noteCount {
		g.addToPattern(p, nextColumn, startTime, startTime)
		nextColumn = g.findAvailableColumn(nextColumn, findOpts{validation: notLast})
		lastColumn = nextColumn
		startTime += g.segmentDuration
	}

	return p
}

func (g *sliderGenerator) generateStair(startTime int) *pattern {
	p := &pattern{}

	column := g.getColumn(g.hitObject.Position.X, true)
	increasing := g.random.NextDouble() > 0.5

	for i := 0; i <= g.spanCount; i++ {
		g.addToPattern(p, column, startTime, startTime)
		startTime += g.segmentDuration

		if increasing {
			if column >= g.totalColumns-1 {
				increasing = false
				column--
			} else {
				column++
			}
		} else {
			if column <= g.randomStart {
				increasing = true
				column++
			} else {
				column--
			}
		}
	}

	return p
}

func (g *sliderGenerator) generateRandomMultipleNotes(startTime int) *pattern {
	p := &pattern{}

	legacy := 0
	if g.totalColumns >= 4 && g.totalColumns <= 8 {
		legacy = 1
	}
	interval := g.getRandomColumn(1, g.totalColumns-legacy)

	nextColumn := g.getColumn(g.hitObject.Position.X, true)

	for i := 0; i <= g.spanCount; i++ {
		g.addToPattern(p, nextColumn, startTime, startTime)

		nextColumn += interval
		if nextColumn >= g.totalColumns-g.randomStart {
			nextColumn = nextColumn - g.totalColumns - g.randomStart + legacy
		}
		nextColumn += g.randomStart

		if g.totalColumns > 2 {
			g.addToPattern(p, nextColumn, startTime, startTime)
		}

		nextColumn = g.getRandomColumn(g.randomStart, g.totalColumns)
		startTime += g.segmentDuration
	}

	return p
}

func isDoubleSample(s []beatmap.Sample) bool {
	return hasSample(s, beatmap.SampleClap, beatmap.SampleFinish)
}

func (g *sliderGenerator) generateNRandomNotes(startTime int, p2, p3, p4 float64) *pattern {
	switch g.totalColumns {
	case 2:
		p2, p3, p4 = 0, 0, 0
	case 3:
		p2 = math.Min(p2, 0.1)
		p3, p4 = 0, 0
	case 4:
		p2 = math.Min(p2, 0.3)
		p3 = math.Min(p3, 0.04)
		p4 = 0
	case 5:
		p2 = math.Min(p2, 0.34)
		p3 = math.Min(p3, 0.1)
		p4 = math.Min(p4, 0.03)
	}

	canGenerateTwoNotes := !g.convertType.has(ptLowProbability)
	canGenerateTwoNotes = canGenerateTwoNotes && (isDoubleSample(g.hitObject.Samples) || isDoubleSample(g.sampleInfoListAt(g.startTime)))

	if canGenerateTwoNotes {
		p2 = 1
	}

	return g.generateRandomHoldNotes(startTime, g.getRandomNoteCount(p2, p3, p4, 0, 0))
}

func (g *sliderGenerator) generateTiledHoldNotes(startTime int) *pattern {
	p := &pattern{}

	columnRepeat := min(g.spanCount, g.totalColumns)

	endTime := startTime + g.segmentDuration*g.spanCount

	nextColumn := g.getColumn(g.hitObject.Position.X, true)
	if g.convertType.has(ptForceNotStack) && g.prev.columnWithObjects() < g.totalColumns {
		nextColumn = g.findAvailableColumn(nextColumn, findOpts{}, g.prev)
	}

	for range columnRepeat {
		nextColumn = g.findAvailableColumn(nextColumn, findOpts{}, p)
		g.addToPattern(p, nextColumn, startTime, endTime)
		startTime += g.segmentDuration
	}

	return p
}

func (g *sliderGenerator) generateHoldAndNormalNotes(startTime int) *pattern {
	p := &pattern{}

	holdColumn := g.getColumn(g.hitObject.Position.X, true)
	if g.convertType.has(ptForceNotStack) && g.prev.columnWithObjects() < g.totalColumns {
		holdColumn = g.findAvailableColumn(holdColumn, findOpts{}, g.prev)
	}

	g.addToPattern(p, holdColumn, startTime, g.endTime)

	nextColumn := g.getRandomColumn(g.randomStart, g.totalColumns)
	var noteCount int
	switch cd := g.conversionDifficulty(); {
	case cd > 6.5:
		noteCount = g.getRandomNoteCount(0.63, 0, 0, 0, 0)
	case cd > 4:
		p2 := 0.45
		if g.totalColumns < 6 {
			p2 = 0.12
		}
		noteCount = g.getRandomNoteCount(p2, 0, 0, 0, 0)
	case cd > 2.5:
		p2 := 0.24
		if g.totalColumns < 6 {
			p2 = 0
		}
		noteCount = g.getRandomNoteCount(p2, 0, 0, 0, 0)
	default:
		noteCount = 0
	}
	noteCount = min(g.totalColumns-1, noteCount)

	ignoreHead := !hasSample(g.sampleInfoListAt(startTime), beatmap.SampleWhistle, beatmap.SampleFinish, beatmap.SampleClap)

	rowPattern := &pattern{}
	notHold := func(c int) bool { return c != holdColumn }

	for i := 0; i <= g.spanCount; i++ {
		if !(ignoreHead && startTime == g.startTime) {
			for range noteCount {
				nextColumn = g.findAvailableColumn(nextColumn, findOpts{validation: notHold}, rowPattern)
				g.addToPattern(rowPattern, nextColumn, startTime, startTime)
			}
		}

		p.addPattern(rowPattern)
		rowPattern.clear()

		startTime += g.segmentDuration
	}

	return p
}

func (g *sliderGenerator) sampleInfoListAt(time int) []beatmap.Sample {
	index := 0
	if g.segmentDuration != 0 {
		index = (time - g.startTime) / g.segmentDuration
	}
	nodes := g.hitObject.Slider.NodeSamples
	if index < 0 || index >= len(nodes) {
		// Enumerable.First on an empty sequence (or Skip with a negative count reaching past the end) throws.
		if index < 0 && len(nodes) > 0 {
			return nodes[0]
		}
		panic(conversionError("no node samples at time"))
	}
	return nodes[index]
}

func (g *sliderGenerator) addToPattern(p *pattern, column, startTime, endTime int) {
	if startTime == endTime {
		_ = g.sampleInfoListAt(startTime) // the note's samples; looked up for the same failure modes
		p.add(&hitObject{startTime: float64(startTime), column: column})
		return
	}
	p.add(&hitObject{startTime: float64(startTime), duration: float64(endTime - startTime), hold: true, column: column})
}
