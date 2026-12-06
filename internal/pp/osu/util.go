package osu

import (
	"math"
	"math/bits"
)

// satInt is a C# (int) cast of a double under .NET 9+: truncation,
// saturating at the int32 range, NaN to 0.
func satInt(v float64) int {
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

// clampF64 mirrors Math.Clamp(double, double, double), which passes NaN through.
func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// degToRad is double.DegreesToRadians, evaluated at run time so that Go's
// exact constant arithmetic doesn't skip the rounding C# performs.
func degToRad(deg float64) float64 { return (deg * math.Pi) / 180 }

// dotnetLerp is double.Lerp: value1 * (1 - amount) + value2 * amount.
func dotnetLerp(value1, value2, amount float64) float64 {
	return float64(value1*(1.0-amount)) + float64(value2*amount)
}

// introSort is .NET's ArraySortHelper<T>.IntrospectiveSort with a Comparison
// delegate (List<T>.Sort). It is unstable; equal keys end up exactly where .NET puts them.
func introSort[T any](keys []T, cmp func(a, b T) int) {
	if len(keys) > 1 {
		introSortRec(keys, 2*(bits.Len(uint(len(keys)))-1+1), cmp)
	}
}

func introSortRec[T any](keys []T, depthLimit int, cmp func(a, b T) int) {
	const introsortSizeThreshold = 16
	partitionSize := len(keys)
	for partitionSize > 1 {
		if partitionSize <= introsortSizeThreshold {
			switch partitionSize {
			case 2:
				swapIfGreater(keys, cmp, 0, 1)
			case 3:
				swapIfGreater(keys, cmp, 0, 1)
				swapIfGreater(keys, cmp, 0, 2)
				swapIfGreater(keys, cmp, 1, 2)
			default:
				insertionSort(keys[:partitionSize], cmp)
			}
			return
		}
		if depthLimit == 0 {
			heapSort(keys[:partitionSize], cmp)
			return
		}
		depthLimit--
		p := pickPivotAndPartition(keys[:partitionSize], cmp)
		introSortRec(keys[p+1:partitionSize], depthLimit, cmp)
		partitionSize = p
	}
}

func swapIfGreater[T any](keys []T, cmp func(a, b T) int, i, j int) {
	if cmp(keys[i], keys[j]) > 0 {
		keys[i], keys[j] = keys[j], keys[i]
	}
}

func pickPivotAndPartition[T any](keys []T, cmp func(a, b T) int) int {
	hi := len(keys) - 1
	middle := hi >> 1
	swapIfGreater(keys, cmp, 0, middle)
	swapIfGreater(keys, cmp, 0, hi)
	swapIfGreater(keys, cmp, middle, hi)

	pivot := keys[middle]
	keys[middle], keys[hi-1] = keys[hi-1], keys[middle]
	left, right := 0, hi-1
	for left < right {
		for left++; cmp(keys[left], pivot) < 0; left++ {
		}
		for right--; cmp(pivot, keys[right]) < 0; right-- {
		}
		if left >= right {
			break
		}
		keys[left], keys[right] = keys[right], keys[left]
	}
	if left != hi-1 {
		keys[left], keys[hi-1] = keys[hi-1], keys[left]
	}
	return left
}

func heapSort[T any](keys []T, cmp func(a, b T) int) {
	n := len(keys)
	for i := n >> 1; i >= 1; i-- {
		downHeap(keys, i, n, cmp)
	}
	for i := n; i > 1; i-- {
		keys[0], keys[i-1] = keys[i-1], keys[0]
		downHeap(keys, 1, i-1, cmp)
	}
}

func downHeap[T any](keys []T, i, n int, cmp func(a, b T) int) {
	d := keys[i-1]
	for i <= n>>1 {
		child := 2 * i
		if child < n && cmp(keys[child-1], keys[child]) < 0 {
			child++
		}
		if !(cmp(d, keys[child-1]) < 0) {
			break
		}
		keys[i-1] = keys[child-1]
		i = child
	}
	keys[i-1] = d
}

func insertionSort[T any](keys []T, cmp func(a, b T) int) {
	for i := 0; i < len(keys)-1; i++ {
		t := keys[i+1]
		j := i
		for j >= 0 && cmp(t, keys[j]) < 0 {
			keys[j+1] = keys[j]
			j--
		}
		keys[j+1] = t
	}
}
