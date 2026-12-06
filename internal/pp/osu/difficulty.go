package osu

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

const (
	performanceBaseMultiplier = 1.12
	performanceNormExponent   = 1.1
)

// DifficultyAttributes is OsuDifficultyAttributes.
type DifficultyAttributes struct {
	StarRating float64
	MaxCombo   int

	AimDifficulty           float64
	AimDifficultSliderCount float64
	SpeedDifficulty         float64
	SpeedNoteCount          float64
	// FlashlightDifficulty is nil unless the mods include Flashlight.
	FlashlightDifficulty         *float64
	ReadingDifficulty            float64
	SliderFactor                 float64
	AimTopWeightedSliderFactor   float64
	SpeedTopWeightedSliderFactor float64
	AimDifficultStrainCount      float64
	SpeedDifficultStrainCount    float64
	ReadingDifficultNoteCount    float64
	NestedScorePerObject         float64
	LegacyScoreBaseMultiplier    float64
	MaximumLegacyComboScore      float64
	HitCircleCount               int
	SliderCount                  int
	SpinnerCount                 int

	// LargeTickCount is the number of slider ticks and repeats. lazer scores
	// record them, so CalculatePerformance needs it for their accuracy.
	LargeTickCount int
}

// CalculateDifficulty is OsuDifficultyCalculator.Calculate for bm with mods m.
func CalculateDifficulty(bm *beatmap.Beatmap, m mods.Mods) DifficultyAttributes {
	p := newPlayable(bm, m)
	clockRate := m.ClockRate()

	aim := newAimSkill(m, true)
	aimNoSliders := newAimSkill(m, false)
	speed := newSpeedSkill(m)
	reading := newReadingSkill(m)
	var flashlight *flashlightSkill
	if m.Has(mods.FL) {
		flashlight = newFlashlightSkill(m, len(p.objects))
	}

	if len(p.objects) == 0 {
		var attrs DifficultyAttributes
		if flashlight != nil {
			zero := 0.0
			attrs.FlashlightDifficulty = &zero
		}
		return attrs
	}

	for _, d := range createDiffObjects(p.objects, clockRate) {
		aim.Process(d)
		aimNoSliders.Process(d)
		speed.Process(d)
		reading.Process(d)
		if flashlight != nil {
			flashlight.Process(d)
		}
	}

	aimDifficultyValue := aim.difficultyValue()
	aimNoSlidersDifficultyValue := aimNoSliders.difficultyValue()
	speedDifficultyValue := speed.DifficultyValue()
	readingDifficultyValue := reading.DifficultyValue()

	aimDifficultStrainCount := aim.CountTopWeightedStrains(aimDifficultyValue)
	speedDifficultStrainCount := speed.CountTopWeightedObjectDifficulties(speedDifficultyValue)
	readingDifficultNoteCount := reading.countTopWeightedObjectDifficulties(readingDifficultyValue)

	speedNotes := speed.relevantObjectCount()

	aimNoSlidersTopWeightedSliderCount := aimNoSliders.countTopWeightedSliders(aimNoSlidersDifficultyValue)
	aimNoSlidersDifficultStrainCount := aimNoSliders.CountTopWeightedStrains(aimNoSlidersDifficultyValue)
	aimTopWeightedSliderFactor := aimNoSlidersTopWeightedSliderCount / math.Max(1, aimNoSlidersDifficultStrainCount-aimNoSlidersTopWeightedSliderCount)

	speedTopWeightedSliderCount := speed.countTopWeightedSliders(speedDifficultyValue)
	speedTopWeightedSliderFactor := speedTopWeightedSliderCount / math.Max(1, speedDifficultStrainCount-speedTopWeightedSliderCount)

	difficultSliders := aim.difficultSliders()

	var circles, sliders, spinners, largeTicks int
	for i := range p.objects {
		switch h := &p.objects[i]; h.kind {
		case kindCircle:
			circles++
		case kindSlider:
			sliders++
			for _, n := range h.nested {
				if n.kind == nestedTick || n.kind == nestedRepeat {
					largeTicks++
				}
			}
		case kindSpinner:
			spinners++
		}
	}

	aimRating := aimDifficultyRating(aimDifficultyValue)
	aimNoSlidersRating := aimDifficultyRating(aimNoSlidersDifficultyValue)

	sliderFactor := 1.0
	if aimDifficultyValue > 0 {
		sliderFactor = aimNoSlidersRating / aimRating
	}

	speedRating := difficultyRating(speedDifficultyValue)
	readingRating := difficultyRating(readingDifficultyValue)

	var flashlightRating *float64
	if flashlight != nil {
		r := difficultyRating(flashlight.difficultyValue())
		flashlightRating = &r
	}

	baseAimPerformance := aimDifficultyToPerformance(aimRating)
	baseSpeedPerformance := strain.DifficultyToPerformance(speedRating)
	baseReadingPerformance := strain.DifficultyToPerformance(readingRating)
	baseFlashlightPerformance := 0.0
	if flashlightRating != nil {
		baseFlashlightPerformance = flashlightDifficultyToPerformance(*flashlightRating)
	}
	baseCognitionPerformance := sumCognitionDifficulty(baseReadingPerformance, baseFlashlightPerformance)

	basePerformance := strain.Norm(performanceNormExponent, baseAimPerformance, baseSpeedPerformance, baseCognitionPerformance)
	starRating := math.Cbrt(basePerformance * performanceBaseMultiplier)

	return DifficultyAttributes{
		StarRating:                   starRating,
		MaxCombo:                     maxCombo(p.objects),
		AimDifficulty:                aimRating,
		AimDifficultSliderCount:      difficultSliders,
		SpeedDifficulty:              speedRating,
		SpeedNoteCount:               speedNotes,
		FlashlightDifficulty:         flashlightRating,
		ReadingDifficulty:            readingRating,
		SliderFactor:                 sliderFactor,
		AimTopWeightedSliderFactor:   aimTopWeightedSliderFactor,
		SpeedTopWeightedSliderFactor: speedTopWeightedSliderFactor,
		AimDifficultStrainCount:      aimDifficultStrainCount,
		SpeedDifficultStrainCount:    speedDifficultStrainCount,
		ReadingDifficultNoteCount:    readingDifficultNoteCount,
		NestedScorePerObject:         nestedScorePerObject(p.objects),
		LegacyScoreBaseMultiplier:    float64(difficultyPeppyStars(bm)),
		MaximumLegacyComboScore:      float64(maximumLegacyComboScore(bm, p.objects)),
		HitCircleCount:               circles,
		SliderCount:                  sliders,
		SpinnerCount:                 spinners,
		LargeTickCount:               largeTicks,
	}
}

// sumCognitionDifficulty is OsuDifficultyCalculator.SumCognitionDifficulty.
func sumCognitionDifficulty(reading, flashlight float64) float64 {
	if reading <= 0 {
		return flashlight
	}
	if flashlight <= 0 {
		return reading
	}
	return strain.Norm(performanceNormExponent, reading, flashlight*clampF64(flashlight/reading, 0.25, 1.0))
}

func aimDifficultyRating(v float64) float64 { return strain.Pow(v, 0.63) * 0.02275 }

func difficultyRating(v float64) float64 { return math.Sqrt(v) * 0.0675 }

// aimDifficultyToPerformance is OsuPerformanceCalculator.DifficultyToPerformance.
func aimDifficultyToPerformance(difficulty float64) float64 {
	return 4.0 * strain.PowInt(difficulty, 3)
}

// maxCombo is IBeatmap.GetMaxCombo: every circle, slider head, tick, repeat
// and tail, and every spinner (classic and lazer slider judgements agree).
func maxCombo(objs []hitObject) int {
	combo := 0
	for i := range objs {
		if objs[i].kind == kindSlider {
			combo += len(objs[i].nested)
		} else {
			combo++
		}
	}
	return combo
}

// nestedScorePerObject is LegacyScoreUtils.CalculateNestedScorePerObject.
func nestedScorePerObject(objs []hitObject) float64 {
	const (
		bigTickScore   = 30
		smallTickScore = 10
	)
	bigTicks, smallTicks := 0, 0
	spinnerScore := 0.0
	for i := range objs {
		h := &objs[i]
		switch h.kind {
		case kindSlider:
			bigTicks += 2 + h.repeatCount
			for _, n := range h.nested {
				if n.kind == nestedTick {
					smallTicks++
				}
			}
		case kindSpinner:
			spinnerScore += float64(spinnerLegacyScore(h.duration()))
		}
	}
	sliderScore := float64(float64(bigTicks)*bigTickScore) + float64(float64(smallTicks)*smallTickScore)
	return (sliderScore + spinnerScore) / float64(len(objs))
}

func spinnerLegacyScore(duration float64) int64 {
	const (
		spinScore                 = 100
		bonusSpinScore            = 1000
		maximumRotationsPerSecond = 477.0 / 60
		minimumRotationsPerSecond = 3
	)
	secondsDuration := duration / 1000
	totalHalfSpinsPossible := satInt(float64(secondsDuration*maximumRotationsPerSecond) * 2)
	halfSpinsRequiredForCompletion := satInt(secondsDuration * minimumRotationsPerSecond)
	halfSpinsRequiredBeforeBonus := halfSpinsRequiredForCompletion + 3

	fullSpins := totalHalfSpinsPossible / 2
	score := int64(spinScore * fullSpins)
	bonusSpins := (totalHalfSpinsPossible - halfSpinsRequiredBeforeBonus) / 2
	bonusSpins = max(0, bonusSpins-fullSpins/2)
	score += int64(bonusSpinScore * bonusSpins)
	return score
}

// difficultyPeppyStars is LegacyScoreUtils.CalculateDifficultyPeppyStars on the unmodified beatmap.
func difficultyPeppyStars(bm *beatmap.Beatmap) int {
	return peppyStars(bm.Difficulty, len(bm.HitObjects), drainLength(bm))
}

func drainLength(bm *beatmap.Beatmap) int {
	if len(bm.HitObjects) == 0 {
		return 0
	}
	breakLength := 0
	for _, b := range bm.Breaks {
		breakLength += satInt(math.RoundToEven(b.EndTime)) - satInt(math.RoundToEven(b.StartTime))
	}
	first := satInt(math.RoundToEven(bm.HitObjects[0].StartTime))
	last := satInt(math.RoundToEven(bm.HitObjects[len(bm.HitObjects)-1].StartTime))
	return (last - first - breakLength) / 1000
}

// peppyStars is LegacyRulesetExtensions.CalculateDifficultyPeppyStars.
func peppyStars(d beatmap.Difficulty, objectCount, drainLength int) int {
	objectToDrainRatio := float32(16)
	if drainLength != 0 {
		objectToDrainRatio = clampF32(float32(float64(objectCount)/float64(drainLength)*8), 0, 16)
	}
	sum := float64(d.HP) + float64(d.OD) + float64(d.CS) + float64(objectToDrainRatio)
	return satInt(math.RoundToEven(sum / 38 * 5))
}

// maximumLegacyComboScore is OsuLegacyScoreSimulator.Simulate's ComboScore.
func maximumLegacyComboScore(bm *beatmap.Beatmap, objs []hitObject) int64 {
	scoreMultiplier := float64(difficultyPeppyStars(bm))

	var comboScore int64
	combo := 0
	addComboScore := func(scoreIncrease int) {
		comboScore += int64(satInt(float64(max(0, combo-1)) * (float64(scoreIncrease/25) * scoreMultiplier)))
	}
	for i := range objs {
		h := &objs[i]
		switch h.kind {
		case kindCircle:
			addComboScore(300)
			combo++
		case kindSlider:
			combo += len(h.nested)
			addComboScore(300)
		case kindSpinner:
			addComboScore(300)
			combo++
		}
	}
	return comboScore
}
