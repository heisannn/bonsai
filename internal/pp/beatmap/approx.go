package beatmap

import "math"

// Ports of osu.Framework.Utils.PathApproximator and CircularArcProperties
// (osu-framework 2026.1203.0), restricted to what SliderPath uses.

const (
	bezierTolerance      float32 = 0.25
	catmullDetail                = 50
	circularArcTolerance float32 = 0.1
)

type circularArc struct {
	valid      bool
	thetaStart float64
	thetaRange float64
	direction  float64
	radius     float32
	centre     Vec2
}

func newCircularArc(cp []Vec2) circularArc {
	a, b, c := cp[0], cp[1], cp[2]

	if almostEqualsF32(0, float32((b.Y-a.Y)*(c.X-a.X))-float32((b.X-a.X)*(c.Y-a.Y))) {
		return circularArc{}
	}

	bc, ca, ab := b.Sub(c), c.Sub(a), a.Sub(b)
	d := 2 * (float32(a.X*bc.Y) + float32(b.X*ca.Y) + float32(c.X*ab.Y))
	aSq, bSq, cSq := a.LenSq(), b.LenSq(), c.LenSq()

	cb, ac, ba := c.Sub(b), a.Sub(c), b.Sub(a)
	centre := Vec2{
		float32(aSq*bc.Y) + float32(bSq*ca.Y) + float32(cSq*ab.Y),
		float32(aSq*cb.X) + float32(bSq*ac.X) + float32(cSq*ba.X),
	}.Div(d)

	dA := a.Sub(centre)
	dC := c.Sub(centre)

	arc := circularArc{valid: true, centre: centre, radius: dA.Len(), direction: 1}
	arc.thetaStart = math.Atan2(float64(dA.Y), float64(dA.X))
	thetaEnd := math.Atan2(float64(dC.Y), float64(dC.X))
	for thetaEnd < arc.thetaStart {
		thetaEnd += 2 * math.Pi
	}
	arc.thetaRange = thetaEnd - arc.thetaStart

	orthoAtoC := c.Sub(a)
	orthoAtoC = Vec2{orthoAtoC.Y, -orthoAtoC.X}
	if orthoAtoC.Dot(b.Sub(a)) < 0 {
		arc.direction = -arc.direction
		arc.thetaRange = 2*math.Pi - arc.thetaRange
	}
	return arc
}

// arcPointCount is the vertex count PathApproximator and SliderPath both derive from the arc.
func (arc circularArc) pointCount() int {
	if 2*arc.radius <= circularArcTolerance {
		return 2
	}
	return max(2, saturatingInt(math.Ceil(arc.thetaRange/(2*math.Acos(float64(1-circularArcTolerance/arc.radius))))))
}

func circularArcToPiecewiseLinear(cp []Vec2) []Vec2 {
	arc := newCircularArc(cp)
	if !arc.valid {
		return bezierToPiecewiseLinear(cp)
	}

	n := arc.pointCount()
	out := make([]Vec2, 0, n)
	for i := 0; i < n; i++ {
		fract := float64(i) / float64(n-1)
		theta := arc.thetaStart + float64(arc.direction*fract*arc.thetaRange)
		o := Vec2{float32(math.Cos(theta)), float32(math.Sin(theta))}.Scale(arc.radius)
		out = append(out, arc.centre.Add(o))
	}
	return out
}

func linearToPiecewiseLinear(cp []Vec2) []Vec2 {
	return append([]Vec2(nil), cp...)
}

func catmullToPiecewiseLinear(cp []Vec2) []Vec2 {
	out := make([]Vec2, 0, max(0, (len(cp)-1)*catmullDetail*2))
	for i := 0; i < len(cp)-1; i++ {
		v1 := cp[i]
		if i > 0 {
			v1 = cp[i-1]
		}
		v2 := cp[i]
		v3 := cp[i+1]
		var v4 Vec2
		if i < len(cp)-2 {
			v4 = cp[i+2]
		} else {
			v4 = v3.Add(v3).Sub(v2)
		}
		for c := 0; c < catmullDetail; c++ {
			out = append(out,
				catmullFindPoint(v1, v2, v3, v4, float32(c)/catmullDetail),
				catmullFindPoint(v1, v2, v3, v4, float32(c+1)/catmullDetail))
		}
	}
	return out
}

func catmullFindPoint(v1, v2, v3, v4 Vec2, t float32) Vec2 {
	t2 := t * t
	t3 := t * t2
	return Vec2{
		catmullAxis(v1.X, v2.X, v3.X, v4.X, t, t2, t3),
		catmullAxis(v1.Y, v2.Y, v3.Y, v4.Y, t, t2, t3),
	}
}

// catmullAxis evaluates
// 0.5f * (2f*p2 + (-p1+p3)*t + (2f*p1 - 5f*p2 + 4f*p3 - p4)*t2 + (-p1 + 3f*p2 - 3f*p3 + p4)*t3)
// with every product rounded to float32 before it is added.
func catmullAxis(p1, p2, p3, p4, t, t2, t3 float32) float32 {
	a := float32(2 * p2)
	b := float32((-p1 + p3) * t)
	c := float32((float32(2*p1) - float32(5*p2) + float32(4*p3) - p4) * t2)
	d := float32((-p1 + float32(3*p2) - float32(3*p3) + p4) * t3)
	return float32(0.5 * (a + b + c + d))
}

func bezierToPiecewiseLinear(cp []Vec2) []Vec2 {
	return bSplineToPiecewiseLinear(cp, max(1, len(cp)-1))
}

func bSplineToPiecewiseLinear(cp []Vec2, degree int) []Vec2 {
	if degree < 1 {
		panic("beatmap: B-spline degree must be at least 1")
	}
	if len(cp) < 2 {
		return append([]Vec2(nil), cp...)
	}

	degree = min(degree, len(cp)-1)
	pointCount := len(cp) - 1

	segments := bSplineToBezier(cp, degree)
	toFlatten := make([][]Vec2, len(segments))
	for i, s := range segments {
		toFlatten[len(segments)-1-i] = s
	}
	var freeBuffers [][]Vec2

	var out []Vec2
	subdivisionBuffer1 := make([]Vec2, degree+1)
	subdivisionBuffer2 := make([]Vec2, degree*2+1)
	leftChild := subdivisionBuffer2

	for len(toFlatten) > 0 {
		parent := toFlatten[len(toFlatten)-1]
		toFlatten = toFlatten[:len(toFlatten)-1]

		if bezierIsFlatEnough(parent) {
			out = bezierApproximate(parent, out, subdivisionBuffer1, subdivisionBuffer2, degree+1)
			freeBuffers = append(freeBuffers, parent)
			continue
		}

		var rightChild []Vec2
		if n := len(freeBuffers); n > 0 {
			rightChild = freeBuffers[n-1]
			freeBuffers = freeBuffers[:n-1]
		} else {
			rightChild = make([]Vec2, degree+1)
		}
		bezierSubdivide(parent, leftChild, rightChild, subdivisionBuffer1, degree+1)

		copy(parent[:degree+1], leftChild[:degree+1])

		toFlatten = append(toFlatten, rightChild, parent)
	}

	return append(out, cp[pointCount])
}

func bSplineToBezier(cp []Vec2, degree int) [][]Vec2 {
	pointCount := len(cp) - 1
	points := append([]Vec2(nil), cp...)

	if degree == pointCount {
		return [][]Vec2{points}
	}

	var result [][]Vec2
	for i := 0; i < pointCount-degree; i++ {
		sub := make([]Vec2, degree+1)
		sub[0] = points[i]
		for j := 0; j < degree-1; j++ {
			sub[j+1] = points[i+1]
			for k := 1; k < degree-j; k++ {
				l := min(k, pointCount-degree-i)
				points[i+k] = points[i+k].Scale(float32(l)).Add(points[i+k+1]).Div(float32(l + 1))
			}
		}
		sub[degree] = points[i+1]
		result = append(result, sub)
	}
	return append(result, points[pointCount-degree:])
}

func bezierIsFlatEnough(cp []Vec2) bool {
	for i := 1; i < len(cp)-1; i++ {
		if cp[i-1].Sub(cp[i].Scale(2)).Add(cp[i+1]).LenSq() > bezierTolerance*bezierTolerance*4 {
			return false
		}
	}
	return true
}

// bezierSubdivide splits a bezier at t=0.5 by de Casteljau. midpoints may
// alias r (bezierApproximate relies on this, as the C# source does).
func bezierSubdivide(cp, l, r, midpoints []Vec2, count int) {
	copy(midpoints[:count], cp[:count])
	for i := 0; i < count; i++ {
		l[i] = midpoints[0]
		r[count-i-1] = midpoints[count-i-1]
		for j := 0; j < count-i-1; j++ {
			midpoints[j] = midpoints[j].Add(midpoints[j+1]).Div(2)
		}
	}
}

func bezierApproximate(cp, out, subdivisionBuffer1, subdivisionBuffer2 []Vec2, count int) []Vec2 {
	l := subdivisionBuffer2
	r := subdivisionBuffer1
	bezierSubdivide(cp, l, r, subdivisionBuffer1, count)

	for i := 0; i < count-1; i++ {
		l[count+i] = r[i+1]
	}

	out = append(out, cp[0])
	for i := 1; i < count-1; i++ {
		index := 2 * i
		p := l[index-1].Add(l[index].Scale(2)).Add(l[index+1]).Scale(0.25)
		out = append(out, p)
	}
	return out
}
