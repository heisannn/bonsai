package mania

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

// ScoreParams are a score's mods and stable hit counts. In mania NGeki is
// Perfect (MAX), N300 Great, NKatu Good (200), N100 Ok, N50 Meh and NMiss Miss.
type ScoreParams struct {
	Mods                                 mods.Mods
	MaxCombo                             int
	NGeki, N300, NKatu, N100, N50, NMiss int
}

// PerformanceAttributes is ManiaPerformanceAttributes.
type PerformanceAttributes struct {
	Total      float64
	Difficulty float64
}

// CalculatePerformance ports ManiaPerformanceCalculator. Mania pp depends only
// on star rating and the judgement counts, so bm is unused and Classic makes no difference.
func CalculatePerformance(_ *beatmap.Beatmap, attrs DifficultyAttributes, score ScoreParams) PerformanceAttributes {
	countPerfect := score.NGeki
	countGreat := score.N300
	countGood := score.NKatu
	countOk := score.N100
	countMeh := score.N50
	countMiss := max(0, score.NMiss)

	totalHits := float64(countPerfect + countOk + countGreat + countGood + countMeh + countMiss)

	scoreAccuracy := 0.0
	if totalHits != 0 {
		scoreAccuracy = float64(countPerfect*320+countGreat*300+countGood*200+countOk*100+countMeh*50) / (totalHits * 320)
	}
	scoreAccuracy = clampF64(scoreAccuracy, 0, 1)

	multiplier := 1.0
	if score.Mods.Has(mods.NF) {
		multiplier *= 0.75
	}
	if score.Mods.Has(mods.EZ) {
		multiplier *= 0.5
	}

	difficultyValue := 8.0 * strain.Pow(math.Max(attrs.StarRating-0.15, 0.05), 2.2) *
		math.Max(0, float64(5*scoreAccuracy)-4) *
		(1 + float64(0.1*math.Min(1, totalHits/1500)))

	return PerformanceAttributes{
		Difficulty: difficultyValue,
		Total:      difficultyValue * multiplier,
	}
}
