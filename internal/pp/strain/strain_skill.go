package strain

import "math"

// StrainSkill ports StrainSkill.cs: strain is sampled per object, and the peak
// of every fixed-length section is kept for a geometrically weighted sum.
type StrainSkill[T Object] struct {
	Skill

	// DecayWeight is the weight ratio between consecutive sorted peaks (C# default 0.9).
	DecayWeight float64
	// SectionLength is the section duration in ms (C# default 400).
	SectionLength int

	// StrainValueAt returns the strain at current (abstract in C#).
	StrainValueAt func(current T) float64
	// CalculateInitialStrain returns the strain carried into a new section starting at time (abstract in C#).
	CalculateInitialStrain func(time float64, current T) float64

	currentSectionPeak float64
	currentSectionEnd  float64
	strainPeaks        []float64
}

// NewStrainSkill returns a StrainSkill with the C# defaults.
func NewStrainSkill[T Object](strainValueAt func(T) float64, initialStrain func(float64, T) float64) *StrainSkill[T] {
	return &StrainSkill[T]{
		DecayWeight:            0.9,
		SectionLength:          400,
		StrainValueAt:          strainValueAt,
		CalculateInitialStrain: initialStrain,
	}
}

// Process feeds the next object; objects must arrive in index order.
func (s *StrainSkill[T]) Process(current T) {
	s.record(s.processInternal(current))
}

func (s *StrainSkill[T]) processInternal(current T) float64 {
	base := current.Base()
	sectionLength := float64(s.SectionLength)

	if base.Index == 0 {
		s.currentSectionEnd = math.Ceil(base.StartTime/sectionLength) * sectionLength
	}

	for base.StartTime > s.currentSectionEnd {
		s.strainPeaks = append(s.strainPeaks, s.currentSectionPeak)
		s.currentSectionPeak = s.CalculateInitialStrain(s.currentSectionEnd, current)
		s.currentSectionEnd += sectionLength
	}

	strain := s.StrainValueAt(current)
	s.currentSectionPeak = math.Max(strain, s.currentSectionPeak)
	return strain
}

// GetCurrentStrainPeaks returns the saved section peaks followed by the current section's peak.
// The returned slice is a fresh copy.
func (s *StrainSkill[T]) GetCurrentStrainPeaks() []float64 {
	out := make([]float64, len(s.strainPeaks), len(s.strainPeaks)+1)
	copy(out, s.strainPeaks)
	return append(out, s.currentSectionPeak)
}

// DifficultyValue is the default weighted sum of the sorted section peaks.
// Rulesets that override DifficultyValue in C# compute their own from GetCurrentStrainPeaks.
func (s *StrainSkill[T]) DifficultyValue() float64 {
	difficulty := 0.0
	weight := 1.0
	for _, strain := range sortedDescendingPositive(s.GetCurrentStrainPeaks()) {
		difficulty += float64(strain * weight)
		weight = float64(weight * s.DecayWeight)
	}
	return difficulty
}

// CountTopWeightedStrains counts object strains weighted against the top strain.
func (s *StrainSkill[T]) CountTopWeightedStrains(difficultyValue float64) float64 {
	return countTopWeighted(s.objectDifficulties, difficultyValue, s.DecayWeight)
}
