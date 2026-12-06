package osu

import (
	"math"
	"slices"

	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

// aimSkill is Skills/Aim.cs.
type aimSkill struct {
	*strain.VariableLengthStrainSkill[*diffObject]

	mods           mods.Mods
	includeSliders bool
	currentStrain  float64
	sliderStrains  []float64
}

func newAimSkill(m mods.Mods, includeSliders bool) *aimSkill {
	a := &aimSkill{mods: m, includeSliders: includeSliders}
	a.VariableLengthStrainSkill = strain.NewVariableLengthStrainSkill(0.9, 400, a.strainValueAt, a.initialStrain)
	return a
}

func aimStrainDecay(ms float64) float64 { return strain.Pow(0.2, ms/1000) }

func (a *aimSkill) initialStrain(time float64, current *diffObject) float64 {
	return a.currentStrain * aimStrainDecay(time-current.previous(0).StartTime)
}

func (a *aimSkill) strainValueAt(current *diffObject) float64 {
	if a.mods.Has(mods.AP) {
		return 0
	}
	decay := aimStrainDecay(current.adjustedDeltaTime)
	a.currentStrain *= decay
	a.currentStrain += float64(a.adjustedDifficulty(current) * (1 - decay))

	if current.isSlider() {
		a.sliderStrains = append(a.sliderStrains, a.currentStrain)
	}
	return a.currentStrain
}

func (a *aimSkill) adjustedDifficulty(current *diffObject) float64 {
	const (
		skillMultiplierSnap    = 70.9
		skillMultiplierAgility = 2.35
		skillMultiplierFlow    = 242.0
	)
	snap := evaluateSnapAim(current, a.includeSliders) * skillMultiplierSnap
	agility := evaluateAgility(current) * skillMultiplierAgility
	flow := evaluateFlowAim(current, a.includeSliders) * skillMultiplierFlow

	total := a.totalValue(snap, agility, flow)
	total *= 0.985 + strain.PowInt(math.Max(0, current.overallDifficulty()), 2)/4000
	return total
}

func (a *aimSkill) totalValue(snap, agility, flow float64) float64 {
	const (
		skillMultiplierTotal     = 1.12
		combinedSnapNormExponent = 1.2
	)
	combinedSnap := strain.Norm(combinedSnapNormExponent, snap, agility)

	pSnap := snapFlowProbability(flow / combinedSnap)
	pFlow := 1 - pSnap

	if a.mods.Has(mods.TD) {
		snap = strain.Pow(snap, 0.89)
		combinedSnap = strain.Norm(combinedSnapNormExponent, snap, agility)
	}
	if a.mods.Has(mods.RX) {
		combinedSnap *= 0.75
		flow *= 0.6
	}

	total := float64(combinedSnap*pSnap) + float64(flow*pFlow)
	return total * skillMultiplierTotal
}

func snapFlowProbability(ratio float64) float64 {
	const k = 7.27
	if ratio == 0 {
		return 0
	}
	if math.IsNaN(ratio) {
		return 1
	}
	return strain.LogisticExp(-k*strain.Log(ratio), 1)
}

func (a *aimSkill) difficultSliders() float64 {
	if len(a.sliderStrains) == 0 {
		return 0
	}
	maxSliderStrain := slices.Max(a.sliderStrains)
	if maxSliderStrain == 0 {
		return 0
	}
	sum := 0.0
	for _, s := range a.sliderStrains {
		sum += strain.Logistic(s/maxSliderStrain, 0.5, 12.0, 1)
	}
	return sum
}

func (a *aimSkill) countTopWeightedSliders(difficultyValue float64) float64 {
	if len(a.sliderStrains) == 0 {
		return 0
	}
	consistentTopStrain := difficultyValue * (1 - a.DecayWeight)
	if consistentTopStrain == 0 {
		return 0
	}
	sum := 0.0
	for _, s := range a.sliderStrains {
		sum += strain.Logistic(s/consistentTopStrain, 0.88, 10, 1.1)
	}
	return sum
}

func (a *aimSkill) difficultyValue() float64 {
	difficulty := 0.0
	time := 0.0
	maxSectionLength := float64(a.MaxSectionLength)

	for _, s := range a.reducedStrainPeaks() {
		startTime := time
		endTime := time + s.SectionLength/maxSectionLength
		weight := strain.Pow(a.DecayWeight, startTime) - strain.Pow(a.DecayWeight, endTime)
		difficulty += float64(s.Value * weight)
		time = endTime
	}
	return difficulty / (1 - a.DecayWeight)
}

func (a *aimSkill) reducedStrainPeaks() []strain.StrainPeak {
	const (
		reducedSectionTime    = 4000
		reducedStrainBaseline = 0.727
		chunkSize             = 20
	)

	var strains []strain.StrainPeak
	for _, p := range a.GetCurrentStrainPeaks() {
		if p.Value > 0 {
			strains = append(strains, p)
		}
	}

	time := 0.0
	skipCount := 0
	for len(strains) > skipCount && time < reducedSectionTime {
		s := strains[skipCount]
		for addedTime := 0.0; addedTime < s.SectionLength; addedTime += chunkSize {
			scale := strain.Log10(strain.Lerp(1, 10, clampF64((time+addedTime)/reducedSectionTime, 0, 1)))
			strains = append(strains, strain.StrainPeak{
				Value:         s.Value * strain.Lerp(reducedStrainBaseline, 1.0, scale),
				SectionLength: math.RoundToEven(math.Min(chunkSize, s.SectionLength-addedTime)),
			})
		}
		time += s.SectionLength
		skipCount++
	}

	out := strains[skipCount:]
	slices.SortStableFunc(out, func(x, y strain.StrainPeak) int { return compareDouble(y.Value, x.Value) })
	return out
}

// speedSkill is Skills/Speed.cs.
type speedSkill struct {
	*strain.HarmonicSkill[*diffObject]

	mods          mods.Mods
	currentStrain float64
	sliderStrains []float64
}

func newSpeedSkill(m mods.Mods) *speedSkill {
	s := &speedSkill{mods: m}
	s.HarmonicSkill = strain.NewHarmonicSkill(s.objectDifficultyOf)
	s.HarmonicScale = 20
	s.DecayExponent = 0.9
	return s
}

func (s *speedSkill) objectDifficultyOf(current *diffObject) float64 {
	const skillMultiplier = 1.16
	if s.mods.Has(mods.RX) {
		return 0
	}
	decay := strain.Pow(0.3, current.adjustedDeltaTime/1000)
	s.currentStrain *= decay
	s.currentStrain += float64(float64(s.adjustedDifficulty(current)*(1-decay)) * skillMultiplier)

	totalStrain := s.currentStrain * evaluateRhythm(current)
	if current.isSlider() {
		s.sliderStrains = append(s.sliderStrains, totalStrain)
	}
	return totalStrain
}

func (s *speedSkill) adjustedDifficulty(current *diffObject) float64 {
	d := evaluateSpeed(current)
	if s.mods.Has(mods.AP) {
		d *= 0.5
	}
	return d
}

func (s *speedSkill) relevantObjectCount() float64 {
	ds := s.ObjectDifficulties()
	if len(ds) == 0 {
		return 0
	}
	maxStrain := slices.Max(ds)
	if maxStrain == 0 {
		return 0
	}
	sum := 0.0
	for _, d := range ds {
		sum += strain.Logistic(d/maxStrain, 0.5, 12.0, 1)
	}
	return sum
}

func (s *speedSkill) countTopWeightedSliders(difficultyValue float64) float64 {
	if len(s.sliderStrains) == 0 || s.ObjectWeightSum == 0 {
		return 0
	}
	consistentTopObject := difficultyValue / s.ObjectWeightSum
	if consistentTopObject == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range s.sliderStrains {
		sum += strain.Logistic(v/consistentTopObject, 0.88, 10, 1.1)
	}
	return sum
}

// readingSkill is Skills/Reading.cs.
type readingSkill struct {
	*strain.HarmonicSkill[*diffObject]

	mods             mods.Mods
	hidden           bool
	currentStrain    float64
	reducedNoteCount float64
	reducedDuration  *float64
}

func newReadingSkill(m mods.Mods) *readingSkill {
	r := &readingSkill{mods: m, hidden: m.Has(mods.HD)}
	r.HarmonicSkill = strain.NewHarmonicSkill(r.objectDifficultyOf)
	r.GetTransformedDifficulties = r.transformedDifficulties
	return r
}

func (r *readingSkill) objectDifficultyOf(current *diffObject) float64 {
	const (
		skillMultiplier           = 2.5
		reducedDifficultyDuration = 60 * 1000
	)
	decay := strain.Pow(0.8, current.DeltaTime/1000)
	r.currentStrain *= decay
	r.currentStrain += float64(float64(r.adjustedDifficulty(current)*(1-decay)) * skillMultiplier)

	if r.reducedDuration == nil {
		d := current.StartTime + reducedDifficultyDuration
		r.reducedDuration = &d
	}
	if current.StartTime <= *r.reducedDuration {
		r.reducedNoteCount++
	}
	return r.currentStrain
}

func (r *readingSkill) adjustedDifficulty(current *diffObject) float64 {
	d := evaluateReading(current, r.hidden)
	if r.mods.Has(mods.TD) {
		d = strain.Pow(d, 0.89)
	}
	if r.mods.Has(mods.RX) {
		d *= 0.4
	}
	if r.mods.Has(mods.AP) {
		d *= 0.1
	}
	d *= 0.825 + strain.Pow(math.Max(0, current.overallDifficulty()), 2.2)/1125.0
	return d
}

func (r *readingSkill) transformedDifficulties(difficulties []float64) []float64 {
	const reducedDifficultyBaseLine = 0.0
	out := make([]float64, 0, len(difficulties))
	for _, v := range difficulties {
		if v > 0 {
			out = append(out, v)
		}
	}
	for i := 0; float64(i) < math.Min(float64(len(out)), r.reducedNoteCount); i++ {
		scale := strain.Log10(strain.Lerp(1, 10, clampF64(float64(i)/r.reducedNoteCount, 0, 1)))
		out[i] *= strain.Lerp(reducedDifficultyBaseLine, 1.0, scale)
	}
	return out
}

func (r *readingSkill) countTopWeightedObjectDifficulties(difficultyValue float64) float64 {
	ds := r.ObjectDifficulties()
	if len(ds) == 0 || r.ObjectWeightSum == 0 {
		return 0
	}
	consistentTopNote := difficultyValue / r.ObjectWeightSum
	if consistentTopNote == 0 {
		return 0
	}
	sum := 0.0
	for _, d := range ds {
		sum += strain.Logistic(d/consistentTopNote, 1.15, 5, 1.1)
	}
	return sum
}

// flashlightSkill is Skills/Flashlight.cs.
type flashlightSkill struct {
	*strain.StrainSkill[*diffObject]

	mods          mods.Mods
	hidden        bool
	totalObjects  int
	currentStrain float64
}

func newFlashlightSkill(m mods.Mods, totalObjects int) *flashlightSkill {
	f := &flashlightSkill{mods: m, hidden: m.Has(mods.HD), totalObjects: totalObjects}
	f.StrainSkill = strain.NewStrainSkill(f.strainValueAt, f.initialStrain)
	return f
}

func flashlightStrainDecay(ms float64) float64 { return strain.Pow(0.15, ms/1000) }

func (f *flashlightSkill) initialStrain(time float64, current *diffObject) float64 {
	return f.currentStrain * flashlightStrainDecay(time-current.previous(0).StartTime)
}

func (f *flashlightSkill) strainValueAt(current *diffObject) float64 {
	const skillMultiplier = 0.058
	if !f.mods.Has(mods.FL) {
		return 0
	}
	f.currentStrain *= flashlightStrainDecay(current.DeltaTime)
	f.currentStrain += float64(f.adjustedDifficulty(current) * skillMultiplier)
	return f.currentStrain
}

func (f *flashlightSkill) adjustedDifficulty(current *diffObject) float64 {
	d := evaluateFlashlight(current, f.hidden)
	if f.mods.Has(mods.TD) {
		d = strain.Pow(d, 0.9)
	}
	if f.mods.Has(mods.RX) {
		d *= 0.7
	}
	if f.mods.Has(mods.AP) {
		d *= 0.4
	}
	d *= 0.985 + strain.PowInt(math.Max(0, current.overallDifficulty()), 2)/4000
	return d
}

func (f *flashlightSkill) difficultyValue() float64 {
	sum := 0.0
	for _, p := range f.GetCurrentStrainPeaks() {
		sum += p
	}
	total := float64(f.totalObjects)
	extra := 0.0
	if f.totalObjects > 200 {
		extra = float64(0.2 * math.Min(1.0, (total-200)/200.0))
	}
	sum *= 0.7 + float64(0.1*math.Min(1.0, total/200.0)) + extra
	return sum
}

func flashlightDifficultyToPerformance(difficulty float64) float64 {
	return 25 * strain.PowInt(difficulty, 2)
}
