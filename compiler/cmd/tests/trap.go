// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Tests of the run-time checks.  Each ends by trapping, after printing
// whatever comes before the failing operation.  Their entries are in
// compile.go's trapTests table.

// x = 7, y = 0 -> 3, then a trap
func divZero(x int, y int) int {
	print(x / 2)
	print(x / y)
	return 0
}

// x = 7, y = 0 -> 1, then a trap
func remZero(x int, y int) int {
	print(x % 2)
	print(x % y)
	return 0
}

// n = 4 -> 1, then a trap
func indexTooBig(n int) int {
	var a [4]int
	a[n-1] = 1
	print(a[n-1])
	a[n] = 2
	print(a[n])
	return 0
}

// n = -1 -> 1, then a trap
func indexNegative(n int) int {
	var a [4]int
	a[n+1] = 1
	print(a[n+1])
	a[n] = 2
	print(a[n])
	return 0
}

// The heap is 64KB, and each array is 40,000 bytes, so the second
// doesn't fit.
// n = 1 -> 1, then a trap
func heapOverflow(n int) int {
	var a [5000]int
	a[n] = 1
	print(a[n])
	var b [5000]int
	b[n] = 2
	print(b[n])
	return 0
}
