package beatmap

// Control points as osu!lazer's LegacyControlPointInfo stores them after
// LegacyBeatmapDecoder: one sorted list per type, at most one point per type
// at any time, and points that repeat the previous state dropped.

// TimingPoint is TimingControlPoint (an uninherited .osu timing point).
type TimingPoint struct {
	Time float64
	// BeatLength is clamped to [6, 60000] ms.
	BeatLength       float64
	TimeSignature    int
	OmitFirstBarLine bool
}

// BPM is 60000 / BeatLength.
func (t TimingPoint) BPM() float64 { return 60000 / t.BeatLength }

// DifficultyPoint is DifficultyControlPoint (slider velocity).
type DifficultyPoint struct {
	Time float64
	// SliderVelocity is clamped to [0.1, 10].
	SliderVelocity float64
	// GenerateTicks is false when the .osu beat length was NaN.
	GenerateTicks bool
}

// EffectPoint is EffectControlPoint.
type EffectPoint struct {
	Time     float64
	KiaiMode bool
	// ScrollSpeed is clamped to [0.01, 10]; only set from timing points in taiko and mania maps.
	ScrollSpeed float64
}

// SamplePoint is LegacySampleControlPoint.
type SamplePoint struct {
	Time             float64
	SampleBank       string
	SampleVolume     int
	CustomSampleBank int
}

var (
	defaultTimingPoint     = TimingPoint{BeatLength: 1000, TimeSignature: 4}
	defaultDifficultyPoint = DifficultyPoint{SliderVelocity: 1, GenerateTicks: true}
	defaultEffectPoint     = EffectPoint{ScrollSpeed: 1}
	defaultSamplePoint     = SamplePoint{SampleBank: "normal", SampleVolume: 100}
)

// ControlPoints holds every control point list of a beatmap, each sorted by time.
type ControlPoints struct {
	TimingPoints     []TimingPoint
	DifficultyPoints []DifficultyPoint
	EffectPoints     []EffectPoint
	SamplePoints     []SamplePoint
}

// TimingPointAt returns the timing point active at time; before the first one it returns the first one.
func (c *ControlPoints) TimingPointAt(time float64) TimingPoint {
	fallback := defaultTimingPoint
	if len(c.TimingPoints) > 0 {
		fallback = c.TimingPoints[0]
	}
	return pointAt(c.TimingPoints, time, fallback, func(p TimingPoint) float64 { return p.Time })
}

// DifficultyPointAt returns the difficulty point active at time, or the default (SV 1) before the first.
func (c *ControlPoints) DifficultyPointAt(time float64) DifficultyPoint {
	return pointAt(c.DifficultyPoints, time, defaultDifficultyPoint, func(p DifficultyPoint) float64 { return p.Time })
}

// EffectPointAt returns the effect point active at time, or the default before the first.
func (c *ControlPoints) EffectPointAt(time float64) EffectPoint {
	return pointAt(c.EffectPoints, time, defaultEffectPoint, func(p EffectPoint) float64 { return p.Time })
}

// SamplePointAt returns the sample point active at time; before the first one it returns the first one.
func (c *ControlPoints) SamplePointAt(time float64) SamplePoint {
	fallback := defaultSamplePoint
	if len(c.SamplePoints) > 0 {
		fallback = c.SamplePoints[0]
	}
	return pointAt(c.SamplePoints, time, fallback, func(p SamplePoint) float64 { return p.Time })
}

// pointAt is ControlPointInfo.BinarySearchWithFallback: the last point with Time <= time.
func pointAt[T any](list []T, time float64, fallback T, timeOf func(T) float64) T {
	if i := indexAt(list, time, timeOf); i >= 0 {
		return list[i]
	}
	return fallback
}

// indexAt returns the index of the last point with Time <= time, or -1. It
// follows ControlPointInfo.BinarySearch (EqualitySelection.Rightmost) step by
// step so that a NaN time behaves as in osu! (it resolves to the last point).
func indexAt[T any](list []T, time float64, timeOf func(T) float64) int {
	n := len(list)
	if n == 0 || time < timeOf(list[0]) {
		return -1
	}
	if time > timeOf(list[n-1]) {
		return n - 1
	}
	l, r := 0, n-1
	for l <= r {
		pivot := l + (r-l)>>1
		switch t := timeOf(list[pivot]); {
		case t < time:
			l = pivot + 1
		case t > time:
			r = pivot - 1
		default:
			l = pivot + 1
		}
	}
	return l - 1
}

// upsert inserts p at its time, replacing an existing point at exactly that
// time (a ControlPointGroup holds one point per type).
func upsert[T any](list []T, p T, timeOf func(T) float64) []T {
	t := timeOf(p)
	i := indexAt(list, t, timeOf)
	if i >= 0 && timeOf(list[i]) == t {
		list[i] = p
		return list
	}
	i++
	list = append(list, p)
	copy(list[i+1:], list[i:])
	list[i] = p
	return list
}

func (c *ControlPoints) addTiming(p TimingPoint) {
	c.TimingPoints = upsert(c.TimingPoints, p, func(p TimingPoint) float64 { return p.Time })
}

func (c *ControlPoints) addDifficulty(p DifficultyPoint) {
	e := c.DifficultyPointAt(p.Time)
	if e.GenerateTicks == p.GenerateTicks && e.SliderVelocity == p.SliderVelocity {
		return
	}
	c.DifficultyPoints = upsert(c.DifficultyPoints, p, func(p DifficultyPoint) float64 { return p.Time })
}

func (c *ControlPoints) addEffect(p EffectPoint) {
	e := c.EffectPointAt(p.Time)
	if e.KiaiMode == p.KiaiMode && e.ScrollSpeed == p.ScrollSpeed {
		return
	}
	c.EffectPoints = upsert(c.EffectPoints, p, func(p EffectPoint) float64 { return p.Time })
}

func (c *ControlPoints) addSample(p SamplePoint) {
	// Redundancy is checked against the point at or before time only, without the
	// first-point fallback SamplePointAt applies.
	if i := indexAt(c.SamplePoints, p.Time, func(p SamplePoint) float64 { return p.Time }); i >= 0 {
		e := c.SamplePoints[i]
		if e.SampleBank == p.SampleBank && e.SampleVolume == p.SampleVolume && e.CustomSampleBank == p.CustomSampleBank {
			return
		}
	}
	c.SamplePoints = upsert(c.SamplePoints, p, func(p SamplePoint) float64 { return p.Time })
}
