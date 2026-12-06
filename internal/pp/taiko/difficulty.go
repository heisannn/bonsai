package taiko

import (
	"slices"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

// DifficultyAttributes is TaikoDifficultyAttributes.
type DifficultyAttributes struct {
	StarRating float64
	MaxCombo   int

	RhythmDifficulty     float64
	ReadingDifficulty    float64
	ColourDifficulty     float64
	StaminaDifficulty    float64
	MechanicalDifficulty float64
	MonoStaminaFactor    float64
	StaminaTopStrains    float64
	ConsistencyFactor    float64
}

// The multipliers are computed at run time: Go folds constant expressions
// exactly, while C# rounds after every operation.
var (
	difficultyMultiplier   = 0.084375
	rhythmSkillMultiplier  = 0.770 * difficultyMultiplier
	readingSkillMultiplier = 0.100 * difficultyMultiplier
	colourSkillMultiplier  = 0.375 * difficultyMultiplier
	staminaSkillMultiplier = 0.445 * difficultyMultiplier
)

type diffSkill = strain.StrainDecaySkill[*diffObject]

// stamina is Skills.Stamina.
type stamina struct {
	*strain.StrainSkill[*diffObject]
	singleColour  bool
	isConvert     bool
	currentStrain float64
}

func newStamina(singleColour, isConvert bool) *stamina {
	s := &stamina{singleColour: singleColour, isConvert: isConvert}
	s.StrainSkill = strain.NewStrainSkill(s.strainValueAt, s.initialStrain)
	return s
}

func staminaDecay(ms float64) float64 { return strain.Pow(0.4, ms/1000) }

func (s *stamina) strainValueAt(o *diffObject) float64 {
	s.currentStrain = float64(s.currentStrain * staminaDecay(o.DeltaTime))
	staminaDifficulty := staminaDifficultyOf(o) * 1.1

	index := 0
	if o.monoStreak != nil {
		index = o.streakIndex
	}

	if !s.singleColour && !s.isConvert {
		staminaDifficulty *= 1.0 + float64(0.5*strain.ReverseLerp(float64(index), 5, 20))
	}

	s.currentStrain += float64(staminaDifficulty)

	if s.singleColour {
		return strain.LogisticExp(float64(-(index-10))/2.0, s.currentStrain)
	}
	return s.currentStrain
}

func (s *stamina) initialStrain(time float64, o *diffObject) float64 {
	if s.singleColour {
		return 0
	}
	return s.currentStrain * staminaDecay(time-o.previous(0).StartTime)
}

func newRhythm() *diffSkill {
	return strain.NewStrainDecaySkill(1.0, 0.4, func(o *diffObject) float64 {
		difficulty := rhythmDifficultyOf(o)
		staminaDifficulty := staminaDifficultyOf(o) - 0.5
		return difficulty * strain.Logistic(staminaDifficulty, 1/15.0, 50.0, 1)
	})
}

func newReading() *diffSkill {
	const strainDecayBase = 0.4
	currentStrain := 0.0
	return strain.NewStrainDecaySkill(1.0, strainDecayBase, func(o *diffObject) float64 {
		if o.kind != kindHit {
			return 0
		}
		index := 0
		if o.monoStreak != nil {
			index = o.streakIndex
		}
		currentStrain *= strain.Logistic(float64(index), 4, -1/25.0, 0.5) + 0.5
		currentStrain = float64(currentStrain * strainDecayBase)
		currentStrain += float64(readingDifficultyOf(o) * 1.0)
		return currentStrain
	})
}

func newColour() *diffSkill {
	return strain.NewStrainDecaySkill(0.12, 0.8, colourDifficultyOf)
}

// CalculateDifficulty is TaikoDifficultyCalculator.Calculate.
func CalculateDifficulty(bm *beatmap.Beatmap, m mods.Mods) DifficultyAttributes {
	p := newPlayable(bm, m)
	if len(p.objects) == 0 {
		return DifficultyAttributes{}
	}

	isConvert := bm.Mode == beatmap.ModeOsu
	isRelax := m.Has(mods.RX)

	rhythm, reading, colour := newRhythm(), newReading(), newColour()
	stam, singleColourStamina := newStamina(false, isConvert), newStamina(true, isConvert)

	for _, o := range createDiffObjects(p, m.ClockRate()) {
		rhythm.Process(o)
		reading.Process(o)
		colour.Process(o)
		stam.Process(o)
		singleColourStamina.Process(o)
	}

	staminaDifficultyValue := stam.DifficultyValue()

	rhythmSkill := float64(rhythm.DifficultyValue() * rhythmSkillMultiplier)
	readingSkill := float64(reading.DifficultyValue() * readingSkillMultiplier)
	colourSkill := float64(colour.DifficultyValue() * colourSkillMultiplier)
	staminaSkill := float64(staminaDifficultyValue * staminaSkillMultiplier)
	monoStaminaSkill := singleColourStamina.DifficultyValue() * staminaSkillMultiplier
	monoStaminaFactor := 1.0
	if staminaSkill != 0 {
		monoStaminaFactor = strain.PowInt(monoStaminaSkill/staminaSkill, 5)
	}

	staminaDifficultStrains := stam.CountTopWeightedStrains(staminaDifficultyValue)

	c := combiner{
		patternMultiplier: strain.Pow(float64(staminaSkill*colourSkill), 0.10),
		strainLengthBonus: 1 + float64(0.15*strain.ReverseLerp(staminaDifficultStrains, 1000, 1555)),
		isConvert:         isConvert,
		isRelax:           isRelax,
	}

	combinedRating, consistencyFactor := c.combinedDifficultyValue(
		skillValues{
			rhythm: rhythm.GetCurrentStrainPeaks(), reading: reading.GetCurrentStrainPeaks(),
			colour: colour.GetCurrentStrainPeaks(), stamina: stam.GetCurrentStrainPeaks(),
		},
		skillValues{
			rhythm: rhythm.ObjectDifficulties(), reading: reading.ObjectDifficulties(),
			colour: colour.ObjectDifficulties(), stamina: stam.ObjectDifficulties(),
		},
	)
	starRating := rescale(combinedRating * 1.4)

	skillRating := starRating / (rhythmSkill + readingSkill + colourSkill + staminaSkill)

	colourDifficulty := float64(colourSkill * skillRating)
	staminaDifficulty := float64(staminaSkill * skillRating)

	return DifficultyAttributes{
		StarRating:           starRating,
		MaxCombo:             maxCombo(p),
		RhythmDifficulty:     rhythmSkill * skillRating,
		ReadingDifficulty:    readingSkill * skillRating,
		ColourDifficulty:     colourDifficulty,
		StaminaDifficulty:    staminaDifficulty,
		MechanicalDifficulty: colourDifficulty + staminaDifficulty,
		MonoStaminaFactor:    monoStaminaFactor,
		StaminaTopStrains:    staminaDifficultStrains,
		ConsistencyFactor:    consistencyFactor,
	}
}

func maxCombo(p *playable) int {
	n := 0
	for _, o := range p.objects {
		if o.kind == kindHit {
			n++
		}
	}
	return n
}

type combiner struct {
	patternMultiplier float64
	strainLengthBonus float64
	isConvert         bool
	isRelax           bool
}

// skillValues holds one value per strain section or object for each skill.
type skillValues struct {
	rhythm, reading, colour, stamina []float64
}

func (c combiner) combinedDifficultyValue(sectionPeaks, objectDifficulties skillValues) (difficulty, consistencyFactor float64) {
	peaks := c.combinePeaks(sectionPeaks)
	if len(peaks) == 0 {
		return 0, 0
	}

	weight := 1.0
	for _, s := range sortedDescending(peaks) {
		difficulty += float64(s * weight)
		weight *= 0.9
	}

	objectPeaks := c.combinePeaks(objectDifficulties)
	if len(objectPeaks) == 0 {
		return 0, 0
	}

	top := sortedDescending(objectPeaks)[:1+len(objectPeaks)/20]
	topAverage := sum(top) / float64(len(top))

	consistencyFactor = sum(objectPeaks) / (topAverage * float64(len(objectPeaks)))
	return difficulty, consistencyFactor
}

func (c combiner) combinePeaks(p skillValues) []float64 {
	rhythm, reading, colour, stamina := p.rhythm, p.reading, p.colour, p.stamina
	var out []float64
	for i := range colour {
		rhythmPeak := rhythm[i] * rhythmSkillMultiplier * c.patternMultiplier
		readingPeak := reading[i] * readingSkillMultiplier
		colourPeak := 0.0
		if !c.isRelax {
			colourPeak = colour[i] * colourSkillMultiplier
		}
		staminaPeak := stamina[i] * staminaSkillMultiplier * c.strainLengthBonus
		if c.isConvert || c.isRelax {
			staminaPeak /= 1.5
		} else {
			staminaPeak /= 1.0
		}

		peak := strain.Norm(2, strain.Norm(1.5, colourPeak, staminaPeak), rhythmPeak, readingPeak)

		if peak > 0 {
			out = append(out, peak)
		}
	}
	return out
}

func sortedDescending(v []float64) []float64 {
	out := slices.Clone(v)
	slices.SortStableFunc(out, func(a, b float64) int { return compareDouble(b, a) })
	return out
}

func sum(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s
}

func rescale(sr float64) float64 {
	if sr < 0 {
		return sr
	}
	return 10.43 * strain.Log(sr/8+1)
}
