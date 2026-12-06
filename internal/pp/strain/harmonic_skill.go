package strain

// HarmonicSkill ports HarmonicSkill.cs: every object's difficulty is kept and
// summed with harmonic weights, hardest first.
type HarmonicSkill[T Object] struct {
	Skill

	// HarmonicScale boosts the weight of the hardest objects (C# default 1.0).
	HarmonicScale float64
	// DecayExponent controls how fast weights fall with rank (C# default 0.9).
	DecayExponent float64

	// ObjectDifficultyOf returns the difficulty of current (abstract in C#).
	ObjectDifficultyOf func(current T) float64
	// GetTransformedDifficulties optionally reshapes the recorded difficulties
	// before summation. Nil means identity. It receives the live slice, as in C#.
	GetTransformedDifficulties func(difficulties []float64) []float64

	// ObjectWeightSum is the sum of weights used by the last DifficultyValue call.
	ObjectWeightSum float64
}

// NewHarmonicSkill returns a HarmonicSkill with the C# defaults.
func NewHarmonicSkill[T Object](objectDifficultyOf func(T) float64) *HarmonicSkill[T] {
	return &HarmonicSkill[T]{
		HarmonicScale:      1.0,
		DecayExponent:      0.9,
		ObjectDifficultyOf: objectDifficultyOf,
	}
}

// Process feeds the next object.
func (s *HarmonicSkill[T]) Process(current T) {
	s.record(s.ObjectDifficultyOf(current))
}

// DifficultyValue is the harmonic weighted sum and also refreshes ObjectWeightSum.
func (s *HarmonicSkill[T]) DifficultyValue() float64 {
	s.ObjectWeightSum = 0
	if len(s.objectDifficulties) == 0 {
		return 0
	}

	difficulties := s.objectDifficulties
	if s.GetTransformedDifficulties != nil {
		difficulties = s.GetTransformedDifficulties(difficulties)
	}

	difficulty := 0.0
	for index, obj := range sortedDescendingPositive(difficulties) {
		boost := s.HarmonicScale / float64(1+index)
		weight := (1 + boost) / (Pow(float64(index), s.DecayExponent) + 1 + boost)
		s.ObjectWeightSum += weight
		difficulty += float64(obj * weight)
	}
	return difficulty
}

// CountTopWeightedObjectDifficulties counts object difficulties weighted against the top one.
// Call DifficultyValue first: it relies on ObjectWeightSum.
func (s *HarmonicSkill[T]) CountTopWeightedObjectDifficulties(difficultyValue float64) float64 {
	if len(s.objectDifficulties) == 0 || s.ObjectWeightSum == 0 {
		return 0
	}
	consistentTopObject := difficultyValue / s.ObjectWeightSum
	if consistentTopObject == 0 {
		return 0
	}
	sum := 0.0
	for _, d := range s.objectDifficulties {
		sum += Logistic(d/consistentTopObject, 0.88, 10, 1.1)
	}
	return sum
}

// DifficultyToPerformance is HarmonicSkill.DifficultyToPerformance: 4 * difficulty^3.
func DifficultyToPerformance(difficulty float64) float64 {
	return 4.0 * PowInt(difficulty, 3)
}
