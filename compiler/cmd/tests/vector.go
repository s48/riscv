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

// The sum of the elements of 'x'.  The last load may not fill the vector, and
// the totals in the other lanes have to be kept.
func sumSlice(x []int32) int32 {
	length := primitives.VectorLength(8)
	totals := primitives.VectorSplat(0, length)
	for start := 0; start < len(x); {
		length = primitives.VectorLength(len(x) - start)
		totals = primitives.VectorAccumulate(totals,
			primitives.VectorLoad(x[start:], length), length)
		start += length
	}
	length = primitives.VectorLength(8)
	return primitives.VectorSum(totals, length)
}

// The sum of the elements of both 'x' and 'y', and of 'start' for each lane.
// The totals between the two calls to VectorAccumulate are in a variable of
// their own.
func sumSlices(x []int32, y []int32, start int32) int32 {
	length := primitives.VectorLength(8)
	totals := primitives.VectorSplat(start, length)
	for start := 0; start < len(x); {
		length = primitives.VectorLength(len(x) - start)
		xs := primitives.VectorLoad(x[start:], length)
		ys := primitives.VectorLoad(y[start:], length)
		totals = primitives.VectorAccumulate(totals, xs, length)
		totals = primitives.VectorAccumulate(totals, ys, length)
		start += length
	}
	length = primitives.VectorLength(8)
	return primitives.VectorSum(totals, length)
}

// Prints the number of sums of slices of every length up to 'n' that are wrong.
// n = 40 -> 0, 0
func vectorSum(n int) int {
	x := make([]int32, n)
	y := make([]int32, n)
	for i := range n {
		x[i] = int32(i*i*0x12345678 + 3)
		y[i] = int32(i*0x7654321 - 5)
	}
	wrong := 0
	wrongBoth := 0
	xSum := int32(0)
	ySum := int32(0)
	for count := range n + 1 {
		if sumSlice(x[:count]) != xSum {
			wrong += 1
		}
		if sumSlices(x[:count], y, int32(count)) != xSum+ySum+int32(8*count) {
			wrongBoth += 1
		}
		if count < n {
			xSum += x[count]
			ySum += y[count]
		}
	}
	print(wrong)
	print(wrongBoth)
	return 0
}

// Passes 'a', 'b' and 'c' around a loop, each time moving each one to the next
// and adding to one of them, and then stores them in 'z'.
func rotateVectors(z []int32, count int) {
	length := primitives.VectorLength(8)
	a := primitives.VectorLoad(z, length)
	b := primitives.VectorLoad(z[8:], length)
	c := primitives.VectorLoad(z[16:], length)
	for i := range count {
		if i&3 == 1 {
			a, b = b, a
		} else {
			a, b, c = b, c, a
		}
	}
	length = primitives.VectorLength(8)
	primitives.VectorStore(z, a, length)
	primitives.VectorStore(z[8:], b, length)
	primitives.VectorStore(z[16:], c, length)
}

// VectorAccumulate must not change inputs that are used again.
func accumulateKept(z []int32, count int) {
	length := primitives.VectorLength(8)
	x := primitives.VectorLoad(z, length)
	y := primitives.VectorLoad(z[8:], length)
	length = primitives.VectorLength(count)
	first := primitives.VectorAccumulate(x, y, length)
	second := primitives.VectorAccumulate(y, x, length)
	double := primitives.VectorAccumulate(x, x, length)
	last := primitives.VectorAccumulate(first, second, length)
	// Here it is only the second input that isn't used again.
	loaded := primitives.VectorAccumulate(x,
		primitives.VectorLoad(z[16:], length), length)
	length = primitives.VectorLength(8)
	primitives.VectorStore(z, first, length)
	primitives.VectorStore(z[8:], second, length)
	primitives.VectorStore(z[16:], double, length)
	primitives.VectorStore(z[24:], last, length)
	primitives.VectorStore(z[32:], x, length)
	primitives.VectorStore(z[40:], y, length)
	primitives.VectorStore(z[48:], loaded, length)
}

// Keeps three vectors of totals, adding to each of them twice each time around
// the loop.
func manyTotals(z []int32, count int) {
	length := primitives.VectorLength(8)
	a := primitives.VectorSplat(1, length)
	b := primitives.VectorSplat(2, length)
	c := primitives.VectorSplat(3, length)
	for start := 0; start < count; {
		length = primitives.VectorLength(count - start)
		x := primitives.VectorLoad(z[start:], length)
		y := primitives.VectorLoad(z[start+8:], length)
		c = primitives.VectorAccumulate(c, x, length)
		b = primitives.VectorAccumulate(b, y, length)
		a = primitives.VectorAccumulate(a, c, length)
		c = primitives.VectorAccumulate(c, b, length)
		b = primitives.VectorAccumulate(b, x, length)
		a = primitives.VectorAccumulate(a, y, length)
		start += length
	}
	length = primitives.VectorLength(8)
	primitives.VectorStore(z, a, length)
	primitives.VectorStore(z[8:], b, length)
	primitives.VectorStore(z[16:], c, length)
}

// Literals from -16 to 15 fit in the instruction.
func splats(z []int32, value int32) {
	length := primitives.VectorLength(8)
	primitives.VectorStore(z, primitives.VectorSplat(value, length), length)
	primitives.VectorStore(z[8:], primitives.VectorSplat(-16, length), length)
	primitives.VectorStore(z[16:], primitives.VectorSplat(15, length), length)
	primitives.VectorStore(z[24:], primitives.VectorSplat(-17, length), length)
	primitives.VectorStore(z[32:], primitives.VectorSplat(16, length), length)
	primitives.VectorStore(z[40:], primitives.VectorSplat(0x7654321, length), length)
}

func vectorMix(sum int, z []int32) int {
	for _, value := range z {
		sum = sum*31 + int(value)
	}
	return sum
}

// Vectors in variables that are passed to jumps.
func vectorVariables(n int) int {
	z := make([]int32, 56)
	sum := 0
	for count := range n + 1 {
		for i := range z {
			z[i] = int32((i + count) * 0x1234567)
		}
		rotateVectors(z, count)
		sum = vectorMix(sum, z)
		accumulateKept(z, count)
		sum = vectorMix(sum, z)
		manyTotals(z, 3*count)
		sum = vectorMix(sum, z)
		splats(z, int32(count*-0x7654321))
		sum = vectorMix(sum, z)
	}
	print(sum)
	return 0
}

// Uses lengths in an order other than the one they are computed in.
func mixedLengths(z []int32, n int) {
	first := primitives.VectorLength(n)
	second := primitives.VectorLength(n + 2)
	x := primitives.VectorLoad(z, 8)
	y := primitives.VectorLoad(z[8:], 8)
	primitives.VectorStore(z[16:], primitives.VectorAdd(x, y, first), first)
	primitives.VectorStore(z[24:], primitives.VectorAdd(x, y, second), second)
	primitives.VectorStore(z[32:], x, first)
	primitives.VectorStore(z[40:], y, 3)
	primitives.VectorStore(z[48:], y, 0)
}

// The length is set before the conditional, in only one of its arms, in both of
// them, and not in either, with a use after it each time.
func lengthsInArms(z []int32, n int) {
	length := primitives.VectorLength(n & 7)
	x := primitives.VectorLoad(z, 8)
	y := primitives.VectorLoad(z[8:], length)
	if n&1 == 0 {
		x = primitives.VectorAccumulate(x, y, length)
	}
	primitives.VectorStore(z[16:], x, length)
	if n&2 == 0 {
		primitives.VectorStore(z[24:], x, 8)
	}
	primitives.VectorStore(z[32:], x, length)
	if n&4 == 0 {
		primitives.VectorStore(z[40:], x, 2)
	} else {
		primitives.VectorStore(z[40:], x, 5)
	}
	primitives.VectorStore(z[48:], x, length)
}

// Only the second of the three calls that use 'length' needs the other lanes to
// be kept, and only in one of the arms.
func lanesKeptInArm(z []int32, n int) {
	totals := primitives.VectorLoad(z, 8)
	length := primitives.VectorLength(n & 7)
	x := primitives.VectorLoad(z[8:], length)
	if n&1 == 0 {
		primitives.VectorStore(z[16:], x, length)
	} else {
		totals = primitives.VectorAccumulate(totals, x, length)
		primitives.VectorStore(z[24:], x, length)
	}
	primitives.VectorStore(z[32:], totals, 8)
}

// The calls to changeLength change vl.
func lengthsAcrossCalls(z []int32, n int) {
	length := primitives.VectorLength(n & 7)
	primitives.VectorStore(z, primitives.VectorLoad(z[8:], length), length)
	changeLength(z, n&3)
	primitives.VectorStore(z[16:], primitives.VectorLoad(z[24:], length), length)
	changeLength(z, n&3)
	primitives.VectorStore(z[32:], primitives.VectorSplat(int32(n), 6), 6)
	changeLength(z, n&3)
	primitives.VectorStore(z[40:], primitives.VectorSplat(int32(n), 6), 6)
}

// This is recursive so that it isn't inlined.
func changeLength(z []int32, count int) {
	primitives.VectorStore(z[48:], primitives.VectorSplat(7, count), count)
	if 0 < count {
		changeLength(z, count-1)
	}
}

// Vectors whose lengths are not from the last call to VectorLength.
func vectorLengths(n int) int {
	z := make([]int32, 56)
	sum := 0
	for count := range n {
		for i := range z {
			z[i] = int32((i + count) * 0x1234567)
		}
		mixedLengths(z, count)
		sum = vectorMix(sum, z)
		lengthsInArms(z, count)
		sum = vectorMix(sum, z)
		lanesKeptInArm(z, count)
		sum = vectorMix(sum, z)
		lengthsAcrossCalls(z, count)
		sum = vectorMix(sum, z)
	}
	print(sum)
	return 0
}

// 'x' has the first vector register and isn't used after it is stored, so that
// register is free when 'y' is added to.  The sum should be in the same register
// as 'y' all the same, as otherwise 'y' has to be copied.  The test checks the
// number of instructions.
func vectorSameRegister(n int) int {
	z := make([]int32, 24)
	for i := range z {
		z[i] = int32(i * n)
	}
	length := primitives.VectorLength(8)
	x := primitives.VectorLoad(z, length)
	y := primitives.VectorLoad(z[8:], length)
	w := primitives.VectorLoad(z[16:], length)
	primitives.VectorStore(z[16:], x, length)
	primitives.VectorStore(z, primitives.VectorAccumulate(y, w, length), length)
	print(vectorMix(0, z))
	return 0
}

// Multiplications whose products are added to totals, which one instruction can
// do, and some that are almost that.
func multiplyVectors(z []int32, count int) {
	length := primitives.VectorLength(count)
	x := primitives.VectorLoad(z, 8)
	y := primitives.VectorLoad(z[8:], 8)
	totals := primitives.VectorLoad(z[16:], 8)
	first := primitives.VectorAccumulate(totals,
		primitives.VectorMultiply(x, y, length), length)
	// The product is used twice.
	product := primitives.VectorMultiply(x, x, length)
	second := primitives.VectorAccumulate(totals, product, length)
	// The lengths are different.
	third := primitives.VectorAccumulate(totals,
		primitives.VectorMultiply(y, y, 8), length)
	// The totals are used again but what is multiplied isn't.
	sixth := primitives.VectorAccumulate(totals, primitives.VectorMultiply(
		primitives.VectorLoad(z[24:], 8), primitives.VectorLoad(z[32:], 8), 8), 8)
	// The product is what is added to.
	fourth := primitives.VectorAccumulate(
		primitives.VectorMultiply(x, y, 8), y, length)
	// The product is added in a loop.
	repeated := primitives.VectorMultiply(y, totals, length)
	fifth := totals
	for range count & 3 {
		fifth = primitives.VectorAccumulate(fifth, repeated, length)
	}
	primitives.VectorStore(z, first, 8)
	primitives.VectorStore(z[8:], second, 8)
	primitives.VectorStore(z[16:], third, 8)
	primitives.VectorStore(z[24:], fourth, 8)
	primitives.VectorStore(z[32:], fifth, 8)
	primitives.VectorStore(z[40:], product, length)
	primitives.VectorStore(z[48:], sixth, 8)
}

func vectorMultiply(n int) int {
	z := make([]int32, 56)
	sum := 0
	for count := range n {
		for i := range z {
			z[i] = int32((i + count) * 0x1234567)
		}
		multiplyVectors(z, count)
		sum = vectorMix(sum, z)
	}
	print(sum)
	return 0
}

// The same loop as in the fully connected and convolution kernels.
func dotInt8s(x []int8, y []int8, xOffset int32, yOffset int32) int32 {
	totals := primitives.VectorSplat(0, 8)
	for i := 0; i < len(x); {
		length := primitives.VectorLength(len(x) - i)
		xs := primitives.VectorExtend(
			primitives.VectorLoadInt8(x[i:], length), length)
		ys := primitives.VectorExtend(
			primitives.VectorLoadInt8(y[i:], length), length)
		xs = primitives.VectorAdd(xs, primitives.VectorSplat(xOffset, 8), length)
		ys = primitives.VectorAdd(ys, primitives.VectorSplat(yOffset, 8), length)
		totals = primitives.VectorAccumulate(totals,
			primitives.VectorMultiply(xs, ys, length), length)
		i += length
	}
	return primitives.VectorSum(totals, 8)
}

// Vectors of int8s that are loop variables, and that are still needed after they
// have been extended.
func rotateInt8s(z []int32, x []int8, count int) {
	a := primitives.VectorLoadInt8(x, 8)
	b := primitives.VectorLoadInt8(x[3:], 8)
	c := primitives.VectorLoadInt8(x[9:], 5)
	totals := primitives.VectorSplat(0, 8)
	for range count {
		totals = primitives.VectorAdd(totals, primitives.VectorExtend(a, 8), 8)
		a, b, c = b, c, a
	}
	primitives.VectorStore(z, totals, 8)
	primitives.VectorStore(z[8:], primitives.VectorExtend(a, 5), 5)
	primitives.VectorStore(z[16:], primitives.VectorExtend(b, 5), 5)
}

func vectorInt8(n int) int {
	x := make([]int8, n+16)
	y := make([]int8, n+16)
	for i := range x {
		x[i] = int8(i*i*37 - 128)
		y[i] = int8(127 - i*91)
	}
	z := make([]int32, 24)
	sum := 0
	for count := range n + 1 {
		// The addresses are not multiples of four.
		sum = sum*31 + int(dotInt8s(x[:count], y[1:], 128, int32(count)))
		sum = sum*31 + int(dotInt8s(x[3:3+count], x[2:], int32(-count), 7))
		rotateInt8s(z, x[count:], count%5)
		sum = vectorMix(sum, z)
	}
	print(sum)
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

// 'xs' is passed to a procedure, one that is recursive so that it isn't inlined.
func vectorAsArgument(n int) int {
	length := primitives.VectorLength(8)
	storeVector(make([]int32, 8), primitives.VectorSplat(1, length), n)
	return 0
}

func storeVector(z []int32, xs primitives.Int32VectorT, count int) {
	length := primitives.VectorLength(8)
	primitives.VectorStore(z, xs, length)
	if 0 < count {
		storeVector(z, xs, count-1)
	}
}

func vectorTooLong(n int) int {
	primitives.VectorStore(make([]int32, 9), primitives.VectorSplat(1, 9), 9)
	return 0
}
