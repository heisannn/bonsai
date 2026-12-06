// Package catch ports osu!lazer's osu!catch beatmap conversion, difficulty
// calculator and performance calculator.
//
// Positions are float32 and times float64, as in lazer. Every product that
// feeds an addition is wrapped in float32()/float64() so Go cannot fuse it
// into an FMA on arm64 (.NET never does).
package catch

import (
	"math"
	"slices"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

const (
	playfieldWidth = 512 // CatchPlayfield.WIDTH

	catcherBaseSize         = 106.75 // Catcher.BASE_SIZE
	catcherAllowedRange     = 0.8    // Catcher.ALLOWED_CATCH_RANGE
	catcherBaseDashSpeed    = 1.0    // Catcher.BASE_DASH_SPEED
	rngSeed                 = 1337   // CatchBeatmapProcessor.RNG_SEED
	juiceStreamBaseDistance = 100    // JuiceStream.base_scoring_distance
	tailLeniency            = -36    // SliderEventGenerator.TAIL_LENIENCY
	maxSliderLength         = 100000 // SliderEventGenerator max_length
)

type objectKind int

const (
	kindFruit objectKind = iota
	kindDroplet
	kindTinyDroplet
	kindBanana
	kindJuiceStream
	kindBananaShower
)

// catchObject is a CatchHitObject. Fruit, Droplet, TinyDroplet and Banana are
// palpable; JuiceStream and BananaShower only hold nested objects.
type catchObject struct {
	kind      objectKind
	startTime float64
	originalX float32
	xOffset   float32

	hyperDash           bool
	distanceToHyperDash float32

	nested []*catchObject

	lastControlPointX float32
}

func (o *catchObject) palpable() bool {
	return o.kind != kindJuiceStream && o.kind != kindBananaShower
}

func (o *catchObject) effectiveX() float32 {
	return clampF32(o.originalX+o.xOffset, 0, playfieldWidth)
}

// applyDifficultyMods applies the IApplicableToDifficulty mods that change CS or AR.
func applyDifficultyMods(d beatmap.Difficulty, m mods.Mods) beatmap.Difficulty {
	if m.Has(mods.EZ) {
		d.CS = float32(d.CS * 0.5)
		d.AR = float32(d.AR * 0.5)
	}
	if m.Has(mods.HR) {
		d.CS = min(float32(d.CS*1.3), 10)
		d.AR = min(float32(d.AR*1.4), 10)
	}
	return d
}

// playableObjects is WorkingBeatmap.GetPlayableBeatmap for the catch ruleset:
// convert, apply defaults (nested objects) and post-process (offsets, hyperdash).
func playableObjects(bm *beatmap.Beatmap, diff beatmap.Difficulty, hardRock bool) []*catchObject {
	objects := make([]*catchObject, 0, len(bm.HitObjects))
	for i := range bm.HitObjects {
		h := &bm.HitObjects[i]
		switch {
		case h.Slider != nil:
			objects = append(objects, newJuiceStream(bm, h, diff))
		case h.IsSpinner() || h.IsHold():
			objects = append(objects, newBananaShower(h))
		default:
			objects = append(objects, &catchObject{kind: kindFruit, startTime: h.StartTime, originalX: h.Position.X})
		}
	}
	applyPositionOffsets(objects, hardRock)
	initialiseHyperDash(objects, diff)
	return objects
}

type sliderEventType int

const (
	eventTick sliderEventType = iota
	eventLegacyLastTick
	eventHead
	eventTail
	eventRepeat
)

type sliderEvent struct {
	typ          sliderEventType
	time         float64
	pathProgress float64
}

func newJuiceStream(bm *beatmap.Beatmap, h *beatmap.HitObject, diff beatmap.Difficulty) *catchObject {
	s := h.Slider
	path := s.Path
	js := &catchObject{kind: kindJuiceStream, startTime: h.StartTime, originalX: h.Position.X}
	if cps := path.ControlPoints; len(cps) > 0 {
		js.lastControlPointX = cps[len(cps)-1].Position.X
	}

	tickDistanceMultiplier := 1.0
	if bm.FormatVersion < 8 {
		tickDistanceMultiplier = 1 / bm.DifficultyPointAt(h.StartTime).SliderVelocity
	}

	timingPoint := bm.TimingPointAt(h.StartTime)
	velocity := juiceStreamBaseDistance * diff.SliderMultiplier / precisionAdjustedBeatLength(s.SliderVelocityMultiplier, timingPoint.BeatLength)
	scoringDistance := velocity * timingPoint.BeatLength
	tickDistance := scoringDistance / diff.SliderTickRate * tickDistanceMultiplier

	spanCount := s.SpanCount()
	duration := float64(spanCount) * path.Distance() / velocity
	spanDuration := duration / float64(spanCount)

	x := js.effectiveX()
	posX := func(progress float64) float32 { return x + path.PositionAt(progress).X }

	var last *sliderEvent
	for _, e := range sliderEvents(h.StartTime, spanDuration, velocity, tickDistance, path.Distance(), spanCount) {
		if last != nil {
			sinceLastTick := float64(csInt(e.time) - csInt(last.time))
			if sinceLastTick > 80 {
				timeBetweenTiny := sinceLastTick
				for timeBetweenTiny > 100 {
					timeBetweenTiny /= 2
				}
				for t := timeBetweenTiny; t < sinceLastTick; t += timeBetweenTiny {
					progress := last.pathProgress + float64((t/sinceLastTick)*(e.pathProgress-last.pathProgress))
					js.nested = append(js.nested, &catchObject{kind: kindTinyDroplet, startTime: t + last.time, originalX: posX(progress)})
				}
			}
		}
		last = &e

		switch e.typ {
		case eventTick:
			js.nested = append(js.nested, &catchObject{kind: kindDroplet, startTime: e.time, originalX: posX(e.pathProgress)})
		case eventHead, eventTail, eventRepeat:
			js.nested = append(js.nested, &catchObject{kind: kindFruit, startTime: e.time, originalX: posX(e.pathProgress)})
		}
	}

	slices.SortStableFunc(js.nested, func(a, b *catchObject) int { return compareTime(a.startTime, b.startTime) })
	return js
}

// precisionAdjustedBeatLength is LegacyRulesetExtensions.GetPrecisionAdjustedBeatLength for "fruits".
func precisionAdjustedBeatLength(sliderVelocityMultiplier, beatLength float64) float64 {
	sliderVelocityAsBeatLength := -100 / sliderVelocityMultiplier
	bpmMultiplier := 1.0
	if sliderVelocityAsBeatLength < 0 {
		bpmMultiplier = float64(clampF32(float32(-sliderVelocityAsBeatLength), 10, 1000)) / 100.0
	}
	return beatLength * bpmMultiplier
}

// sliderEvents is SliderEventGenerator.Generate.
func sliderEvents(startTime, spanDuration, velocity, tickDistance, totalDistance float64, spanCount int) []sliderEvent {
	length := math.Min(maxSliderLength, totalDistance)
	tickDistance = clampF64(tickDistance, 0, length)
	minDistanceFromEnd := velocity * 10

	events := []sliderEvent{{typ: eventHead, time: startTime, pathProgress: 0}}

	for span := 0; span < spanCount; span++ {
		spanStartTime := startTime + float64(float64(span)*spanDuration)
		reversed := span%2 == 1

		if tickDistance != 0 {
			var ticks []sliderEvent
			for d := tickDistance; d <= length; d += tickDistance {
				if d >= length-minDistanceFromEnd {
					break
				}
				pathProgress := d / length
				timeProgress := pathProgress
				if reversed {
					timeProgress = 1 - pathProgress
				}
				ticks = append(ticks, sliderEvent{typ: eventTick, time: spanStartTime + float64(timeProgress*spanDuration), pathProgress: pathProgress})
			}
			if reversed {
				slices.Reverse(ticks)
			}
			events = append(events, ticks...)
		}

		if span < spanCount-1 {
			events = append(events, sliderEvent{typ: eventRepeat, time: spanStartTime + spanDuration, pathProgress: float64((span + 1) % 2)})
		}
	}

	totalDuration := float64(spanCount) * spanDuration
	finalSpanStartTime := startTime + float64(float64(spanCount-1)*spanDuration)

	legacyLastTickTime := math.Max(startTime+totalDuration/2, (finalSpanStartTime+spanDuration)+tailLeniency)
	legacyLastTickProgress := (legacyLastTickTime - finalSpanStartTime) / spanDuration
	if spanCount%2 == 0 {
		legacyLastTickProgress = 1 - legacyLastTickProgress
	}

	return append(events,
		sliderEvent{typ: eventLegacyLastTick, time: legacyLastTickTime, pathProgress: legacyLastTickProgress},
		sliderEvent{typ: eventTail, time: startTime + totalDuration, pathProgress: float64(spanCount % 2)},
	)
}

func newBananaShower(h *beatmap.HitObject) *catchObject {
	bs := &catchObject{kind: kindBananaShower, startTime: h.StartTime}

	// Int truncation added to match osu!stable.
	startTime := csInt(h.StartTime)
	endTime := csInt(h.EndTime)
	spacing := float32(h.EndTime - h.StartTime)
	for spacing > 100 {
		spacing /= 2
	}
	if spacing <= 0 {
		return bs
	}
	for t := float32(startTime); t <= float32(endTime); t += spacing {
		bs.nested = append(bs.nested, &catchObject{kind: kindBanana, startTime: float64(t)})
	}
	return bs
}

// applyPositionOffsets is CatchBeatmapProcessor.ApplyPositionOffsets without initialiseHyperDash.
func applyPositionOffsets(objects []*catchObject, hardRock bool) {
	rng := beatmap.NewLegacyRandom(rngSeed)

	var lastPosition *float32
	lastStartTime := 0.0

	for _, obj := range objects {
		obj.xOffset = 0

		switch obj.kind {
		case kindFruit:
			if hardRock {
				applyHardRockOffset(obj, &lastPosition, &lastStartTime, rng)
			}

		case kindBananaShower:
			for _, banana := range obj.nested {
				banana.xOffset = float32(rng.NextDouble() * playfieldWidth)
				rng.Next() // banana type
				rng.Next() // banana rotation
				rng.Next() // banana colour
			}

		case kindJuiceStream:
			// Stable used the last control point rather than the computed path end.
			p := obj.originalX + obj.lastControlPointX
			lastPosition = &p
			// Stable used the start time rather than the end time.
			lastStartTime = obj.startTime

			for _, nested := range obj.nested {
				nested.xOffset = 0
				switch nested.kind {
				case kindTinyDroplet:
					nested.xOffset = clampF32(float32(rng.NextRange(-20, 20)), -nested.originalX, playfieldWidth-nested.originalX)
				case kindDroplet:
					rng.Next() // droplet rotation
				}
			}
		}
	}
}

func applyHardRockOffset(obj *catchObject, lastPosition **float32, lastStartTime *float64, rng *beatmap.LegacyRandom) {
	offsetPosition := obj.originalX
	startTime := obj.startTime

	// Stable also re-seeds the reference when the last position is exactly zero.
	if *lastPosition == nil || **lastPosition == 0 {
		*lastPosition = &offsetPosition
		*lastStartTime = startTime
		return
	}

	positionDiff := offsetPosition - **lastPosition
	// Stable calculated time deltas as ints.
	timeDiff := csInt(startTime - *lastStartTime)

	if timeDiff > 1000 {
		*lastPosition = &offsetPosition
		*lastStartTime = startTime
		return
	}

	if positionDiff == 0 {
		applyRandomOffset(&offsetPosition, float64(timeDiff)/4, rng)
		obj.xOffset = offsetPosition - obj.originalX
		return
	}

	if float32(math.Abs(float64(positionDiff))) < float32(timeDiff/3) {
		applyOffset(&offsetPosition, positionDiff)
	}

	obj.xOffset = offsetPosition - obj.originalX
	*lastPosition = &offsetPosition
	*lastStartTime = startTime
}

func applyRandomOffset(position *float32, maxOffset float64, rng *beatmap.LegacyRandom) {
	right := rng.NextBool()
	rand := min(20, float32(rng.NextRangeF(0, math.Max(0, maxOffset))))

	if right {
		if *position+rand <= playfieldWidth {
			*position += rand
		} else {
			*position -= rand
		}
	} else {
		if *position-rand >= 0 {
			*position -= rand
		} else {
			*position += rand
		}
	}
}

func applyOffset(position *float32, amount float32) {
	if amount > 0 {
		if *position+amount < playfieldWidth {
			*position += amount
		}
	} else {
		if *position+amount > 0 {
			*position += amount
		}
	}
}

// palpableObjects is CatchBeatmap.GetPalpableObjects: every palpable object
// and nested object, stably sorted by start time.
func palpableObjects(objects []*catchObject, keep func(*catchObject) bool) []*catchObject {
	var out []*catchObject
	for _, obj := range objects {
		if obj.palpable() && keep(obj) {
			out = append(out, obj)
		}
		for _, n := range obj.nested {
			if n.palpable() && keep(n) {
				out = append(out, n)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *catchObject) int { return compareTime(a.startTime, b.startTime) })
	return out
}

func initialiseHyperDash(objects []*catchObject, diff beatmap.Difficulty) {
	palpable := palpableObjects(objects, func(o *catchObject) bool { return o.kind == kindFruit || o.kind == kindDroplet })

	halfCatcherWidth := float64(catchWidth(diff.CS) / 2)
	// osu!stable calculated hyperdashes using the full catcher size, excluding the margins.
	halfCatcherWidth /= float64(float32(catcherAllowedRange))

	// 1/4th of a frame of grace time, evaluated in float like the C# constant.
	frame := float32(1000)
	frame = frame / float32(60) / float32(4)

	lastDirection := 0
	lastExcess := halfCatcherWidth

	for i := 0; i < len(palpable)-1; i++ {
		current := palpable[i]
		next := palpable[i+1]

		current.hyperDash = false
		current.distanceToHyperDash = 0

		thisDirection := -1
		if next.effectiveX() > current.effectiveX() {
			thisDirection = 1
		}

		timeToNext := float64(float32(csInt(next.startTime)-csInt(current.startTime)) - frame)
		excess := halfCatcherWidth
		if lastDirection == thisDirection {
			excess = lastExcess
		}
		distanceToNext := float64(float32(math.Abs(float64(next.effectiveX()-current.effectiveX())))) - excess
		distanceToHyper := float32(float64(timeToNext*catcherBaseDashSpeed) - distanceToNext)

		if distanceToHyper < 0 {
			current.hyperDash = true
			lastExcess = halfCatcherWidth
		} else {
			current.distanceToHyperDash = distanceToHyper
			lastExcess = clampF64(float64(distanceToHyper), 0, halfCatcherWidth)
		}

		lastDirection = thisDirection
	}
}

// catchWidth is Catcher.CalculateCatchWidth(IBeatmapDifficultyInfo).
func catchWidth(circleSize float32) float32 {
	scale := float32(scaleFromCircleSize(circleSize) * 2)
	return float32(float32(catcherBaseSize*float32(math.Abs(float64(scale)))) * catcherAllowedRange)
}

// scaleFromCircleSize is LegacyRulesetExtensions.CalculateScaleFromCircleSize without the fudge.
func scaleFromCircleSize(circleSize float32) float32 {
	ratio := (float64(circleSize) - 5) / 5
	return float32(1.0-float64(float64(float32(0.7))*ratio)) / 2
}

// csInt is a C# (int) cast of a double: truncation saturating at the int32 range, NaN to 0.
func csInt(v float64) int32 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	default:
		return int32(v)
	}
}

// compareTime is double.CompareTo: NaN sorts first.
func compareTime(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	case a == b:
		return 0
	case math.IsNaN(a):
		if math.IsNaN(b) {
			return 0
		}
		return -1
	default:
		return 1
	}
}

// clampF32 is Math.Clamp(float, float, float).
func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// clampF64 is Math.Clamp(double, double, double).
func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
