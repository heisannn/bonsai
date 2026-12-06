package strain

import "math"

// Exp, Log, Log10 and Pow reproduce glibc 2.39's generic (non-FMA) x86-64
// libm bit for bit. .NET's Math.Exp/Log/Log10/Pow call the C library, and the
// official numbers come from linux/amd64, so these must be used wherever the
// C# source calls Math.Exp, Math.Log, Math.Log10, Math.Pow or DiffUtils.Pow.
// Go's math package rounds differently in roughly a third of cases.
//
// Exp, Log and Pow are ARM optimized-routines (MIT OR Apache-2.0 WITH
// LLVM-exception) as shipped in glibc; Log10 is glibc's fdlibm-derived e_log10.c.
// Every product is wrapped in float64() so Go cannot fuse it into an FMA.

const expTableBits = 7

var (
	expInvLn2N   = math.Float64frombits(expInvLn2NBits)
	expNegLn2hiN = math.Float64frombits(expNegLn2hiNBits)
	expNegLn2loN = math.Float64frombits(expNegLn2loNBits)
	expShift     = math.Float64frombits(expShiftBits)
	ln2hi        = math.Float64frombits(ln2hiBits)
	ln2lo        = math.Float64frombits(ln2loBits)

	expC2, expC3, expC4, expC5 = f64(expPoly[0]), f64(expPoly[1]), f64(expPoly[2]), f64(expPoly[3])
)

func f64(b uint64) float64 { return math.Float64frombits(b) }

func top12(x float64) uint32 { return uint32(math.Float64bits(x) >> 52) }

var (
	top12Tiny = top12(0x1p-54)
	top12Big  = top12(512.0)
	top12Huge = top12(1024.0)
	top12Inf  = top12(math.Inf(1))
)

// mathOflow and mathUflow are __math_oflow/__math_uflow: ±Inf and ±0.
func mathOflow(sign uint32) float64 {
	if sign != 0 {
		return math.Inf(-1)
	}
	return math.Inf(1)
}

func mathUflow(sign uint32) float64 {
	if sign != 0 {
		return math.Copysign(0, -1)
	}
	return 0
}

// Exp is glibc's exp.
func Exp(x float64) float64 {
	abstop := top12(x) & 0x7ff
	if abstop-top12Tiny >= top12Big-top12Tiny {
		if abstop-top12Tiny >= 0x80000000 {
			return 1.0 + x
		}
		if abstop >= top12Huge {
			if math.Float64bits(x) == math.Float64bits(math.Inf(-1)) {
				return 0
			}
			if abstop >= top12Inf {
				return 1.0 + x
			}
			if math.Float64bits(x)>>63 != 0 {
				return mathUflow(0)
			}
			return mathOflow(0)
		}
		abstop = 0
	}

	z := float64(expInvLn2N * x)
	kd := z + expShift
	ki := math.Float64bits(kd)
	kd -= expShift
	r := x + float64(kd*expNegLn2hiN) + float64(kd*expNegLn2loN)
	idx := 2 * (ki % (1 << expTableBits))
	top := ki << (52 - expTableBits)
	tail := f64(expTab[idx])
	sbits := expTab[idx+1] + top
	r2 := float64(r * r)
	tmp := tail + r + float64(r2*(expC2+float64(r*expC3))) + float64(float64(r2*r2)*(expC4+float64(r*expC5)))
	if abstop == 0 {
		return expSpecialCase(tmp, sbits, ki)
	}
	scale := f64(sbits)
	return scale + float64(scale*tmp)
}

func expSpecialCase(tmp float64, sbits, ki uint64) float64 {
	if ki&0x80000000 == 0 {
		sbits -= 1009 << 52
		scale := f64(sbits)
		return float64(0x1p1009 * (scale + float64(scale*tmp)))
	}
	sbits += 1022 << 52
	scale := f64(sbits)
	y := scale + float64(scale*tmp)
	if y < 1.0 {
		lo := scale - y + float64(scale*tmp)
		hi := 1.0 + y
		lo = 1.0 - hi + y + lo
		y = (hi + lo) - 1.0
		if y == 0 {
			y = 0
		}
	}
	return float64(0x1p-1022 * y)
}

const logTableBits = 7

var (
	logA  [5]float64
	logB  [11]float64
	powLA [7]float64
)

func init() {
	for i, b := range logPoly {
		logA[i] = f64(b)
	}
	for i, b := range logPoly1 {
		logB[i] = f64(b)
	}
	for i, b := range powLogPoly {
		powLA[i] = f64(b)
	}
}

// Log is glibc's log.
func Log(x float64) float64 {
	ix := math.Float64bits(x)
	top := uint32(ix >> 48)

	const lo1 = 0x3fee000000000000
	const hi1 = 0x3ff1090000000000
	if ix-lo1 < hi1-lo1 {
		if ix == 0x3ff0000000000000 {
			return 0
		}
		B := &logB
		r := x - 1.0
		r2 := float64(r * r)
		r3 := float64(r * r2)
		y := float64(r3 * (B[1] + float64(r*B[2]) + float64(r2*B[3]) +
			float64(r3*(B[4]+float64(r*B[5])+float64(r2*B[6])+
				float64(r3*(B[7]+float64(r*B[8])+float64(r2*B[9])+float64(r3*B[10])))))))
		w := float64(r * 0x1p27)
		rhi := r + w - w
		rlo := r - rhi
		w = float64(float64(rhi*rhi) * B[0])
		hi := r + w
		lo := r - hi + w
		lo += float64(float64(B[0]*rlo) * (rhi + r))
		y += lo
		y += hi
		return y
	}
	if top-0x0010 >= 0x7ff0-0x0010 {
		if ix*2 == 0 {
			return math.Inf(-1)
		}
		if ix == math.Float64bits(math.Inf(1)) {
			return x
		}
		if top&0x8000 != 0 || top&0x7ff0 == 0x7ff0 {
			return math.NaN()
		}
		ix = math.Float64bits(float64(x * 0x1p52))
		ix -= 52 << 52
	}

	const off = 0x3fe6000000000000
	tmp := ix - off
	i := (tmp >> (52 - logTableBits)) % (1 << logTableBits)
	k := int64(tmp) >> 52
	iz := ix - (tmp & (0xfff << 52))
	invc := f64(logTab[2*i])
	logc := f64(logTab[2*i+1])
	z := f64(iz)

	r := float64((z - f64(logTab2[2*i]) - f64(logTab2[2*i+1])) * invc)
	kd := float64(k)

	w := float64(kd*ln2hi) + logc
	hi := w + r
	lo := w - hi + r + float64(kd*ln2lo)

	A := &logA
	r2 := float64(r * r)
	return lo + float64(r2*A[0]) + float64(float64(r*r2)*(A[1]+float64(r*A[2])+float64(r2*(A[3]+float64(r*A[4]))))) + hi
}

// Log10 is glibc's log10 (dbl-64/e_log10.c).
func Log10(x float64) float64 {
	const (
		two54    = 0x1p54
		ivln10   = 0x3FDBCB7B1526E50E
		log102hi = 0x3FD34413509F6000
		log102lo = 0x3D59FEF311F12B36
	)

	hx := int64(math.Float64bits(x))
	k := int32(0)
	if hx < 0x0010000000000000 {
		if hx&0x7fffffffffffffff == 0 {
			return math.Inf(-1)
		}
		if hx < 0 {
			return math.NaN()
		}
		k -= 54
		x = float64(x * two54)
		hx = int64(math.Float64bits(x))
	}
	if uint64(hx) >= 0x7ff0000000000000 {
		return x + x
	}
	k += int32(hx>>52) - 1023
	i := (uint64(int64(k)) & 0x8000000000000000) >> 63
	hx = (hx & 0x000fffffffffffff) | int64((0x3ff-i)<<52)
	y := float64(int64(k) + int64(i))
	x = math.Float64frombits(uint64(hx))
	z := float64(y*f64(log102lo)) + float64(f64(ivln10)*Log(x))
	return z + float64(y*f64(log102hi))
}

const (
	powLogTableBits = 7
	powSignBias     = 0x800 << expTableBits
)

// Pow is glibc's pow, and therefore also DiffUtils.Pow(double, double).
func Pow(x, y float64) float64 {
	var signBias uint32
	ix := math.Float64bits(x)
	iy := math.Float64bits(y)
	topx := top12(x)
	topy := top12(y)
	const inf = 0x7ff0000000000000
	const one = 0x3ff0000000000000

	if topx-0x001 >= 0x7ff-0x001 || (topy&0x7ff)-0x3be >= 0x43e-0x3be {
		if zeroInfNaN(iy) {
			if 2*iy == 0 {
				if isSignaling(ix) {
					return x + y
				}
				return 1.0
			}
			if ix == one {
				if isSignaling(iy) {
					return x + y
				}
				return 1.0
			}
			if 2*ix > 2*inf || 2*iy > 2*inf {
				return x + y
			}
			if 2*ix == 2*one {
				return 1.0
			}
			if (2*ix < 2*one) == (iy>>63 == 0) {
				return 0.0
			}
			return float64(y * y)
		}
		if zeroInfNaN(ix) {
			x2 := float64(x * x)
			if ix>>63 != 0 && checkInt(iy) == intOdd {
				x2 = -x2
				signBias = 1
			}
			if 2*ix == 0 && iy>>63 != 0 {
				if signBias != 0 {
					return math.Inf(-1)
				}
				return math.Inf(1)
			}
			if iy>>63 != 0 {
				return 1 / x2
			}
			return x2
		}
		if ix>>63 != 0 {
			yint := checkInt(iy)
			if yint == intNone {
				return math.NaN()
			}
			if yint == intOdd {
				signBias = powSignBias
			}
			ix &= 0x7fffffffffffffff
			topx &= 0x7ff
		}
		if (topy&0x7ff)-0x3be >= 0x43e-0x3be {
			if ix == one {
				return 1.0
			}
			if topy&0x7ff < 0x3be {
				if ix > one {
					return 1.0 + y
				}
				return 1.0 - y
			}
			if (ix > one) == (topy < 0x800) {
				return mathOflow(0)
			}
			return mathUflow(0)
		}
		if topx == 0 {
			ix = math.Float64bits(float64(x * 0x1p52))
			ix &= 0x7fffffffffffffff
			ix -= 52 << 52
		}
	}

	hi, lo := powLogInline(ix)
	yhi := f64(iy & (math.MaxUint64 << 27 & math.MaxUint64))
	ylo := y - yhi
	lhi := f64(math.Float64bits(hi) & (math.MaxUint64 << 27 & math.MaxUint64))
	llo := hi - lhi + lo
	ehi := float64(yhi * lhi)
	elo := float64(ylo*lhi) + float64(y*llo)
	return powExpInline(ehi, elo, signBias)
}

// powLogInline returns log(x) as hi + tail with ~15 extra bits.
func powLogInline(ix uint64) (y, tail float64) {
	const off = 0x3fe6955500000000
	tmp := ix - off
	i := (tmp >> (52 - powLogTableBits)) % (1 << powLogTableBits)
	k := int64(tmp) >> 52
	iz := ix - (tmp & (0xfff << 52))
	z := f64(iz)
	kd := float64(k)

	invc := f64(powLogTab[4*i])
	logc := f64(powLogTab[4*i+2])
	logctail := f64(powLogTab[4*i+3])

	zhi := f64((iz + (1 << 31)) & (math.MaxUint64 << 32 & math.MaxUint64))
	zlo := z - zhi
	rhi := float64(zhi*invc) - 1.0
	rlo := float64(zlo * invc)
	r := rhi + rlo

	t1 := float64(kd*ln2hi) + logc
	t2 := t1 + r
	lo1 := float64(kd*ln2lo) + logctail
	lo2 := t1 - t2 + r

	A := &powLA
	ar := float64(A[0] * r)
	ar2 := float64(r * ar)
	ar3 := float64(r * ar2)
	arhi := float64(A[0] * rhi)
	arhi2 := float64(rhi * arhi)
	hi := t2 + arhi2
	lo3 := float64(rlo * (ar + arhi))
	lo4 := t2 - hi + arhi2

	p := float64(ar3 * (A[1] + float64(r*A[2]) + float64(ar2*(A[3]+float64(r*A[4])+float64(ar2*(A[5]+float64(r*A[6])))))))
	lo := lo1 + lo2 + lo3 + lo4 + p
	y = hi + lo
	tail = hi - y + lo
	return y, tail
}

// powExpInline computes sign * exp(x + xtail).
func powExpInline(x, xtail float64, signBias uint32) float64 {
	abstop := top12(x) & 0x7ff
	if abstop-top12Tiny >= top12Big-top12Tiny {
		if abstop-top12Tiny >= 0x80000000 {
			one := 1.0 + x
			if signBias != 0 {
				return -one
			}
			return one
		}
		if abstop >= top12Huge {
			if math.Float64bits(x)>>63 != 0 {
				return mathUflow(signBias)
			}
			return mathOflow(signBias)
		}
		abstop = 0
	}

	z := float64(expInvLn2N * x)
	kd := z + expShift
	ki := math.Float64bits(kd)
	kd -= expShift
	r := x + float64(kd*expNegLn2hiN) + float64(kd*expNegLn2loN)
	r += xtail
	idx := 2 * (ki % (1 << expTableBits))
	top := (ki + uint64(signBias)) << (52 - expTableBits)
	tail := f64(expTab[idx])
	sbits := expTab[idx+1] + top
	r2 := float64(r * r)
	tmp := tail + r + float64(r2*(expC2+float64(r*expC3))) + float64(float64(r2*r2)*(expC4+float64(r*expC5)))
	if abstop == 0 {
		return powSpecialCase(tmp, sbits, ki)
	}
	scale := f64(sbits)
	return scale + float64(scale*tmp)
}

func powSpecialCase(tmp float64, sbits, ki uint64) float64 {
	if ki&0x80000000 == 0 {
		sbits -= 1009 << 52
		scale := f64(sbits)
		return float64(0x1p1009 * (scale + float64(scale*tmp)))
	}
	sbits += 1022 << 52
	scale := f64(sbits)
	y := scale + float64(scale*tmp)
	if math.Abs(y) < 1.0 {
		one := 1.0
		if y < 0.0 {
			one = -1.0
		}
		lo := scale - y + float64(scale*tmp)
		hi := one + y
		lo = one - hi + y + lo
		y = (hi + lo) - one
		if y == 0.0 {
			y = f64(sbits & 0x8000000000000000)
		}
	}
	return float64(0x1p-1022 * y)
}

// checkInt results: y is not an integer, an odd integer, or an even integer.
const (
	intNone = iota
	intOdd
	intEven
)

func checkInt(iy uint64) int {
	e := int(iy >> 52 & 0x7ff)
	if e < 0x3ff {
		return intNone
	}
	if e > 0x3ff+52 {
		return intEven
	}
	if iy&((1<<(0x3ff+52-e))-1) != 0 {
		return intNone
	}
	if iy&(1<<(0x3ff+52-e)) != 0 {
		return intOdd
	}
	return intEven
}

func zeroInfNaN(i uint64) bool {
	return 2*i-1 >= 2*0x7ff0000000000000-1
}

func isSignaling(ix uint64) bool {
	return 2*(ix^0x0008000000000000) > 2*0x7ff8000000000000
}
