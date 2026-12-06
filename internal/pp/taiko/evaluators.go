package taiko

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/strain"
)

// ColourEvaluator.

func colourDifficultyOf(o *diffObject) float64 {
	difficulty := 0.0
	if o.monoStreak != nil && o.monoStreak.objects[0] == o {
		difficulty += monoStreakDifficulty(o.monoStreak)
	}
	if o.altPattern != nil && o.altPattern.first() == o {
		difficulty += alternatingMonoPatternDifficulty(o.altPattern)
	}
	if o.repeating != nil && o.repeating.first() == o {
		difficulty += repeatingHitPatternsDifficulty(o.repeating)
	}
	return float64(difficulty * consistentRatioPenalty(o))
}

func indexLogistic(index int) float64 {
	return strain.LogisticExp(float64(math.E*float64(index))-float64(2*math.E), 1)
}

func monoStreakDifficulty(m *monoStreak) float64 {
	return float64(indexLogistic(m.index) * alternatingMonoPatternDifficulty(m.parent) * 0.5)
}

func alternatingMonoPatternDifficulty(a *alternatingMonoPattern) float64 {
	return float64(indexLogistic(a.index) * repeatingHitPatternsDifficulty(a.parent))
}

func repeatingHitPatternsDifficulty(r *repeatingHitPatterns) float64 {
	return float64(2 * (1 - indexLogistic(r.repetitionInterval)))
}

func consistentRatioPenalty(o *diffObject) float64 {
	const threshold, maxObjectsToCheck = 0.01, 64

	consistentRatioCount := 0
	totalRatioCount := 0.0
	var recentRatios []float64
	current := o
	// Previous(1) is taken once, so after the first step the object is compared with itself.
	previous := o.previous(1)

	for i := 0; i < maxObjectsToCheck; i++ {
		if current.Index <= 1 {
			break
		}
		currentRatio := current.ratio
		previousRatio := previous.ratio
		recentRatios = append(recentRatios, currentRatio)
		if math.Abs(1-currentRatio/previousRatio) <= threshold {
			consistentRatioCount++
			totalRatioCount += currentRatio
			break
		}
		current = previous
	}

	if consistentRatioCount > 0 {
		return 1 - float64(totalRatioCount/float64(consistentRatioCount+1)*0.80)
	}
	if len(recentRatios) <= 1 {
		return 1
	}

	sum := 0.0
	for _, r := range recentRatios {
		sum += r
	}
	average := sum / float64(len(recentRatios))
	maxDeviation := math.Inf(-1)
	for _, r := range recentRatios {
		maxDeviation = math.Max(maxDeviation, math.Abs(r-average))
	}
	return 0.7 + float64(0.3*strain.Smootherstep(maxDeviation, 0, 1))
}

// ReadingEvaluator.

var (
	midVelocityCenter, midVelocityRange   = (480.0 + 360.0) / 2, 480.0 - 360.0
	highVelocityCenter, highVelocityRange = (640.0 + 480.0) / 2, 640.0 - 480.0
)

func readingDifficultyOf(o *diffObject) float64 {
	effectiveBPM := math.Max(1.0, o.effectiveBPM)

	midVelocityDifficulty := 0.5 * strain.Logistic(effectiveBPM, midVelocityCenter, 1.0/(midVelocityRange/10), 1)

	expectedDeltaTime := 21000.0 / effectiveBPM
	objectDensity := expectedDeltaTime / math.Max(1.0, o.DeltaTime)

	densityPenalty := strain.Logistic(objectDensity, 0.925, 15, 1)

	highVelocityDifficulty := (1.0 - float64(0.33*densityPenalty)) *
		strain.Logistic(effectiveBPM, highVelocityCenter+float64(8*densityPenalty), (1.0+float64(0.5*densityPenalty))/(highVelocityRange/10), 1)

	return float64(midVelocityDifficulty) + float64(highVelocityDifficulty)
}

// RhythmEvaluator.

func rhythmDifficultyOf(o *diffObject) float64 {
	if o.kind != kindHit {
		return 0
	}

	sameRhythm, samePattern, intervalPenalty, gapPenalty := 0.0, 0.0, 0.0, 0.0
	hitWindow := o.hitWindowGreat

	if g := o.rhythmGroup; g != nil && g.objects[0] == o {
		sameRhythm += float64(10.0 * rhythmGroupDifficulty(g, hitWindow))
		intervalPenalty = repeatedIntervalPenalty(g, hitWindow)
		gapPenalty = longGapPenalty(g.previous)
	}

	if p := o.patternGroup; p != nil && p.first() == o {
		samePattern += float64(1.15 * ratioDifficulty(p.intervalRatio()))
	}

	return float64(math.Max(sameRhythm, samePattern) * intervalPenalty * gapPenalty)
}

func rhythmGroupDifficulty(g *rhythmGroup, hitWindow float64) float64 {
	intervalDifficulty := ratioDifficulty(g.hitObjectRatio)
	intervalDifficulty *= repeatedIntervalPenalty(g, hitWindow)

	if prev := g.previous; prev != nil && prev.hasHitObjectInterval && len(g.objects) > 1 {
		expectedDurationFromPrevious := float64(prev.hitObjectInterval * float64(len(g.objects)))
		durationDifference := g.duration() - expectedDurationFromPrevious
		if durationDifference > 0 {
			intervalDifficulty *= strain.Logistic(durationDifference/hitWindow, 0.35, 2, 1)
		}
	}

	intervalDifficulty *= strain.Logistic(g.duration()/hitWindow, 0.3, 2, 1)

	return strain.Pow(intervalDifficulty, 0.75)
}

func repeatedIntervalPenalty(g *rhythmGroup, hitWindow float64) float64 {
	const threshold = 0.1

	sameInterval := func(start *rhythmGroup, intervalCount int) float64 {
		var intervals []float64
		for i, cur := 0, start; i < intervalCount && cur != nil; i, cur = i+1, cur.previous {
			if cur.hasHitObjectInterval {
				intervals = append(intervals, cur.hitObjectInterval)
			}
		}
		if len(intervals) < intervalCount {
			return 1.0
		}
		for i := range intervals {
			for j := i + 1; j < len(intervals); j++ {
				if math.Abs(1-intervals[i]/intervals[j]) <= threshold {
					return 0.80
				}
			}
		}
		return 1.0
	}

	longIntervalPenalty := sameInterval(g, 3)
	shortIntervalPenalty := 1.0
	if len(g.objects) < 6 {
		shortIntervalPenalty = sameInterval(g, 4)
	}

	durationPenalty := math.Max(1-g.duration()*2/hitWindow, 0.5)

	return math.Min(longIntervalPenalty, shortIntervalPenalty) * durationPenalty
}

func longGapPenalty(prev *rhythmGroup) float64 {
	if prev == nil {
		return 1.0
	}

	gapInterval := prev.objects[0].DeltaTime
	rhythmInterval := gapInterval
	if prev.hasHitObjectInterval {
		rhythmInterval = prev.hitObjectInterval
	}
	rhythmLength := float64(len(prev.objects))

	gapRatio := gapInterval / math.Max(rhythmInterval, 1)
	gapFactor := strain.Logistic(gapRatio, 1.75, 20, 1)
	lengthFactor := strain.ReverseLerp(rhythmLength, 8, 2)

	return 1.0 - float64(0.75*gapFactor*lengthFactor)
}

func ratioDifficulty(ratio float64) float64 {
	const terms = 8
	difficulty := 0.0

	if !isNormal(ratio) {
		ratio = 0
	}

	for i := 1; i <= terms; i++ {
		difficulty += termPenalty(ratio, i, 4, 1)
	}

	difficulty += terms / (1 + ratio)

	difficulty += strain.BellCurve(ratio, 1, 0.5, 1)

	difficulty -= strain.BellCurve(ratio, 1, 0.3, 1)

	difficulty = math.Max(difficulty, 0)
	return difficulty / math.Sqrt(8)
}

func termPenalty(ratio float64, denominator int, power, multiplier float64) float64 {
	return float64(-multiplier * strain.Pow(math.Cos(float64(denominator)*math.Pi*ratio), power))
}

// isNormal is double.IsNormal: finite, non-zero and not subnormal.
func isNormal(v float64) bool {
	a := math.Abs(v)
	return a >= 0x1p-1022 && !math.IsInf(a, 0) && !math.IsNaN(a)
}

// StaminaEvaluator.

func staminaDifficultyOf(o *diffObject) float64 {
	if o.kind != kindHit {
		return 0
	}

	previous := o.previous(1)
	previousMono := o.previousMono(availableFingersFor(o) - 1)

	objectStrain := 0.5
	if previous == nil {
		return objectStrain
	}
	if previousMono != nil {
		objectStrain += speedBonus(o.StartTime-previousMono.StartTime) + float64(0.5*speedBonus(o.StartTime-previous.StartTime))
	}
	return objectStrain
}

func speedBonus(interval float64) float64 {
	return 20 / math.Max(interval, 1)
}

func availableFingersFor(o *diffObject) int {
	if prev := o.previousColourChange(); prev != nil && o.StartTime-prev.StartTime < 300 {
		return 2
	}
	if next := o.nextColourChange(); next != nil && next.StartTime-o.StartTime < 300 {
		return 2
	}
	return 8
}
