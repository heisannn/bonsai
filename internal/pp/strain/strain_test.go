package strain

import (
	"math"
	"testing"
)

func objectsAt(times ...float64) []*testObject {
	out := make([]*testObject, len(times))
	for i, t := range times {
		o := &testObject{DifficultyHitObject{Index: i, StartTime: t, EndTime: t, ClockRate: 1}}
		if i > 0 {
			o.DeltaTime = t - times[i-1]
		}
		out[i] = o
	}
	return out
}

func TestStrainDecaySkillSections(t *testing.T) {
	s := NewStrainDecaySkill(1, 1, func(*testObject) float64 { return 0 })
	for _, o := range objectsAt(0, 100, 500, 900, 1300) {
		s.Process(o)
	}
	peaks := s.GetCurrentStrainPeaks()
	if len(peaks) != 5 {
		t.Fatalf("got %d peaks want 5: %v", len(peaks), peaks)
	}
	if s.DifficultyValue() != 0 {
		t.Error("zero strain must give zero difficulty")
	}
	if got := s.StrainDecay(1000); got != 1 {
		t.Errorf("StrainDecay = %v", got)
	}
}

func TestStrainSkillWeighting(t *testing.T) {
	s := NewStrainSkill(func(*testObject) float64 { return 1 }, func(float64, *testObject) float64 { return 1 })
	n := 10
	times := make([]float64, n)
	for i := range times {
		times[i] = float64(i * 400)
	}
	for _, o := range objectsAt(times...) {
		s.Process(o)
	}
	want, w := 0.0, 1.0
	for i := 0; i < n; i++ {
		want += w
		w *= 0.9
	}
	if got := s.DifficultyValue(); math.Abs(got-want) > 1e-12 {
		t.Errorf("DifficultyValue = %v want %v", got, want)
	}
	if got := s.CountTopWeightedStrains(s.DifficultyValue()); got <= 0 {
		t.Errorf("CountTopWeightedStrains = %v", got)
	}
	if got := len(s.ObjectDifficulties()); got != n {
		t.Errorf("object difficulties %d", got)
	}
}

func TestEmptySkills(t *testing.T) {
	if v := NewStrainSkill(func(*testObject) float64 { return 1 }, nil).DifficultyValue(); v != 0 {
		t.Errorf("empty strain skill = %v", v)
	}
	h := NewHarmonicSkill(func(*testObject) float64 { return 1 })
	if v := h.DifficultyValue(); v != 0 {
		t.Errorf("empty harmonic skill = %v", v)
	}
}

func TestDiffUtils(t *testing.T) {
	if PowInt(3, 0) != 1 || PowInt(3, 1) != 3 || PowInt(3, 4) != 81 || PowInt(2, 10) != 1024 {
		t.Error("PowInt")
	}
	if DifficultyToPerformance(2) != 32 {
		t.Error("DifficultyToPerformance")
	}
	if Lerp(10, 20, 0.25) != 12.5 || ReverseLerp(12.5, 10, 20) != 0.25 {
		t.Error("Lerp/ReverseLerp")
	}
	if Smoothstep(-1, 0, 1) != 0 || Smoothstep(2, 0, 1) != 1 || Smoothstep(0.5, 0, 1) != 0.5 {
		t.Error("Smoothstep")
	}
	if Logistic(0.5, 0.5, 3, 2) != 1 {
		t.Error("Logistic midpoint")
	}
	if BPMToMilliseconds(150, 4) != 100 || MillisecondsToBPM(100, 4) != 150 {
		t.Error("BPM conversions")
	}
	if Erf(0) != 0 || Erf(math.Inf(1)) != 1 || Erf(math.Inf(-1)) != -1 || !math.IsNaN(Erf(math.NaN())) {
		t.Error("Erf specials")
	}
	if Exp(0) != 1 || Log(1) != 0 || Log10(1000) != 3 || Pow(2, 10) != 1024 || Pow(-2, 3) != -8 || !math.IsNaN(Pow(-2, 0.5)) {
		t.Error("libm basics")
	}
}
