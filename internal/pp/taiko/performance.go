package taiko

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

// ScoreParams are the stable-style counts of a score. Taiko maps N300 to
// Great, N100 to Ok and NMiss to Miss; N50, NGeki and NKatu carry no
// judgement the calculator reads (stable's 50 count is always 0 in taiko).
type ScoreParams struct {
	Mods     mods.Mods
	MaxCombo int

	N300, N100, N50, NGeki, NKatu, NMiss int
}

// PerformanceAttributes is TaikoPerformanceAttributes.
type PerformanceAttributes struct {
	Total      float64
	Difficulty float64
	Accuracy   float64
	// EstimatedUnstableRate is nil when no great was hit.
	EstimatedUnstableRate *float64
}

// z is the 99% one-tailed critical value of the normal distribution. It is a
// variable so z*z rounds like C#'s constant folding.
var z = 2.32634787404

type performance struct {
	attrs DifficultyAttributes
	mods  mods.Mods

	countGreat, countOk, countMeh, countMiss int

	greatHitWindow        float64
	estimatedUnstableRate *float64
	totalDifficultHits    float64
}

func (p *performance) totalHits() int { return p.countGreat + p.countOk + p.countMeh + p.countMiss }

// CalculatePerformance is TaikoPerformanceCalculator.Calculate.
func CalculatePerformance(bm *beatmap.Beatmap, attrs DifficultyAttributes, score ScoreParams) PerformanceAttributes {
	p := &performance{
		attrs:      attrs,
		mods:       score.Mods,
		countGreat: score.N300,
		countOk:    score.N100,
		countMiss:  max(0, score.NMiss),
	}

	clockRate := score.Mods.ClockRate()
	od, _ := adjustDifficulty(bm.Difficulty, score.Mods)
	p.greatHitWindow = greatHitWindow(od) / clockRate

	if p.countGreat != 0 && p.greatHitWindow > 0 {
		ur := float64(p.deviationUpperBound(float64(p.countGreat)/float64(p.totalHits())) * 10)
		p.estimatedUnstableRate = &ur
	}

	p.totalDifficultHits = float64(float64(p.totalHits()) * attrs.ConsistencyFactor)

	isConvert := bm.Mode != beatmap.ModeTaiko
	isClassic := score.Mods.Has(mods.Classic)

	difficultyValue := float64(p.difficultyValue(isConvert, isClassic) * 1.08)
	accuracyValue := float64(p.accuracyValue(isConvert) * 1.1)

	return PerformanceAttributes{
		Difficulty:            difficultyValue,
		Accuracy:              accuracyValue,
		EstimatedUnstableRate: p.estimatedUnstableRate,
		Total:                 difficultyValue + accuracyValue,
	}
}

func (p *performance) difficultyValue(isConvert, isClassic bool) float64 {
	if p.estimatedUnstableRate == nil || p.totalDifficultHits == 0 {
		return 0
	}
	ur := *p.estimatedUnstableRate
	a := p.attrs
	tdh := p.totalDifficultHits

	rhythmExpectedUnstableRate := float64(p.deviationUpperBound(1.0) * 10)

	rhythmMaximumUnstableRate := float64(p.deviationUpperBound(0.8) * 10)

	rhythmFactor := strain.ReverseLerp(a.RhythmDifficulty/a.StarRating, 0.15, 0.4)

	rhythmPenalty := 1 - strain.Logistic(
		ur,
		(rhythmExpectedUnstableRate+rhythmMaximumUnstableRate)/2,
		10/(rhythmMaximumUnstableRate-rhythmExpectedUnstableRate),
		float64(0.25*strain.PowInt(rhythmFactor, 3)),
	)

	baseDifficulty := float64(5*math.Max(1.0, a.StarRating*rhythmPenalty/0.110)) - 4.0
	difficultyValue := math.Min(strain.PowInt(baseDifficulty, 3)/69052.51, strain.Pow(baseDifficulty, 2.25)/1250.0)

	difficultyValue *= 1 + float64(0.10*math.Max(0, a.StarRating-10))

	lengthBonus := 1 + float64(0.25*tdh)/(tdh+4000)
	difficultyValue *= lengthBonus

	missPenalty := 0.97 + float64(0.03*tdh)/(tdh+1500)
	difficultyValue *= strain.PowInt(missPenalty, p.countMiss)

	if p.mods.Has(mods.HD) {
		hiddenBonus := 0.1
		if isConvert {
			hiddenBonus = 0.025
		}
		if !p.mods.Has(mods.FL) {
			if !isClassic {
				hiddenBonus *= 0.2
			}
			if p.mods.Has(mods.EZ) && isClassic {
				hiddenBonus *= 0.5
			}
		}
		difficultyValue *= 1 + hiddenBonus
	}

	if p.mods.Has(mods.FL) {
		difficultyValue *= math.Max(1, 1.050-float64(math.Min(a.MonoStaminaFactor/50, 1)*lengthBonus))
	}

	monoAccScalingExponent := 2 + a.MonoStaminaFactor
	monoAccScalingShift := 500 - float64(100*(a.MonoStaminaFactor*3))

	return difficultyValue * strain.Pow(strain.Erf(monoAccScalingShift/(strain.Sqrt2*ur)), monoAccScalingExponent)
}

func (p *performance) accuracyValue(isConvert bool) float64 {
	if p.greatHitWindow <= 0 || p.estimatedUnstableRate == nil {
		return 0
	}
	ur := *p.estimatedUnstableRate
	tdh := p.totalDifficultHits

	accuracyValue := 470 * strain.Pow(0.9885, ur)

	accuracyValue *= 1 + strain.PowInt(50/ur, 2)*strain.Pow(p.attrs.StarRating, 2.8)/600

	if p.mods.Has(mods.HD) && !isConvert {
		accuracyValue *= 1.075
	}

	accuracyValue *= 1 + float64(0.3*tdh)/(tdh+4000)

	memoryLengthBonus := math.Min(1.15, strain.Pow(float64(p.totalHits())/1500.0, 0.3))

	if p.mods.Has(mods.FL) && p.mods.Has(mods.HD) && !isConvert {
		accuracyValue *= math.Max(1.0, 1.05*memoryLengthBonus)
	}

	return accuracyValue
}

func (p *performance) deviationUpperBound(accuracy float64) float64 {
	n := float64(p.totalHits())
	zz := z * z

	pLowerBound := (float64(n*accuracy)+zz/2)/(n+zz) -
		float64(z/(n+zz)*math.Sqrt(float64(n*accuracy*(1-accuracy))+zz/4))

	return p.greatHitWindow / (strain.Sqrt2 * strain.ErfInv(pLowerBound))
}
