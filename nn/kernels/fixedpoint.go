/* Copyright 2026 The TensorFlow Authors. All Rights Reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
==============================================================================*/

// Translated into Go in 2026 from the parts of TensorFlow Lite Micro's
// tensorflow/lite/micro/kernels/internal/fixedpoint.h that Softmax uses,
// for int32 only, and GetReciprocal and CountLeadingZeros in
// kernels/internal/common.h.  The C++ has a FixedPoint class with the
// number of integer bits as a template parameter.  Here a fixed-point
// number is an int32, and the comments give its format: Qm.n has a sign
// bit, m integer bits and n fraction bits, with m+n = 31.

package kernels

// 1 in Q0.31, or as close to it as there is.
const oneQ0 = 1<<31 - 1

// Returns (a+b)/2, rounded to the nearest integer, with halves away from
// zero.
func roundingHalfSum(a int32, b int32) int32 {
	sum := int64(a) + int64(b)
	var sign int64 = -1
	if 0 <= sum {
		sign = 1
	}
	return int32((sum + sign) / 2)
}

// Returns a*b/2^31, rounded to the nearest integer, or the largest int32
// if both are the smallest one, whose product is too big.  This is the
// product of two fixed-point numbers: if 'a' has m integer bits and 'b'
// has n, the result has m+n.
func saturatingRoundingDoublingHighMul(a int32, b int32) int32 {
	if a == b && a == -1<<31 {
		return 1<<31 - 1
	}
	product := int64(a) * int64(b)
	var nudge int64 = 1 - 1<<30
	if 0 <= product {
		nudge = 1 << 30
	}
	return int32((product + nudge) / (1 << 31))
}

// Returns x/2^exponent, rounded to the nearest integer, with halves away
// from zero.  'exponent' is from 0 to 31.  For a fixed-point number this
// adds 'exponent' to its integer bits.
func roundingDivideByPOT(x int32, exponent int) int32 {
	mask := int32(int64(1)<<exponent - 1)
	remainder := x & mask
	threshold := mask >> 1
	if x < 0 {
		threshold++
	}
	result := x >> exponent
	if threshold < remainder {
		result++
	}
	return result
}

// Returns x*2^exponent, or the closest int32 to it.  'exponent' is from 0
// to 31.  For a fixed-point number this takes 'exponent' from its integer
// bits.
func saturatingMultiplyByPOT(x int32, exponent int) int32 {
	result := int64(x) << exponent
	result = max(result, -1<<31)
	result = min(result, 1<<31-1)
	return int32(result)
}

// Returns e^a, where 'a' is from -1/4 up to but not including 0.  Both
// are Q0.31.
func expOnIntervalBetweenNegativeOneQuarterAnd0Excl(a int32) int32 {
	const constantTerm = 1895147668 // e^(-1/8)
	const constant1Over3 = 715827883
	// A Taylor expansion around -1/8, in x = a + 1/8.
	x := a + 1<<28
	x2 := saturatingRoundingDoublingHighMul(x, x)
	x3 := saturatingRoundingDoublingHighMul(x2, x)
	x4 := saturatingRoundingDoublingHighMul(x2, x2)
	x4Over4 := roundingDivideByPOT(x4, 2)
	// x^4/24 + x^3/6 + x^2/2
	higherTerms := roundingDivideByPOT(
		saturatingRoundingDoublingHighMul(x4Over4+x3, constant1Over3)+x2, 1)
	return constantTerm +
		saturatingRoundingDoublingHighMul(constantTerm, x+higherTerms)
}

// Returns e^a in Q0.31, where 'a' is Q5.26 and not positive.
func expOnNegativeValues(a int32) int32 {
	if a == 0 {
		return oneQ0
	}
	const fractionalBits = 26
	const oneQuarter = 1 << (fractionalBits - 2)
	// a = aModQuarterMinusOneQuarter - remainder, where the first is from
	// -1/4 up to 0 and the second is a multiple of 1/4.
	aModQuarterMinusOneQuarter := (a & (oneQuarter - 1)) - oneQuarter
	remainder := aModQuarterMinusOneQuarter - a
	result := expOnIntervalBetweenNegativeOneQuarterAnd0Excl(
		saturatingMultiplyByPOT(aModQuarterMinusOneQuarter, 5))
	// Multiply by e^(-2^i) for each bit, with the value 2^i, that is set
	// in 'remainder'.
	if remainder&(1<<(fractionalBits-2)) != 0 {
		result = saturatingRoundingDoublingHighMul(result, 1672461947)
	}
	if remainder&(1<<(fractionalBits-1)) != 0 {
		result = saturatingRoundingDoublingHighMul(result, 1302514674)
	}
	if remainder&(1<<fractionalBits) != 0 {
		result = saturatingRoundingDoublingHighMul(result, 790015084)
	}
	if remainder&(1<<(fractionalBits+1)) != 0 {
		result = saturatingRoundingDoublingHighMul(result, 290630308)
	}
	if remainder&(1<<(fractionalBits+2)) != 0 {
		result = saturatingRoundingDoublingHighMul(result, 39332535)
	}
	if remainder&(1<<(fractionalBits+3)) != 0 {
		result = saturatingRoundingDoublingHighMul(result, 720401)
	}
	if remainder&(1<<(fractionalBits+4)) != 0 {
		result = saturatingRoundingDoublingHighMul(result, 242)
	}
	return result
}

// Returns 1/(1+a), where 'a' is from 0 to 1.  Both are Q0.31.
func oneOverOnePlusXForXIn01(a int32) int32 {
	const constant48Over17 = 1515870810     // Q2.29
	const constantNeg32Over17 = -1010580540 // Q2.29
	const oneQ2 = 1 << 29
	halfDenominator := roundingHalfSum(a, oneQ0) // Q0.31
	// Newton-Raphson division
	// https://en.wikipedia.org/wiki/Division_algorithm#Newton.E2.80.93Raphson_division
	// Refer to that page for the logic behind the 48/17 and 32/17 constants.
	// x is Q2.29, and becomes 1/halfDenominator.
	x := constant48Over17 +
		saturatingRoundingDoublingHighMul(halfDenominator, constantNeg32Over17)
	for i := 0; i < 3; i++ {
		halfDenominatorTimesX := saturatingRoundingDoublingHighMul(halfDenominator,
			x)
		oneMinusHalfDenominatorTimesX := oneQ2 - halfDenominatorTimesX
		// The product is Q4.27.
		x += saturatingMultiplyByPOT(
			saturatingRoundingDoublingHighMul(x, oneMinusHalfDenominatorTimesX), 2)
	}
	// Taken as Q1.30, x is half as big, which is 1/(1+a).
	return saturatingMultiplyByPOT(x, 1)
}

// Returns the number of zero bits above the highest one bit in x.
func countLeadingZeros(x uint32) int {
	if x == 0 {
		return 32
	}
	leadingZeros := 0
	for x < 1<<31 {
		x <<= 1
		leadingZeros++
	}
	return leadingZeros
}

// Returns r, in Q0.31, and n such that 1/x is r/2^n.  x is positive, with
// 'integerDigits' integer bits.
func getReciprocal(x int32, integerDigits int) (int32, int) {
	headroomPlusOne := countLeadingZeros(uint32(x))
	// The number of bits to the left of the binary point above 1.0.  For
	// x = 1.25 this is zero, as r = 0.8 needs no adjustment.
	numBitsOverUnit := integerDigits - headroomPlusOne
	shiftedXMinusOne := int32(uint32(x)<<headroomPlusOne - 1<<31)
	return oneOverOnePlusXForXIn01(shiftedXMinusOne), numBitsOverUnit
}
