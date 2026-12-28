// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"errors"

	"github.com/s48/riscv/compiler/runtime/primitives"
)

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

// x = 3, n = -1 -> 3, then a trap
func shiftNegative(x int, n int) int {
	print(x << (n + 1))
	print(x << n)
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

// The arrays that heapOverflow keeps, so that they are on the heap and
// not in its frame (see the escape analysis, in transform's
// backend/escape.go).
var heapOverflowKept [2]*[5000]int

// The heap is 64KB, and each array is 40,000 bytes, so the second
// doesn't fit.
// n = 1 -> 1, then a trap
func heapOverflow(n int) int {
	var a [5000]int
	heapOverflowKept[0] = &a
	a[n] = 1
	print(a[n])
	var b [5000]int
	heapOverflowKept[1] = &b
	b[n] = 2
	print(b[n])
	return 0
}

// n = 3 -> 1, then a trap
func sliceIndexTooBig(n int) int {
	s := make([]int, n)
	s[n-1] = 1
	print(s[n-1])
	print(s[n])
	return 0
}

// n = 3 -> 2, then a trap, as the capacity is 3
func sliceHighTooBig(n int) int {
	var a [4]int
	s := a[1:n]
	print(len(s))
	t := s[0 : n+1]
	print(len(t))
	return 0
}

// n = 2 -> 1, then a trap
func sliceLowAfterHigh(n int) int {
	s := make([]int, 4)
	print(len(s[n:3]))
	print(len(s[n+2 : 3]))
	return 0
}

// n = -1 -> 0, then a trap
func makeNegative(n int) int {
	s := make([]int, n+1)
	print(len(s))
	t := make([]int, n)
	print(len(t))
	return 0
}

// n = 3 -> 3, then a trap
func primitiveTrap(n int) int {
	print(n)
	if 0 < n {
		primitives.Trap()
	}
	print(n + 1)
	return 0
}

func panicIfPositive(n int) int {
	if n <= 0 {
		return n
	}
	panic("positive")
}

// panic traps, after its argument is evaluated.  A function may end in
// a panic instead of a return.
// n = 3 -> -3, 3, then a trap
func panicTrap(n int) int {
	print(panicIfPositive(-n))
	print(n)
	panic(errors.New("stop"))
}

func literalFour() int {
	return 4
}

// An index that is only seen to be out of range once literalFour is
// inlined, which must still trap.
// n = 3 -> 3, then a trap
func indexInlined(n int) int {
	var a [4]int
	a[3] = n
	print(a[literalFour()-1])
	print(a[literalFour()])
	return 0
}
