package strain

import "math"

// Ports of osu.Game.Rulesets.Difficulty.Utils.DiffUtils.
//
// Go may fuse a*b+c into a single FMA on arm64 while .NET never does, so every
// product that feeds an addition is wrapped in float64() to force the
// intermediate rounding .NET performs.

// Sqrt2 is DiffUtils.SQRT2.
const Sqrt2 = 1.4142135623730950

// BPMToMilliseconds converts a BPM into the interval between 1/delimiter notes.
// osu! code calls it with delimiter 4 unless stated otherwise.
func BPMToMilliseconds(bpm float64, delimiter int) float64 {
	return 60000.0 / float64(delimiter) / bpm
}

// MillisecondsToBPM is the inverse of BPMToMilliseconds.
func MillisecondsToBPM(ms float64, delimiter int) float64 {
	return 60000.0 / (ms * float64(delimiter))
}

// Logistic is maxValue / (1 + e^(multiplier*(midpointOffset-x))).
func Logistic(x, midpointOffset, multiplier, maxValue float64) float64 {
	return maxValue / (1 + Exp(multiplier*(midpointOffset-x)))
}

// LogisticExp is the DiffUtils.Logistic(exponent, maxValue) overload: maxValue / (1 + e^exponent).
func LogisticExp(exponent, maxValue float64) float64 {
	return maxValue / (1 + Exp(exponent))
}

// Norm is the p-norm of values.
func Norm(p float64, values ...float64) float64 {
	sum := 0.0
	for _, x := range values {
		sum += Pow(x, p)
	}
	return Pow(sum, 1.0/p)
}

// BellCurve is multiplier * e^(e * -((x-mean)^2 / width^2)).
// The C# source squares via Pow(double, int), i.e. plain multiplication.
func BellCurve(x, mean, width, multiplier float64) float64 {
	d := x - mean
	return multiplier * Exp(math.E*-((d*d)/(width*width)))
}

// SmoothstepBellCurve returns 1 at x == mean, falling smoothly to 0 at mean±width.
func SmoothstepBellCurve(x, mean, width float64) float64 {
	x -= mean
	if x > 0 {
		x = width - x
	} else {
		x = width + x
	}
	return Smoothstep(x, 0, width)
}

// SmoothstepBellCurveUnit is the parameterless overload: a bell over [0, 1] peaking at 0.5.
func SmoothstepBellCurveUnit(x float64) float64 {
	x = 0.5 - math.Abs(x-0.5)
	x = clamp(x*2.0, 0.0, 1.0)
	return x * x * (3.0 - float64(2.0*x))
}

// Smoothstep is 0 at start, 1 at end, cubic Hermite in between.
func Smoothstep(x, start, end float64) float64 {
	x = clamp((x-start)/(end-start), 0.0, 1.0)
	return x * x * (3.0 - float64(2.0*x))
}

// Smootherstep is Ken Perlin's quintic variant of Smoothstep.
func Smootherstep(x, start, end float64) float64 {
	x = clamp((x-start)/(end-start), 0.0, 1.0)
	return x * x * x * (float64(x*float64(float64(6.0*x)-15.0)) + 10.0)
}

// ReverseLerp maps x to [0, 1] relative to [start, end], clamped.
func ReverseLerp(x, start, end float64) float64 {
	return clamp((x-start)/(end-start), 0.0, 1.0)
}

// Erf is the Abramowitz–Stegun 7.1.26 approximation used by osu!, not the exact error function.
func Erf(x float64) float64 {
	switch {
	case x == 0:
		return 0
	case math.IsInf(x, 1):
		return 1
	case math.IsInf(x, -1):
		return -1
	case math.IsNaN(x):
		return math.NaN()
	}

	t := 1.0 / (1.0 + float64(0.3275911*math.Abs(x)))
	tau := t * (0.254829592 +
		float64(t*(-0.284496736+
			float64(t*(1.421413741+
				float64(t*(-1.453152027+
					float64(t*1.061405429))))))))

	erf := 1.0 - float64(tau*Exp(-x*x))
	if x >= 0 {
		return erf
	}
	return -erf
}

// Erfc is 1 - Erf(x).
func Erfc(x float64) float64 { return 1 - Erf(x) }

// ErfInv is osu!'s approximate inverse of Erf (Winitzki's approximation with a tail correction).
func ErfInv(x float64) float64 {
	switch {
	case x <= -1:
		return math.Inf(-1)
	case x >= 1:
		return math.Inf(1)
	case x == 0:
		return 0
	}

	// a is a variable, not a constant: Go folds constant expressions exactly,
	// while C# rounds Math.PI * a to double before dividing.
	a := 0.147
	sgn := signum(x)
	x = math.Abs(x)

	ln := Log(1 - float64(x*x))
	t1 := 2/(math.Pi*a) + ln/2
	t2 := ln / a
	baseApprox := math.Sqrt(float64(t1*t1)-t2) - t1

	c := 0.0
	if x >= 0.85 {
		c = Pow((x-0.85)/0.293, 8)
	}
	return sgn * (math.Sqrt(baseApprox) + c)
}

// ErfcInv is ErfInv(1 - x).
func ErfcInv(x float64) float64 { return ErfInv(1 - x) }

// PowInt is DiffUtils.Pow(double, int). Small exponents are expanded into
// multiplications, which round differently from Pow; use it wherever the
// C# source passes an int literal or int variable.
func PowInt(x float64, exponent int) float64 {
	switch exponent {
	case 0:
		return 1
	case 1:
		return x
	case 2:
		return x * x
	case 3:
		return x * x * x
	case 4:
		return x * x * x * x
	case 5:
		return x * x * x * x * x
	default:
		return Pow(x, float64(exponent))
	}
}

// Lerp is osu.Framework's Interpolation.Lerp(double, double, double).
func Lerp(start, final, amount float64) float64 {
	return start + float64((final-start)*amount)
}

// clamp mirrors Math.Clamp(double, double, double), which returns NaN for NaN input.
func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func signum(v float64) float64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}
