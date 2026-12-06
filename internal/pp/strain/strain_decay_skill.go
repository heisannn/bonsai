package strain

// StrainDecaySkill ports StrainDecaySkill.cs: a StrainSkill whose strain
// decays exponentially between objects and grows by StrainValueOf * SkillMultiplier.
type StrainDecaySkill[T Object] struct {
	StrainSkill[T]

	// SkillMultiplier scales each object's StrainValueOf.
	SkillMultiplier float64
	// StrainDecayBase is the fraction of strain left after one second, e.g. 0.15.
	StrainDecayBase float64
	// StrainValueOf returns the raw strain added by current (abstract in C#).
	// It may read CurrentStrain, which already has the decay since the previous object applied.
	StrainValueOf func(current T) float64

	// CurrentStrain is the decayed running strain (protected CurrentStrain in C#).
	CurrentStrain float64

	prevStartTime float64
}

// NewStrainDecaySkill returns a StrainDecaySkill with StrainSkill's defaults.
// Rulesets that override StrainValueAt or CalculateInitialStrain in C# replace
// the corresponding func field on the embedded StrainSkill after construction.
func NewStrainDecaySkill[T Object](skillMultiplier, strainDecayBase float64, strainValueOf func(T) float64) *StrainDecaySkill[T] {
	s := &StrainDecaySkill[T]{
		SkillMultiplier: skillMultiplier,
		StrainDecayBase: strainDecayBase,
		StrainValueOf:   strainValueOf,
	}
	s.DecayWeight = 0.9
	s.SectionLength = 400
	s.StrainValueAt = s.defaultStrainValueAt
	s.CalculateInitialStrain = s.defaultInitialStrain
	return s
}

// Process feeds the next object; objects must arrive in index order.
func (s *StrainDecaySkill[T]) Process(current T) {
	s.StrainSkill.Process(current)
	s.prevStartTime = current.Base().StartTime
}

// StrainDecay is StrainDecayBase^(ms/1000).
func (s *StrainDecaySkill[T]) StrainDecay(ms float64) float64 {
	return Pow(s.StrainDecayBase, ms/1000)
}

func (s *StrainDecaySkill[T]) defaultInitialStrain(time float64, _ T) float64 {
	return s.CurrentStrain * s.StrainDecay(time-s.prevStartTime)
}

func (s *StrainDecaySkill[T]) defaultStrainValueAt(current T) float64 {
	s.CurrentStrain = float64(s.CurrentStrain * s.StrainDecay(current.Base().DeltaTime))
	s.CurrentStrain += float64(s.StrainValueOf(current) * s.SkillMultiplier)
	return s.CurrentStrain
}
