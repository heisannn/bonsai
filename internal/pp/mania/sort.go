package mania

// legacySort ports MathUtils/LegacySortHelper: .NET Framework's introspective
// quicksort, whose unstable ordering of equal keys osu!stable's difficulty
// calculation depends on.
func legacySort[T any](keys []T, compare func(a, b T) int) {
	if len(keys) == 0 {
		return
	}
	depthLimitedQuickSort(keys, 0, len(keys)-1, compare, 32)
}

func depthLimitedQuickSort[T any](keys []T, left, right int, compare func(a, b T) int, depthLimit int) {
	for {
		if depthLimit == 0 {
			heapsort(keys, left, right, compare)
			return
		}

		i, j := left, right

		middle := i + ((j - i) >> 1)
		swapIfGreater(keys, compare, i, middle)
		swapIfGreater(keys, compare, i, j)
		swapIfGreater(keys, compare, middle, j)

		x := keys[middle]

		for {
			for compare(keys[i], x) < 0 {
				i++
			}
			for compare(x, keys[j]) < 0 {
				j--
			}
			if i > j {
				break
			}
			if i < j {
				keys[i], keys[j] = keys[j], keys[i]
			}
			i++
			j--
			if i > j {
				break
			}
		}

		depthLimit--

		if j-left <= right-i {
			if left < j {
				depthLimitedQuickSort(keys, left, j, compare, depthLimit)
			}
			left = i
		} else {
			if i < right {
				depthLimitedQuickSort(keys, i, right, compare, depthLimit)
			}
			right = j
		}

		if left >= right {
			return
		}
	}
}

func heapsort[T any](keys []T, lo, hi int, compare func(a, b T) int) {
	n := hi - lo + 1
	for i := n / 2; i >= 1; i-- {
		downHeap(keys, i, n, lo, compare)
	}
	for i := n; i > 1; i-- {
		swap(keys, lo, lo+i-1)
		downHeap(keys, 1, i-1, lo, compare)
	}
}

func downHeap[T any](keys []T, i, n, lo int, compare func(a, b T) int) {
	d := keys[lo+i-1]
	for i <= n/2 {
		child := 2 * i
		if child < n && compare(keys[lo+child-1], keys[lo+child]) < 0 {
			child++
		}
		if !(compare(d, keys[lo+child-1]) < 0) {
			break
		}
		keys[lo+i-1] = keys[lo+child-1]
		i = child
	}
	keys[lo+i-1] = d
}

func swap[T any](a []T, i, j int) {
	if i != j {
		a[i], a[j] = a[j], a[i]
	}
}

func swapIfGreater[T any](keys []T, compare func(a, b T) int, a, b int) {
	if a != b && compare(keys[a], keys[b]) > 0 {
		keys[a], keys[b] = keys[b], keys[a]
	}
}
