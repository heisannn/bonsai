package osu

import "github.com/heisannn/bonsai/internal/pp/beatmap"

// stackDistance is OsuBeatmapProcessor.STACK_DISTANCE.
const stackDistance = 3

// applyStacking is OsuBeatmapProcessor.ApplyStacking.
func applyStacking(objs []hitObject, formatVersion int, stackLeniency float32) {
	if len(objs) == 0 {
		return
	}
	for i := range objs {
		objs[i].stackHeight = 0
	}
	if formatVersion >= 6 {
		applyStackingNew(objs, 0, len(objs)-1, stackLeniency)
	} else {
		applyStackingOld(objs, stackLeniency)
	}
}

func stackThreshold(h *hitObject, stackLeniency float32) float32 {
	return float32(float32(satInt(h.timePreempt)) * stackLeniency)
}

func dist(a, b beatmap.Vec2) float32 { return a.Dist(b) }

func applyStackingNew(objs []hitObject, startIndex, endIndex int, stackLeniency float32) {
	extendedEndIndex := endIndex
	if endIndex < len(objs)-1 {
		for i := endIndex; i >= startIndex; i-- {
			stackBaseIndex := i
			for n := stackBaseIndex + 1; n < len(objs); n++ {
				stackBase := &objs[stackBaseIndex]
				if stackBase.kind == kindSpinner {
					break
				}
				objN := &objs[n]
				if objN.kind == kindSpinner {
					continue
				}
				threshold := stackThreshold(objN, stackLeniency)
				if objN.startTime-stackBase.endTime > float64(threshold) {
					break
				}
				if dist(stackBase.position, objN.position) < stackDistance ||
					(stackBase.kind == kindSlider && dist(stackBase.endPosition(), objN.position) < stackDistance) {
					stackBaseIndex = n
					objN.stackHeight = 0
				}
			}
			if stackBaseIndex > extendedEndIndex {
				extendedEndIndex = stackBaseIndex
				if extendedEndIndex == len(objs)-1 {
					break
				}
			}
		}
	}

	extendedStartIndex := startIndex
	for i := extendedEndIndex; i > startIndex; i-- {
		n := i
		objI := &objs[i]
		if objI.stackHeight != 0 || objI.kind == kindSpinner {
			continue
		}
		threshold := stackThreshold(objI, stackLeniency)

		switch objI.kind {
		case kindCircle:
			for n--; n >= 0; n-- {
				objN := &objs[n]
				if objN.kind == kindSpinner {
					continue
				}
				// Both times are truncated to integers to match stable.
				if float32(satInt(objI.startTime)-satInt(objN.endTime)) > threshold {
					break
				}
				if n < extendedStartIndex {
					objN.stackHeight = 0
					extendedStartIndex = n
				}
				if objN.kind == kindSlider && dist(objN.endPosition(), objI.position) < stackDistance {
					offset := objI.stackHeight - objN.stackHeight + 1
					for j := n + 1; j <= i; j++ {
						if objJ := &objs[j]; dist(objN.endPosition(), objJ.position) < stackDistance {
							objJ.stackHeight -= offset
						}
					}
					break
				}
				if dist(objN.position, objI.position) < stackDistance {
					objN.stackHeight = objI.stackHeight + 1
					objI = objN
				}
			}
		case kindSlider:
			for n--; n >= startIndex; n-- {
				objN := &objs[n]
				if objN.kind == kindSpinner {
					continue
				}
				if objI.startTime-objN.startTime > float64(threshold) {
					break
				}
				if dist(objN.endPosition(), objI.position) < stackDistance {
					objN.stackHeight = objI.stackHeight + 1
					objI = objN
				}
			}
		}
	}
}

func applyStackingOld(objs []hitObject, stackLeniency float32) {
	for i := range objs {
		curr := &objs[i]
		if curr.stackHeight != 0 && curr.kind != kindSlider {
			continue
		}
		startTime := curr.endTime
		sliderStack := 0

		for j := i + 1; j < len(objs); j++ {
			threshold := stackThreshold(&objs[i], stackLeniency)
			if objs[j].startTime-float64(threshold) > startTime {
				break
			}
			position2 := curr.position
			if curr.kind == kindSlider {
				position2 = curr.position.Add(curr.path.PositionAt(1))
			}
			if dist(objs[j].position, curr.position) < stackDistance {
				curr.stackHeight++
				startTime = objs[j].startTime
			} else if dist(objs[j].position, position2) < stackDistance {
				sliderStack++
				objs[j].stackHeight -= sliderStack
				startTime = objs[j].startTime
			}
		}
	}
}
