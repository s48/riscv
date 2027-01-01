// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

func add(x int, y int) int {
	print(x + y)
	return 0
}

func divmod(x int, y int) (int, int) {
	return x / y, x % y
}

func add8(x int) int {
	var z int8 = 100
	z = z + int8(x)
	print(int(z))
	return 0
}

func add8u(x uint) uint {
	var z uint8 = 200
	z = z + uint8(x)
	print(uint(z))
	return 0
}

func lt(x int, y int) int {
	r0 := 0
	if x < y {
		r0 = 1
	}
	r1 := 0
	if x < x {
		r1 = 1
	}
	r2 := 0
	if y < x {
		r2 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	return 0
}

func leq(x int, y int) int {
	r0 := 0
	if x <= y {
		r0 = 1
	}
	r1 := 0
	if x <= x {
		r1 = 1
	}
	r2 := 0
	if y <= x {
		r2 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	return 0
}

func gt(x int, y int) int {
	r0 := 0
	if x > y {
		r0 = 1
	}
	r1 := 0
	if x > x {
		r1 = 1
	}
	r2 := 0
	if y > x {
		r2 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	return 0
}

func geq(x int, y int) int {
	r0 := 0
	if x >= y {
		r0 = 1
	}
	r1 := 0
	if x >= x {
		r1 = 1
	}
	r2 := 0
	if y >= x {
		r2 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	return 0
}

// The ...Const functions take no inputs.  Their purpose is to test
// constant folding.  The test verifies that the object code has
// minimal size, as nothing is computed, as well as producing the
// correct result.

func addConst() int {
	print(2 + 3)
	return 0
}

func sub(x int, y int) int {
	print(x - y)
	return 0
}

func subConst() int {
	print(10 - 3)
	return 0
}

func bitXor(x int, y int) int {
	print(x ^ y)
	return 0
}

func bitXorConst() int {
	print(12 ^ 10)
	return 0
}

func bitOr(x int, y int) int {
	print(x | y)
	return 0
}

func bitOrConst() int {
	print(12 | 10)
	return 0
}

func bitAnd(x int, y int) int {
	print(x & y)
	return 0
}

func bitAndConst() int {
	print(12 & 10)
	return 0
}

func mul(x int, y int) int {
	print(x * y)
	return 0
}

func mulConst() int {
	print(6 * 7)
	return 0
}

func div(x int, y int) int {
	print(x / y)
	return 0
}

func divConst() int {
	print(17 / 5)
	return 0
}

func rem(x int, y int) int {
	print(x % y)
	return 0
}

func remConst() int {
	print(17 % 5)
	return 0
}

func negate(x int) int {
	print(-x)
	return 0
}

// The front end has already folded constant expressions like '-5', so
// these use a variable that is bound to a constant.
func negateConst() int {
	x := 5
	print(-x)
	return 0
}

func bitNot(x int) int {
	print(^x)
	return 0
}

func bitNotConst() int {
	x := 12
	print(^x)
	return 0
}

// x = 5 -> -5, 251, -6, 250
func unaryNarrow(x int) int {
	a := int8(x)
	b := uint8(x)
	print(int(-a))
	print(uint(-b))
	print(int(^a))
	print(uint(^b))
	return 0
}

// -> -5, 251, -6, 250
func unaryNarrowConst() int {
	var a int8 = 5
	var b uint8 = 5
	print(int(-a))
	print(uint(-b))
	print(int(^a))
	print(uint(^b))
	return 0
}

func shl(x int, y int) int {
	print(x << y)
	return 0
}

func shlConst() int {
	print(2 << 3)
	return 0
}

func shr(x int, y int) int {
	print(x >> y)
	return 0
}

// Shifts by counts of 64 or more, which the shift instructions would
// reduce to their low six bits, and by a smaller count.
// x = -5, n = 64 -> 0, -1, 0, 0, -40, -1, -1, 0
func bigVariableShifts(x int, n uint) int {
	print(x << n)
	print(x >> n)
	print(-x >> n)
	print(int(uint(x) >> n))
	print(x << (n - 61))
	print(x >> (n - 61))
	print(int(int8(x) >> n))
	print(int(uint8(x) << n))
	return 0
}

func shrConst() int {
	print(64 >> 3)
	return 0
}

// Conversions from each size to every other.  The inputs are chosen
// so that the narrowed value has its sign bit set, and some tests
// add the value to itself first so that there are carries into the
// bits above it.  Results that would not fit in 32 bits are shifted
// down, as print only prints the low 32 bits (see regression.go).

// x = 200, so int8(x) is -56.
func convInt8(x int) int {
	a := int8(x)
	print(int(a))
	print(uint(a) >> 40)
	print(int(uint8(a)))
	print(int(int16(a)))
	print(int(uint16(a)))
	print(int(int32(a)))
	print(int(uint32(a)) >> 8)
	print(int(int64(a)))
	print(uint64(a) >> 40)
	return 0
}

// x = 200, so a + a carries into bit 8.
func convUint8(x int) int {
	a := uint8(x)
	a = a + a
	print(int(a))
	print(int(int8(a)))
	print(int(int16(a)))
	print(int(uint16(a)))
	print(int(int32(a)))
	print(int(uint32(a)))
	print(int(int64(a)))
	print(int(uint64(a)))
	return 0
}

// x = 40000, so int16(x) is -25536.
func convInt16(x int) int {
	a := int16(x)
	print(int(a))
	print(uint(a) >> 40)
	print(int(int8(a)))
	print(int(uint8(a)))
	print(int(uint16(a)))
	print(int(int32(a)))
	print(int(uint32(a)) >> 8)
	print(int(int64(a)))
	print(uint64(a) >> 40)
	return 0
}

// x = 40000, so a + a carries into bit 16 and int16(x) is negative.
func convUint16(x int) int {
	a := uint16(x)
	a = a + a
	print(int(a))
	print(int(int8(a)))
	print(int(uint8(a)))
	print(int(int16(a)))
	print(int(int32(a)))
	print(int(uint32(a)))
	b := uint16(x)
	print(int(int16(b)))
	print(int(int32(b)))
	print(int(uint64(b)))
	return 0
}

// x = 3000000200, so int32(x) is -1294967096 and int8(x) is -56.
func convInt32(x int) int {
	a := int32(x)
	print(int(a))
	print(uint(a) >> 40)
	print(int(int8(a)))
	print(int(uint8(a)))
	print(int(int16(a)))
	print(int(uint16(a)))
	print(int(uint32(a)) >> 8)
	print(int(int64(a)))
	print(uint64(a) >> 40)
	return 0
}

// x = 3000000200, so a + a carries into bit 32 and int32(x) is negative.
func convUint32(x int) int {
	a := uint32(x)
	a = a + a
	print(int(a))
	print(int(int8(a)))
	print(int(uint8(a)))
	print(int(int16(a)))
	print(int(uint16(a)))
	print(int(int32(a)))
	b := uint32(x)
	print(int(int32(b)))
	print(int(b) >> 8)
	print(int(uint64(b)) >> 8)
	return 0
}

// x = 0x7FFFFFFF_FFFFFF80 (signed 64 bits down to every size), y the
// same, as a uint.
func convInt64(x int, y uint) int {
	print(int(int8(x)))
	print(int(uint8(x)))
	print(int(int16(x)))
	print(int(uint16(x)))
	print(int(int32(x)))
	print(int(uint32(x)) >> 8)
	print(uint64(x) >> 40)
	print(int(int8(y)))
	print(int(uint8(y)))
	print(int(int16(y)))
	print(int(uint16(y)))
	print(int(int32(y)))
	print(int(uint32(y)) >> 8)
	print(int64(y) >> 40)
	return 0
}

// Results that carry out of a narrow type have to wrap before they are
// compared, shifted, or divided.
// x = 100 -> 1, 44, 36, 5
func narrowWrap(x int) int {
	a := int8(x)
	r0 := 0
	if a+a < 0 { // 200 is -56 as an int8
		r0 = 1
	}
	print(r0)
	print(int(a * 3)) // 300 is 44 as an int8
	b := uint16(x)
	print(int((b << 10) >> 10)) // 102400 is 36864 as a uint16
	c := uint8(x)
	print(int((c + c) / 36)) // 200 / 36
	return 0
}

// Constants at the edges of loadImmediate's cases: 12 bits, 32 bits,
// and 64 bits, including ones where the low 12 bits round the upper
// part up.
func bigConsts() int {
	print(2047)
	print(-2048)
	print(2048)
	print(-2049)
	print(0x7FFFF800)
	print(0x7FFFFFFF)
	print(-0x80000000)
	print(0x80000000)
	print(0xFFFFFFFF)
	print(0x123456789ABCDEF0)
	print(0x7FFFFFFFFFFFFFFF)
	print(-0x8000000000000000)
	print(uint(0xFFFFFFFFFFFFFFFF))
	print(uint(0x8000000000000800))
	return 0
}

// Signed '/', '%', and '>>' use DIV, REM, and SRA.  Division
// truncates toward zero, and '>>' rounds down.
// x = -17, y = 5 -> -3, -2, -5, 3, 3, -2
func signedDiv(x int, y int) int {
	print(x / y)
	print(x % y)
	print(x >> 2)
	print(-x / y)
	print(x / -y)
	print(x % -y)
	return 0
}

// For narrow signed types.  int8(-128) / int8(-1) is 128, which wraps
// to -128.
// x = -128 -> -128, 0, -3, -1, -4, -1600, -182857142, -2
func narrowSigned(x int) int {
	a := int8(x)
	b := int8(x + 127)
	print(int(a / b))
	print(int(a % b))
	c := int8(x + 121)
	print(int(c / 2))
	print(int(c % 3))
	print(int(c >> 1))
	d := int16(x * 100)
	print(int(d >> 3))
	e := int32(x * 10000000)
	print(int(e / 7))
	print(int(e >> 30))
	return 0
}

// Run-time arithmetic that overflows 8-bit values has to wrap.
// x = 1 -> -128, 127, 1, -2, -128, -128, 0, 0, 255, 1, 254, 255, 254
func narrowOverflow8(x int) int {
	one := int8(x)
	max := int8(x + 127 - 1) // 127
	min := int8(-x - 127)    // -127 - 1
	print(int(max + one))
	print(int(min - one))
	print(int(max * max))
	print(int(max << 1))
	print(int(-min))
	print(int(min / -one))
	print(int(min % -one))
	uone := uint8(x)
	umax := uint8(x + 255 - 1) // 255
	print(uint(umax + uone))
	print(uint(uone - uint8(2*x)))
	print(uint(umax * umax))
	print(uint(umax << 1))
	print(uint(-uone))
	print(uint(^uone))
	return 0
}

// Run-time arithmetic that overflows 16-bit values has to wrap.
// x = 1 -> -32768, 32767, 1, -2, -32768, -32768, 0, 0, 65535, 1, 65534, 65535, 65534
func narrowOverflow16(x int) int {
	one := int16(x)
	max := int16(x + 32767 - 1) // 32767
	min := int16(-x - 32767)    // -32767 - 1
	print(int(max + one))
	print(int(min - one))
	print(int(max * max))
	print(int(max << 1))
	print(int(-min))
	print(int(min / -one))
	print(int(min % -one))
	uone := uint16(x)
	umax := uint16(x + 65535 - 1) // 65535
	print(uint(umax + uone))
	print(uint(uone - uint16(2*x)))
	print(uint(umax * umax))
	print(uint(umax << 1))
	print(uint(-uone))
	print(uint(^uone))
	return 0
}

// Run-time arithmetic that overflows 32-bit values has to wrap.
// x = 1 -> -2147483648, 2147483647, 1, -2, -2147483648, -2147483648, 0, 0,
// 4294967295, 1, 4294967294, 4294967295, 4294967294
func narrowOverflow32(x int) int {
	one := int32(x)
	max := int32(x + 2147483647 - 1) // 2147483647
	min := int32(-x - 2147483647)    // -2147483647 - 1
	print(int(max + one))
	print(int(min - one))
	print(int(max * max))
	print(int(max << 1))
	print(int(-min))
	print(int(min / -one))
	print(int(min % -one))
	uone := uint32(x)
	umax := uint32(x + 4294967295 - 1) // 4294967295
	print(uint(umax + uone))
	print(uint(uone - uint32(2*x)))
	print(uint(umax * umax))
	print(uint(umax << 1))
	print(uint(-uone))
	print(uint(^uone))
	return 0
}

// Unsigned values with the top bit set still use DIVU, REMU, and SRL.
// x = 0xFFFFFFFFFFFFFFF0 -> 0x0FFFFFFFFFFFFFFF, 0, 0x0FFFFFFFFFFFFFFF, 120, 34, 2
func unsignedDiv(x uint) int {
	print(x / 16)
	print(x % 7)
	print(x >> 4)
	c := uint8(x)
	print(uint(c >> 1))
	print(uint(c / 7))
	print(uint(c % 7))
	return 0
}

func signedDivConst() int {
	x := -17
	print(x / 5)
	print(x % 5)
	print(x >> 2)
	return 0
}

// Unsigned comparisons use BLTU and BGEU.  1<<63 is a large unsigned
// value but a negative signed one.
// x = 1<<63, y = 1 -> 0, 1, 0, 1, 1, 0
func unsignedCompare(x uint, y uint) int {
	r := 0
	if x < y {
		r = 1
	}
	print(r)
	r = 0
	if x > y {
		r = 1
	}
	print(r)
	r = 0
	if x <= y {
		r = 1
	}
	print(r)
	r = 0
	if x >= y {
		r = 1
	}
	print(r)
	r = 0
	if int(x) < int(y) {
		r = 1
	}
	print(r)
	r = 0
	if int(x) >= int(y) {
		r = 1
	}
	print(r)
	return 0
}

// byte and rune are aliases for uint8 and int32.
func byteRune(n int) int {
	b := byte(n + 251)
	print(int(b))
	var c byte = 200
	c += byte(n) * 20
	print(int(c))
	r := rune(n - 10)
	print(int(r))
	s := []byte{1, 2, byte(n)}
	var u uint8 = s[2]
	print(int(u + s[0]))
	return 0
}

// Signed division and remainder by powers of two use shifts, and round
// towards zero as DIV and REM do.  Each result is compared with the one for
// a divisor that isn't known at compile time.  The values include the
// smallest and largest of their types, and those on either side of the
// multiples of the divisor.
// one = 1 -> 0, 0, 0, 0, -3, -1, 0, -5, -2, -1073741824
func signedPowers(one int) int {
	print(powers64(one))
	print(powers32(one))
	print(powers16(one))
	print(powers8(one))
	x := -13 * one
	print(x / 4)
	print(x % 4)
	print((x + 13) % 4)
	print((x + 3) / 2)
	print(int(int8(x+3)) % 8)
	print(int(int32(-1<<31*one) / 2))
	return 0
}

// Values near the multiple 'm' of 'power' in the 64-bit integers, for
// i from 0 to 4.
func nearMultiple(power int, m int, i int) int {
	return power*m + i - 2
}

// The number of wrong quotients and remainders.
func powers64(one int) int {
	wrong := 0
	for m := -3; m <= 3; m++ {
		for i := 0; i < 5; i++ {
			// Those for 1<<62 include the smallest and largest integers,
			// as its multiples wrap.
			x := nearMultiple(one<<1, m, i)
			if x/(1<<1) != x/(one<<1) || x%(1<<1) != x%(one<<1) {
				wrong++
			}
			x = nearMultiple(one<<2, m, i)
			if x/(1<<2) != x/(one<<2) || x%(1<<2) != x%(one<<2) {
				wrong++
			}
			x = nearMultiple(one<<11, m, i)
			if x/(1<<11) != x/(one<<11) || x%(1<<11) != x%(one<<11) {
				wrong++
			}
			x = nearMultiple(one<<12, m, i)
			if x/(1<<12) != x/(one<<12) || x%(1<<12) != x%(one<<12) {
				wrong++
			}
			x = nearMultiple(one<<31, m, i)
			if x/(1<<31) != x/(one<<31) || x%(1<<31) != x%(one<<31) {
				wrong++
			}
			x = nearMultiple(one<<62, m, i)
			if x/(1<<62) != x/(one<<62) || x%(1<<62) != x%(one<<62) {
				wrong++
			}
			if x/(1<<1) != x/(one<<1) || x%(1<<31) != x%(one<<31) {
				wrong++
			}
		}
	}
	return wrong
}

func powers32(one int) int {
	wrong := 0
	for m := -3; m <= 3; m++ {
		for i := 0; i < 5; i++ {
			x := int32(nearMultiple(one<<30, m, i))
			d := int32(one << 30)
			if x/(1<<30) != x/d || x%(1<<30) != x%d {
				wrong++
			}
			d = int32(one << 1)
			if x/(1<<1) != x/d || x%(1<<1) != x%d {
				wrong++
			}
			d = int32(one << 12)
			if x/(1<<12) != x/d || x%(1<<12) != x%d {
				wrong++
			}
		}
	}
	return wrong
}

func powers16(one int) int {
	wrong := 0
	for n := -1 << 15; n < 1<<15; n += 97 {
		x := int16(n)
		d := int16(one << 14)
		if x/(1<<14) != x/d || x%(1<<14) != x%d {
			wrong++
		}
		d = int16(one << 5)
		if x/(1<<5) != x/d || x%(1<<5) != x%d {
			wrong++
		}
	}
	return wrong
}

func powers8(one int) int {
	wrong := 0
	for n := -1 << 7; n < 1<<7; n++ {
		x := int8(n)
		d := int8(one << 6)
		if x/(1<<6) != x/d || x%(1<<6) != x%d {
			wrong++
		}
		d = int8(one << 1)
		if x/(1<<1) != x/d || x%(1<<1) != x%d {
			wrong++
		}
	}
	return wrong
}
