// Package beatmap decodes .osu files the way osu!lazer's LegacyBeatmapDecoder
// does and provides the geometry (SliderPath, PathApproximator) and RNG
// (LegacyRandom) the ruleset converters build on.
//
// Values keep lazer's precision: positions, path vertices, CS/AR/OD/HP and
// stack leniency are float32 because lazer stores them as float. Convert with
// float64(...) exactly where the C# source widens implicitly.
package beatmap

// Ruleset IDs as stored in the .osu Mode field.
const (
	ModeOsu   = 0
	ModeTaiko = 1
	ModeCatch = 2
	ModeMania = 3
)

// HitObjectType is the legacy object kind with NewCombo and ComboOffset bits removed.
type HitObjectType int

const (
	TypeCircle  HitObjectType = 1 << 0
	TypeSlider  HitObjectType = 1 << 1
	TypeSpinner HitObjectType = 1 << 3
	TypeHold    HitObjectType = 1 << 7
)

// HitSoundType is the legacy hitsound bitmask.
type HitSoundType int

const (
	HitSoundNormal  HitSoundType = 1 << 0
	HitSoundWhistle HitSoundType = 1 << 1
	HitSoundFinish  HitSoundType = 1 << 2
	HitSoundClap    HitSoundType = 1 << 3
)

// Sample names (HitSampleInfo.HIT_*).
const (
	SampleNormal  = "hitnormal"
	SampleWhistle = "hitwhistle"
	SampleFinish  = "hitfinish"
	SampleClap    = "hitclap"
)

// Sample is a LegacyHitSampleInfo after sample control points were applied.
type Sample struct {
	Name   string
	Bank   string
	Volume int
	// CustomSampleBank is 0 for the skin's samples, 1 for the beatmap's default, n >= 2 for suffix n.
	CustomSampleBank int
	EditorAutoBank   bool
	// IsLayered marks the normal sample implied when the hitsound lacks the Normal bit.
	IsLayered bool
	// Filename is set for samples that name a file directly.
	Filename string

	bankSpecified bool
}

// Difficulty is BeatmapDifficulty after LegacyBeatmapDecoder's range clamps.
type Difficulty struct {
	HP, CS, OD, AR   float32
	SliderMultiplier float64
	SliderTickRate   float64
}

// BreakPeriod is a break from the [Events] section.
type BreakPeriod struct {
	StartTime, EndTime float64
}

// Duration is EndTime - StartTime.
func (b BreakPeriod) Duration() float64 { return b.EndTime - b.StartTime }

// Slider is the slider part of a ConvertSlider.
type Slider struct {
	// Path is calculated without OptimiseCatmull, as ConvertSlider does. osu!'s
	// own Slider sets OptimiseCatmull; use Path.WithOptimiseCatmull(true) there.
	Path *SliderPath
	// RepeatCount excludes the first span; it is forced to 0 for zero-length paths.
	RepeatCount int
	// NodeSamples has RepeatCount+2 entries: head, each repeat, tail.
	NodeSamples [][]Sample
	// Velocity is in osu!pixels per ms.
	Velocity                 float64
	SliderVelocityMultiplier float64
	GenerateTicks            bool
}

// SpanCount is RepeatCount + 1.
func (s *Slider) SpanCount() int { return s.RepeatCount + 1 }

// HitObject is a ConvertHitObject (the ruleset-agnostic object the decoder produces).
type HitObject struct {
	Position  Vec2
	StartTime float64
	// EndTime equals StartTime for circles.
	EndTime float64
	// Type is LegacyType: every object-kind bit from the file, so it may hold
	// more than one. Use the Is* predicates for the kind the parser created.
	Type        HitObjectType
	NewCombo    bool
	ComboOffset int
	Samples     []Sample

	// Slider is non-nil for sliders.
	Slider *Slider

	kind HitObjectType
}

func (h *HitObject) IsCircle() bool  { return h.kind == TypeCircle }
func (h *HitObject) IsSlider() bool  { return h.kind == TypeSlider }
func (h *HitObject) IsSpinner() bool { return h.kind == TypeSpinner }
func (h *HitObject) IsHold() bool    { return h.kind == TypeHold }

// Duration is EndTime - StartTime.
func (h *HitObject) Duration() float64 { return h.EndTime - h.StartTime }

// Beatmap is a decoded .osu file.
type Beatmap struct {
	FormatVersion int
	Mode          int
	StackLeniency float32
	SpecialStyle  bool
	Difficulty    Difficulty
	ControlPoints
	// Breaks are sorted by StartTime.
	Breaks []BreakPeriod
	// HitObjects are stably sorted by StartTime.
	HitObjects []HitObject
}

// TotalBreakTime is the summed duration of all breaks.
func (b *Beatmap) TotalBreakTime() float64 {
	total := 0.0
	for _, br := range b.Breaks {
		total += br.Duration()
	}
	return total
}
