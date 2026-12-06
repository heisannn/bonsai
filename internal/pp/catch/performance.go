package catch

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

// PerformanceAttributes is CatchPerformanceAttributes.
type PerformanceAttributes struct {
	Total float64
}

// ScoreParams is the score a performance value is calculated for. In catch,
// N300 counts fruits (Great), N100 droplets (LargeTickHit), N50 tiny droplets
// (SmallTickHit), NKatu missed tiny droplets (SmallTickMiss) and NMiss missed
// fruits and droplets (Miss + LargeTickMiss).
type ScoreParams struct {
	Mods     mods.Mods
	MaxCombo int

	N300, N100, N50, NKatu, NMiss int
}

// CalculatePerformance is CatchPerformanceCalculator.CreatePerformanceAttributes.
func CalculatePerformance(bm *beatmap.Beatmap, attrs DifficultyAttributes, score ScoreParams) PerformanceAttributes {
	num300, num100, num50, numKatu := score.N300, score.N100, score.N50, score.NKatu
	numMiss := max(0, score.NMiss)

	scoreMaxCombo := float64(min(max(score.MaxCombo, 0), attrs.MaxCombo))

	value := strain.Pow(float64(5.0*math.Max(1.0, attrs.StarRating/0.0049))-4.0, 2.0) / 100000.0

	numTotalHits := numMiss + num100 + num300

	lengthBonus := 0.95 + float64(0.3*math.Min(1.0, float64(numTotalHits)/2500.0))
	if numTotalHits > 2500 {
		lengthBonus += float64(strain.Log10(float64(numTotalHits)/2500.0) * 0.475)
	}
	value *= lengthBonus

	value *= strain.PowInt(0.97, numMiss)

	if attrs.MaxCombo > 0 {
		value *= math.Min(strain.Pow(scoreMaxCombo, 0.35)/strain.Pow(float64(attrs.MaxCombo), 0.35), 1.0)
	}

	diff := applyDifficultyMods(bm.Difficulty, score.Mods)
	clockRate := score.Mods.ClockRate()

	preempt := mods.DifficultyRange(float64(diff.AR), 1800, 1200, 450) / clockRate

	var approachRate float64
	if preempt > 1200.0 {
		approachRate = -(preempt - 1800.0) / 120.0
	} else {
		approachRate = -(preempt-1200.0)/150.0 + 5.0
	}

	approachRateFactor := 1.0
	if approachRate > 9.0 {
		approachRateFactor += float64(0.1 * (approachRate - 9.0))
	}
	if approachRate > 10.0 {
		approachRateFactor += float64(0.1 * (approachRate - 10.0))
	} else if approachRate < 8.0 {
		approachRateFactor += float64(0.025 * (8.0 - approachRate))
	}
	value *= approachRateFactor

	if score.Mods.Has(mods.HD) {
		if approachRate <= 10.0 {
			value *= 1.05 + float64(0.075*(10.0-approachRate))
		} else if approachRate > 10.0 {
			value *= 1.01 + float64(0.04*(11.0-math.Min(11.0, approachRate)))
		}
	}

	if score.Mods.Has(mods.FL) {
		value *= 1.35 * lengthBonus
	}

	accuracy := 0.0
	if totalHits := num50 + num100 + num300 + numMiss + numKatu; totalHits != 0 {
		accuracy = clampF64(float64(num50+num100+num300)/float64(totalHits), 0, 1)
	}
	value *= strain.Pow(accuracy, 5.5)

	if score.Mods.Has(mods.NF) {
		value *= math.Max(0.90, 1.0-float64(0.02*float64(numMiss)))
	}

	return PerformanceAttributes{Total: value}
}
