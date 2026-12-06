package strain

import "math"

// StrainPeak is the peak strain of one variable-length section.
type StrainPeak struct {
	Value float64
	// SectionLength is rounded half-to-even, as Math.Round does.
	SectionLength float64
}

func newStrainPeak(value, sectionLength float64) StrainPeak {
	return StrainPeak{Value: value, SectionLength: math.RoundToEven(sectionLength)}
}

// equals mirrors the record struct's generated equality (double.Equals treats NaN as equal to NaN).
func (p StrainPeak) equals(o StrainPeak) bool {
	return doubleEquals(p.Value, o.Value) && doubleEquals(p.SectionLength, o.SectionLength)
}

// VariableLengthStrainSkill ports VariableLengthStrainSkill.cs: a new section
// starts at every object whose strain exceeds the current peak, so sections
// vary in length up to MaxSectionLength.
type VariableLengthStrainSkill[T Object] struct {
	Skill

	DecayWeight      float64
	MaxSectionLength int

	// StrainValueAt returns the strain at current (abstract in C#).
	StrainValueAt func(current T) float64
	// CalculateInitialStrain returns the strain carried into a new section starting at time (abstract in C#).
	CalculateInitialStrain func(time float64, current T) float64

	currentSectionPeak  float64
	currentSectionBegin float64
	currentSectionEnd   float64
	maxStoredLength     float64
	totalLength         float64

	strainPeaks   []StrainPeak
	queuedStrains []queuedStrain
	finalPeak     *StrainPeak
}

type queuedStrain struct {
	strainValue float64
	startTime   float64
}

// NewVariableLengthStrainSkill mirrors the C# constructor; C# defaults are decayWeight 0.9, maxSectionLength 400.
func NewVariableLengthStrainSkill[T Object](decayWeight float64, maxSectionLength int, strainValueAt func(T) float64, initialStrain func(float64, T) float64) *VariableLengthStrainSkill[T] {
	return &VariableLengthStrainSkill[T]{
		DecayWeight:            decayWeight,
		MaxSectionLength:       maxSectionLength,
		StrainValueAt:          strainValueAt,
		CalculateInitialStrain: initialStrain,
		maxStoredLength:        11 / (1 - decayWeight),
	}
}

// Process feeds the next object; objects must arrive in index order.
func (s *VariableLengthStrainSkill[T]) Process(current T) {
	s.record(s.processInternal(current))
}

func (s *VariableLengthStrainSkill[T]) processInternal(current T) float64 {
	base := current.Base()
	maxLen := float64(s.MaxSectionLength)

	if base.Index == 0 {
		s.currentSectionBegin = base.StartTime
		s.currentSectionEnd = s.currentSectionBegin + maxLen
		s.currentSectionPeak = s.StrainValueAt(current)
		return s.currentSectionPeak
	}

	s.backfillPeaks(current)

	currentStrain := s.StrainValueAt(current)

	if currentStrain > s.currentSectionPeak {
		s.queuedStrains = s.queuedStrains[:0]
		s.saveCurrentPeak(base.StartTime - s.currentSectionBegin)
		s.currentSectionBegin = base.StartTime
		s.currentSectionEnd = s.currentSectionBegin + maxLen
		s.currentSectionPeak = currentStrain
	} else {
		for n := len(s.queuedStrains); n > 0 && s.queuedStrains[n-1].strainValue < currentStrain; n = len(s.queuedStrains) {
			s.queuedStrains = s.queuedStrains[:n-1]
		}
		s.queuedStrains = append(s.queuedStrains, queuedStrain{currentStrain, base.StartTime})
	}

	return currentStrain
}

func (s *VariableLengthStrainSkill[T]) backfillPeaks(current T) {
	start := current.Base().StartTime
	maxLen := float64(s.MaxSectionLength)

	for start > s.currentSectionEnd {
		s.saveCurrentPeak(s.currentSectionEnd - s.currentSectionBegin)
		s.currentSectionBegin = s.currentSectionEnd

		if len(s.queuedStrains) > 0 {
			q := s.queuedStrains[0]
			s.queuedStrains = s.queuedStrains[1:]

			s.currentSectionEnd = q.startTime + maxLen
			s.currentSectionPeak = s.CalculateInitialStrain(s.currentSectionBegin, current)
			s.currentSectionPeak = math.Max(s.currentSectionPeak, q.strainValue)
		} else {
			s.currentSectionEnd = s.currentSectionBegin + maxLen
			s.currentSectionPeak = s.CalculateInitialStrain(s.currentSectionBegin, current)
		}
	}
}

func (s *VariableLengthStrainSkill[T]) saveCurrentPeak(sectionLength float64) {
	if s.finalPeak != nil {
		s.removePeak(*s.finalPeak)
		s.finalPeak = nil
	}

	s.addPeakInPlace(newStrainPeak(s.currentSectionPeak, sectionLength))
	s.totalLength += sectionLength

	for s.totalLength > s.maxStoredLength*float64(s.MaxSectionLength) {
		last := len(s.strainPeaks) - 1
		s.totalLength -= s.strainPeaks[last].SectionLength
		s.strainPeaks = s.strainPeaks[:last]
	}
}

// GetCurrentStrainPeaks returns the stored peaks, highest first, including the
// current section. Like the C# source it inserts the current section once and
// keeps it until the next peak is saved. The returned slice is a copy.
func (s *VariableLengthStrainSkill[T]) GetCurrentStrainPeaks() []StrainPeak {
	if s.finalPeak == nil {
		p := newStrainPeak(s.currentSectionPeak, s.currentSectionEnd-s.currentSectionBegin)
		s.finalPeak = &p
		s.addPeakInPlace(p)
	}
	return append([]StrainPeak(nil), s.strainPeaks...)
}

// CountTopWeightedStrains counts object strains weighted against the top strain.
func (s *VariableLengthStrainSkill[T]) CountTopWeightedStrains(difficultyValue float64) float64 {
	return countTopWeighted(s.objectDifficulties, difficultyValue, s.DecayWeight)
}

// addPeakInPlace is osu.Framework's List.AddInPlace: List.BinarySearch with
// StrainPeak.CompareTo (descending by Value), inserting at the found index.
// Equal values land wherever the binary search probes first, which decides
// which equal-valued peak is trimmed later, so the probe order is reproduced.
func (s *VariableLengthStrainSkill[T]) addPeakInPlace(p StrainPeak) {
	lo, hi := 0, len(s.strainPeaks)-1
	index := -1
	for lo <= hi {
		i := lo + (hi-lo)>>1
		order := compareDouble(p.Value, s.strainPeaks[i].Value)
		if order == 0 {
			index = i
			break
		}
		if order < 0 {
			lo = i + 1
		} else {
			hi = i - 1
		}
	}
	if index < 0 {
		index = lo
	}
	s.strainPeaks = append(s.strainPeaks, StrainPeak{})
	copy(s.strainPeaks[index+1:], s.strainPeaks[index:])
	s.strainPeaks[index] = p
}

func (s *VariableLengthStrainSkill[T]) removePeak(p StrainPeak) {
	for i, x := range s.strainPeaks {
		if x.equals(p) {
			s.strainPeaks = append(s.strainPeaks[:i], s.strainPeaks[i+1:]...)
			return
		}
	}
}

// compareDouble is double.CompareTo: NaN sorts below every number and equals itself.
func compareDouble(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	case a == b:
		return 0
	case math.IsNaN(a):
		if math.IsNaN(b) {
			return 0
		}
		return -1
	default:
		return 1
	}
}

func doubleEquals(a, b float64) bool {
	return a == b || (math.IsNaN(a) && math.IsNaN(b))
}
