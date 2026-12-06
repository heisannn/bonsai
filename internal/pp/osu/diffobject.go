package osu

import (
	"math"

	"github.com/heisannn/bonsai/internal/pp/beatmap"
	"github.com/heisannn/bonsai/internal/pp/strain"
)

const (
	normalisedRadius   = 50
	normalisedDiameter = normalisedRadius * 2
	minDeltaTime       = 25
	tailLeniency       = -36
)

// maximumSliderRadius and assumedSliderRadius are float constants folded in single precision by C#.
var (
	maximumSliderRadius = mulF32(normalisedRadius, 2.4)
	assumedSliderRadius = mulF32(normalisedRadius, 1.8)
)

func mulF32(a, b float32) float32 { return a * b }

// diffObject is OsuDifficultyHitObject.
type diffObject struct {
	strain.DifficultyHitObject

	base  *hitObject
	last  *hitObject
	list  []*diffObject
	index int

	hitWindowGreat float64

	adjustedDeltaTime      float64
	lastObjectEndDeltaTime float64
	jumpDistance           float64
	lazyJumpDistance       float64
	minimumJumpDistance    float64
	minimumJumpTime        float64
	travelDistance         float64
	travelTime             float64
	lazyEndPosition        *beatmap.Vec2
	lazyTravelDistance     float64
	lazyTravelTime         float64
	angle                  *float64
	normalisedVectorAngle  *float64
}

func (d *diffObject) previous(skip int) *diffObject {
	i := d.index - (skip + 1)
	if i >= 0 && i < len(d.list) {
		return d.list[i]
	}
	return nil
}

func (d *diffObject) next(skip int) *diffObject {
	i := d.index + (skip + 1)
	if i >= 0 && i < len(d.list) {
		return d.list[i]
	}
	return nil
}

func (d *diffObject) preempt() float64 { return d.base.timePreempt / d.ClockRate }

func (d *diffObject) smallCircleBonus() float64 {
	return math.Max(1.0, 1.0+(30-d.base.radius())/70)
}

func (d *diffObject) overallDifficulty() float64 { return (79.5 - d.hitWindowGreat/2) / 6 }

func (d *diffObject) isSlider() bool  { return d.base.kind == kindSlider }
func (d *diffObject) isSpinner() bool { return d.base.kind == kindSpinner }

// createDiffObjects is OsuDifficultyCalculator.CreateDifficultyHitObjects.
// list is filled in order, so each constructor only sees its predecessors, as in C#.
func createDiffObjects(objs []hitObject, clockRate float64) []*diffObject {
	if len(objs) < 2 {
		return nil
	}
	list := make([]*diffObject, 0, len(objs)-1)
	for i := 1; i < len(objs); i++ {
		d := newDiffObject(&objs[i], &objs[i-1], clockRate, len(list))
		list = append(list, d)
		d.list = list
		d.init(clockRate)
	}
	for _, d := range list {
		d.list = list
	}
	return list
}

func newDiffObject(h, last *hitObject, clockRate float64, index int) *diffObject {
	d := &diffObject{base: h, last: last, index: index}
	d.Index = index
	d.DeltaTime = (h.startTime - last.startTime) / clockRate
	d.StartTime = h.startTime / clockRate
	d.EndTime = h.endTime / clockRate
	d.ClockRate = clockRate
	d.hitWindowGreat = 2 * h.hitWindowGreat / clockRate
	return d
}

func (d *diffObject) init(clockRate float64) {
	d.adjustedDeltaTime = math.Max(d.DeltaTime, minDeltaTime)
	if last := d.previous(0); last != nil {
		d.lastObjectEndDeltaTime = math.Max(d.StartTime-last.EndTime, minDeltaTime)
	} else {
		d.lastObjectEndDeltaTime = d.adjustedDeltaTime
	}
	d.computeSliderCursorPosition()
	d.setDistances(clockRate)
}

// opacityAt is OsuDifficultyHitObject.OpacityAt.
func (d *diffObject) opacityAt(time float64, hidden bool) float64 {
	b := d.base
	if time > b.startTime {
		return 0.0
	}
	fadeInStartTime := b.startTime - b.timePreempt
	fadeInDuration := 400 * math.Min(1, b.timePreempt/preemptMin)

	if hidden {
		fadeOutStartTime := b.startTime - b.timePreempt + b.timeFadeIn
		fadeOutDuration := b.timePreempt * 0.3
		return math.Min(
			clampF64((time-fadeInStartTime)/fadeInDuration, 0.0, 1.0),
			1.0-clampF64((time-fadeOutStartTime)/fadeOutDuration, 0.0, 1.0),
		)
	}
	return clampF64((time-fadeInStartTime)/fadeInDuration, 0.0, 1.0)
}

// doubleTapFeasibility is CalculateDoubleTapFeasibility.
func (d *diffObject) doubleTapFeasibility(next *diffObject) float64 {
	if next == nil {
		return 0
	}
	currDeltaTime := math.Max(1, d.DeltaTime)
	nextDeltaTime := math.Max(1, next.DeltaTime)
	deltaDifference := math.Abs(nextDeltaTime - currDeltaTime)

	speedRatio := currDeltaTime / math.Max(currDeltaTime, deltaDifference)
	windowRatio := strain.PowInt(math.Min(1, currDeltaTime/d.hitWindowGreat), 5)
	distanceFactor := strain.PowInt(strain.ReverseLerp(d.lazyJumpDistance, normalisedDiameter, normalisedRadius), 2)

	return 1.0 - strain.Pow(speedRatio, distanceFactor*(1-windowRatio))
}

func (d *diffObject) setDistances(clockRate float64) {
	if d.isSlider() {
		d.travelDistance = d.lazyTravelDistance * math.Max(1, strain.Pow(float64(d.base.repeatCount), 0.3))
		d.travelTime = math.Max(d.lazyTravelTime/clockRate, minDeltaTime)
	}

	d.minimumJumpTime = d.adjustedDeltaTime

	if d.base.kind == kindSpinner || d.last.kind == kindSpinner {
		return
	}

	scalingFactor := float32(normalisedRadius) / float32(d.base.radius())

	lastDiff := d.previous(0)
	lastLastDiff := d.previous(1)

	lastCursorPosition := d.last.stackedPosition()
	if lastDiff != nil {
		lastCursorPosition = lastDiff.endCursorPosition()
	}

	basePos := d.base.stackedPosition()
	d.jumpDistance = float64(float32(d.last.stackedPosition().Sub(basePos).Len() * scalingFactor))
	d.lazyJumpDistance = float64(float32(basePos.Sub(lastCursorPosition).Len() * scalingFactor))
	d.minimumJumpDistance = d.lazyJumpDistance

	if d.last.kind == kindSlider && lastDiff != nil {
		lastTravelTime := math.Max(lastDiff.lazyTravelTime/clockRate, minDeltaTime)
		d.minimumJumpTime = math.Max(d.adjustedDeltaTime-lastTravelTime, minDeltaTime)

		tailPos := d.last.nestedStackedPosition(d.last.tail())
		tailJumpDistance := float32(tailPos.Sub(basePos).Len() * scalingFactor)
		d.minimumJumpDistance = math.Max(0, math.Min(
			d.lazyJumpDistance-float64(maximumSliderRadius-assumedSliderRadius),
			float64(tailJumpDistance-maximumSliderRadius),
		))
	}

	if lastLastDiff != nil && lastLastDiff.base.kind != kindSpinner {
		if lastDiff.isSlider() && lastDiff.travelDistance > 0 {
			lastCursorPosition = lastDiff.base.stackedPosition()
		}
		lastLastCursorPosition := lastLastDiff.endCursorPosition()

		angle := calculateAngle(basePos, lastCursorPosition, lastLastCursorPosition)
		sliderAngle := d.calculateSliderAngle(lastDiff, lastLastCursorPosition)

		v := basePos.Sub(lastCursorPosition)
		nva := math.Atan2(math.Abs(float64(v.Y)), math.Abs(float64(v.X)))
		d.normalisedVectorAngle = &nva

		a := math.Min(angle, sliderAngle)
		d.angle = &a
	}
}

func (d *diffObject) computeSliderCursorPosition() {
	if !d.isSlider() || d.lazyEndPosition != nil {
		return
	}
	s := d.base

	duration := s.duration()
	trackingEndTime := math.Max(s.startTime+duration+tailLeniency, s.startTime+duration/2)

	nested := s.nested
	lastRealTick := -1
	for i := range nested {
		if nested[i].kind == nestedTick {
			lastRealTick = i
		}
	}

	if lastRealTick >= 0 && nested[lastRealTick].startTime > trackingEndTime {
		trackingEndTime = nested[lastRealTick].startTime

		reordered := make([]nestedObject, 0, len(nested))
		reordered = append(reordered, nested[:lastRealTick]...)
		reordered = append(reordered, nested[lastRealTick+1:]...)
		reordered = append(reordered, nested[lastRealTick])
		nested = reordered
	}

	d.lazyTravelTime = trackingEndTime - s.startTime

	spanDuration := duration / float64(s.repeatCount+1)
	endTimeMin := d.lazyTravelTime / spanDuration
	if math.Mod(endTimeMin, 2) >= 1 {
		endTimeMin = 1 - math.Mod(endTimeMin, 1)
	} else {
		endTimeMin = math.Mod(endTimeMin, 1)
	}

	lazyEnd := s.stackedPosition().Add(s.path.PositionAt(endTimeMin))
	d.lazyEndPosition = &lazyEnd

	currCursorPosition := s.stackedPosition()
	scalingFactor := normalisedRadius / s.radius()

	for i := 1; i < len(nested); i++ {
		currMovementObj := &nested[i]

		currMovement := s.nestedStackedPosition(currMovementObj).Sub(currCursorPosition)
		currMovementLength := scalingFactor * float64(currMovement.Len())

		requiredMovement := float64(assumedSliderRadius)

		if i == len(nested)-1 {
			lazyMovement := d.lazyEndPosition.Sub(currCursorPosition)
			if lazyMovement.Len() < currMovement.Len() {
				currMovement = lazyMovement
			}
			currMovementLength = scalingFactor * float64(currMovement.Len())
		} else if currMovementObj.kind == nestedRepeat {
			requiredMovement = normalisedRadius
		}

		if currMovementLength > requiredMovement {
			currCursorPosition = currCursorPosition.Add(currMovement.Scale(float32((currMovementLength - requiredMovement) / currMovementLength)))
			currMovementLength = float64(currMovementLength * ((currMovementLength - requiredMovement) / currMovementLength))
			d.lazyTravelDistance += currMovementLength
		}

		if i == len(nested)-1 {
			p := currCursorPosition
			d.lazyEndPosition = &p
		}
	}
}

func (d *diffObject) calculateSliderAngle(lastDiff *diffObject, lastLastCursorPosition beatmap.Vec2) float64 {
	lastCursorPosition := lastDiff.endCursorPosition()

	if lastDiff.isSlider() && lastDiff.travelDistance > 0 {
		prev := lastDiff.base
		secondLast := &prev.nested[len(prev.nested)-2]
		lastLastCursorPosition = prev.nestedStackedPosition(secondLast)
	}
	return calculateAngle(d.base.stackedPosition(), lastCursorPosition, lastLastCursorPosition)
}

func calculateAngle(currentPosition, lastPosition, lastLastPosition beatmap.Vec2) float64 {
	v1 := lastLastPosition.Sub(lastPosition)
	v2 := currentPosition.Sub(lastPosition)

	dot := v1.Dot(v2)
	det := float32(v1.X*v2.Y) - float32(v1.Y*v2.X)

	return math.Abs(math.Atan2(float64(det), float64(dot)))
}

func (d *diffObject) endCursorPosition() beatmap.Vec2 {
	if d.lazyEndPosition != nil {
		return *d.lazyEndPosition
	}
	return d.base.stackedPosition()
}
