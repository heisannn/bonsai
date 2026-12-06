package beatmap

import "math"

// SplineType is osu.Game.Rulesets.Objects.Types.SplineType.
type SplineType int

const (
	Catmull SplineType = iota
	BSpline
	Linear
	PerfectCurve
)

// PathType is a spline type plus an optional B-spline degree. Degree 0 means
// unset (a plain Bezier when Type is BSpline).
type PathType struct {
	Type   SplineType
	Degree int
}

var (
	PathCatmull      = PathType{Type: Catmull}
	PathBezier       = PathType{Type: BSpline}
	PathLinear       = PathType{Type: Linear}
	PathPerfectCurve = PathType{Type: PerfectCurve}
)

// PathControlPoint is a slider control point relative to the slider head.
// Type is non-nil on the first point of every segment.
type PathControlPoint struct {
	Position Vec2
	Type     *PathType
}

// SliderPath ports osu.Game.Rulesets.Objects.SliderPath. Build it with
// NewSliderPath; it is computed eagerly and immutable afterwards.
type SliderPath struct {
	ControlPoints []PathControlPoint
	// ExpectedDistance is the length from the .osu file, or nil to use the calculated length.
	ExpectedDistance *float64
	// OptimiseCatmull reproduces stable's 6px Catmull vertex culling. osu!'s
	// Slider sets it; ConvertSlider (used by taiko, catch and mania conversion) does not.
	OptimiseCatmull bool

	calculatedPath      []Vec2
	cumulativeLength    []float64
	calculatedLength    float64
	optimisedLength     float64
	segmentEnds         []int
	segmentEndDistances []float64
}

// NewSliderPath computes the path for the given control points.
func NewSliderPath(controlPoints []PathControlPoint, expectedDistance *float64, optimiseCatmull bool) *SliderPath {
	p := &SliderPath{
		ControlPoints:    controlPoints,
		ExpectedDistance: expectedDistance,
		OptimiseCatmull:  optimiseCatmull,
	}
	p.calculatePath()
	p.calculateLength()
	return p
}

// WithOptimiseCatmull returns a copy of p recomputed with the given OptimiseCatmull setting.
func (p *SliderPath) WithOptimiseCatmull(optimise bool) *SliderPath {
	if p.OptimiseCatmull == optimise {
		return p
	}
	return NewSliderPath(p.ControlPoints, p.ExpectedDistance, optimise)
}

// Distance is the final path length, after trimming or extending to ExpectedDistance.
func (p *SliderPath) Distance() float64 {
	if len(p.cumulativeLength) == 0 {
		return 0
	}
	return p.cumulativeLength[len(p.cumulativeLength)-1]
}

// CalculatedDistance is the length of the computed path before ExpectedDistance is applied.
func (p *SliderPath) CalculatedDistance() float64 { return p.calculatedLength }

// CalculatedPath returns the piecewise-linear vertices (do not modify).
func (p *SliderPath) CalculatedPath() []Vec2 { return p.calculatedPath }

// SegmentEnds returns the progress (0-1) at which each control-point segment ends.
func (p *SliderPath) SegmentEnds() []float64 {
	out := make([]float64, len(p.segmentEndDistances))
	for i, d := range p.segmentEndDistances {
		out[i] = d / p.Distance()
	}
	return out
}

// PositionAt returns the position at progress (clamped to 0-1) along the path, relative to the slider head.
func (p *SliderPath) PositionAt(progress float64) Vec2 {
	d := p.progressToDistance(progress)
	return p.interpolateVertices(p.indexOfDistance(d), d)
}

// PathToProgress returns the vertices between progress p0 and p1, with interpolated endpoints.
func (p *SliderPath) PathToProgress(p0, p1 float64) []Vec2 {
	d0 := p.progressToDistance(p0)
	d1 := p.progressToDistance(p1)

	i := 0
	for i < len(p.calculatedPath) && p.cumulativeLength[i] < d0 {
		i++
	}
	out := []Vec2{p.interpolateVertices(i, d0)}
	for ; i < len(p.calculatedPath) && p.cumulativeLength[i] <= d1; i++ {
		out = append(out, p.calculatedPath[i])
	}
	return append(out, p.interpolateVertices(i, d1))
}

func (p *SliderPath) calculatePath() {
	cps := p.ControlPoints
	if len(cps) == 0 {
		return
	}

	vertices := make([]Vec2, len(cps))
	for i, c := range cps {
		vertices[i] = c.Position
	}

	start := 0
	for i := range cps {
		if cps[i].Type == nil && i < len(cps)-1 {
			continue
		}

		segment := vertices[start : i+1]
		segmentType := PathLinear
		if cps[start].Type != nil {
			segmentType = *cps[start].Type
		}

		if len(segment) == 1 {
			p.calculatedPath = append(p.calculatedPath, segment[0])
		} else if len(segment) > 1 {
			sub := p.calculateSubPath(segment, segmentType)
			skipFirst := len(p.calculatedPath) > 0 && len(sub) > 0 && p.calculatedPath[len(p.calculatedPath)-1].Equal(sub[0])
			if skipFirst {
				sub = sub[1:]
			}
			p.calculatedPath = append(p.calculatedPath, sub...)
		}

		if i > 0 {
			p.segmentEnds = append(p.segmentEnds, len(p.calculatedPath)-1)
		}
		start = i
	}
}

func (p *SliderPath) calculateSubPath(cp []Vec2, t PathType) []Vec2 {
	switch t.Type {
	case Linear:
		return linearToPiecewiseLinear(cp)

	case PerfectCurve:
		if len(cp) != 3 {
			break
		}
		arc := newCircularArc(cp)
		if !arc.valid {
			break
		}
		// Huge arcs (>= 1000 vertices) fall back to a B-spline, as osu! does.
		if arc.pointCount() >= 1000 {
			break
		}
		sub := circularArcToPiecewiseLinear(cp)
		if len(sub) == 0 {
			break
		}
		return sub

	case Catmull:
		sub := catmullToPiecewiseLinear(cp)
		if !p.OptimiseCatmull {
			return sub
		}
		return p.optimiseCatmull(sub)
	}

	degree := t.Degree
	if degree == 0 {
		degree = len(cp)
	}
	return bSplineToPiecewiseLinear(cp, degree)
}

// optimiseCatmull keeps only vertices 6px apart (plus every knot's last vertex
// and the path end), adding the culled length to optimisedLength so the path
// is not extended to compensate.
func (p *SliderPath) optimiseCatmull(sub []Vec2) []Vec2 {
	const catmullSegmentLength = catmullDetail * 2

	out := make([]Vec2, 0, len(sub))
	var lastStart *Vec2
	lengthRemovedSinceStart := 0.0

	for i := range sub {
		if lastStart == nil {
			out = append(out, sub[i])
			v := sub[i]
			lastStart = &v
			continue
		}

		distFromStart := float64(lastStart.Dist(sub[i]))
		lengthRemovedSinceStart += float64(sub[i-1].Dist(sub[i]))

		if distFromStart > 6 || (i+1)%catmullSegmentLength == 0 || i == len(sub)-1 {
			out = append(out, sub[i])
			p.optimisedLength += lengthRemovedSinceStart - distFromStart
			lastStart = nil
			lengthRemovedSinceStart = 0
		}
	}
	return out
}

func (p *SliderPath) calculateLength() {
	p.calculatedLength = p.optimisedLength
	p.cumulativeLength = append(p.cumulativeLength[:0], 0)

	for i := 0; i < len(p.calculatedPath)-1; i++ {
		p.calculatedLength += float64(p.calculatedPath[i+1].Sub(p.calculatedPath[i]).Len())
		p.cumulativeLength = append(p.cumulativeLength, p.calculatedLength)
	}

	p.segmentEndDistances = make([]float64, len(p.segmentEnds))
	for i, e := range p.segmentEnds {
		p.segmentEndDistances[i] = p.cumulativeLength[e]
	}

	if p.ExpectedDistance == nil || p.calculatedLength == *p.ExpectedDistance {
		return
	}
	expected := *p.ExpectedDistance
	path := p.calculatedPath

	// In osu-stable, if the last two path points of a slider are equal, extension is not performed.
	if len(path) >= 2 && path[len(path)-1].Equal(path[len(path)-2]) && expected > p.calculatedLength {
		p.cumulativeLength = append(p.cumulativeLength, p.calculatedLength)
		return
	}

	p.cumulativeLength = p.cumulativeLength[:len(p.cumulativeLength)-1]
	pathEndIndex := len(path) - 1

	if p.calculatedLength > expected {
		for len(p.cumulativeLength) > 0 && p.cumulativeLength[len(p.cumulativeLength)-1] >= expected {
			p.cumulativeLength = p.cumulativeLength[:len(p.cumulativeLength)-1]
			path = path[:pathEndIndex]
			pathEndIndex--
		}
	}
	p.calculatedPath = path

	if pathEndIndex <= 0 {
		p.cumulativeLength = append(p.cumulativeLength, 0)
		return
	}

	dir := path[pathEndIndex].Sub(path[pathEndIndex-1]).Normalized()
	path[pathEndIndex] = path[pathEndIndex-1].Add(dir.Scale(float32(expected - p.cumulativeLength[len(p.cumulativeLength)-1])))
	p.cumulativeLength = append(p.cumulativeLength, expected)
}

// indexOfDistance is List<double>.BinarySearch: with duplicate lengths it returns
// whichever equal index the search probes first, which interpolateVertices depends on.
func (p *SliderPath) indexOfDistance(d float64) int {
	lo, hi := 0, len(p.cumulativeLength)-1
	for lo <= hi {
		i := lo + (hi-lo)>>1
		switch c := compareDouble(p.cumulativeLength[i], d); {
		case c == 0:
			return i
		case c < 0:
			lo = i + 1
		default:
			hi = i - 1
		}
	}
	return lo
}

func (p *SliderPath) progressToDistance(progress float64) float64 {
	return clampF64(progress, 0, 1) * p.Distance()
}

func (p *SliderPath) interpolateVertices(i int, d float64) Vec2 {
	path := p.calculatedPath
	if len(path) == 0 {
		return Vec2{}
	}
	if i <= 0 {
		return path[0]
	}
	if i >= len(path) {
		return path[len(path)-1]
	}

	p0, p1 := path[i-1], path[i]
	d0, d1 := p.cumulativeLength[i-1], p.cumulativeLength[i]

	if almostEqualsF64(d0, d1) {
		return p0
	}
	w := (d - d0) / (d1 - d0)
	return p0.Add(p1.Sub(p0).Scale(float32(w)))
}

// compareDouble is double.CompareTo: NaN sorts below every number and equals itself.
func compareDouble(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	case a == b:
		return 0
	case math.IsNaN(a):
		if math.IsNaN(b) {
			return 0
		}
		return -1
	default:
		return 1
	}
}

// clampF64 is Math.Clamp(double, double, double).
func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
