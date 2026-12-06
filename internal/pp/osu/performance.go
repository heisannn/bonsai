package osu

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

// ScoreParams is the score a performance value is computed for.
type ScoreParams struct {
	// Mods carries mods.Classic for scores set on stable or with lazer's Classic mod.
	Mods     mods.Mods
	MaxCombo int

	N300, N100, N50, NMiss int
	// LegacyTotalScore is the score V1 total; 0 means unknown.
	LegacyTotalScore int64
	// SliderTailMiss and LargeTickMiss are only recorded by lazer (non-Classic) scores.
	SliderTailMiss, LargeTickMiss int
}

// PerformanceAttributes is OsuPerformanceAttributes.
type PerformanceAttributes struct {
	Total      float64
	Aim        float64
	Speed      float64
	Accuracy   float64
	Flashlight float64
	Reading    float64

	EffectiveMissCount float64
	// SpeedDeviation is nil when the score has no successful hits.
	SpeedDeviation               *float64
	ComboBasedEstimatedMissCount float64
	// ScoreBasedEstimatedMissCount is only set for Classic scores with a LegacyTotalScore.
	ScoreBasedEstimatedMissCount *float64
	AimEstimatedSliderBreaks     float64
	SpeedEstimatedSliderBreaks   float64
}

type performanceCalc struct {
	attrs DifficultyAttributes
	mods  mods.Mods

	usingClassicSliderAccuracy bool
	usingScoreV2               bool

	accuracy               float64
	scoreMaxCombo          int
	countGreat             int
	countOk                int
	countMeh               int
	countMiss              int
	countSliderTickMiss    int
	countSliderEndsDropped int
	effectiveMissCount     float64

	greatHitWindow    float64
	okHitWindow       float64
	mehHitWindow      float64
	overallDifficulty float64
	approachRate      float64

	speedDeviation             *float64
	aimEstimatedSliderBreaks   float64
	speedEstimatedSliderBreaks float64
}

func (c *performanceCalc) totalHits() int           { return c.countGreat + c.countOk + c.countMeh + c.countMiss }
func (c *performanceCalc) totalSuccessfulHits() int { return c.countGreat + c.countOk + c.countMeh }
func (c *performanceCalc) totalImperfectHits() int  { return c.countOk + c.countMeh + c.countMiss }

// CalculatePerformance is OsuPerformanceCalculator.Calculate. attrs must come
// from CalculateDifficulty(bm, score.Mods).
func CalculatePerformance(bm *beatmap.Beatmap, attrs DifficultyAttributes, score ScoreParams) PerformanceAttributes {
	m := score.Mods
	c := &performanceCalc{
		attrs:                      attrs,
		mods:                       m,
		usingClassicSliderAccuracy: m.Has(mods.Classic),
		usingScoreV2:               m.Has(mods.V2),
		scoreMaxCombo:              min(max(score.MaxCombo, 0), attrs.MaxCombo),
		countGreat:                 score.N300,
		countOk:                    score.N100,
		countMeh:                   score.N50,
		countMiss:                  score.NMiss,
		countSliderTickMiss:        score.LargeTickMiss,
	}
	c.accuracy = clampF64(scoreAccuracy(attrs, score), 0, 1)

	sliderTailHit := 0
	if !c.usingClassicSliderAccuracy {
		sliderTailHit = attrs.SliderCount - score.SliderTailMiss
	}
	c.countSliderEndsDropped = attrs.SliderCount - sliderTailHit

	diff := applyDifficultyMods(bm.Difficulty, m)
	clockRate := m.ClockRate()
	od := float64(diff.OD)
	c.greatHitWindow = greatHitWindow(od) / clockRate
	c.okHitWindow = okHitWindow(od) / clockRate
	c.mehHitWindow = mehHitWindow(od) / clockRate

	preempt := mods.DifficultyRange(float64(diff.AR), preemptMax, preemptMid, preemptMin) / clockRate
	c.approachRate = mods.InverseDifficultyRange(preempt, preemptMax, preemptMid, preemptMin)
	c.overallDifficulty = (79.5 - c.greatHitWindow) / 6

	comboBasedEstimatedMissCount := c.comboBasedEstimatedMissCount()
	var scoreBasedEstimatedMissCount *float64

	if c.usingClassicSliderAccuracy && !c.usingScoreV2 && score.LegacyTotalScore > 0 {
		v := c.legacyScoreMissCount(score)
		scoreBasedEstimatedMissCount = &v
		c.effectiveMissCount = v
	} else {
		c.effectiveMissCount = comboBasedEstimatedMissCount
	}

	c.effectiveMissCount = math.Max(float64(c.countMiss), c.effectiveMissCount)
	c.effectiveMissCount = math.Min(float64(c.totalHits()), c.effectiveMissCount)
	c.effectiveMissCount = math.Max(0, c.effectiveMissCount)

	if c.effectiveMissCount > 0 {
		c.aimEstimatedSliderBreaks = c.estimatedSliderBreaks(attrs.AimTopWeightedSliderFactor)
		c.speedEstimatedSliderBreaks = c.estimatedSliderBreaks(attrs.SpeedTopWeightedSliderFactor)
	}

	multiplier := performanceBaseMultiplier
	if m.Has(mods.NF) {
		multiplier *= math.Max(0.90, 1.0-float64(0.02*c.effectiveMissCount))
	}
	if m.Has(mods.SO) && c.totalHits() > 0 {
		multiplier *= 1.0 - strain.Pow(float64(attrs.SpinnerCount)/float64(c.totalHits()), 0.85)
	}
	if m.Has(mods.RX) {
		okMultiplier := 1.0
		mehMultiplier := 1.0
		if c.overallDifficulty > 0.0 {
			okMultiplier = 1 - c.overallDifficulty/13.33
			mehMultiplier = 1 - strain.PowInt(c.overallDifficulty/13.33, 5)
		}
		okMultiplier = 0.75 * math.Max(0.0, okMultiplier)
		mehMultiplier = math.Max(0.0, mehMultiplier)
		c.effectiveMissCount = math.Min(c.effectiveMissCount+float64(float64(c.countOk)*okMultiplier)+float64(float64(c.countMeh)*mehMultiplier), float64(c.totalHits()))
	}

	c.speedDeviation = c.calculateSpeedDeviation()

	aimValue := c.aimValue()
	speedValue := c.speedValue()
	accuracyValue := c.accuracyValue()
	readingValue := c.readingValue()
	flashlightValue := c.flashlightValue()
	cognitionValue := sumCognitionDifficulty(readingValue, flashlightValue)

	total := strain.Norm(performanceNormExponent, aimValue, speedValue, accuracyValue, cognitionValue) * multiplier

	return PerformanceAttributes{
		Total:                        total,
		Aim:                          aimValue,
		Speed:                        speedValue,
		Accuracy:                     accuracyValue,
		Flashlight:                   flashlightValue,
		Reading:                      readingValue,
		EffectiveMissCount:           c.effectiveMissCount,
		SpeedDeviation:               c.speedDeviation,
		ComboBasedEstimatedMissCount: comboBasedEstimatedMissCount,
		ScoreBasedEstimatedMissCount: scoreBasedEstimatedMissCount,
		AimEstimatedSliderBreaks:     c.aimEstimatedSliderBreaks,
		SpeedEstimatedSliderBreaks:   c.speedEstimatedSliderBreaks,
	}
}

// scoreAccuracy is StandardisedScoreMigrationTools.ComputeAccuracy for the
// statistics osu! records: stable judgements only for Classic scores, plus
// slider tails and large ticks for lazer scores.
func scoreAccuracy(attrs DifficultyAttributes, s ScoreParams) float64 {
	base := 300*s.N300 + 100*s.N100 + 50*s.N50
	var maxBase int
	if s.Mods.Has(mods.Classic) {
		maxBase = 300 * (s.N300 + s.N100 + s.N50 + s.NMiss)
	} else {
		objects := attrs.HitCircleCount + attrs.SliderCount + attrs.SpinnerCount
		base += 150*(attrs.SliderCount-s.SliderTailMiss) + 30*(attrs.LargeTickCount-s.LargeTickMiss)
		maxBase = 300*objects + 150*attrs.SliderCount + 30*attrs.LargeTickCount
	}
	if maxBase == 0 {
		return 1
	}
	return float64(base) / float64(maxBase)
}

func (c *performanceCalc) aimValue() float64 {
	if c.mods.Has(mods.AP) {
		return 0.0
	}
	a := &c.attrs
	aimDifficulty := a.AimDifficulty

	if a.SliderCount > 0 && a.AimDifficultSliderCount > 0 {
		var improperlyFollowed float64
		if c.usingClassicSliderAccuracy {
			maximumPossibleDroppedSliders := c.totalImperfectHits()
			improperlyFollowed = clampF64(float64(min(maximumPossibleDroppedSliders, a.MaxCombo-c.scoreMaxCombo)), 0, a.AimDifficultSliderCount)
		} else {
			improperlyFollowed = clampF64(float64(c.countSliderEndsDropped+c.countSliderTickMiss), 0, a.AimDifficultSliderCount)
		}
		sliderNerfFactor := float64((1-a.SliderFactor)*strain.PowInt(1-improperlyFollowed/a.AimDifficultSliderCount, 3)) + a.SliderFactor
		aimDifficulty *= sliderNerfFactor
	}

	aimValue := aimDifficultyToPerformance(aimDifficulty)

	totalHits := float64(c.totalHits())
	lengthBonus := 0.95 + float64(0.35*math.Min(1.0, totalHits/2000.0))
	if c.totalHits() > 2000 {
		lengthBonus += float64(strain.Log10(totalHits/2000.0) * 0.5)
	}
	aimValue *= lengthBonus

	if c.effectiveMissCount > 0 {
		relevantMissCount := math.Min(c.effectiveMissCount+c.aimEstimatedSliderBreaks, float64(c.totalImperfectHits()+c.countSliderTickMiss))
		aimValue *= missPenalty(relevantMissCount, a.AimDifficultStrainCount)
	}

	aimValue *= c.accuracy
	return aimValue
}

func (c *performanceCalc) speedValue() float64 {
	if c.mods.Has(mods.RX) || c.speedDeviation == nil {
		return 0.0
	}
	a := &c.attrs
	speedValue := strain.DifficultyToPerformance(a.SpeedDifficulty)

	if c.effectiveMissCount > 0 {
		relevantMissCount := math.Min(c.effectiveMissCount+c.speedEstimatedSliderBreaks, float64(c.totalImperfectHits()+c.countSliderTickMiss))
		speedValue *= missPenalty(relevantMissCount, a.SpeedDifficultStrainCount)
	}

	speedValue *= c.speedHighDeviationNerf()

	effectiveHitWindow := 20 * strain.Pow(4/a.SpeedDifficulty, 0.35)
	effectiveAccuracy := strain.Erf(effectiveHitWindow / *c.speedDeviation)
	speedValue *= strain.PowInt(effectiveAccuracy, 2)
	return speedValue
}

func (c *performanceCalc) accuracyValue() float64 {
	if c.mods.Has(mods.RX) {
		return 0.0
	}
	a := &c.attrs
	amountHitObjectsWithAccuracy := a.HitCircleCount
	if !c.usingClassicSliderAccuracy || c.usingScoreV2 {
		amountHitObjectsWithAccuracy += a.SliderCount
	}

	betterAccuracyPercentage := 0.0
	if amountHitObjectsWithAccuracy > 0 {
		betterAccuracyPercentage = float64((c.countGreat-max(c.totalHits()-amountHitObjectsWithAccuracy, 0))*6+c.countOk*2+c.countMeh) / float64(amountHitObjectsWithAccuracy*6)
	}
	if betterAccuracyPercentage < 0 {
		betterAccuracyPercentage = 0
	}

	accuracyValue := strain.Pow(1.52163, c.overallDifficulty) * strain.PowInt(betterAccuracyPercentage, 24) * 2.83

	if amountHitObjectsWithAccuracy < 1000 {
		accuracyValue *= strain.Pow(float64(amountHitObjectsWithAccuracy)/1000.0, 0.3)
	} else {
		accuracyValue *= strain.Pow(float64(amountHitObjectsWithAccuracy)/1000.0, 0.1)
	}
	return accuracyValue
}

func (c *performanceCalc) flashlightValue() float64 {
	if !c.mods.Has(mods.FL) || c.attrs.FlashlightDifficulty == nil {
		return 0.0
	}
	a := &c.attrs
	flashlightValue := flashlightDifficultyToPerformance(*a.FlashlightDifficulty)

	if c.effectiveMissCount > 0 {
		flashlightValue *= 0.97 * strain.Pow(1-strain.Pow(c.effectiveMissCount/float64(c.totalHits()), 0.775), strain.Pow(c.effectiveMissCount, .875))
	}

	flashlightValue *= c.comboScalingFactor()
	flashlightValue *= 0.5 + c.accuracy/2.0
	return flashlightValue
}

func (c *performanceCalc) readingValue() float64 {
	a := &c.attrs
	readingValue := strain.DifficultyToPerformance(a.ReadingDifficulty)

	if c.effectiveMissCount > 0 {
		readingValue *= missPenalty(c.effectiveMissCount+c.aimEstimatedSliderBreaks, a.ReadingDifficultNoteCount)
	}

	readingValue *= strain.PowInt(c.accuracy, 3)
	return readingValue
}

func (c *performanceCalc) comboBasedEstimatedMissCount() float64 {
	a := &c.attrs
	if a.SliderCount <= 0 {
		return float64(c.countMiss)
	}
	missCount := float64(c.countMiss)

	if c.usingClassicSliderAccuracy {
		likelyMissedSliderendPortion := 0.04 + float64(0.06*strain.PowInt(math.Min(a.AimTopWeightedSliderFactor, 1), 2))
		fullComboThreshold := float64(a.MaxCombo) - math.Min(4+float64(likelyMissedSliderendPortion*float64(a.SliderCount)), float64(a.SliderCount))

		if float64(c.scoreMaxCombo) < fullComboThreshold {
			missCount = fullComboThreshold / math.Max(1.0, float64(c.scoreMaxCombo))
		}
		missCount = math.Min(missCount, float64(c.totalImperfectHits()))

		maxPossibleSliderBreaks := min(a.SliderCount, (a.MaxCombo-c.scoreMaxCombo)/2)
		sliderBreaks := missCount - float64(c.countMiss)
		if sliderBreaks > float64(maxPossibleSliderBreaks) {
			missCount = float64(c.countMiss + maxPossibleSliderBreaks)
		}
	} else {
		fullComboThreshold := float64(a.MaxCombo - c.countSliderEndsDropped)
		if float64(c.scoreMaxCombo) < fullComboThreshold {
			missCount = fullComboThreshold / math.Max(1.0, float64(c.scoreMaxCombo))
		}
		missCount = math.Min(missCount, float64(c.countSliderTickMiss+c.countMiss))
	}
	return missCount
}

func (c *performanceCalc) estimatedSliderBreaks(topWeightedSliderFactor float64) float64 {
	nonMissMistakes := c.countOk + c.countMeh
	if !c.usingClassicSliderAccuracy || nonMissMistakes == 0 {
		return 0
	}
	missedComboPercent := 1.0 - float64(c.scoreMaxCombo)/float64(c.attrs.MaxCombo)
	estimated := math.Min(float64(nonMissMistakes), c.effectiveMissCount*topWeightedSliderFactor)

	nonMissMistakeAdjustment := (float64(nonMissMistakes) - estimated + 4.5) / float64(nonMissMistakes+4)

	estimated *= strain.Smoothstep(c.effectiveMissCount, 1, 2)
	return estimated * nonMissMistakeAdjustment * strain.Logistic(missedComboPercent, 0.33, 15, 1)
}

func (c *performanceCalc) calculateSpeedDeviation() *float64 {
	if c.totalSuccessfulHits() == 0 {
		return nil
	}
	speedNoteCount := c.attrs.SpeedNoteCount
	speedNoteCount += float64((float64(c.totalHits()) - c.attrs.SpeedNoteCount) * 0.1)

	relevantCountMiss := math.Min(float64(c.countMiss), speedNoteCount)
	relevantCountMeh := math.Min(float64(c.countMeh), speedNoteCount-relevantCountMiss)
	relevantCountOk := math.Min(float64(c.countOk), speedNoteCount-relevantCountMiss-relevantCountMeh)
	relevantCountGreat := math.Max(0, speedNoteCount-relevantCountMiss-relevantCountMeh-relevantCountOk)

	return c.calculateDeviation(relevantCountGreat, relevantCountOk, relevantCountMeh)
}

func (c *performanceCalc) calculateDeviation(relevantCountGreat, relevantCountOk, relevantCountMeh float64) *float64 {
	if relevantCountGreat+relevantCountOk+relevantCountMeh <= 0 {
		return nil
	}

	n := math.Max(1, relevantCountGreat+relevantCountOk)
	p := relevantCountGreat / n

	z := 2.32634787404
	zz := z * z
	pLowerBound := math.Min(p, (float64(n*p)+zz/2)/(n+zz)-float64(z/(n+zz)*math.Sqrt(float64(float64(n*p)*(1-p))+zz/4)))

	var deviation float64
	if pLowerBound > 0.01 {
		deviation = c.greatHitWindow / (strain.Sqrt2 * strain.ErfInv(pLowerBound))
		okHitWindowTailAmount := math.Sqrt(2/runtimePi) * c.okHitWindow * strain.Exp(-0.5*strain.PowInt(c.okHitWindow/deviation, 2)) /
			(deviation * strain.Erf(c.okHitWindow/(strain.Sqrt2*deviation)))
		deviation *= math.Sqrt(1 - okHitWindowTailAmount)
	} else {
		deviation = c.okHitWindow / math.Sqrt(3)
	}

	mehVariance := (float64(float64(c.mehHitWindow*c.mehHitWindow)+float64(c.okHitWindow*c.mehHitWindow)) + float64(c.okHitWindow*c.okHitWindow)) / 3
	deviation = math.Sqrt((float64((relevantCountGreat+relevantCountOk)*strain.PowInt(deviation, 2)) + float64(relevantCountMeh*mehVariance)) / (relevantCountGreat + relevantCountOk + relevantCountMeh))
	return &deviation
}

func (c *performanceCalc) speedHighDeviationNerf() float64 {
	if c.speedDeviation == nil {
		return 0
	}
	speedValue := float64(strain.DifficultyToPerformance(c.attrs.SpeedDifficulty))

	excessSpeedDifficultyCutoff := 100 + float64(220*strain.Pow(22 / *c.speedDeviation, 6.5))
	if speedValue <= excessSpeedDifficultyCutoff {
		return 1.0
	}

	const scale = 50
	adjustedSpeedValue := scale * (strain.Log((speedValue-excessSpeedDifficultyCutoff)/scale+1) + excessSpeedDifficultyCutoff/scale)

	lerp := 1 - strain.ReverseLerp(*c.speedDeviation, 22.0, 27.0)
	adjustedSpeedValue = dotnetLerp(adjustedSpeedValue, speedValue, lerp)
	return adjustedSpeedValue / speedValue
}

// runtimePi keeps 2/Math.PI a rounded double division as in C#, not Go's exact constant arithmetic.
var runtimePi = math.Pi

func missPenalty(missCount, difficultStrainCount float64) float64 {
	return 0.93 / (missCount/(4*strain.Log(math.Max(1, difficultStrainCount))) + 1)
}

func (c *performanceCalc) comboScalingFactor() float64 {
	if c.attrs.MaxCombo <= 0 {
		return 1.0
	}
	return math.Min(strain.Pow(float64(c.scoreMaxCombo), 0.8)/strain.Pow(float64(c.attrs.MaxCombo), 0.8), 1.0)
}

// legacyScoreMultiplier is OsuLegacyScoreMissCalculator.getLegacyScoreMultiplier.
func legacyScoreMultiplier(m mods.Mods) float64 {
	if m.HasAny(mods.RX | mods.AP) {
		return 0
	}
	scoreV2 := m.Has(mods.V2)
	multiplier := 1.0
	if m.Has(mods.NF) && !scoreV2 {
		multiplier *= 0.5
	}
	if m.Has(mods.EZ) {
		multiplier *= 0.5
	}
	if m.Has(mods.HT) {
		multiplier *= 0.3
	}
	if m.Has(mods.HD) {
		multiplier *= 1.06
	}
	if m.Has(mods.HR) {
		if scoreV2 {
			multiplier *= 1.10
		} else {
			multiplier *= 1.06
		}
	}
	if m.HasAny(mods.DT | mods.NC) {
		if scoreV2 {
			multiplier *= 1.20
		} else {
			multiplier *= 1.12
		}
	}
	if m.Has(mods.FL) {
		multiplier *= 1.12
	}
	if m.Has(mods.SO) {
		multiplier *= 0.9
	}
	return multiplier
}

// legacyScoreMissCount is OsuLegacyScoreMissCalculator.Calculate.
func (c *performanceCalc) legacyScoreMissCount(score ScoreParams) float64 {
	a := &c.attrs
	if a.MaxCombo == 0 || score.LegacyTotalScore == 0 {
		return 0
	}
	acc := scoreAccuracy(*a, score)

	scoreV1Multiplier := a.LegacyScoreBaseMultiplier * legacyScoreMultiplier(c.mods)
	relevantComboPerObject := c.relevantScoreComboPerObject()
	maximumMissCount := c.maximumComboBasedMissCount(score)

	scoreObtainedDuringMaxCombo := c.scoreAtCombo(float64(score.MaxCombo), relevantComboPerObject, scoreV1Multiplier, acc)
	remainingScore := float64(score.LegacyTotalScore) - scoreObtainedDuringMaxCombo
	if remainingScore <= 0 {
		return maximumMissCount
	}

	remainingCombo := float64(a.MaxCombo - score.MaxCombo)
	expectedRemainingScore := c.scoreAtCombo(remainingCombo, relevantComboPerObject, scoreV1Multiplier, acc)

	scoreBasedMissCount := expectedRemainingScore / remainingScore
	scoreBasedMissCount = math.Max(scoreBasedMissCount, 1)
	return math.Min(scoreBasedMissCount, maximumMissCount)
}

func (c *performanceCalc) scoreAtCombo(combo, relevantComboPerObject, scoreV1Multiplier, acc float64) float64 {
	a := &c.attrs
	totalHits := c.totalHits()

	estimatedObjects := combo/relevantComboPerObject - 1

	comboScore := 0.0
	if relevantComboPerObject > 0 {
		comboScore = (float64(2*(relevantComboPerObject-1)) + float64((estimatedObjects-1)*relevantComboPerObject)) * estimatedObjects / 2
	}
	comboScore *= acc * 300 / 25 * scoreV1Multiplier

	objectsHit := float64(totalHits-c.countMiss) * combo / float64(a.MaxCombo)
	nonComboScore := (300 + a.NestedScorePerObject) * acc * objectsHit

	return float64(comboScore) + float64(nonComboScore)
}

func (c *performanceCalc) relevantScoreComboPerObject() float64 {
	a := &c.attrs
	comboScore := a.MaximumLegacyComboScore
	comboScore /= 300.0 / 25.0 * a.LegacyScoreBaseMultiplier

	result := float64((a.MaxCombo - 2) * a.MaxCombo)
	result /= math.Max(float64(a.MaxCombo)+float64(2*(comboScore-1)), 1)
	return result
}

func (c *performanceCalc) maximumComboBasedMissCount(score ScoreParams) float64 {
	a := &c.attrs
	countMiss := c.countMiss
	if a.SliderCount <= 0 {
		return float64(countMiss)
	}
	totalImperfectHits := c.totalImperfectHits()

	missCount := 0.0

	likelyMissedSliderendPortion := 0.04 + float64(0.06*strain.PowInt(math.Min(a.AimTopWeightedSliderFactor, 1), 2))
	fullComboThreshold := float64(a.MaxCombo) - math.Min(4+float64(likelyMissedSliderendPortion*float64(a.SliderCount)), float64(a.SliderCount))

	if float64(score.MaxCombo) < fullComboThreshold {
		missCount = strain.Pow(fullComboThreshold/math.Max(1.0, float64(score.MaxCombo)), 2.5)
	}
	missCount = math.Min(missCount, float64(totalImperfectHits))

	maxPossibleSliderBreaks := min(a.SliderCount, (a.MaxCombo-score.MaxCombo)/2)
	sliderBreaks := missCount - float64(countMiss)
	if sliderBreaks > float64(maxPossibleSliderBreaks) {
		missCount = float64(countMiss + maxPossibleSliderBreaks)
	}
	return missCount
}
