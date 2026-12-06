package beatmap

// LegacyRandom ports osu.Game.Utils.LegacyRandom, the xorshift generator
// osu!stable seeds deterministically for catch and mania conversion.
type LegacyRandom struct {
	X, Y, Z, W uint32

	bitBuffer uint32
	bitIndex  int
}

const intToReal = 1.0 / (2147483647 + 1.0)

// NewLegacyRandom seeds the generator; the seed's bits become X as (uint)seed does.
func NewLegacyRandom(seed int32) *LegacyRandom {
	return &LegacyRandom{
		X:        uint32(seed),
		Y:        842502087,
		Z:        3579807591,
		W:        273326509,
		bitIndex: 32,
	}
}

// NextUInt returns the next raw 32-bit value.
func (r *LegacyRandom) NextUInt() uint32 {
	t := r.X ^ (r.X << 11)
	r.X, r.Y, r.Z = r.Y, r.Z, r.W
	r.W = r.W ^ (r.W >> 19) ^ t ^ (t >> 8)
	return r.W
}

// Next returns a value in [0, int.MaxValue].
func (r *LegacyRandom) Next() int32 { return int32(0x7FFFFFFF & r.NextUInt()) }

// NextDouble returns a value in [0, 1).
func (r *LegacyRandom) NextDouble() float64 { return intToReal * float64(r.Next()) }

// NextN returns a value in [0, upperBound): Next(int upperBound).
func (r *LegacyRandom) NextN(upperBound int32) int32 {
	return int32(saturatingInt(r.NextDouble() * float64(upperBound)))
}

// NextRange returns a value in [lowerBound, upperBound): Next(int, int).
func (r *LegacyRandom) NextRange(lowerBound, upperBound int32) int32 {
	return int32(saturatingInt(float64(lowerBound) + float64(r.NextDouble()*float64(upperBound-lowerBound))))
}

// NextRangeF is the Next(double, double) overload.
func (r *LegacyRandom) NextRangeF(lowerBound, upperBound float64) int32 {
	return int32(saturatingInt(lowerBound + float64(r.NextDouble()*(upperBound-lowerBound))))
}

// NextBool returns one bit at a time from a buffered NextUInt.
func (r *LegacyRandom) NextBool() bool {
	if r.bitIndex == 32 {
		r.bitBuffer = r.NextUInt()
		r.bitIndex = 1
		return r.bitBuffer&1 == 1
	}
	r.bitIndex++
	r.bitBuffer >>= 1
	return r.bitBuffer&1 == 1
}
