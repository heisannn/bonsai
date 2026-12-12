package catch

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/mods"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

const (
	difficultyMultiplier = 4.59

	normalizedHalfCatcherWidth     = 41.0 // CatchDifficultyHitObject.NORMALIZED_HALF_CATCHER_WIDTH
	absolutePlayerPositioningError = 16.0
	directionChangeBonus           = 21.0
)

// DifficultyAttributes is CatchDifficultyAttributes.
type DifficultyAttributes struct {
	StarRating   float64
	MaxCombo     int
	TinyDroplets int
}

// diffObject is CatchDifficultyHitObject.
type diffObject struct {
	strain.DifficultyHitObject

	lastObject *catchObject

	playerPosition     float32
	distanceMoved      float32
	exactDistanceMoved float32
	strainTime         float64
}

// CalculateDifficulty is CatchDifficultyCalculator.Calculate.
func CalculateDifficulty(bm *beatmap.Beatmap, m mods.Mods) DifficultyAttributes {
	if len(bm.HitObjects) == 0 {
		return DifficultyAttributes{}
	}

	diff := applyDifficultyMods(bm.Difficulty, m)
	objects := playableObjects(bm, diff, m.Has(mods.HR))
	clockRate := m.ClockRate()

	movement := strain.NewStrainDecaySkill[*diffObject](1, 0.2, nil)
	movement.DecayWeight = 0.94
	movement.SectionLength = 750

	diffObjects := createDiffObjects(objects, diff, clockRate)
	movement.StrainValueOf = func(current *diffObject) float64 { return evaluateMovement(current, diffObjects) }
	for _, o := range diffObjects {
		movement.Process(o)
	}

	combo, tiny := objectCounts(objects)
	return DifficultyAttributes{
		TinyDroplets: tiny,
		StarRating:   math.Sqrt(movement.DifficultyValue()) * difficultyMultiplier,
		MaxCombo:     combo,
	}
}

func objectCounts(objects []*catchObject) (n, tiny int) {
	count := func(o *catchObject) {
		switch o.kind {
		case kindFruit, kindDroplet:
			n++
		case kindTinyDroplet:
			tiny++
		}
	}
	for _, o := range objects {
		count(o)
		for _, nested := range o.nested {
			count(nested)
		}
	}
	return n, tiny
}

func createDiffObjects(objects []*catchObject, diff beatmap.Difficulty, clockRate float64) []*diffObject {
	halfCatcherWidth := float32(catchWidth(diff.CS) * 0.5)
	halfCatcherWidth = float32(halfCatcherWidth * (1 - float32(max(0, diff.CS-5.5)*0.0625)))
	scalingFactor := normalizedHalfCatcherWidth / halfCatcherWidth

	palpable := palpableObjects(objects, func(o *catchObject) bool { return o.kind == kindFruit || o.kind == kindDroplet })

	var out []*diffObject
	for i := 1; i < len(palpable); i++ {
		current, last := palpable[i], palpable[i-1]
		d := &diffObject{
			DifficultyHitObject: strain.DifficultyHitObject{
				Index:     len(out),
				StartTime: current.startTime / clockRate,
				EndTime:   current.startTime / clockRate,
				DeltaTime: (current.startTime - last.startTime) / clockRate,
				ClockRate: clockRate,
			},
			lastObject: last,
		}
		d.strainTime = math.Max(40, d.DeltaTime)

		normalizedPosition := float32(current.effectiveX() * scalingFactor)
		lastNormalizedPosition := float32(last.effectiveX() * scalingFactor)

		lastPlayerPosition := lastNormalizedPosition
		if d.Index > 0 {
			lastPlayerPosition = out[d.Index-1].playerPosition
		}

		const margin = float32(normalizedHalfCatcherWidth - absolutePlayerPositioningError)
		d.playerPosition = clampF32(lastPlayerPosition, normalizedPosition-margin, normalizedPosition+margin)
		d.distanceMoved = d.playerPosition - lastPlayerPosition
		d.exactDistanceMoved = normalizedPosition - lastPlayerPosition

		if last.hyperDash {
			d.playerPosition = normalizedPosition
		}

		out = append(out, d)
	}
	return out
}

// evaluateMovement is MovementEvaluator.EvaluateDifficultyOf.
func evaluateMovement(current *diffObject, objects []*diffObject) float64 {
	previous := func(i int) *diffObject {
		j := current.Index - (i + 1)
		if j < 0 {
			return nil
		}
		return objects[j]
	}
	last := previous(0)
	lastLast := previous(1)

	catcherSpeedMultiplier := current.ClockRate

	weightedStrainTime := current.strainTime + 13 + (3 / catcherSpeedMultiplier)

	absMoved := float32(math.Abs(float64(current.distanceMoved)))
	distanceAddition := strain.Pow(float64(absMoved), 1.3) / 510
	sqrtStrain := math.Sqrt(weightedStrainTime)

	edgeDashBonus := 0.0

	if float64(absMoved) > 0.1 {
		if current.Index >= 1 && math.Abs(float64(last.distanceMoved)) > 0.1 && signF32(current.distanceMoved) != signF32(last.distanceMoved) {
			bonusFactor := min(50, absMoved) / 50
			antiflowFactor := math.Max(float64(min(70, float32(math.Abs(float64(last.distanceMoved))))/70), 0.38)

			distanceAddition += float64(float64(float64(directionChangeBonus/math.Sqrt(last.strainTime+16)*float64(bonusFactor))*antiflowFactor) *
				math.Max(1-float64(strain.PowInt(weightedStrainTime/1000, 3)), 0))
		}

		distanceAddition += float64(12.5*float64(min(absMoved, float32(normalizedHalfCatcherWidth*2)))) /
			float64(float32(normalizedHalfCatcherWidth*6)) / sqrtStrain
	}

	linearSpacingCount := 0
	for i := 0; i < min(current.Index, 10); i++ {
		prev := previous(i)

		if signF32(current.distanceMoved) != signF32(prev.distanceMoved) || current.distanceMoved == 0 || prev.distanceMoved == 0 {
			break
		}

		currentSpacing := math.Abs(float64(current.distanceMoved) / current.strainTime)
		prevSpacing := math.Abs(float64(prev.distanceMoved) / prev.strainTime)

		if math.Abs(currentSpacing/prevSpacing-1) > 0.05 {
			break
		}
		linearSpacingCount++
	}

	distanceAddition *= strain.PowInt(0.7, linearSpacingCount)

	lastObj := current.lastObject
	if lastObj.distanceToHyperDash <= 20.0 {
		if !lastObj.hyperDash {
			edgeDashBonus += 5.7
		}
		edgeFactor := float64((20 - lastObj.distanceToHyperDash) / 20)
		speedFactor := strain.Pow(math.Min(float64(current.strainTime*catcherSpeedMultiplier), 265)/265, 1.5)
		distanceAddition *= 1.0 + float64(float64(edgeDashBonus*edgeFactor)*speedFactor)
	}

	if current.Index >= 2 && float32(math.Abs(float64(current.exactDistanceMoved))) <= float32(normalizedHalfCatcherWidth*2) &&
		current.exactDistanceMoved == -last.exactDistanceMoved && last.exactDistanceMoved == -lastLast.exactDistanceMoved &&
		current.strainTime == last.strainTime && last.strainTime == lastLast.strainTime {
		distanceAddition = 0
	}

	return distanceAddition / weightedStrainTime
}

// signF32 is Math.Sign(float) for non-NaN input.
func signF32(v float32) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}
