package osu

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/strain"
)

// AgilityEvaluator.
func evaluateAgility(curr *diffObject) float64 {
	if curr.isSpinner() {
		return 0
	}
	const distanceCap = normalisedDiameter * 1.2

	travelDistance := 0.0
	if curr.Index > 0 {
		travelDistance = curr.previous(0).lazyTravelDistance
	}
	distance := travelDistance + curr.lazyJumpDistance
	distanceScaled := math.Min(distance, distanceCap) / distanceCap

	agility := distanceScaled * 1000 / curr.adjustedDeltaTime
	agility *= strain.Pow(curr.smallCircleBonus(), 1.5)
	agility *= 1 / (1 - strain.Pow(0.2, curr.adjustedDeltaTime/1000))
	return agility
}

// FlowAimEvaluator.
func evaluateFlowAim(curr *diffObject, withSliderTravelDistance bool) float64 {
	last := curr.previous(0)
	if curr.isSpinner() || curr.Index <= 1 || last.isSpinner() {
		return 0
	}
	const velocityChangeMultiplier = 0.52
	lastLast := curr.previous(1)

	currDistance, prevDistance := curr.jumpDistance, last.jumpDistance
	if withSliderTravelDistance {
		currDistance, prevDistance = curr.lazyJumpDistance, last.lazyJumpDistance
	}

	currVelocity := currDistance / curr.adjustedDeltaTime
	if last.isSlider() && withSliderTravelDistance {
		sliderDistance := last.lazyTravelDistance + curr.lazyJumpDistance
		currVelocity = math.Max(currVelocity, sliderDistance/curr.adjustedDeltaTime)
	}
	prevVelocity := prevDistance / last.adjustedDeltaTime

	flow := currVelocity
	flow *= math.Sqrt(curr.smallCircleBonus())
	flow *= 1 + math.Min(0.25, strain.PowInt((math.Max(curr.adjustedDeltaTime, last.adjustedDeltaTime)-math.Min(curr.adjustedDeltaTime, last.adjustedDeltaTime))/50, 4))

	if curr.angle != nil && last.angle != nil {
		angleDifference := math.Abs(*curr.angle - *last.angle)
		angleDifferenceAdjusted := math.Sin(angleDifference/2) * 180.0
		angularVelocity := angleDifferenceAdjusted / (curr.adjustedDeltaTime * 0.1)
		flow *= 0.8 + math.Sqrt(angularVelocity/270.0)
	}

	overlappedNotesWeight := 1.0
	if curr.Index > 2 {
		o1 := overlapFactor(curr, last)
		o2 := overlapFactor(curr, lastLast)
		o3 := overlapFactor(last, lastLast)
		overlappedNotesWeight = 1 - float64(o1*o2*o3)
	}

	if curr.angle != nil {
		flow += float64(float64(currVelocity*calcAngleAcuteness(*curr.angle)) * overlappedNotesWeight)
	}

	if math.Max(prevVelocity, currVelocity) != 0 {
		if withSliderTravelDistance {
			currVelocity = currDistance / curr.adjustedDeltaTime
		}
		distRatio := strain.Smoothstep(math.Abs(prevVelocity-currVelocity)/math.Max(prevVelocity, currVelocity), 0, 1)
		overlapVelocityBuff := math.Min(normalisedDiameter*1.25/math.Min(curr.adjustedDeltaTime, last.adjustedDeltaTime), math.Abs(prevVelocity-currVelocity))
		flow += float64(float64(float64(overlapVelocityBuff*distRatio)*overlappedNotesWeight) * velocityChangeMultiplier)
	}

	if curr.isSlider() && withSliderTravelDistance {
		flow += curr.travelDistance / curr.travelTime
	}

	flow = strain.Pow(flow, 1.45)
	return flow * strain.Smootherstep(currDistance, 0, normalisedRadius)
}

func overlapFactor(first, second *diffObject) float64 {
	objectRadius := first.base.radius()
	distance := float64(first.base.stackedPosition().Dist(second.base.stackedPosition()))
	return clampF64(1-strain.PowInt(math.Max(distance-objectRadius, 0)/objectRadius, 2), 0, 1)
}

// SnapAimEvaluator.
func evaluateSnapAim(curr *diffObject, withSliderTravelDistance bool) float64 {
	last := curr.previous(0)
	if curr.isSpinner() || curr.Index <= 1 || last.isSpinner() {
		return 0
	}
	const (
		wideAngleMultiplier      = 9.67
		acuteAngleMultiplier     = 2.41
		sliderMultiplier         = 1.5
		velocityChangeMultiplier = 0.9
		wiggleMultiplier         = 1.02
		radius                   = normalisedRadius
		diameter                 = normalisedDiameter
		wideAngleTimeScale       = 1.45
	)
	last2 := curr.previous(2)

	currDistance := curr.jumpDistance
	if withSliderTravelDistance {
		currDistance = curr.lazyJumpDistance
	}
	currVelocity := currDistance / curr.adjustedDeltaTime

	if last.isSlider() && withSliderTravelDistance {
		sliderDistance := last.lazyTravelDistance + curr.lazyJumpDistance
		currVelocity = math.Max(currVelocity, sliderDistance/curr.adjustedDeltaTime)
	}

	prevDistance := last.jumpDistance
	if withSliderTravelDistance {
		prevDistance = last.lazyJumpDistance
	}
	prevVelocity := prevDistance / last.adjustedDeltaTime

	snap := currVelocity
	snap = float64(snap * vectorAngleRepetition(curr, last))

	if curr.angle != nil && last.angle != nil {
		currAngle := *curr.angle
		lastAngle := *last.angle

		velocityInfluence := math.Min(currVelocity, prevVelocity)
		acuteAngleBonus := 0.0

		if math.Max(curr.adjustedDeltaTime, last.adjustedDeltaTime) < 1.25*math.Min(curr.adjustedDeltaTime, last.adjustedDeltaTime) {
			acuteAngleBonus = calcAngleAcuteness(currAngle)
			acuteAngleBonus *= 0.08 + float64(0.92*(1-math.Min(acuteAngleBonus, strain.PowInt(calcAngleAcuteness(lastAngle), 3))))
			acuteAngleBonus *= velocityInfluence * strain.Smootherstep(strain.MillisecondsToBPM(curr.adjustedDeltaTime, 2), 300, 400) *
				strain.Smootherstep(currDistance, 0, diameter*2)
		}

		wideAngleBonus := calcAngleWideness(currAngle)
		wideAngleBonus *= 0.25 + float64(0.75*(1-math.Min(wideAngleBonus, strain.PowInt(calcAngleWideness(lastAngle), 3))))

		wideAngleCurrVelocity := currDistance / strain.Pow(curr.adjustedDeltaTime, wideAngleTimeScale)
		wideAnglePrevVelocity := prevDistance / strain.Pow(last.adjustedDeltaTime, wideAngleTimeScale)

		if last.isSlider() && withSliderTravelDistance {
			sliderDistance := last.lazyTravelDistance + curr.lazyJumpDistance
			wideAngleCurrVelocity = math.Max(wideAngleCurrVelocity, sliderDistance/strain.Pow(curr.adjustedDeltaTime, wideAngleTimeScale))
		}

		wideAngleBonus *= math.Min(wideAngleCurrVelocity, wideAnglePrevVelocity)

		if last2 != nil {
			distance := last2.base.stackedPosition().Sub(last.base.stackedPosition()).Len()
			if distance < 1 {
				wideAngleBonus *= 1 - float64(0.55*float64(1-distance))
			}
		}

		snap += math.Max(float64(acuteAngleBonus*acuteAngleMultiplier), float64(wideAngleBonus*wideAngleMultiplier))

		wiggleBonus := velocityInfluence *
			strain.Smootherstep(currDistance, radius, diameter) *
			strain.Pow(strain.ReverseLerp(currDistance, diameter*3, diameter), 1.8) *
			strain.Smootherstep(currAngle, degToRad(110), degToRad(60)) *
			strain.Smootherstep(prevDistance, radius, diameter) *
			strain.Pow(strain.ReverseLerp(prevDistance, diameter*3, diameter), 1.8) *
			strain.Smootherstep(lastAngle, degToRad(110), degToRad(60))

		snap += float64(wiggleBonus * wiggleMultiplier)
	}

	if math.Max(prevVelocity, currVelocity) != 0 {
		if withSliderTravelDistance {
			currVelocity = currDistance / curr.adjustedDeltaTime
		}
		distRatio := strain.Smoothstep(math.Abs(prevVelocity-currVelocity)/math.Max(prevVelocity, currVelocity), 0, 1)
		overlapVelocityBuff := math.Min(diameter*1.25/math.Min(curr.adjustedDeltaTime, last.adjustedDeltaTime), math.Abs(prevVelocity-currVelocity))
		velocityChangeBonus := overlapVelocityBuff * distRatio
		velocityChangeBonus *= strain.PowInt(math.Min(curr.adjustedDeltaTime, last.adjustedDeltaTime)/math.Max(curr.adjustedDeltaTime, last.adjustedDeltaTime), 2)
		snap += float64(velocityChangeBonus * velocityChangeMultiplier)
	}

	if curr.isSlider() && withSliderTravelDistance {
		sliderBonus := curr.travelDistance / curr.travelTime
		if sliderBonus < 1 {
			snap += float64(sliderBonus * sliderMultiplier)
		} else {
			snap += float64(strain.Pow(sliderBonus, 0.75) * sliderMultiplier)
		}
	}

	snap *= curr.smallCircleBonus()
	snap *= 1 / (1 - strain.Pow(0.03, strain.Pow(curr.adjustedDeltaTime/1000, 0.65)))
	return snap
}

func vectorAngleRepetition(curr, prev *diffObject) float64 {
	if curr.angle == nil || prev.angle == nil {
		return 1
	}
	const (
		noteLimit              = 6
		maximumRepetitionNerf  = 0.15
		maximumVectorInfluence = 0.5
	)

	constantAngleCount := 0.0
	for index := 0; index < noteLimit; index++ {
		prevObj := curr.previous(index)
		if prevObj == nil {
			break
		}
		if math.Max(curr.adjustedDeltaTime, prevObj.adjustedDeltaTime) > 1.1*math.Min(curr.adjustedDeltaTime, prevObj.adjustedDeltaTime) {
			break
		}
		if prevObj.normalisedVectorAngle != nil && curr.normalisedVectorAngle != nil {
			angleDifference := math.Abs(*curr.normalisedVectorAngle - *prevObj.normalisedVectorAngle)
			constantAngleCount += math.Cos(8 * math.Min(degToRad(11.25), angleDifference))
		}
	}

	vectorRepetition := strain.PowInt(math.Min(0.5/constantAngleCount, 1), 2)
	stackFactor := strain.Smootherstep(curr.lazyJumpDistance, 0, normalisedDiameter)

	currAngle := *curr.angle
	lastAngle := *prev.angle
	angleDifferenceAdjusted := math.Cos(2 * math.Min(degToRad(45), math.Abs(currAngle-lastAngle)*stackFactor))

	baseNerf := 1 - float64(float64(maximumRepetitionNerf*calcAngleAcuteness(lastAngle))*angleDifferenceAdjusted)
	return strain.PowInt(baseNerf+float64(float64(float64((1-baseNerf)*vectorRepetition)*maximumVectorInfluence)*stackFactor), 2)
}

func calcAngleWideness(angle float64) float64 {
	return strain.Smoothstep(angle, degToRad(40), degToRad(140))
}

func calcAngleAcuteness(angle float64) float64 {
	return strain.Smoothstep(angle, degToRad(140), degToRad(40))
}

// SpeedEvaluator.
func evaluateSpeed(curr *diffObject) float64 {
	if curr.isSpinner() {
		return 0
	}
	const (
		minSpeedBonus        = 200
		speedBalancingFactor = 40
	)

	strainTime := curr.adjustedDeltaTime
	doubleTapFeasibility := 1.0 - curr.doubleTapFeasibility(curr.next(0))

	strainTime /= clampF64((strainTime/curr.hitWindowGreat)/0.93, 0.92, 1)

	speedBonus := 0.0
	if strain.MillisecondsToBPM(strainTime, 4) > minSpeedBonus {
		speedBonus = 0.75 * strain.PowInt((strain.BPMToMilliseconds(minSpeedBonus, 4)-strainTime)/speedBalancingFactor, 2)
	}

	speed := (1 + speedBonus) * 1000 / strainTime
	speed *= 1 / (1 - strain.Pow(0.3, curr.adjustedDeltaTime/1000))
	return speed * doubleTapFeasibility
}

// island is RhythmEvaluator.Island.
type island struct {
	delta       int
	deltaCount  int
	occurrences int
}

func newIsland(delta int) *island {
	return &island{delta: max(delta, minDeltaTime), deltaCount: 1, occurrences: 1}
}

func newEmptyIsland() *island {
	return &island{delta: math.MaxInt32, deltaCount: 1, occurrences: 1}
}

func (i *island) addDelta(delta int) {
	if i.delta == math.MaxInt32 {
		i.delta = max(delta, minDeltaTime)
	}
	i.deltaCount++
}

func (i *island) isSimilarPolarity(other *island, epsilon float64) bool {
	if i.deltaCount <= 1 || other.deltaCount <= 1 {
		return false
	}
	return math.Abs(float64(i.delta-other.delta)) < epsilon && i.deltaCount%2 == other.deltaCount%2
}

func (i *island) almostEquals(other *island, epsilon float64) bool {
	return math.Abs(float64(i.delta-other.delta)) < epsilon && i.deltaCount == other.deltaCount
}

// RhythmEvaluator.
func evaluateRhythm(curr *diffObject) float64 {
	if curr.isSpinner() {
		return 0
	}
	const (
		historyTimeMax          = 5 * 1000
		historyObjectsMax       = 32
		rhythmOverallMultiplier = 0.95
		deltaMinValue           = 1e-7
	)

	rhythmComplexitySum := 0.0
	deltaDifferenceEpsilon := float64(curr.hitWindowGreat * 0.3)

	isl := newEmptyIsland()
	previousIsland := newEmptyIsland()
	var islands []*island

	startDifficulty := 0.0
	firstDeltaSwitch := false

	historicalNoteCount := min(curr.Index, historyObjectsMax)

	rhythmStart := 0
	for rhythmStart < historicalNoteCount-2 && curr.StartTime-curr.previous(rhythmStart).StartTime < historyTimeMax {
		rhythmStart++
	}

	prevObj := curr.previous(rhythmStart)
	prevPrevObj := curr.previous(rhythmStart + 1)

	for i := rhythmStart; i > 0; i-- {
		currObj := curr.previous(i - 1)
		if currObj.isSpinner() {
			continue
		}

		timeDecay := (historyTimeMax - (curr.StartTime - currObj.StartTime)) / historyTimeMax
		noteDecay := float64(historicalNoteCount-i) / float64(historicalNoteCount)
		currHistoricalDecay := math.Min(noteDecay, timeDecay)

		currDelta := math.Max(currObj.DeltaTime, deltaMinValue)
		prevDelta := math.Max(prevObj.DeltaTime, deltaMinValue)
		deltaDifference := math.Abs(prevDelta - currDelta)

		if isl.delta == math.MaxInt32 {
			isl = newIsland(satInt(currDelta))
		}

		deltaDifferenceRatio := math.Max(prevDelta, currDelta) / math.Min(prevDelta, currDelta)
		differenceMultiplier := clampF64(2.0-deltaDifferenceRatio/8.0, 0.0, 1.0)
		windowPenalty := clampF64((deltaDifference-deltaDifferenceEpsilon)/deltaDifferenceEpsilon, 0, 1)

		effectiveDifficulty := effectiveRhythmDifficulty(deltaDifferenceRatio) * windowPenalty * differenceMultiplier

		if prevObj.isSlider() {
			sliderLazyEndDelta := currObj.minimumJumpTime
			sliderLazyDeltaDifferenceRatio := math.Max(sliderLazyEndDelta, currDelta) / math.Min(sliderLazyEndDelta, currDelta)
			sliderRealEndDelta := currObj.lastObjectEndDeltaTime
			sliderRealDeltaDifferenceRatio := math.Max(sliderRealEndDelta, currDelta) / math.Min(sliderRealEndDelta, currDelta)
			sliderEffectiveDifficulty := math.Min(effectiveRhythmDifficulty(sliderLazyDeltaDifferenceRatio), effectiveRhythmDifficulty(sliderRealDeltaDifferenceRatio))
			effectiveDifficulty = math.Min(sliderEffectiveDifficulty, effectiveDifficulty)
		}

		if deltaDifference < deltaDifferenceEpsilon {
			isl.addDelta(satInt(currDelta))
		}

		if firstDeltaSwitch {
			if deltaDifference > deltaDifferenceEpsilon {
				if currObj.isSlider() {
					effectiveDifficulty *= 0.5
				}
				if isl.isSimilarPolarity(previousIsland, deltaDifferenceEpsilon) {
					effectiveDifficulty *= 0.5
				}
				if math.Max(prevPrevObj.DeltaTime, deltaMinValue) > prevDelta+deltaDifferenceEpsilon && prevDelta > currDelta+deltaDifferenceEpsilon {
					effectiveDifficulty *= 0.125
				}
				if previousIsland.deltaCount == isl.deltaCount {
					effectiveDifficulty *= 0.5
				}
				if prevDelta > currDelta+deltaDifferenceEpsilon {
					effectiveDifficulty *= 0.65
				}

				found := false
				for _, existing := range islands {
					if existing.almostEquals(isl, deltaDifferenceEpsilon) {
						if previousIsland.almostEquals(isl, deltaDifferenceEpsilon) {
							existing.occurrences++
						}
						power := strain.Logistic(float64(isl.delta), 58.33, 0.24, 2.75)
						effectiveDifficulty *= math.Min(3.0/float64(existing.occurrences), strain.Pow(1.0/float64(existing.occurrences), power))
						found = true
						break
					}
				}
				if !found && isl.deltaCount > 0 {
					islands = append(islands, isl)
				}

				effectiveDifficulty *= 1 - float64(prevObj.doubleTapFeasibility(currObj)*0.75)

				if isl.deltaCount > 1 {
					rhythmComplexitySum += float64(math.Sqrt(effectiveDifficulty*startDifficulty) * currHistoricalDecay)
				} else {
					rhythmComplexitySum += float64(0.7 * currHistoricalDecay)
				}

				startDifficulty = effectiveDifficulty

				if prevDelta+deltaDifferenceEpsilon < currDelta {
					firstDeltaSwitch = false
				}

				previousIsland = isl
				isl = newIsland(satInt(currDelta))
			}
		} else if prevDelta > currDelta+deltaDifferenceEpsilon {
			firstDeltaSwitch = true

			if currObj.isSlider() {
				effectiveDifficulty *= 0.6
			}
			if prevObj.isSlider() {
				effectiveDifficulty *= 0.6
			}

			startDifficulty = effectiveDifficulty
			isl = newIsland(satInt(currDelta))
		}

		prevPrevObj = prevObj
		prevObj = currObj
	}

	rhythmComplexitySum *= strain.ReverseLerp(float64(isl.deltaCount), 22, 3)
	return math.Sqrt(4+float64(rhythmComplexitySum*rhythmOverallMultiplier)) / 2.0
}

func effectiveRhythmDifficulty(deltaDifferenceRatio float64) float64 {
	const rhythmRatioDifficultyMultiplier = 26.0
	deltaDifferenceFraction := deltaDifferenceRatio - math.Trunc(deltaDifferenceRatio)
	return 1.0 + float64(rhythmRatioDifficultyMultiplier*math.Min(0.5, strain.SmoothstepBellCurveUnit(deltaDifferenceFraction)))
}
