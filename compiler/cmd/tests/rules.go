// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Tests of the arithmetic rewrite rules in compiler/arith_rules.go.
// The instruction counts check that the rules were applied.

// (x + 3) + 4 is x + 7.
// x = 5 -> 12
func reassociateAdd(x int) int {
	y := x + 3
	print(y + 4)
	return 0
}

// (y + 4) + (y + 5) is first (y + y) + 9.  Both uses of y are then in
// y + y, which a single match rewrites to (x + x) + 6, so y's addition
// goes away.  Then ((x + x) + 6) + 9 is (x + x) + 15.
// x = 5 -> 25
func reassociateShared(x int) int {
	y := x + 3
	print((y + 4) + (y + 5))
	return 0
}

// Each use of y has its own match, and the two are applied together,
// rewriting them to x + 7 and x + 8, so y's addition goes away.
// x = 5 -> 12, 13
func reassociateUses(x int) int {
	y := x + 3
	print(y + 4)
	print(y + 5)
	return 0
}

// y is also printed, so its other use is not rewritten, which would
// leave both x and y live.
// x = 5 -> 8, 12
func reassociateKept(x int) int {
	y := x + 3
	print(y)
	print(y + 4)
	return 0
}

// x = 5 -> 4, 12, 2, 18, 30, 0, 7, 3, -5, -2
func reassociateSub(x int) int {
	print((x - 3) + 2)
	print((x + 10) - 3)
	print(10 - (x + 3))
	print(20 - (x - 3))
	print((x * 3) * 2)
	print((x - 3) - 2)
	print((10 - x) + 2)
	print((10 - x) - 2)
	print(10 - (20 - x))
	print(-(x - 3))
	return 0
}

// x = 5 -> 4, 15, 0
func reassociateBitwise(x int) int {
	print((x & 7) & 12)
	print((x | 8) | 2)
	print((x ^ 3) ^ 6)
	return 0
}

// A single literal goes second.
// x = 5 -> 8, 15, 4, 13, 3
func literalsSecond(x int) int {
	print(3 + x)
	print(3 * x)
	print(12 & x)
	print(8 | x)
	print(6 ^ x)
	return 0
}

// Multiplying or xoring by -1 makes a negation, which is then combined
// with the inner literal: x * -3 and x ^ -4.
// x = 5 -> -15, -7
func reassociateMinusOne(x int) int {
	print((x * 3) * -1)
	print((x ^ 3) ^ -1)
	return 0
}

// The literals are combined in the narrow type: 200 + 100 is 44 as a
// uint8.
// x = 5 -> 49
func reassociateNarrow(x int) int {
	a := uint8(x)
	b := a + 200
	print(int(b + 100))
	return 0
}

// Subtracting a literal from an unsigned value narrower than 64 bits
// wraps in the value's type.
// x = 5 -> 255, 65535, 4294967295
func subtractNarrow(x int) int {
	print(int(uint8(x) - 6))
	print(int(uint16(x) - 6))
	print(int(uint32(x) - 6))
	return 0
}

// A shift by 64 or more gives 0, or, for a signed right shift, -1 if
// the value is negative.
// x = 5 -> 0, -1, 0, 0
func bigLiteralShifts(x int) int {
	print(x << 64)
	y := -x
	print(y >> 70)
	print(x >> 64)
	print(int(uint(y) >> 100))
	return 0
}

// Shifts by literals add.  A total of 64 or more gives 0, or, for a
// signed right shift, -1 if the value is negative.
// x = 1 -> 128, 0, -8, -1, 0, 0
func mergeShifts(x int) int {
	print((x << 3) << 4)
	print((x << 40) << 30)
	y := x * -256
	print((y >> 2) >> 3)
	print((y >> 40) >> 30)
	print((x >> 40) >> 30)
	u := uint(y)
	print(int((u >> 40) >> 30))
	return 0
}

// x = 5 -> 5, 0, 5, 0, 0, 5, 0, 5, 5, 5, 5, 5, 5
func identities(x int) int {
	print(x * 1)
	print(x - x)
	print(x + 0)
	print(x ^ x)
	print(x * 0)
	print(x / 1)
	print(x & 0)
	print(x | 0)
	print(x ^ 0)
	print(x << 0)
	print(x >> 0)
	print(x & x)
	print(x | x)
	return 0
}

// int8(int32(x)) is int8(x), int32(a) holds every int16 a, and
// int16(int32(a)) is a.
// x = 300 -> 44, 300, 300, 44
func conversions(x int) int {
	print(int(int8(int32(x))))
	a := int16(x)
	print(int(int32(a)))
	print(int(int16(int32(a))))
	print(int(uint32(uint8(x))))
	return 0
}

// x = 5, y = 7 -> -5, -6, 5, -1, 5, 5, 2, -2, -2, 0, 0, -1, -1, -1, -1,
// -1, -1, -5, 6, -5, -5, -6, 5, -1, 0, 0
func moreIdentities(x int, y int) int {
	print(x * -1)
	print(x ^ -1)
	print(x & -1)
	print(x | -1)
	print(-(-x))
	print(^(^x))
	print(-(x - y))
	print(x + -y)
	print(-y + x)
	print(x & ^x)
	print(^x & x)
	print(x | ^x)
	print(^x | x)
	print(x ^ ^x)
	print(^x ^ x)
	print(x + ^x)
	print(^x + x)
	print(^x + 1)
	print(-(^x))
	print(^(x - 1))
	u := uint(x)
	print(int(u * ^uint(0)))
	print(int(u ^ ^uint(0)))
	print(int(u & ^uint(0)))
	print(int(u | ^uint(0)))
	n := uint(y)
	print(0 << n)
	print(0 >> n)
	return 0
}

// Unsigned division and remainder by powers of two are a shift and an '&',
// which combine with the others: (x / 8) / 64 is x >> 9.  The divisor of
// 2^63 is one that would be negative if it were signed.
// x = 1<<63 + 1005 -> 1<<60 + 125, 5, 1<<54 + 1, 1, 1005, 29, 13
func unsignedPowers(x uint) int {
	print(x / 8)
	print(x % 8)
	print(x / 8 / 64)
	print(x / (1 << 63))
	print(x % (1 << 63))
	c := uint8(x)
	print(uint(c / 8))
	print(uint(c % 32))
	return 0
}
