package beatmap

import "math"

// Vec2 is osuTK.Vector2: single-precision, because osu!lazer computes all
// object positions and slider paths in float32. Converting to float64 too
// early changes slider lengths and, through them, star ratings.
//
// Every product is wrapped in float32() so the Go compiler cannot fuse it
// into an FMA with a following addition (.NET never fuses).
type Vec2 struct {
	X, Y float32
}

func (a Vec2) Add(b Vec2) Vec2 { return Vec2{a.X + b.X, a.Y + b.Y} }

func (a Vec2) Sub(b Vec2) Vec2 { return Vec2{a.X - b.X, a.Y - b.Y} }

// Scale is Vector2 * float.
func (a Vec2) Scale(s float32) Vec2 { return Vec2{float32(a.X * s), float32(a.Y * s)} }

// Div is Vector2 / float (a true division per component, not a reciprocal multiply).
func (a Vec2) Div(s float32) Vec2 { return Vec2{a.X / s, a.Y / s} }

// LenSq is Vector2.LengthSquared.
func (a Vec2) LenSq() float32 { return float32(a.X*a.X) + float32(a.Y*a.Y) }

// Len is Vector2.Length: the square root is taken in double and rounded back.
func (a Vec2) Len() float32 { return float32(math.Sqrt(float64(a.LenSq()))) }

// Dist is Vector2.Distance(a, b).
func (a Vec2) Dist(b Vec2) float32 { return b.Sub(a).Len() }

// Dot is Vector2.Dot.
func (a Vec2) Dot(b Vec2) float32 { return float32(a.X*b.X) + float32(a.Y*b.Y) }

// Normalized is Vector2.Normalized: multiplies by the reciprocal length (NaN for a zero vector).
func (a Vec2) Normalized() Vec2 { return a.Scale(1 / a.Len()) }

// Equal is Vector2 ==: exact component equality, false for NaN.
func (a Vec2) Equal(b Vec2) bool { return a.X == b.X && a.Y == b.Y }

// almostEqualsF32 is Precision.AlmostEquals(float, float) with FLOAT_EPSILON.
func almostEqualsF32(a, b float32) bool {
	return float32(math.Abs(float64(a-b))) <= 1e-3
}

// almostEqualsF64 is Precision.AlmostEquals(double, double) with DOUBLE_EPSILON.
func almostEqualsF64(a, b float64) bool {
	return math.Abs(a-b) <= 1e-7
}

// saturatingInt is a C# (int) cast of a double under .NET 9+: truncation,
// saturating at the int32 range, NaN to 0.
func saturatingInt(v float64) int {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	default:
		return int(v)
	}
}
