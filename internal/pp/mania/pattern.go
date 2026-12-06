package mania

// hitObject is a ManiaHitObject: a Note, or a HoldNote when hold is set.
type hitObject struct {
	startTime float64
	duration  float64
	hold      bool
	column    int
}

// endTime is HitObject.GetEndTime: StartTime + Duration for hold notes.
func (h *hitObject) endTime() float64 {
	if h.hold {
		return h.startTime + h.duration
	}
	return h.startTime
}

// pattern ports Patterns/Pattern.cs.
type pattern struct {
	objects []*hitObject
	columns map[int]struct{}
}

func (p *pattern) columnHasObject(column int) bool {
	_, ok := p.columns[column]
	return ok
}

func (p *pattern) columnWithObjects() int { return len(p.columns) }

func (p *pattern) add(h *hitObject) {
	if p.columns == nil {
		p.columns = map[int]struct{}{}
	}
	p.objects = append(p.objects, h)
	p.columns[h.column] = struct{}{}
}

func (p *pattern) addPattern(other *pattern) {
	if p.columns == nil {
		p.columns = map[int]struct{}{}
	}
	for _, h := range other.objects {
		p.add(h)
	}
}

func (p *pattern) clear() {
	p.objects = p.objects[:0:0]
	clear(p.columns)
}

// patternType ports Patterns/Legacy/PatternType.cs.
type patternType int

const (
	ptNone           patternType = 0
	ptForceStack     patternType = 1 << 0
	ptForceNotStack  patternType = 1 << 1
	ptKeepSingle     patternType = 1 << 2
	ptLowProbability patternType = 1 << 3
	ptAlternate      patternType = 1 << 4
	ptForceSigSlider patternType = 1 << 5
	ptForceNotSlider patternType = 1 << 6
	ptGathered       patternType = 1 << 7
	ptMirror         patternType = 1 << 8
	ptReverse        patternType = 1 << 9
	ptCycle          patternType = 1 << 10
	ptStair          patternType = 1 << 11
	ptReverseStair   patternType = 1 << 12
)

func (t patternType) has(f patternType) bool { return t&f == f }
