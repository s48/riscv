// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The functions that compute one element of a vector instruction's output.
// These are the values of the 'compute' field in vectorOpT, which describes
// their arguments and results.

package emulator

import (
	"math"
	"math/bits"
)

type computeT func(vector *vectorStateT, x int64, y int64, old int64) int64

func addElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x + y
}
func subtractElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x - y
}
func reverseSubtractElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return y - x
}

func minElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return min(x, y)
}
func maxElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return max(x, y)
}
func minUnsignedElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return int64(min(uint64(x), uint64(y)))
}
func maxUnsignedElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return int64(max(uint64(x), uint64(y)))
}

//----------------------------------------------------------------
// Logic, on either elements or the bits of a mask

func andElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x & y
}
func orElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x | y
}
func xorElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x ^ y
}
func andNotElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x &^ y
}
func orNotElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x | ^y
}
func nandElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return ^(x & y)
}
func norElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return ^(x | y)
}
func xnorElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return ^(x ^ y)
}

//----------------------------------------------------------------
// Comparisons

func boolElement(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func equalElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(x == y)
}
func notEqualElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(x != y)
}
func lessElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(x < y)
}
func lessUnsignedElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(uint64(x) < uint64(y))
}
func lessOrEqualElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(x <= y)
}
func lessOrEqualUnsignedElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(uint64(x) <= uint64(y))
}
func greaterElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(y < x)
}
func greaterUnsignedElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return boolElement(uint64(y) < uint64(x))
}

//----------------------------------------------------------------
// Multiplication

func multiplyElements(_ *vectorStateT, x int64, y int64, _ int64) int64 {
	return x * y
}

// The product and the output's old value are added.
func multiplyAddElements(_ *vectorStateT, x int64, y int64, old int64) int64 {
	return old + x*y
}
func multiplySubtractElements(_ *vectorStateT, x int64, y int64, old int64) int64 {
	return old - x*y
}

// The output's old value is one of those that are multiplied.
func multiplyOldAddElements(_ *vectorStateT, x int64, y int64, old int64) int64 {
	return x + old*y
}
func multiplyOldSubtractElements(
	_ *vectorStateT,
	x int64,
	y int64,
	old int64,
) int64 {
	return x - old*y
}

// The high half of a product that is twice as wide as an element.
func multiplyHighElements(signs signsT) computeT {
	return func(vector *vectorStateT, x int64, y int64, _ int64) int64 {
		if vector.width < 8 {
			return (x * y) >> (vector.width * 8)
		}
		high, _ := multiplyWide(x, y, signs)
		return high
	}
}

// The 128-bit product of two 64-bit values.
func multiplyWide(x int64, y int64, signs signsT) (int64, uint64) {
	high, low := bits.Mul64(uint64(x), uint64(y))
	// A negative value is 2^64 less than what Mul64 takes it to be.
	if signs.first() && x < 0 {
		high -= uint64(y)
	}
	if signs.second() && y < 0 {
		high -= uint64(x)
	}
	return int64(high), low
}

//----------------------------------------------------------------
// Shifts, which use only as many of the low bits of 'y' as are needed for the
// width of 'x'.

func shiftLeftElements(vector *vectorStateT, x int64, y int64, _ int64) int64 {
	return x << (y & int64(vector.width*8-1))
}

func shiftRightElements(vector *vectorStateT, x int64, y int64, _ int64) int64 {
	return x >> (y & int64(vector.width*8-1))
}

func shiftRightUnsignedElements(
	vector *vectorStateT,
	x int64,
	y int64,
	_ int64,
) int64 {
	return int64(uint64(x) >> (y & int64(vector.width*8-1)))
}

// For these 'x' is twice as wide as the other elements.

func narrowElements(vector *vectorStateT, x int64, y int64, _ int64) int64 {
	return x >> (y & int64(vector.width*16-1))
}

func narrowUnsignedElements(vector *vectorStateT, x int64, y int64, _ int64) int64 {
	return int64(uint64(x) >> (y & int64(vector.width*16-1)))
}

//----------------------------------------------------------------
// Fixed point.  These round, saturate, or both.

// What to add to 'value >> shift' in order to round it, which is zero or one.
func (vector *vectorStateT) roundingBit(value uint64, shift int64) int64 {
	if shift == 0 {
		return 0
	}
	lostBits := value & (1<<shift - 1)
	half := uint64(1) << (shift - 1)
	isOdd := (value>>shift)&1 == 1
	switch vector.roundingMode {
	case 0: // to the nearest, with a half going up
		return boolElement(half <= lostBits)
	case 1: // to the nearest, with a half going to the one that is even
		return boolElement(half < lostBits || (lostBits == half && isOdd))
	case 2: // down
		return 0
	default: // to the one that is odd, if any bits were lost
		return boolElement(lostBits != 0 && !isOdd)
	}
}

// The largest signed value in an element.
func (vector *vectorStateT) maxSigned() int64 {
	return math.MaxInt64 >> (64 - vector.width*8)
}

// Limits 'value' to those that fit in an element.
func (vector *vectorStateT) saturate(value int64) int64 {
	most := vector.maxSigned()
	least := -most - 1
	if value < least {
		vector.saturated = 1
		return least
	}
	if most < value {
		vector.saturated = 1
		return most
	}
	return value
}

func (vector *vectorStateT) saturateUnsigned(value uint64) int64 {
	most := uint64(math.MaxUint64) >> (64 - vector.width*8)
	if most < value {
		vector.saturated = 1
		return int64(most)
	}
	return int64(value)
}

func addSaturatedElements(vector *vectorStateT, x int64, y int64, _ int64) int64 {
	sum := x + y
	// With 64-bit elements the sum itself can overflow, which it has if its
	// sign isn't that of either input.
	if (x^sum)&(y^sum) < 0 {
		vector.saturated = 1
		return math.MaxInt64 ^ (x >> 63)
	}
	return vector.saturate(sum)
}

func addSaturatedUnsignedElements(
	vector *vectorStateT,
	x int64,
	y int64,
	_ int64,
) int64 {
	sum, carry := bits.Add64(uint64(x), uint64(y), 0)
	if carry != 0 {
		vector.saturated = 1
		return -1
	}
	return vector.saturateUnsigned(sum)
}

func subtractSaturatedElements(
	vector *vectorStateT,
	x int64,
	y int64,
	_ int64,
) int64 {
	difference := x - y
	// This has overflowed if the inputs have different signs and the
	// difference doesn't have that of x.
	if (x^y)&(x^difference) < 0 {
		vector.saturated = 1
		return math.MaxInt64 ^ (x >> 63)
	}
	return vector.saturate(difference)
}

func subtractSaturatedUnsignedElements(
	vector *vectorStateT,
	x int64,
	y int64,
	_ int64,
) int64 {
	if uint64(x) < uint64(y) {
		vector.saturated = 1
		return 0
	}
	return x - y
}

// The inputs and the output are fractions between -1 and 1, so a product has
// twice as many bits after the point as the output does.  The only one that
// is too large is -1 times -1.
func multiplyFractionElements(
	vector *vectorStateT,
	x int64,
	y int64,
	_ int64,
) int64 {
	if x == y && x == -vector.maxSigned()-1 {
		vector.saturated = 1
		return vector.maxSigned()
	}
	if vector.width < 8 {
		shift := int64(vector.width*8 - 1)
		product := x * y
		return product>>shift + vector.roundingBit(uint64(product), shift)
	}
	high, low := multiplyWide(x, y, signed)
	return high<<1 + int64(low>>63) + vector.roundingBit(low, 63)
}

func shiftRightRoundedElements(
	vector *vectorStateT,
	x int64,
	y int64,
	_ int64,
) int64 {
	shift := y & int64(vector.width*8-1)
	return x>>shift + vector.roundingBit(uint64(x), shift)
}

func shiftRightRoundedUnsignedElements(
	vector *vectorStateT,
	x int64,
	y int64,
	_ int64,
) int64 {
	shift := y & int64(vector.width*8-1)
	return int64(uint64(x)>>shift) + vector.roundingBit(uint64(x), shift)
}

// As with the other narrowing shifts, 'x' is twice as wide as the others.

func clipElements(vector *vectorStateT, x int64, y int64, _ int64) int64 {
	shift := y & int64(vector.width*16-1)
	return vector.saturate(x>>shift + vector.roundingBit(uint64(x), shift))
}

func clipUnsignedElements(vector *vectorStateT, x int64, y int64, _ int64) int64 {
	shift := y & int64(vector.width*16-1)
	return vector.saturateUnsigned(uint64(x)>>shift +
		uint64(vector.roundingBit(uint64(x), shift)))
}
