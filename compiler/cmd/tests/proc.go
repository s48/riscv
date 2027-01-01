// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

func fib(x int) int {
	x0 := 0
	x1 := 1
	for range x {
		temp := x0 + x1
		x0 = x1
		x1 = temp
	}
	print(x1)
	return 0
}

func branch(x int, y int) int {
	if x < y {
		x += 1
	} else {
		x -= 1
	}
	if x < y {
		x += 1
	} else {
		x -= 1
	}
	print(x)
	return 0
}

// Nested loops.  'scale' is used only in the inner loop, 'y' only in the
// outer one (other than to limit the inner one), and 'offset' in neither.
func nested(x int, y int) int {
	scale := x + y
	offset := x - y
	sum := 0
	for i := range x {
		row := 0
		for j := range y {
			row += (i + j) * scale
		}
		sum += row - y
	}
	print(sum)
	print(sum + offset)
	return 0
}

func logOr(x int, y int) int {
	r0 := 0
	if y < x || y < x { // false || false
		r0 = 1
	}
	r1 := 0
	if x < y || y < x { // true || false
		r1 = 1
	}
	r2 := 0
	if y < x || x < y { // false || true
		r2 = 1
	}
	r3 := 0
	if x < y || x < y { // true || true
		r3 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	print(r3)
	return 0
}

func logAnd(x int, y int) int {
	r0 := 0
	if y < x && y < x { // false && false
		r0 = 1
	}
	r1 := 0
	if x < y && y < x { // true && false
		r1 = 1
	}
	r2 := 0
	if y < x && x < y { // false && true
		r2 = 1
	}
	r3 := 0
	if x < y && x < y { // true && true
		r3 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	print(r3)
	return 0
}

func not(x int, y int) int {
	// Test constant folding into 'if' expressions.
	r0 := 0
	if !(x < y) { // !true
		r0 = 1
	}
	r1 := 0
	if !(y < x) { // !false
		r1 = 1
	}
	// Test constant folding for !.
	r2 := 0
	if !true {
		r2 = 1
	}
	r3 := 0
	if !!true {
		r3 = 1
	}
	// Test generating an actual run-time '!'.
	b := false
	if x < y {
		b = !b
	}
	print(r0)
	print(r1)
	print(r2)
	print(r3)
	print(b)
	return 0
}

func eq(x int, y int) int {
	r0 := 0
	if x == y {
		r0 = 1
	}
	r1 := 0
	if x == x {
		r1 = 1
	}
	r2 := 0
	if y == x {
		r2 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	return 0
}

func neq(x int, y int) int {
	r0 := 0
	if x != y {
		r0 = 1
	}
	r1 := 0
	if x != x {
		r1 = 1
	}
	r2 := 0
	if y != x {
		r2 = 1
	}
	print(r0)
	print(r1)
	print(r2)
	return 0
}

func square(x int) int {
	return x * x
}

func calls(x int, y int) int {
	print(square(x) + square(y))
	return 0
}

// Recursion, with 'n' live across the call.
func fact(n int) int {
	if n < 2 {
		return 1
	}
	return n * fact(n-1)
}

func recursive(n int) int {
	print(fact(n))
	print(fact(n + 1))
	return 0
}

func array(n int) int {
	var a [4]int
	for i := range 4 {
		a[i] = i*10 + 10
	}
	print(a[n])
	return 0
}

// Narrow elements are stored in their own size, and sign- or
// zero-extended when loaded.  Each store would overwrite the next
// element if they were 64 bits.
// n = 1 -> -56, 200, -1, 65535, -100000, 4000000000
func arrayNarrow(n int) int {
	var a [3]int8
	var b [3]uint8
	var c [3]int16
	var d [3]uint16
	var e [3]int32
	var f [3]uint32
	for i := range 3 {
		a[i] = int8(n * 200)
		b[i] = uint8(n * 200)
		c[i] = int16(-n)
		d[i] = uint16(-n)
		e[i] = int32(n * -100000)
		f[i] = uint32(n * 4000000000)
	}
	a[n+1] = 0
	b[n+1] = 0
	c[n+1] = 0
	d[n+1] = 0
	e[n+1] = 0
	f[n+1] = 0
	print(int(a[n]))
	print(int(b[n]))
	print(int(c[n]))
	print(int(d[n]))
	print(int(e[n]))
	print(int(f[n]))
	return 0
}

// Arrays of arrays, with inner arrays whose sizes are a power of two
// (4 * 8) and not (3 * 2).
// n = 2 -> 21, 12, -21, 1
func arrayNested(n int) int {
	var a [3][4]int
	var b [4][3]int16
	for i := range 3 {
		for j := range 4 {
			a[i][j] = i*10 + j
			b[j][i] = int16(-(i*10 + j))
		}
	}
	print(a[n][n-1])
	print(a[n-1][n])
	print(int(b[n-1][n]))
	print(a[0][1])
	return 0
}

// Arrays are values, so assigning one copies it.  Each check changes
// the original after the copy, which must not change the copy.
// n = 1 -> 11, 22, 0, 12, 7, 63
func arrayCopy(n int) int {
	var a [3][2]int
	for i := range 3 {
		a[i][0] = i*10 + 1
		a[i][1] = i*10 + 2
	}
	a[0] = a[n] // copy in place
	a[n][0] = 0
	print(a[0][0])
	row := a[2] // copy to a new variable
	a[2][1] = 0
	print(row[1])
	b := a[0]
	b = a[n] // copy in place, to a variable
	a[n][1] = 3
	print(b[0])
	print(b[1])
	var c [2]int
	setFirst(c, 5) // the argument is copied
	c[0] = 7
	print(c[0])
	print(arraySum(a[2]))
	return 0
}

func setFirst(a [2]int, x int) {
	a[0] = x
}

func arraySum(a [2]int) int {
	return a[0] + a[1] + a[0] + a[0]
}

// Copies too large for straight-line code use the library routines,
// with 8-byte pieces for 'a' and single bytes for 'b'.  'c' is
// copied in 2-byte pieces.
// n = 5 -> 50, 5, 3, 0, 0, 0
func arrayCopyBig(n int) int {
	var a [20]int
	var b [30]uint8
	var c [3]int16
	for i := range 20 {
		a[i] = i * 10
	}
	for i := range 30 {
		b[i] = uint8(i)
	}
	c[2] = 3
	a2 := a
	b2 := b
	c2 := c
	a[n] = 0
	b[n] = 0
	c[2] = 0
	print(a2[n])
	print(int(b2[n]))
	print(int(c2[2]))
	print(a[n])
	print(int(b[n]))
	print(int(c[2]))
	return 0
}

// A pointer to an array is the array's data.  Assigning to the array
// through the pointer copies into it.  The last check assigns through
// a pointer to an int.
// n = 1 -> 20, 7, 30, 7, 5
func arrayPointer(n int) int {
	var a [3]int
	var b [3]int
	p := &a
	(*p)[n] = 20
	print(a[n])
	a[n] = 7
	print((*p)[n])
	b[n] = 30
	*p = b
	print(a[n])
	b[n] = 0
	a = *p
	print(arraySum3(*p, n) - 23)
	x := 0
	q := &x
	*q = 5
	print(x)
	return 0
}

func arraySum3(a [3]int, n int) int {
	a[0] = 0
	return a[n]
}

// Pointers to an array's elements, both arrays and ints, and to the
// whole array.
// n = 1 -> 5, 9, 4, 5, 6
func arrayAddress(n int) int {
	var a [3][2]int
	p := &a[n]
	(*p)[0] = 5
	print(a[n][0])
	q := &a[2][n]
	*q = 9
	print(a[2][1])
	r := &a
	(*r)[0][1] = 4
	print(a[0][1])
	row := *p // a copy
	a[n][0] = 6
	print(row[0])
	print((*p)[0])
	return 0
}

// Ranging over arrays, with and without values, over a pointer to an
// array, and over an array of arrays.  The values come from a copy of
// the array, so changing it in the loop doesn't change them, but the
// values from a pointer are not copied.
// n = 2 -> 3, 60, 60, 90, 21
func arrayRange(n int) int {
	var a [3]int
	for i := range a {
		a[i] = (i + 1) * 10
	}
	count := 0
	for range a {
		count++
	}
	print(count)
	sum := 0
	for i, v := range a {
		a[2] = 100 // not seen by v
		sum += v
		a[i] = v
	}
	print(sum)
	a[2] = 30
	sum = 0
	for _, v := range &a {
		sum += v
	}
	print(sum)
	sum = 0
	for i, v := range &a {
		if i == 0 {
			a[n] = 60 // seen by v
		}
		sum += v
	}
	print(sum)
	var b [2][3]int
	b[1][n] = 21
	last := 0
	for _, row := range b {
		last = row[n]
	}
	print(last)
	return 0
}

// A pointer to an array can be indexed and given to len and cap, as
// if it were the array.  len(arrayOf(n)) is not a constant, as it
// contains a call, which is made and prints 2.
// n = 1 -> 7, 7, 3, 3, 4, 5, 2, 2, 9
func arrayPointerIndex(n int) int {
	var a [3]int
	var b [4][5]int
	p := &a
	p[n] = 7
	print(a[n])
	print(p[n])
	print(len(p))
	print(cap(p))
	q := &b
	print(len(q))
	print(len(q[n]))
	q[n][2] = 2
	print(b[n][2])
	print(len(arrayOf(n)) + 4)
	return 0
}

func arrayOf(n int) *[5]int {
	var a [5]int
	print(n * 2)
	return &a
}

// An array too big for an addi immediate, and two arrays, to check
// that they don't overlap.
// n = 299 -> 2990, 299, 0
func arrayBig(n int) int {
	var a [300]int
	var b [300]int
	for i := range 300 {
		a[i] = i * 10
		b[i] = i
	}
	print(a[n])
	print(b[n])
	print(a[0])
	return 0
}

// Arrays as arguments and results of procedures that are really
// called.  Each procedure in these tests has at least two calls, so
// it is not inlined.  Arguments and results are copies.
// n = 1 -> 15, 15, 5, 99, 7, 0, 99, 0, 53, 8, 301, 301, 255
func arrayArgs(n int) int {
	var a [3]int
	a[n] = 5
	print(bumpArray(a, n))
	print(bumpArray(a, n)) // the same, as 'a' is unchanged
	print(a[n])
	var b [2][3]int
	b[n][1] = 7
	row := nestedRow(b, n)
	print(row[0])
	print(row[1])
	print(b[n][0])
	row2 := nestedRow(b, 0)
	row[0] = 8 // the results are separate copies
	print(row2[0])
	print(b[0][0])
	c := makeArray(n)
	d := makeArray(n + 1)
	c[0] = 50
	print(c[0] + c[2])
	print(d[0] + d[2])
	var e [4]uint8
	e[1] = 200
	e[2] = 100
	e[3] = 1
	print(sumNarrow(e))
	e[0] = 255
	print(sumNarrow(e))
	print(int(e[0]))
	return 0
}

func bumpArray(a [3]int, i int) int {
	a[i] += 10
	return a[i]
}

func nestedRow(a [2][3]int, i int) [3]int {
	a[i][0] = 99
	return a[i]
}

func makeArray(n int) [3]int {
	var a [3]int
	a[0] = n
	a[1] = n * 2
	a[2] = n * 3
	return a
}

func sumNarrow(a [4]uint8) int {
	a[0] = 0
	return int(a[0]) + int(a[1]) + int(a[2]) + int(a[3])
}

// Pointers to arrays, to cells, and to array elements as arguments.
// Changes made through them are seen by the caller.
// n = 1 -> 7, 10, 9, 9, 4, 5, 5, 6, 7, 7
func pointerArgs(n int) int {
	var a [3]int
	setThrough(&a, n, 7)
	print(a[n])
	p := &a
	setThrough(p, 0, 3)
	print(p[0] + a[n])
	var b [4][5]int
	print(lenThrough(&b))
	q := &b
	print(lenThrough(q))
	x := 1
	setInt(&x, 4)
	print(x)
	print(addTo(&x, n))
	print(x)
	var c [2][3]int
	setInt(&c[n][2], 6)
	print(c[n][2])
	print(addTo(&c[n][2], 1))
	print(c[1][2])
	return 0
}

func setThrough(p *[3]int, i int, v int) {
	p[i] = v
}

func lenThrough(p *[4][5]int) int {
	return len(p) + len(p[0])
}

func setInt(p *int, v int) {
	*p = v
}

func addTo(p *int, v int) int {
	*p += v
	return *p
}

// Pointers to a procedure's local variables, returned as results,
// stay valid after the procedure returns, and each call's are
// separate.
// n = 1 -> 101, 100, 100, 11, 2, 13, 13
func pointerResults(n int) int {
	p := newArray(n)
	q := newArray(0)
	print(p[n])
	print(q[0])
	p[0] = 5
	print(q[0])
	r := newInt(n)
	s := newInt(n + 1)
	*r += 10
	print(*r)
	print(*s)
	print(addTo(r, *s))
	print(addTo(r, 0))
	return 0
}

func newArray(n int) *[3]int {
	var a [3]int
	a[n] = n + 100
	return &a
}

func newInt(v int) *int {
	x := v
	return &x
}

// Seven arguments and the closure fill a0-a7.
func sum7(a int, b int, c int, d int, e int, f int, g int) int {
	return a + 2*b + 3*c + 4*d + 5*e + 6*f + 7*g
}

// Multiple results, many arguments, constant arguments, calls in a loop,
// and calls as arguments.
func manyCalls(x int, y int) int {
	q, r := divmod(x, y)
	print(q)
	print(r)
	total := 0
	for i := range y {
		q, r = divmod(x+i, y)
		total += q*10 + r
	}
	print(total)
	print(sum7(1, 2, 3, 4, 5, 6, 7))
	print(sum7(x, y, q, r, total, x, fact(4)))
	print(fact(fact(3)))
	return 0
}

// More values live across a call than there are callee-saved registers.
func pressure(x int, y int) int {
	a := x + 1
	b := x + 2
	c := x + 3
	d := x + 4
	e := x + 5
	f := x + 6
	g := x + 7
	h := x + 8
	i := x + 9
	j := x + 10
	k := x + 11
	l := x + 12
	m := x + 13
	n := x + 14
	z := fact(y)
	print(a + b + c + d + e + f + g + h + i + j + k + l + m + n + z)
	print(a*b - c*d + e*f - g*h + i*j - k*l + m*n)
	return 0
}

func cells(x int, y int) int {
	var z *int
	if x < y {
		z = &x
	} else {
		z = &y
	}
	x += 10
	y += 20
	print(*z)
	return 0
}

// Calls and returns with arguments and results that do not fit in
// a0-a7 pass the rest on the stack.  A package procedure's closure is
// in a0, so sum10's last three arguments are on the stack.
func sum10(
	a int,
	b int,
	c int,
	d int,
	e int,
	f int,
	g int,
	h int,
	i int,
	j int,
) int {
	return a + 2*b + 3*c + 4*d + 5*e + 6*f + 7*g + 8*h + 9*i + 10*j
}

// Nine results, the ninth on the stack.
func nine(x int) (int, int, int, int, int, int, int, int, int) {
	return x, x + 1, x + 2, x + 3, x + 4, x + 5, x + 6, x + 7, x + 8
}

// Recursion with stack arguments: each call's arguments must not be
// overwritten by the calls it makes.
func stackRecur(
	n int,
	a int,
	b int,
	c int,
	d int,
	e int,
	f int,
	g int,
	h int,
	i int,
) int {
	if n == 0 {
		return a + b + c + d + e + f + g + h + i
	}
	return stackRecur(n-1, a, b, c, d, e, f, g, h, i+n) + i
}

type manyT struct {
	base int
}

// A method, with its receiver in a0 and eight more arguments, so the
// last is on the stack.
func (m *manyT) weigh(a int, b int, c int, d int, e int, f int, g int, h int) int {
	return m.base + a + b + c + d + e + f + g + 100*h
}

func manyArgs(x int) int {
	print(sum10(1, 2, 3, 4, 5, 6, 7, 8, 9, 10))
	print(sum10(x, x, x, x, x, x, x, x, x, x+1))
	r0, r1, r2, r3, r4, r5, r6, r7, r8 := nine(x)
	print(r0 + r1 + r2 + r3 + r4 + r5 + r6 + r7)
	print(r8)
	_, _, _, _, _, _, _, _, s8 := nine(10 * x)
	print(s8)
	print(stackRecur(3, 1, 2, 3, 4, 5, 6, 7, 8, x))
	mv := manyT{base: x}
	m := &mv
	print(m.weigh(1, 1, 1, 1, 1, 1, 1, 2))
	w := m.weigh
	print(w(0, 0, 0, 0, 0, 0, 0, 3))
	add := func(a int, b int, c int, d int, e int, f int, g int, h int, i int) int {
		return a + b + c + d + e + f + g + h + i*x
	}
	print(add(1, 1, 1, 1, 1, 1, 1, 1, 2))
	s := sum10
	print(s(0, 0, 0, 0, 0, 0, 0, 0, 1, 2))
	return 0
}

// Forty arguments, 33 of them on the stack.
func sum40(
	a0 int,
	a1 int,
	a2 int,
	a3 int,
	a4 int,
	a5 int,
	a6 int,
	a7 int,
	a8 int,
	a9 int,
	a10 int,
	a11 int,
	a12 int,
	a13 int,
	a14 int,
	a15 int,
	a16 int,
	a17 int,
	a18 int,
	a19 int,
	a20 int,
	a21 int,
	a22 int,
	a23 int,
	a24 int,
	a25 int,
	a26 int,
	a27 int,
	a28 int,
	a29 int,
	a30 int,
	a31 int,
	a32 int,
	a33 int,
	a34 int,
	a35 int,
	a36 int,
	a37 int,
	a38 int,
	a39 int,
) int {
	return 1*a0 + 2*a1 + 3*a2 + 4*a3 + 5*a4 + 6*a5 + 7*a6 + 8*a7 + 9*a8 + 10*a9 +
		11*a10 + 12*a11 + 13*a12 + 14*a13 + 15*a14 + 16*a15 + 17*a16 + 18*a17 +
		19*a18 + 20*a19 + 21*a20 + 22*a21 + 23*a22 + 24*a23 + 25*a24 + 26*a25 +
		27*a26 + 28*a27 + 29*a28 + 30*a29 + 31*a30 + 32*a31 + 33*a32 + 34*a33 +
		35*a34 + 36*a35 + 37*a36 + 38*a37 + 39*a38 + 40*a39
}

func args40(x int) int {
	print(sum40(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18,
		19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37,
		38, 39))
	print(sum40(x+0, x+1, x+2, x+3, x+4, x+5, x+6, x+7, x+8, x+9, x+10, x+11, x+12,
		x+13, x+14, x+15, x+16, x+17, x+18, x+19, x+20, x+21, x+22, x+23, x+24, x+25,
		x+26, x+27, x+28, x+29, x+30, x+31, x+32, x+33, x+34, x+35, x+36, x+37,
		x+38, x+39))
	return 0
}

// roundedProduct is just small enough to be inlined, as the calls that bind
// its joins aren't counted in its size.  When it is inlined for the second
// and third calls, whose arguments include a literal, the test for the
// smallest int32 goes away.  The code size shows that all of them are inlined.
// n = 3 -> 3, 1073741824, 2147483647
func roundedProducts(n int) int {
	x := int32(n)
	print(int(roundedProduct(x<<29, x+1)))
	print(int(roundedProduct(x<<29, 1431655765)))
	print(int(roundedProduct(-1<<31, -1<<31)))
	return 0
}

// a*b/2^31, rounded, or the largest int32 if that is too large.
func roundedProduct(a int32, b int32) int32 {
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
