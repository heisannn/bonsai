// Package strain ports the ruleset-independent difficulty skill machinery of
// osu.Game.Rulesets.Difficulty (Skill, StrainSkill, StrainDecaySkill,
// HarmonicSkill, VariableLengthStrainSkill) and DiffUtils.
//
// C# subclasses override abstract members; here each skill is a struct whose
// overridable behaviour is a func field set by the ruleset. Skills read the
// shared timing of an object through DifficultyHitObject, which ruleset
// objects embed:
//
//	type OsuObject struct {
//		strain.DifficultyHitObject
//		// ruleset fields...
//	}
//
// so that *OsuObject satisfies Object.
package strain

import "slices"

// DifficultyHitObject is the clock-rate-adjusted timing every skill reads
// (the ruleset-independent part of DifficultyHitObject.cs).
type DifficultyHitObject struct {
	// Index is the position in the difficulty object list; skills treat 0 as the first object.
	Index     int
	StartTime float64
	EndTime   float64
	DeltaTime float64
	ClockRate float64
}

// Base returns d. Ruleset object types embed DifficultyHitObject and inherit it.
func (d *DifficultyHitObject) Base() *DifficultyHitObject { return d }

// Object is any ruleset difficulty object embedding DifficultyHitObject.
type Object interface {
	Base() *DifficultyHitObject
}

// Skill is the list of per-object difficulties every skill records while processing.
type Skill struct {
	objectDifficulties []float64
}

// ObjectDifficulties returns the value recorded for each processed object, in processing order.
func (s *Skill) ObjectDifficulties() []float64 { return s.objectDifficulties }

func (s *Skill) record(v float64) { s.objectDifficulties = append(s.objectDifficulties, v) }

// countTopWeighted is the logistic sum shared by StrainSkill and
// VariableLengthStrainSkill.CountTopWeightedStrains.
func countTopWeighted(difficulties []float64, difficultyValue, decayWeight float64) float64 {
	if len(difficulties) == 0 {
		return 0
	}
	consistentTopStrain := difficultyValue * (1 - decayWeight)
	if consistentTopStrain == 0 {
		return float64(len(difficulties))
	}
	sum := 0.0
	for _, s := range difficulties {
		sum += Logistic(s/consistentTopStrain, 0.88, 10, 1.1)
	}
	return sum
}

func sortedDescendingPositive(v []float64) []float64 {
	out := make([]float64, 0, len(v))
	for _, x := range v {
		if x > 0 {
			out = append(out, x)
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out
}
