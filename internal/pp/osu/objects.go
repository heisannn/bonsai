// Package osu computes osu!standard difficulty and performance exactly as
// osu!lazer's OsuDifficultyCalculator and OsuPerformanceCalculator do.
//
// Go may fuse a*b+c into one FMA on arm64 while .NET never does, so every
// product that feeds an addition or subtraction is wrapped in a float64() or
// float32() conversion to force the rounding .NET performs.
package osu

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

type objectKind int

const (
	kindCircle objectKind = iota
	kindSlider
	kindSpinner
)

type nestedKind int

const (
	nestedHead nestedKind = iota
	nestedTick
	nestedRepeat
	nestedTail
)

// nestedObject is a slider's SliderHeadCircle, SliderTick, SliderRepeat or SliderTailCircle.
type nestedObject struct {
	kind         nestedKind
	startTime    float64
	pathProgress float64
	position     beatmap.Vec2
}

// hitObject is an OsuHitObject of the playable beatmap.
type hitObject struct {
	kind           objectKind
	startTime      float64
	endTime        float64
	position       beatmap.Vec2
	stackHeight    int
	scale          float32
	timePreempt    float64
	timeFadeIn     float64
	hitWindowGreat float64

	path         *beatmap.SliderPath
	repeatCount  int
	spanDuration float64
	velocity     float64
	nested       []nestedObject
	sliderEnd    beatmap.Vec2
}

// radius is OBJECT_RADIUS * Scale, multiplied in single precision.
func (h *hitObject) radius() float64 { return float64(float32(64 * h.scale)) }

func (h *hitObject) stackOffset() beatmap.Vec2 {
	if h.kind == kindSpinner {
		return beatmap.Vec2{}
	}
	v := float32(float32(float32(h.stackHeight)*h.scale) * -6.4)
	return beatmap.Vec2{X: v, Y: v}
}

func (h *hitObject) stackedPosition() beatmap.Vec2 { return h.position.Add(h.stackOffset()) }

func (h *hitObject) stackedEndPosition() beatmap.Vec2 {
	if h.kind != kindSlider {
		return h.stackedPosition()
	}
	return h.endPosition().Add(h.stackOffset())
}

// endPosition is OsuHitObject.EndPosition.
func (h *hitObject) endPosition() beatmap.Vec2 {
	if h.kind == kindSlider {
		return h.sliderEnd
	}
	return h.position
}

func (h *hitObject) nestedStackedPosition(n *nestedObject) beatmap.Vec2 {
	return n.position.Add(h.stackOffset())
}

// tail returns the slider's SliderTailCircle.
func (h *hitObject) tail() *nestedObject {
	for i := len(h.nested) - 1; i >= 0; i-- {
		if h.nested[i].kind == nestedTail {
			return &h.nested[i]
		}
	}
	return nil
}

func (h *hitObject) duration() float64 { return h.endTime - h.startTime }

// playable is the playable beatmap osu! derives for difficulty calculation.
type playable struct {
	objects    []hitObject
	difficulty beatmap.Difficulty
}

const (
	preemptMin = 450.0
	preemptMid = 1200.0
	preemptMax = 1800.0

	playfieldHeight = 384
)

// applyDifficultyMods is IApplicableToDifficulty for the osu! mods (EZ, HR); values stay float32.
func applyDifficultyMods(d beatmap.Difficulty, m mods.Mods) beatmap.Difficulty {
	if m.Has(mods.EZ) {
		const ratio float32 = 0.5
		d.CS = float32(d.CS * ratio)
		d.AR = float32(d.AR * ratio)
		d.HP = float32(d.HP * ratio)
		d.OD = float32(d.OD * ratio)
	}
	if m.Has(mods.HR) {
		const ratio float32 = 1.4
		d.HP = min(float32(d.HP*ratio), 10)
		d.OD = min(float32(d.OD*ratio), 10)
		d.CS = min(float32(d.CS*1.3), 10)
		d.AR = min(float32(d.AR*ratio), 10)
	}
	return d
}

// scaleFromCircleSize is LegacyRulesetExtensions.CalculateScaleFromCircleSize(cs, applyFudge: true).
func scaleFromCircleSize(cs float32) float32 {
	ratio := (float64(cs) - 5) / 5
	brokenGamefieldRoundingAllowance := float32(1.00041)
	seven := float32(0.7)
	return float32(float32(1.0-float64(float64(seven)*ratio))/2) * brokenGamefieldRoundingAllowance
}

// greatHitWindow is OsuHitWindows' Great window for od.
func greatHitWindow(od float64) float64 {
	return math.Floor(mods.DifficultyRange(od, 80, 50, 20)) - 0.5
}

func okHitWindow(od float64) float64 {
	return math.Floor(mods.DifficultyRange(od, 140, 100, 60)) - 0.5
}

func mehHitWindow(od float64) float64 {
	return math.Floor(mods.DifficultyRange(od, 200, 150, 100)) - 0.5
}

// newPlayable mirrors WorkingBeatmap.GetPlayableBeatmap for the osu! ruleset:
// conversion, difficulty mods, defaults and nested objects, HardRock's
// reflection, stacking, and Hidden's fade-in adjustment.
func newPlayable(bm *beatmap.Beatmap, m mods.Mods) *playable {
	diff := applyDifficultyMods(bm.Difficulty, m)
	p := &playable{objects: make([]hitObject, 0, len(bm.HitObjects)), difficulty: diff}

	preempt := float64(mods.DifficultyRangeInt(float64(diff.AR), preemptMax, preemptMid, preemptMin))
	fadeIn := 400 * math.Min(1, preempt/preemptMin)
	scale := scaleFromCircleSize(diff.CS)
	great := greatHitWindow(float64(diff.OD))

	for i := range bm.HitObjects {
		src := &bm.HitObjects[i]
		h := hitObject{
			startTime:      src.StartTime,
			endTime:        src.StartTime,
			position:       src.Position,
			scale:          scale,
			timePreempt:    preempt,
			timeFadeIn:     fadeIn,
			hitWindowGreat: great,
		}
		switch {
		case src.IsSlider():
			h.kind = kindSlider
			applySliderDefaults(&h, src, bm, diff)
		case src.IsSpinner() || src.IsHold():
			h.kind = kindSpinner
			h.endTime = src.EndTime
			h.hitWindowGreat = 0
		default:
			h.kind = kindCircle
		}
		p.objects = append(p.objects, h)
	}

	// BeatmapConverter orders converted objects with a stable OrderBy.
	stableSortByStartTime(p.objects)

	if m.Has(mods.HR) {
		for i := range p.objects {
			reflectVertically(&p.objects[i])
		}
	}
	for i := range p.objects {
		resolveSliderPositions(&p.objects[i])
	}

	applyStacking(p.objects, bm.FormatVersion, bm.StackLeniency)

	if m.Has(mods.HD) {
		for i := range p.objects {
			// Sliders retain their default TimeFadeIn to match stable.
			if h := &p.objects[i]; h.kind != kindSlider {
				h.timeFadeIn = h.timePreempt * 0.4
			}
		}
	}
	return p
}

func stableSortByStartTime(objs []hitObject) {
	for i := 1; i < len(objs); i++ {
		for j := i; j > 0 && compareDouble(objs[j].startTime, objs[j-1].startTime) < 0; j-- {
			objs[j], objs[j-1] = objs[j-1], objs[j]
		}
	}
}

// applySliderDefaults is Slider.ApplyDefaultsToSelf plus CreateNestedHitObjects.
func applySliderDefaults(h *hitObject, src *beatmap.HitObject, bm *beatmap.Beatmap, diff beatmap.Difficulty) {
	s := src.Slider
	h.path = s.Path.WithOptimiseCatmull(true)
	h.repeatCount = s.RepeatCount

	timing := bm.TimingPointAt(h.startTime)
	velocity := 100 * diff.SliderMultiplier / precisionAdjustedBeatLength(s.SliderVelocityMultiplier, timing.BeatLength)
	h.velocity = velocity
	scoringDistance := velocity * timing.BeatLength

	tickDistanceMultiplier := 1.0
	if bm.FormatVersion < 8 {
		tickDistanceMultiplier = 1 / bm.DifficultyPointAt(h.startTime).SliderVelocity
	}
	tickDistance := math.Inf(1)
	if s.GenerateTicks {
		tickDistance = scoringDistance / diff.SliderTickRate * tickDistanceMultiplier
	}

	spanCount := h.repeatCount + 1
	h.endTime = h.startTime + float64(spanCount)*h.path.Distance()/velocity
	h.spanDuration = h.duration() / float64(spanCount)
	h.nested = generateNested(h.startTime, h.spanDuration, velocity, tickDistance, h.path.Distance(), spanCount)
}

// precisionAdjustedBeatLength is LegacyRulesetExtensions.GetPrecisionAdjustedBeatLength for "osu".
func precisionAdjustedBeatLength(sliderVelocity, beatLength float64) float64 {
	asBeatLength := -100 / sliderVelocity
	bpmMultiplier := 1.0
	if asBeatLength < 0 {
		bpmMultiplier = float64(clampF32(float32(-asBeatLength), 10, 1000)) / 100.0
	}
	return beatLength * bpmMultiplier
}

// generateNested is SliderEventGenerator.Generate as consumed by Slider.CreateNestedHitObjects
// (the legacy last tick is dropped), followed by HitObject's sort of nested objects.
func generateNested(startTime, spanDuration, velocity, tickDistance, totalDistance float64, spanCount int) []nestedObject {
	const maxLength = 100000
	length := math.Min(maxLength, totalDistance)
	tickDistance = clampF64(tickDistance, 0, length)
	minDistanceFromEnd := float64(velocity * 10)

	out := []nestedObject{{kind: nestedHead, startTime: startTime}}

	for span := 0; span < spanCount; span++ {
		spanStartTime := startTime + float64(float64(span)*spanDuration)
		reversed := span%2 == 1

		if tickDistance != 0 {
			var ticks []nestedObject
			for d := tickDistance; d <= length; d += tickDistance {
				if d >= length-minDistanceFromEnd {
					break
				}
				pathProgress := d / length
				timeProgress := pathProgress
				if reversed {
					timeProgress = 1 - pathProgress
				}
				ticks = append(ticks, nestedObject{
					kind:         nestedTick,
					startTime:    spanStartTime + float64(timeProgress*spanDuration),
					pathProgress: pathProgress,
				})
			}
			if reversed {
				for i, j := 0, len(ticks)-1; i < j; i, j = i+1, j-1 {
					ticks[i], ticks[j] = ticks[j], ticks[i]
				}
			}
			out = append(out, ticks...)
		}

		if span < spanCount-1 {
			out = append(out, nestedObject{
				kind:         nestedRepeat,
				startTime:    startTime + float64(float64(span+1)*spanDuration),
				pathProgress: float64((span + 1) % 2),
			})
		}
	}

	totalDuration := float64(float64(spanCount) * spanDuration)
	out = append(out, nestedObject{
		kind:         nestedTail,
		startTime:    startTime + totalDuration,
		pathProgress: float64(spanCount % 2),
	})

	introSort(out, func(a, b nestedObject) int { return compareDouble(a.startTime, b.startTime) })
	return out
}

// reflectVertically is OsuHitObjectGenerationUtils.ReflectVerticallyAlongPlayfield.
func reflectVertically(h *hitObject) {
	h.position = beatmap.Vec2{X: h.position.X, Y: playfieldHeight - h.position.Y}
	if h.kind != kindSlider {
		return
	}
	cps := make([]beatmap.PathControlPoint, len(h.path.ControlPoints))
	for i, cp := range h.path.ControlPoints {
		cps[i] = beatmap.PathControlPoint{Position: beatmap.Vec2{X: cp.Position.X, Y: -cp.Position.Y}, Type: cp.Type}
	}
	h.path = beatmap.NewSliderPath(cps, h.path.ExpectedDistance, true)
}

// resolveSliderPositions is Slider.updateNestedPositions with the final path;
// EndTime is re-read from the final path like Slider.EndTime does.
func resolveSliderPositions(h *hitObject) {
	if h.kind != kindSlider {
		return
	}
	spanCount := h.repeatCount + 1
	h.endTime = h.startTime + float64(spanCount)*h.path.Distance()/h.velocity

	// EndPosition is Position + CurvePositionAt(1): progress 1 lands on the
	// path end for an odd span count and on the head for an even one.
	endProgress := 0.0
	if spanCount%2 == 1 {
		endProgress = 1
	}
	h.sliderEnd = h.position.Add(h.path.PositionAt(endProgress))

	for i := range h.nested {
		n := &h.nested[i]
		switch n.kind {
		case nestedHead:
			n.position = h.position
		case nestedTail:
			n.position = h.sliderEnd
		default:
			n.position = h.position.Add(h.path.PositionAt(n.pathProgress))
		}
	}
}
