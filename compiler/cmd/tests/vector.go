// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"github.com/s48/riscv/compiler/runtime/primitives"
)

// Sets each element of 'z' to the sum of those in 'x' and 'y'.
func addSlices(z []int32, x []int32, y []int32) {
	for start := 0; start < len(z); {
		length := primitives.VectorLength(len(z) - start)
		xs := primitives.VectorLoad(x[start:], length)
		ys := primitives.VectorLoad(y[start:], length)
		primitives.VectorStore(z[start:],
			primitives.VectorAdd(xs, ys, length), length)
		start += length
	}
}

// Adds slices of every length up to 'n'.  Prints the number of sums that are
// wrong, the number of elements past the end of the result that are changed,
// and the first of all of the sums that is wrong, if there is one.
// n = 40 -> 0, 0, 0
func vectorAdd(n int) int {
	x := make([]int32, n)
	y := make([]int32, n)
	z := make([]int32, n+8)
	for i := range n {
		// These include sums that are negative and ones that wrap around.
		x[i] = int32(i * 0x12345678)
		y[i] = int32(i*i*0x7654321 - 5)
	}
	wrong := 0
	changed := 0
	first := int32(0)
	for count := range n + 1 {
		for i := range z {
			z[i] = 77
		}
		addSlices(z[:count], x, y)
		for i, sum := range z {
			if count <= i {
				if sum != 77 {
					changed += 1
				}
			} else if sum != x[i]+y[i] {
				if wrong == 0 {
					first = sum
				}
				wrong += 1
			}
		}
	}
	print(wrong)
	print(changed)
	print(int(first))
	return 0
}

// The rest are errors, as they need what the compiler can't do yet.

// 'xs' is in a register that the call to print changes.
func vectorAcrossCall(n int) int {
	x := make([]int32, 8)
	length := primitives.VectorLength(8)
	xs := primitives.VectorLoad(x, length)
	print(n)
	length = primitives.VectorLength(8)
	primitives.VectorStore(x, xs, length)
	return 0
}

// 'sum' is passed around the loop.
func vectorAsVariable(n int) int {
	x := make([]int32, 8)
	length := primitives.VectorLength(8)
	sum := primitives.VectorLoad(x, length)
	for i := range n {
		length = primitives.VectorLength(n - i)
		sum = primitives.VectorAdd(sum, sum, length)
	}
	length = primitives.VectorLength(8)
	primitives.VectorStore(x, sum, length)
	return 0
}

// VectorAdd uses the first length after the second has been set.
func vectorOldLength(n int) int {
	x := make([]int32, 8)
	length := primitives.VectorLength(n)
	xs := primitives.VectorLoad(x, length)
	other := primitives.VectorLength(n + 1)
	sum := primitives.VectorAdd(xs, xs, length)
	primitives.VectorStore(x, sum, other)
	return 0
}
