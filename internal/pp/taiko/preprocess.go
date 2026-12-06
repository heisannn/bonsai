package taiko

import (
	"math"
	"slices"

	"github.com/heisannn/bonsai/internal/pp/strain"
)

// Go may fuse a*b+c into one FMA on arm64; .NET never does. Every product
// feeding an addition or subtraction is wrapped in float64() to force rounding.

// diffObject is TaikoDifficultyHitObject.
type diffObject struct {
	strain.DifficultyHitObject

	lists *diffLists

	kind objectKind
	typ  hitType

	// monoIndex and noteIndex are 0 for objects outside those lists, as in C#.
	monoIndex int
	noteIndex int

	hitWindowGreat float64
	effectiveBPM   float64

	ratio        float64
	rhythmGroup  *rhythmGroup
	patternGroup *patternGroup

	monoStreak  *monoStreak
	streakIndex int // MonoStreak.HitObjects.IndexOf(this)
	altPattern  *alternatingMonoPattern
	repeating   *repeatingHitPatterns
}

type diffLists struct {
	objects []*diffObject
	centre  []*diffObject
	rim     []*diffObject
	notes   []*diffObject
}

func at(list []*diffObject, i int) *diffObject {
	if i < 0 || i >= len(list) {
		return nil
	}
	return list[i]
}

func (d *diffObject) previous(skip int) *diffObject { return at(d.lists.objects, d.Index-(skip+1)) }

func (d *diffObject) monoList() []*diffObject {
	switch d.typ {
	case hitCentre:
		return d.lists.centre
	case hitRim:
		return d.lists.rim
	}
	return nil
}

func (d *diffObject) previousMono(skip int) *diffObject {
	return at(d.monoList(), d.monoIndex-(skip+1))
}
func (d *diffObject) previousNote(skip int) *diffObject {
	return at(d.lists.notes, d.noteIndex-(skip+1))
}
func (d *diffObject) nextNote(skip int) *diffObject { return at(d.lists.notes, d.noteIndex+(skip+1)) }

func (d *diffObject) previousColourChange() *diffObject {
	if d.monoStreak == nil {
		return nil
	}
	return d.monoStreak.objects[0].previousNote(0)
}

func (d *diffObject) nextColourChange() *diffObject {
	if d.monoStreak == nil {
		return nil
	}
	return d.monoStreak.objects[len(d.monoStreak.objects)-1].nextNote(0)
}

var commonRatios = [...]float64{1.0 / 1, 2.0 / 1, 1.0 / 2, 3.0 / 1, 1.0 / 3, 3.0 / 2, 2.0 / 3, 5.0 / 4, 4.0 / 5}

// createDiffObjects is TaikoDifficultyCalculator.CreateDifficultyHitObjects.
func createDiffObjects(p *playable, clockRate float64) []*diffObject {
	lists := &diffLists{}
	hitWindowGreat := 2 * greatHitWindow(p.overallDifficulty) / clockRate

	for i := 2; i < len(p.objects); i++ {
		h, last := &p.objects[i], &p.objects[i-1]
		d := &diffObject{
			DifficultyHitObject: strain.DifficultyHitObject{
				Index:     len(lists.objects),
				StartTime: h.startTime / clockRate,
				EndTime:   h.endTime / clockRate,
				DeltaTime: (h.startTime - last.startTime) / clockRate,
				ClockRate: clockRate,
			},
			lists: lists,
			kind:  h.kind,
			typ:   h.typ,
		}
		if h.kind == kindHit {
			d.hitWindowGreat = hitWindowGreat
		}

		d.ratio = 1
		if prev := at(lists.objects, d.Index-1); prev != nil {
			actual := d.DeltaTime / prev.DeltaTime
			best := math.Abs(commonRatios[0] - actual)
			d.ratio = commonRatios[0]
			for _, r := range commonRatios[1:] {
				if k := math.Abs(r - actual); k < best {
					best, d.ratio = k, r
				}
			}
		}

		if h.kind == kindHit {
			switch h.typ {
			case hitCentre:
				d.monoIndex = len(lists.centre)
				lists.centre = append(lists.centre, d)
			case hitRim:
				d.monoIndex = len(lists.rim)
				lists.rim = append(lists.rim, d)
			}
			d.noteIndex = len(lists.notes)
			lists.notes = append(lists.notes, d)
		}

		// Using the beatmap object's start time causes floating point error differences.
		normalisedStartTime := d.StartTime * clockRate
		bpm := p.controlPoints.TimingPointAt(normalisedStartTime).BPM()
		sliderVelocity := p.sliderMultiplier * p.controlPoints.EffectPointAt(normalisedStartTime).ScrollSpeed * clockRate
		d.effectiveBPM = bpm * sliderVelocity

		lists.objects = append(lists.objects, d)
	}

	processColour(lists.objects)
	processRhythm(lists.notes)
	return lists.objects
}

type monoStreak struct {
	objects []*diffObject
	parent  *alternatingMonoPattern
	index   int
}

func (m *monoStreak) hitType() hitType { return m.objects[0].typ }

type alternatingMonoPattern struct {
	streaks []*monoStreak
	parent  *repeatingHitPatterns
	index   int
}

func (a *alternatingMonoPattern) first() *diffObject { return a.streaks[0].objects[0] }

func (a *alternatingMonoPattern) isRepetitionOf(o *alternatingMonoPattern) bool {
	return a.hasIdenticalMonoLength(o) && len(o.streaks) == len(a.streaks) && o.streaks[0].hitType() == a.streaks[0].hitType()
}

func (a *alternatingMonoPattern) hasIdenticalMonoLength(o *alternatingMonoPattern) bool {
	return len(o.streaks[0].objects) == len(a.streaks[0].objects)
}

const maxRepetitionInterval = 16

type repeatingHitPatterns struct {
	patterns           []*alternatingMonoPattern
	previous           *repeatingHitPatterns
	repetitionInterval int
}

func (r *repeatingHitPatterns) first() *diffObject { return r.patterns[0].first() }

func (r *repeatingHitPatterns) isRepetitionOf(o *repeatingHitPatterns) bool {
	if len(r.patterns) != len(o.patterns) {
		return false
	}
	for i := 0; i < min(len(r.patterns), 2); i++ {
		if !r.patterns[i].hasIdenticalMonoLength(o.patterns[i]) {
			return false
		}
	}
	return true
}

func (r *repeatingHitPatterns) findRepetitionInterval() {
	r.repetitionInterval = maxRepetitionInterval + 1
	other := r.previous
	for interval := 1; other != nil && interval < maxRepetitionInterval; interval++ {
		if r.isRepetitionOf(other) {
			r.repetitionInterval = min(interval, maxRepetitionInterval)
			return
		}
		other = other.previous
	}
}

func processColour(objects []*diffObject) {
	for _, rp := range encodeRepeatingHitPatterns(encodeAlternatingMonoPatterns(encodeMonoStreaks(objects))) {
		for i, ap := range rp.patterns {
			ap.parent = rp
			ap.index = i
			for j, ms := range ap.streaks {
				ms.parent = ap
				ms.index = j
				for k, o := range ms.objects {
					o.repeating = rp
					o.altPattern = ap
					o.monoStreak = ms
					o.streakIndex = k
				}
			}
		}
	}
}

func encodeMonoStreaks(objects []*diffObject) []*monoStreak {
	var out []*monoStreak
	var current *monoStreak
	for _, o := range objects {
		prev := o.previousNote(0)
		if current == nil || prev == nil || o.typ != prev.typ {
			current = &monoStreak{}
			out = append(out, current)
		}
		current.objects = append(current.objects, o)
	}
	return out
}

func encodeAlternatingMonoPatterns(streaks []*monoStreak) []*alternatingMonoPattern {
	var out []*alternatingMonoPattern
	var current *alternatingMonoPattern
	for i, s := range streaks {
		if current == nil || len(s.objects) != len(streaks[i-1].objects) {
			current = &alternatingMonoPattern{}
			out = append(out, current)
		}
		current.streaks = append(current.streaks, s)
	}
	return out
}

func encodeRepeatingHitPatterns(data []*alternatingMonoPattern) []*repeatingHitPatterns {
	var out []*repeatingHitPatterns
	var current *repeatingHitPatterns
	for i := 0; i < len(data); i++ {
		current = &repeatingHitPatterns{previous: current}
		isCoupled := i < len(data)-2 && data[i].isRepetitionOf(data[i+2])
		if !isCoupled {
			current.patterns = append(current.patterns, data[i])
		} else {
			for isCoupled {
				current.patterns = append(current.patterns, data[i])
				i++
				isCoupled = i < len(data)-2 && data[i].isRepetitionOf(data[i+2])
			}
			current.patterns = append(current.patterns, data[i], data[i+1])
			i++
		}
		out = append(out, current)
	}
	for _, r := range out {
		r.findRepetitionInterval()
	}
	return out
}

const marginOfError = 5.0

// rhythmGroup is SameRhythmHitObjectGrouping.
type rhythmGroup struct {
	objects  []*diffObject
	previous *rhythmGroup

	hasHitObjectInterval bool
	hitObjectInterval    float64
	hitObjectRatio       float64
	interval             float64
}

func (g *rhythmGroup) startTime() float64 { return g.objects[0].StartTime }
func (g *rhythmGroup) duration() float64 {
	return g.objects[len(g.objects)-1].StartTime - g.objects[0].StartTime
}

func newRhythmGroup(previous *rhythmGroup, objects []*diffObject) *rhythmGroup {
	g := &rhythmGroup{objects: objects, previous: previous, interval: math.Inf(1)}

	if len(objects) > 1 {
		delta := objects[1].DeltaTime
		if median, ok := normaliseDeltaTimes(objects)[delta]; ok {
			delta = median
		}
		modalDelta := math.RoundToEven(delta)
		g.hasHitObjectInterval = true
		g.hitObjectInterval = modalDelta
		if previous != nil && previous.hasHitObjectInterval && math.Abs(modalDelta-previous.hitObjectInterval) <= marginOfError {
			g.hitObjectInterval = previous.hitObjectInterval
		}
	}

	g.hitObjectRatio = 1
	if previous != nil && previous.hasHitObjectInterval && g.hasHitObjectInterval {
		g.hitObjectRatio = g.hitObjectInterval / previous.hitObjectInterval
	}

	if previous != nil {
		if math.Abs(g.startTime()-previous.startTime()) <= marginOfError {
			g.interval = 0
		} else {
			g.interval = g.startTime() - previous.startTime()
		}
	}
	return g
}

// normaliseDeltaTimes is DeltaTimeNormaliser.Normalise: it maps every delta
// time to the median of its cluster of sorted distinct delta times.
func normaliseDeltaTimes(objects []*diffObject) map[float64]float64 {
	deltas := make([]float64, 0, len(objects))
	for _, o := range objects {
		deltas = append(deltas, o.DeltaTime)
	}
	slices.SortFunc(deltas, compareDouble)
	deltas = slices.Compact(deltas)

	medians := make(map[float64]float64, len(deltas))
	for start := 0; start < len(deltas); {
		end := start + 1
		for end < len(deltas) && math.Abs(deltas[end]-deltas[start]) <= marginOfError {
			end++
		}
		set := deltas[start:end]
		mid := len(set) / 2
		median := set[mid]
		if len(set)%2 == 0 {
			median = (set[mid-1] + set[mid]) / 2
		}
		for _, v := range set {
			medians[v] = median
		}
		start = end
	}
	return medians
}

// patternGroup is SamePatternsGroupedHitObjects.
type patternGroup struct {
	groups   []*rhythmGroup
	previous *patternGroup
}

func (p *patternGroup) first() *diffObject { return p.groups[0].objects[0] }

func (p *patternGroup) groupInterval() float64 {
	if len(p.groups) > 1 {
		return p.groups[1].interval
	}
	return p.groups[0].interval
}

func (p *patternGroup) intervalRatio() float64 {
	if p.previous == nil {
		return 1
	}
	return p.groupInterval() / p.previous.groupInterval()
}

func processRhythm(notes []*diffObject) {
	var rhythmGroups []*rhythmGroup
	for _, objs := range groupByInterval(notes, func(o *diffObject) float64 { return o.DeltaTime }) {
		var prev *rhythmGroup
		if len(rhythmGroups) > 0 {
			prev = rhythmGroups[len(rhythmGroups)-1]
		}
		g := newRhythmGroup(prev, objs)
		rhythmGroups = append(rhythmGroups, g)
		for _, o := range objs {
			o.rhythmGroup = g
		}
	}

	var prev *patternGroup
	for _, groups := range groupByInterval(rhythmGroups, func(g *rhythmGroup) float64 { return g.interval }) {
		pg := &patternGroup{groups: groups, previous: prev}
		prev = pg
		for _, g := range groups {
			for _, o := range g.objects {
				o.patternGroup = pg
			}
		}
	}
}

// groupByInterval is IntervalGroupingUtils.GroupByInterval.
func groupByInterval[T any](objects []T, interval func(T) float64) [][]T {
	var groups [][]T
	for i := 0; i < len(objects); {
		var g []T
		g, i = nextIntervalGroup(objects, i, interval)
		groups = append(groups, g)
	}
	return groups
}

func nextIntervalGroup[T any](objects []T, i int, interval func(T) float64) ([]T, int) {
	almostEquals := func(a, b float64) bool { return math.Abs(a-b) <= marginOfError }
	n := len(objects)

	// This never compares the first two elements in the group, as intended upstream.
	group := []T{objects[i]}
	i++

	for ; i < n-1; i++ {
		cur, next := interval(objects[i]), interval(objects[i+1])
		if !almostEquals(cur, next) {
			if next > cur+marginOfError {
				group = append(group, objects[i])
				i++
			}
			return group, i
		}
		group = append(group, objects[i])
	}

	if n > 2 && i < n && almostEquals(interval(objects[n-1]), interval(objects[n-2])) {
		group = append(group, objects[i])
		i++
	}
	return group, i
}
