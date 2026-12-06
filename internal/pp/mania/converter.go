package mania

import (
	"math"
	"slices"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

const (
	maxStageKeys       = 10
	maxNotesForDensity = 7
)

// converter ports ManiaBeatmapConverter.
type converter struct {
	bm                  *beatmap.Beatmap
	isForCurrentRuleset bool
	targetColumns       int
	dual                bool
	random              *beatmap.LegacyRandom

	lastPattern   *pattern
	prevNoteTimes []float64
	density       float64
	lastTime      float64
	lastPosition  beatmap.Vec2
	lastStair     patternType

	convDifficulty    float64
	hasConvDifficulty bool
}

func roundF32(x float32) int { return int(math.RoundToEven(float64(x))) }

func newConverter(bm *beatmap.Beatmap, m mods.Mods) *converter {
	d := bm.Difficulty
	c := &converter{
		bm:                  bm,
		isForCurrentRuleset: bm.Mode == beatmap.ModeMania,
		lastPattern:         &pattern{},
		density:             math.MaxInt32,
		lastStair:           ptStair,
	}
	seed := roundF32(d.HP+d.CS)*20 + saturatingInt(float64(d.OD)*41.2) + roundF32(d.AR)
	c.random = beatmap.NewLegacyRandom(int32(seed))
	c.targetColumns = c.columnCount()

	if c.isForCurrentRuleset && c.targetColumns > maxStageKeys {
		c.targetColumns /= 2
		c.dual = true
	}

	// Key mods and Co-op only apply to converts. ManiaRuleset.ConvertFromLegacyMods
	// lists the key mods in ascending order, so the highest one set wins.
	if !c.isForCurrentRuleset {
		for i, k := range [...]mods.Mods{mods.Key1, mods.Key2, mods.Key3, mods.Key4, mods.Key5, mods.Key6, mods.Key7, mods.Key8, mods.Key9} {
			if m.Has(k) {
				c.targetColumns = i + 1
			}
		}
		if m.Has(mods.CP) {
			c.dual = true
		}
	}
	return c
}

func (c *converter) totalColumns() int {
	if c.dual {
		return c.targetColumns * 2
	}
	return c.targetColumns
}

func (c *converter) columnCount() int {
	d := c.bm.Difficulty
	roundedCircleSize := math.RoundToEven(float64(d.CS))

	if c.isForCurrentRuleset {
		return int(math.Max(1, roundedCircleSize))
	}

	roundedOverallDifficulty := math.RoundToEven(float64(d.OD))

	total := len(c.bm.HitObjects)
	if total > 0 {
		endTimeObjects := 0
		for i := range c.bm.HitObjects {
			if !c.bm.HitObjects[i].IsCircle() {
				endTimeObjects++
			}
		}
		percentSpecialObjects := float64(endTimeObjects) / float64(total)

		if percentSpecialObjects < 0.2 {
			return 7
		}
		if percentSpecialObjects < 0.3 || roundedCircleSize >= 5 {
			if roundedOverallDifficulty > 5 {
				return 7
			}
			return 6
		}
		if percentSpecialObjects > 0.6 {
			if roundedOverallDifficulty > 4 {
				return 5
			}
			return 4
		}
	}

	return max(4, min(int(roundedOverallDifficulty)+1, 7))
}

// conversionDifficulty is LegacyPatternGenerator.ConversionDifficulty; it only depends on the beatmap.
func (c *converter) conversionDifficulty() float64 {
	if c.hasConvDifficulty {
		return c.convDifficulty
	}
	objs := c.bm.HitObjects
	var first, last float64
	if len(objs) > 0 {
		first = objs[0].StartTime
		last = objs[len(objs)-1].StartTime
	}
	drainTime := saturatingInt((last - first - c.bm.TotalBreakTime()) / 1000)
	if drainTime == 0 {
		drainTime = 10000
	}

	d := c.bm.Difficulty
	ar := min(max(d.AR, 4), 7)
	hpAr := float64(d.HP + ar)
	v := (hpAr/1.5 + float64(float64(len(objs))/float64(drainTime)*9)) / 38 * 5 / 1.15
	c.convDifficulty = math.Min(v, 12)
	c.hasConvDifficulty = true
	return c.convDifficulty
}

func (c *converter) computeDensity(newNoteTime float64) {
	if len(c.prevNoteTimes) == maxNotesForDensity {
		c.prevNoteTimes = c.prevNoteTimes[1:]
	}
	c.prevNoteTimes = append(c.prevNoteTimes, newNoteTime)
	if n := len(c.prevNoteTimes); n >= 2 {
		c.density = (c.prevNoteTimes[n-1] - c.prevNoteTimes[0]) / float64(n)
	}
}

func (c *converter) recordNote(time float64, position beatmap.Vec2) {
	c.lastTime = time
	c.lastPosition = position
}

// convert is BeatmapConverter.Convert: every object converted in order, then stably sorted by start time.
func (c *converter) convert() []*hitObject {
	var out []*hitObject
	for i := range c.bm.HitObjects {
		out = append(out, c.convertHitObject(&c.bm.HitObjects[i])...)
	}
	slices.SortStableFunc(out, func(a, b *hitObject) int {
		switch {
		case a.startTime < b.startTime:
			return -1
		case a.startTime > b.startTime:
			return 1
		}
		return 0
	})
	return out
}

const objectTypes = beatmap.TypeCircle | beatmap.TypeSlider | beatmap.TypeSpinner | beatmap.TypeHold

func (c *converter) convertHitObject(h *beatmap.HitObject) []*hitObject {
	startTime := h.StartTime
	endTime := h.EndTime
	position := h.Position

	var patterns []*pattern
	isCircleGen, isSliderGen := false, false
	var circleGen *hitCircleGenerator

	switch h.Type & objectTypes {
	case beatmap.TypeCircle:
		if c.isForCurrentRuleset {
			patterns = c.passThrough(h)
			c.recordNote(startTime, position)
		} else {
			c.computeDensity(startTime)
			circleGen = newHitCircleGenerator(c, h, c.lastTime, c.lastPosition, c.density, c.lastStair)
			c.recordNote(startTime, position)
			patterns = []*pattern{circleGen.generate()}
			isCircleGen = true
		}

	case beatmap.TypeSlider:
		if c.isForCurrentRuleset {
			patterns = c.passThrough(h)
			c.recordNote(startTime, position)
		} else {
			gen := newSliderGenerator(c, h)
			for i := 0; i <= gen.spanCount; i++ {
				time := h.StartTime + float64(gen.segmentDuration*i)
				c.recordNote(time, position)
				c.computeDensity(time)
			}
			patterns = gen.generate()
			isSliderGen = true
		}

	case beatmap.TypeSpinner:
		gen := newSpinnerGenerator(c, h)
		c.recordNote(endTime, beatmap.Vec2{X: 256, Y: 192})
		c.computeDensity(endTime)
		patterns = []*pattern{gen.generate()}

	case beatmap.TypeHold:
		patterns = c.passThrough(h)
		c.recordNote(endTime, position)
		c.computeDensity(endTime)

	default:
		panic(conversionError("invalid legacy object type"))
	}

	var out []*hitObject
	for _, p := range patterns {
		if isCircleGen {
			c.lastStair = circleGen.stairType
		}
		if isCircleGen || isSliderGen {
			c.lastPattern = p
		}
		out = append(out, p.objects...)
	}
	return out
}

// passThrough ports PassThroughPatternGenerator.
func (c *converter) passThrough(h *beatmap.HitObject) []*pattern {
	g := newGenerator(c, h)
	column := g.getColumn(h.Position.X, false)
	p := &pattern{}
	if h.IsCircle() {
		p.add(&hitObject{startTime: h.StartTime, column: column})
	} else {
		p.add(&hitObject{startTime: h.StartTime, duration: h.Duration(), hold: true, column: column})
	}
	return []*pattern{p}
}
