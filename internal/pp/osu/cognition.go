package osu

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/strain"
)

// FlashlightEvaluator.
func evaluateFlashlight(curr *diffObject, hidden bool) float64 {
	if curr.isSpinner() {
		return 0
	}
	const (
		maxOpacityBonus    = 0.4
		hiddenBonus        = 0.2
		minVelocity        = 0.5
		sliderMultiplier   = 1.3
		minAngleMultiplier = 0.2
	)

	h := curr.base
	scalingFactor := 52.0 / h.radius()
	smallDistNerf := 1.0
	cumulativeStrainTime := 0.0
	flashlight := 0.0
	lastObj := curr
	angleRepeatCount := 0.0

	for i := 0; i < min(curr.Index, 10); i++ {
		currentObj := curr.previous(i)
		currentHit := currentObj.base

		cumulativeStrainTime += lastObj.adjustedDeltaTime

		if !currentObj.isSpinner() {
			jumpDistance := float64(h.stackedPosition().Sub(currentHit.stackedEndPosition()).Len())

			if i == 0 {
				smallDistNerf = math.Min(1.0, jumpDistance/75.0)
			}

			stackNerf := math.Min(1.0, (currentObj.lazyJumpDistance/scalingFactor)/25.0)
			opacityBonus := 1.0 + float64(maxOpacityBonus*(1.0-curr.opacityAt(currentHit.startTime, hidden)))

			flashlight += stackNerf * opacityBonus * scalingFactor * jumpDistance / cumulativeStrainTime

			if currentObj.angle != nil && curr.angle != nil {
				if math.Abs(*currentObj.angle-*curr.angle) < 0.02 {
					angleRepeatCount += math.Max(1.0-float64(0.1*float64(i)), 0.0)
				}
			}
		}

		lastObj = currentObj
	}

	flashlight = strain.PowInt(smallDistNerf*flashlight, 2)

	if hidden {
		flashlight *= 1.0 + hiddenBonus
	}

	flashlight = float64(flashlight * (minAngleMultiplier + (1.0-minAngleMultiplier)/(angleRepeatCount+1.0)))

	sliderBonus := 0.0
	if curr.isSlider() {
		pixelTravelDistance := curr.lazyTravelDistance / scalingFactor
		sliderBonus = strain.Pow(math.Max(0.0, pixelTravelDistance/curr.travelTime-minVelocity), 0.5)
		sliderBonus = float64(sliderBonus * pixelTravelDistance)
		if h.repeatCount > 0 {
			sliderBonus /= float64(h.repeatCount + 1)
		}
	}

	flashlight += float64(sliderBonus * sliderMultiplier)
	return flashlight
}

const (
	readingWindowSize          = 3000
	distanceInfluenceThreshold = normalisedDiameter * 1.5
)

// ReadingEvaluator.
func evaluateReading(curr *diffObject, hidden bool) float64 {
	if curr.isSpinner() || curr.Index == 0 {
		return 0
	}
	next := curr.next(0)

	velocity := math.Max(1, curr.lazyJumpDistance/curr.adjustedDeltaTime)

	currentVisibleObjectDensity := visibleObjectDensity(curr)
	pastInfluence := pastObjectDifficultyInfluence(curr)
	constantAngleNerf := constantAngleNerfFactor(curr)

	noteDensityDifficulty := densityDifficulty(next, velocity, constantAngleNerf, pastInfluence, currentVisibleObjectDensity)
	hiddenDifficulty := 0.0
	if hidden {
		hiddenDifficulty = calculateHiddenDifficulty(curr, pastInfluence, currentVisibleObjectDensity, velocity, constantAngleNerf)
	}
	preemptDifficulty := calculatePreemptDifficulty(velocity, constantAngleNerf, curr.preempt())

	reading := strain.Norm(1.5, preemptDifficulty, hiddenDifficulty, noteDensityDifficulty)
	reading *= 1 / (1 - strain.Pow(0.8, curr.adjustedDeltaTime/1000))
	return reading
}

func densityDifficulty(next *diffObject, velocity, constantAngleNerf, pastInfluence, currentVisibleObjectDensity float64) float64 {
	const (
		densityMultiplier     = 2.4
		densityDifficultyBase = 2.5
	)
	futureInfluence := math.Sqrt(currentVisibleObjectDensity)
	if next != nil {
		futureInfluence *= strain.Smootherstep(next.lazyJumpDistance, 15, distanceInfluenceThreshold)
	}

	d := float64(strain.Pow(pastInfluence+futureInfluence, 1.7) * 0.4 * constantAngleNerf * velocity)
	d = math.Max(0, d-densityDifficultyBase)
	return strain.Pow(d, 0.45) * densityMultiplier
}

func calculatePreemptDifficulty(velocity, constantAngleNerf, preempt float64) float64 {
	const (
		preemptBalancingFactor = 140000
		preemptStartingPoint   = 500
	)
	d := strain.Pow((preemptStartingPoint-preempt+math.Abs(preempt-preemptStartingPoint))/2, 2.5) / preemptBalancingFactor
	d *= constantAngleNerf * velocity
	return d
}

func calculateHiddenDifficulty(curr *diffObject, pastInfluence, currentVisibleObjectDensity, velocity, constantAngleNerf float64) float64 {
	const hiddenMultiplier = 0.28

	preemptFactor := float64(strain.Pow(curr.preempt(), 2.2) * 0.01)
	densityFactor := float64(strain.Pow(currentVisibleObjectDensity+pastInfluence, 3.3) * 3)

	d := (preemptFactor + densityFactor) * constantAngleNerf * velocity * 0.01
	d = float64(strain.Pow(d, 0.4) * hiddenMultiplier)

	prev := curr.previous(0)
	if curr.lazyJumpDistance == 0 && curr.opacityAt(prev.base.startTime, true) == 0 && prev.StartTime > curr.StartTime-curr.preempt() {
		d += hiddenMultiplier * 2500 / strain.Pow(curr.adjustedDeltaTime, 1.5)
	}
	return d
}

func pastObjectDifficultyInfluence(curr *diffObject) float64 {
	influence := 0.0
	for i := 0; i < curr.Index; i++ {
		loopObj := curr.previous(i)
		if loopObj == nil ||
			curr.StartTime-loopObj.StartTime > readingWindowSize ||
			loopObj.StartTime < curr.StartTime-curr.preempt() {
			break
		}

		loopDifficulty := curr.opacityAt(loopObj.base.startTime, false)
		loopDifficulty *= strain.Smootherstep(loopObj.lazyJumpDistance, 15, distanceInfluenceThreshold)
		loopDifficulty = float64(loopDifficulty * timeNerfFactor(curr.StartTime-loopObj.StartTime))
		influence += loopDifficulty
	}
	return influence
}

func visibleObjectDensity(curr *diffObject) float64 {
	count := 0.0
	for obj := curr.next(0); obj != nil; obj = obj.next(0) {
		if obj.StartTime-curr.StartTime > readingWindowSize ||
			curr.StartTime < obj.StartTime-obj.preempt() {
			break
		}
		nerf := timeNerfFactor(obj.StartTime - curr.StartTime)
		count += float64(obj.opacityAt(curr.base.startTime, false) * nerf)
	}
	return count
}

func constantAngleNerfFactor(curr *diffObject) float64 {
	const (
		minimumAngleRelevancyTime = 2000
		maximumAngleRelevancyTime = 200
	)
	constantAngleCount := 0.0
	index := 0
	currentTimeGap := 0.0

	loopObjPrev0 := curr
	var loopObjPrev1, loopObjPrev2 *diffObject

	for currentTimeGap < minimumAngleRelevancyTime {
		loopObj := curr.previous(index)
		if loopObj == nil {
			break
		}

		longIntervalFactor := 1 - strain.ReverseLerp(loopObj.adjustedDeltaTime, maximumAngleRelevancyTime, minimumAngleRelevancyTime)

		if loopObj.angle != nil && curr.angle != nil {
			angleDifference := math.Abs(*curr.angle - *loopObj.angle)
			angleDifferenceAlternating := math.Pi

			if loopObjPrev0.angle != nil && loopObjPrev1 != nil && loopObjPrev1.angle != nil && loopObjPrev2 != nil && loopObjPrev2.angle != nil {
				angleDifferenceAlternating = math.Abs(*loopObjPrev1.angle - *loopObj.angle)
				angleDifferenceAlternating += math.Abs(*loopObjPrev2.angle - *loopObjPrev0.angle)

				weight := 1.0
				weight *= strain.ReverseLerp(math.Min(*loopObj.angle, *loopObjPrev0.angle)*180/math.Pi, 20, 5)
				weight = float64(weight * strain.ReverseLerp(math.Max(*loopObj.angle, *loopObjPrev0.angle)*180/math.Pi, 60, 120))

				angleDifferenceAlternating = dotnetLerp(math.Pi, 0.1*angleDifferenceAlternating, weight)
			}

			stackFactor := strain.Smootherstep(loopObj.lazyJumpDistance, 0, normalisedRadius)
			constantAngleCount += float64(math.Cos(3*math.Min(degToRad(30), math.Min(angleDifference, angleDifferenceAlternating)*stackFactor)) * longIntervalFactor)
		}

		currentTimeGap = curr.StartTime - loopObj.StartTime
		index++
		loopObjPrev2 = loopObjPrev1
		loopObjPrev1 = loopObjPrev0
		loopObjPrev0 = loopObj
	}

	return clampF64(2/constantAngleCount, 0.2, 1)
}

func timeNerfFactor(deltaTime float64) float64 {
	return clampF64(2-deltaTime/(readingWindowSize/2), 0, 1)
}
