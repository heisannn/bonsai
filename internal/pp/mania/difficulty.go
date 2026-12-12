// Package mania ports osu!mania's beatmap conversion, difficulty and
// performance calculation from osu!lazer (osu.Game.Rulesets.Mania).
package mania

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

const difficultyMultiplier = 0.018

// DifficultyAttributes is ManiaDifficultyAttributes.
type DifficultyAttributes struct {
	StarRating float64
	MaxCombo   int
	Notes      int
}

// CalculateDifficulty runs ManiaDifficultyCalculator on bm with m applied.
// A beatmap osu! fails to convert yields zero attributes.
func CalculateDifficulty(bm *beatmap.Beatmap, m mods.Mods) (attrs DifficultyAttributes) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(conversionError); !ok {
				panic(r)
			}
			attrs = DifficultyAttributes{}
		}
	}()

	c := newConverter(bm, m)
	objects := c.convert()
	totalColumns := c.totalColumns()

	if m.Has(mods.MR) {
		for _, h := range objects {
			h.column = totalColumns - 1 - h.column
		}
	}

	if len(objects) == 0 {
		return DifficultyAttributes{}
	}

	diffObjects := createDifficultyObjects(objects, totalColumns, m.ClockRate())
	s := newStrain(diffObjects, totalColumns)
	for _, o := range diffObjects {
		s.Process(o)
	}

	maxCombo := 0
	for _, h := range objects {
		maxCombo += maxComboForObject(h)
	}

	return DifficultyAttributes{
		StarRating: s.DifficultyValue() * difficultyMultiplier,
		MaxCombo:   maxCombo,
		Notes:      len(objects),
	}
}

func maxComboForObject(h *hitObject) int {
	if h.hold {
		return 1 + saturatingInt((h.endTime()-h.startTime)/100)
	}
	return 1
}

// difficultyObject is ManiaDifficultyHitObject.
type difficultyObject struct {
	strain.DifficultyHitObject

	column             int
	previousHitObjects []*difficultyObject
	columnStrainTime   float64
}

func createDifficultyObjects(hitObjects []*hitObject, totalColumns int, clockRate float64) []*difficultyObject {
	sorted := make([]*hitObject, len(hitObjects))
	copy(sorted, hitObjects)
	legacySort(sorted, func(a, b *hitObject) int {
		return int(math.RoundToEven(a.startTime)) - int(math.RoundToEven(b.startTime))
	})

	objects := make([]*difficultyObject, 0, len(sorted))
	perColumn := make([][]*difficultyObject, totalColumns)

	for i := 1; i < len(sorted); i++ {
		h, last := sorted[i], sorted[i-1]
		o := &difficultyObject{
			DifficultyHitObject: strain.DifficultyHitObject{
				Index:     len(objects),
				DeltaTime: (h.startTime - last.startTime) / clockRate,
				StartTime: h.startTime / clockRate,
				EndTime:   h.endTime() / clockRate,
				ClockRate: clockRate,
			},
			column:             h.column,
			previousHitObjects: make([]*difficultyObject, totalColumns),
		}

		col := perColumn[o.column]
		if n := len(col); n > 0 {
			o.columnStrainTime = o.StartTime - col[n-1].StartTime
		} else {
			o.columnStrainTime = o.StartTime
		}

		if n := len(objects); n > 0 {
			prev := objects[n-1]
			copy(o.previousHitObjects, prev.previousHitObjects)
			// intentionally depends on processing order to match live.
			o.previousHitObjects[prev.column] = prev
		}

		objects = append(objects, o)
		perColumn[o.column] = append(perColumn[o.column], o)
	}

	return objects
}

// definitelyBigger is Precision.DefinitelyBigger with an acceptable difference of 1.
func definitelyBigger(a, b float64) bool { return a-1 > b }

// evaluateIndividualStrain is IndividualStrainEvaluator.EvaluateDifficultyOf.
func evaluateIndividualStrain(current *difficultyObject) float64 {
	holdFactor := 1.0
	for _, prev := range current.previousHitObjects {
		if prev == nil {
			continue
		}
		if definitelyBigger(prev.EndTime, current.EndTime) && definitelyBigger(current.StartTime, prev.StartTime) {
			holdFactor = 1.25
			break
		}
	}
	return 2.0 * holdFactor
}

const releaseThreshold = 30

// evaluateOverallStrain is OverallStrainEvaluator.EvaluateDifficultyOf.
func evaluateOverallStrain(current *difficultyObject) float64 {
	startTime, endTime := current.StartTime, current.EndTime
	isOverlapping := false

	closestEndTime := math.Abs(endTime - startTime)
	holdFactor := 1.0
	holdAddition := 0.0

	for _, prev := range current.previousHitObjects {
		if prev == nil {
			continue
		}

		isOverlapping = isOverlapping || (definitelyBigger(prev.EndTime, startTime) &&
			definitelyBigger(endTime, prev.EndTime) &&
			definitelyBigger(startTime, prev.StartTime))

		if definitelyBigger(prev.EndTime, endTime) && definitelyBigger(startTime, prev.StartTime) {
			holdFactor = 1.25
		}

		closestEndTime = math.Min(closestEndTime, math.Abs(endTime-prev.EndTime))
	}

	if isOverlapping {
		holdAddition = strain.Logistic(closestEndTime, releaseThreshold, 0.27, 1)
	}

	return (1 + holdAddition) * holdFactor
}

const (
	individualDecayBase = 0.125
	overallDecayBase    = 0.30
)

// strainSkill is Skills/Strain.cs.
type strainSkill struct {
	*strain.StrainDecaySkill[*difficultyObject]

	individualStrains       []float64
	highestIndividualStrain float64
	overallStrain           float64
}

func applyDecay(value, deltaTime, decayBase float64) float64 {
	return float64(value * strain.Pow(decayBase, deltaTime/1000))
}

func newStrain(objects []*difficultyObject, totalColumns int) *strainSkill {
	s := &strainSkill{individualStrains: make([]float64, totalColumns), overallStrain: 1}
	s.StrainDecaySkill = strain.NewStrainDecaySkill(1, 1, s.strainValueOf)
	s.CalculateInitialStrain = func(offset float64, current *difficultyObject) float64 {
		prevStart := objects[current.Index-1].StartTime
		return applyDecay(s.highestIndividualStrain, offset-prevStart, individualDecayBase) +
			applyDecay(s.overallStrain, offset-prevStart, overallDecayBase)
	}
	return s
}

func (s *strainSkill) strainValueOf(current *difficultyObject) float64 {
	col := current.column

	s.individualStrains[col] = applyDecay(s.individualStrains[col], current.columnStrainTime, individualDecayBase)
	s.individualStrains[col] += evaluateIndividualStrain(current)

	if current.DeltaTime <= 1 {
		s.highestIndividualStrain = math.Max(s.highestIndividualStrain, s.individualStrains[col])
	} else {
		s.highestIndividualStrain = s.individualStrains[col]
	}

	s.overallStrain = applyDecay(s.overallStrain, current.DeltaTime, overallDecayBase)
	s.overallStrain += evaluateOverallStrain(current)

	return s.highestIndividualStrain + s.overallStrain - s.CurrentStrain
}
