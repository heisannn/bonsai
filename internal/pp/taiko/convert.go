// Package taiko ports osu!lazer's osu!taiko difficulty and performance
// calculation (osu.Game.Rulesets.Taiko at ppy/osu 97cfe15c7a).
package taiko

import (
	"math"
	"slices"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
)

type objectKind int8

const (
	kindHit objectKind = iota
	kindDrumRoll
	kindSwell
)

// hitType is Hit.Type, or hitNone for drum rolls and swells (`(BaseObject as Hit)?.Type` is null).
type hitType int8

const (
	hitNone hitType = iota
	hitCentre
	hitRim
)

type object struct {
	kind      objectKind
	typ       hitType
	startTime float64
	endTime   float64
}

type playable struct {
	objects           []object
	controlPoints     beatmap.ControlPoints
	overallDifficulty float32
	sliderMultiplier  float64
}

// velocityMultiplier is TaikoBeatmapConverter.VELOCITY_MULTIPLIER (1.4f), widened to double.
var velocityMultiplier = float64(float32(1.4))

// hrSliderMultiplier is TaikoModHardRock's 1.4 * 4 / 3, folded with double
// rounding after each operation as the C# compiler does.
var hrSliderMultiplier = func() float64 {
	x := 1.4
	x *= 4
	return x / 3
}()

// newPlayable is WorkingBeatmap.GetPlayableBeatmap for the taiko ruleset.
func newPlayable(bm *beatmap.Beatmap, m mods.Mods) *playable {
	objects, effects := convert(bm)
	od, sm := adjustDifficulty(bm.Difficulty, m)
	return &playable{
		objects: objects,
		controlPoints: beatmap.ControlPoints{
			TimingPoints:     bm.TimingPoints,
			DifficultyPoints: bm.DifficultyPoints,
			EffectPoints:     effects,
			SamplePoints:     bm.SamplePoints,
		},
		overallDifficulty: od,
		sliderMultiplier:  sm,
	}
}

// adjustDifficulty applies TaikoModEasy and TaikoModHardRock's ApplyToDifficulty.
// OverallDifficulty stays float as in BeatmapDifficulty.
func adjustDifficulty(d beatmap.Difficulty, m mods.Mods) (od float32, sliderMultiplier float64) {
	od, sliderMultiplier = d.OD, d.SliderMultiplier
	if m.Has(mods.EZ) {
		od *= 0.5
		sliderMultiplier *= 0.8
	}
	if m.Has(mods.HR) {
		od = minF32(od*1.4, 10)
		sliderMultiplier *= hrSliderMultiplier
	}
	return od, sliderMultiplier
}

// greatHitWindow is TaikoHitWindows.WindowFor(HitResult.Great).
func greatHitWindow(od float32) float64 {
	return math.Floor(mods.DifficultyRange(float64(od), 50, 35, 20)) - 0.5
}

// convert is TaikoBeatmapConverter.Convert. It returns the converted objects
// sorted by start time and the effect points of the converted beatmap.
func convert(bm *beatmap.Beatmap) ([]object, []beatmap.EffectPoint) {
	isForCurrentRuleset := bm.Mode == beatmap.ModeTaiko

	var out []object
	for i := range bm.HitObjects {
		h := &bm.HitObjects[i]
		switch {
		case h.Slider != nil:
			out = convertSlider(out, bm, h, isForCurrentRuleset)
		case h.IsSpinner() || h.IsHold():
			out = append(out, object{kind: kindSwell, typ: hitNone, startTime: h.StartTime, endTime: h.EndTime})
		default:
			out = append(out, newHit(h.StartTime, h.Samples))
		}
	}
	slices.SortStableFunc(out, func(a, b object) int { return compareDouble(a.startTime, b.startTime) })

	effects := bm.EffectPoints
	switch bm.Mode {
	case beatmap.ModeOsu:
		effects = scrollSpeedFromSliderVelocity(bm)
	case beatmap.ModeMania:
		out = dedupeStartTimes(out)
	}
	return out, effects
}

func newHit(startTime float64, samples []beatmap.Sample) object {
	typ := hitCentre
	for _, s := range samples {
		if s.Name == beatmap.SampleClap || s.Name == beatmap.SampleWhistle {
			typ = hitRim
			break
		}
	}
	return object{kind: kindHit, typ: typ, startTime: startTime, endTime: startTime}
}

func convertSlider(out []object, bm *beatmap.Beatmap, h *beatmap.HitObject, isForCurrentRuleset bool) []object {
	s := h.Slider
	taikoDuration, tickSpacing, toHits := shouldConvertSliderToHits(bm, h, isForCurrentRuleset)
	if !toHits {
		return append(out, object{
			kind:      kindDrumRoll,
			typ:       hitNone,
			startTime: h.StartTime,
			endTime:   h.StartTime + float64(taikoDuration),
		})
	}

	i := 0
	for j := h.StartTime; j <= h.StartTime+float64(taikoDuration)+tickSpacing/8; j += tickSpacing {
		out = append(out, newHit(j, s.NodeSamples[i]))
		i = (i + 1) % len(s.NodeSamples)
		if math.Abs(0-tickSpacing) <= 1e-7 {
			break
		}
	}
	return out
}

// shouldConvertSliderToHits keeps the C# operation order exactly; stable's
// conversion depends on its rounding.
func shouldConvertSliderToHits(bm *beatmap.Beatmap, h *beatmap.HitObject, isForCurrentRuleset bool) (taikoDuration int, tickSpacing float64, ok bool) {
	s := h.Slider
	spans := s.SpanCount()
	distance := 0.0
	if s.Path.ExpectedDistance != nil {
		distance = *s.Path.ExpectedDistance
	}
	distance *= velocityMultiplier
	distance *= float64(spans)

	timingPoint := bm.TimingPointAt(h.StartTime)
	beatLength := precisionAdjustedBeatLength(s.SliderVelocityMultiplier, timingPoint)

	sliderScoringPointDistance := 100 * (bm.Difficulty.SliderMultiplier * velocityMultiplier) / bm.Difficulty.SliderTickRate
	taikoVelocity := sliderScoringPointDistance * bm.Difficulty.SliderTickRate
	taikoDuration = int(csInt32(distance / taikoVelocity * beatLength))

	if isForCurrentRuleset {
		return taikoDuration, 0, false
	}

	osuVelocity := taikoVelocity * (1000 / beatLength)

	// osu-stable always uses the speed-adjusted beatlength to determine the osu! velocity, but only uses it for conversion if beatmap version < 8
	if bm.FormatVersion >= 8 {
		beatLength = timingPoint.BeatLength
	}

	tickSpacing = math.Min(beatLength/bm.Difficulty.SliderTickRate, float64(taikoDuration)/float64(spans))
	return taikoDuration, tickSpacing, tickSpacing > 0 && distance/osuVelocity*1000 < 2*beatLength
}

// precisionAdjustedBeatLength is LegacyRulesetExtensions.GetPrecisionAdjustedBeatLength for "taiko".
func precisionAdjustedBeatLength(sliderVelocityMultiplier float64, tp beatmap.TimingPoint) float64 {
	asBeatLength := -100 / sliderVelocityMultiplier
	bpmMultiplier := 1.0
	if asBeatLength < 0 {
		bpmMultiplier = float64(clampF32(float32(-asBeatLength), 10, 10000)) / 100.0
	}
	return tp.BeatLength * bpmMultiplier
}

func scrollSpeedFromSliderVelocity(bm *beatmap.Beatmap) []beatmap.EffectPoint {
	cp := beatmap.ControlPoints{EffectPoints: slices.Clone(bm.EffectPoints)}
	lastScrollSpeed := 1.0
	for i := range bm.HitObjects {
		h := &bm.HitObjects[i]
		if h.Slider == nil {
			continue
		}
		next := h.Slider.SliderVelocityMultiplier
		current := cp.EffectPointAt(h.StartTime)
		// ScrollSpeedBindable.Precision is the BindableDouble default, double.Epsilon.
		if math.Abs(lastScrollSpeed-next) <= math.SmallestNonzeroFloat64 {
			continue
		}
		lastScrollSpeed = next
		p := beatmap.EffectPoint{Time: h.StartTime, KiaiMode: current.KiaiMode, ScrollSpeed: clampF64(next, 0.01, 10)}
		// ControlPointInfo.Add drops points redundant with the active one.
		if current.KiaiMode == p.KiaiMode && current.ScrollSpeed == p.ScrollSpeed {
			continue
		}
		cp.EffectPoints = upsertEffect(cp.EffectPoints, p)
	}
	return cp.EffectPoints
}

// upsertEffect inserts p after every point at or before its time, replacing a
// point at exactly that time (a ControlPointGroup holds one point per type).
func upsertEffect(list []beatmap.EffectPoint, p beatmap.EffectPoint) []beatmap.EffectPoint {
	i, found := slices.BinarySearchFunc(list, p.Time, func(e beatmap.EffectPoint, t float64) int { return compareDouble(e.Time, t) })
	if found {
		list[i] = p
		return list
	}
	return slices.Insert(list, i, p)
}

// dedupeStartTimes keeps the first object of each start time, as the mania
// conversion's GroupBy(StartTime) does (the extra objects only make it strong).
func dedupeStartTimes(objects []object) []object {
	seen := make(map[float64]bool, len(objects))
	seenNaN := false
	out := objects[:0:0]
	for _, o := range objects {
		if math.IsNaN(o.startTime) {
			if seenNaN {
				continue
			}
			seenNaN = true
		} else {
			if seen[o.startTime] {
				continue
			}
			seen[o.startTime] = true
		}
		out = append(out, o)
	}
	return out
}

// compareDouble is double.CompareTo: NaN sorts before every number.
func compareDouble(a, b float64) int {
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

// csInt32 is a C# (int) cast on .NET 9+: truncating and saturating, with NaN mapping to 0.
func csInt32(v float64) int32 {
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

// clampF32 is Math.Clamp(float, float, float); NaN passes through.
func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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

// minF32 is Math.Min(float, float), which returns NaN if either argument is NaN.
func minF32(a, b float32) float32 {
	if a != a || b != b {
		return float32(math.NaN())
	}
	if a < b {
		return a
	}
	return b
}
