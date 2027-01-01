// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Regression tests for bugs that have been fixed.  Each test is moved
// here from bug.go when its bug is fixed.

// Unary minus on a variable.  The front end made a '-' call with one
// input, and SimplifyArithBinop indexes a second input.
// x = 3 -> 7
func negVar(x int) int {
	y := -x
	print(y + 10)
	return 0
}

// Unary minus on a constant, as in 'var e int8 = -56'.
// x = 100 -> 44
func negConst(x int) int {
	var e int8 = -56
	print(int(e + int8(x)))
	return 0
}

// Printing a narrow value directly, without converting it to int
// first.  The register held 200 in its low byte, but the bits above
// it were not the sign extension.
// x = 200 -> -56
func printNarrow(x int) int {
	a := int8(x)
	print(a)
	return 0
}

// The operations below use all of a register's bits, so a narrow
// value has to be extended before they are applied to it.  They
// failed when narrow values were not kept extended.  In each, x = 200
// and a + a, 400, carries into bit 8, giving 144 as a uint8.

// x = 200 -> 1, 0
func narrowEq(x int) int {
	a := uint8(x)
	a = a + a
	r0 := 0
	if a == 144 {
		r0 = 1
	}
	r1 := 0
	if a != 144 {
		r1 = 1
	}
	print(r0)
	print(r1)
	return 0
}

// x = 200 -> 1, 1
func narrowLt(x int) int {
	a := uint8(x)
	a = a + a
	r0 := 0
	if a < 150 {
		r0 = 1
	}
	// int8(200) is -56.
	b := int8(x)
	r1 := 0
	if b < 0 {
		r1 = 1
	}
	print(r0)
	print(r1)
	return 0
}

// x = 200 -> 72, 4
func narrowDiv(x int) int {
	a := uint8(x)
	a = a + a
	print(int(a / 2))
	print(int(a % 10))
	return 0
}

// x = 200 -> 72
func narrowShr(x int) int {
	a := uint8(x)
	a = a + a
	print(int(a >> 1))
	return 0
}

// Literals that do not fit in 12 bits.  loadConstant only used 'li'
// (addi), so this panicked with "iFormat imm12 out of range".
// x = 1 -> 30001, 19088743
func bigLiteral(x int) int {
	print(x + 30000)
	print((x + 0x123456789) >> 8)
	return 0
}

// print only printed the low 32 bits, sign-extended (it did
// 'addw a0, a0, zero').
// x = 3000000000 -> 3000000000
func printBig(x int) int {
	print(x)
	return 0
}

// Constant folding has to wrap a narrow result to its type.  200 + 100
// folded to 300 as a uint8, so 300 < 50 folded to false.  -uint8(1)
// folded to -1, 200 << 1 to 400, and int8 127 + 1 to 128.
// -> 1 1 1 1
func foldWrap() int {
	var a uint8 = 200
	a = a + 100 // 44
	if a < 50 {
		print(1)
	} else {
		print(0)
	}
	var b uint8 = 1
	b = -b // 255
	if 254 < b {
		print(1)
	} else {
		print(0)
	}
	var c uint8 = 200
	c = c << 1 // 144
	if c < 200 {
		print(1)
	} else {
		print(0)
	}
	var d int8 = 127
	d = d + 1 // -128
	if d < 0 {
		print(1)
	} else {
		print(0)
	}
	return 0
}

// A literal first operand is moved second, which is only correct for
// operators that commute.  7 / x became x / 7, and 7 % x became x % 7.
// x = 2 -> 3 1
func literalDividend(x int) int {
	print(7 / x)
	print(7 % x)
	return 0
}

// Constant folding through a conversion.  convertInt did not fold, so
// this compiled to 7 instructions, with a move, instead of 6.
// -> 44
func convConst() int {
	var z uint8 = 200
	z = z + 100
	print(int(z))
	return 0
}

func arrayLiteral(n int) int {
	a := [4]int{10, 20, 30, 40}
	print(a[n])
	return 0
}

func arrayLiteralNarrow(n int) int {
	a := [5]int8{-1, 2, -3, 4, -128}
	b := [3]uint16{65535, 7}
	print(int(a[n]) + int(a[n+3]))
	print(int(b[n-1]) + int(b[n+1]))
	return 0
}

func arrayLiteralNested(n int) int {
	a := [2][3]int32{{1, 2, 3}, {4, -5, 6}}
	print(int(a[n][n]) + int(a[n-1][n+1]))
	return 0
}

func arrayLiteralBig(n int) int {
	a := [260]int{0, 3, 6, 9, 12, 15, 18, 21, 24, 27, 30, 33, 36, 39, 42, 45, 48,
		51, 54, 57, 60, 63, 66, 69, 72, 75, 78, 81, 84, 87, 90, 93, 96, 99, 102,
		105, 108, 111, 114, 117, 120, 123, 126, 129, 132, 135, 138, 141, 144, 147,
		150, 153, 156, 159, 162, 165, 168, 171, 174, 177, 180, 183, 186, 189, 192,
		195, 198, 201, 204, 207, 210, 213, 216, 219, 222, 225, 228, 231, 234, 237,
		240, 243, 246, 249, 252, 255, 258, 261, 264, 267, 270, 273, 276, 279, 282,
		285, 288, 291, 294, 297, 300, 303, 306, 309, 312, 315, 318, 321, 324, 327,
		330, 333, 336, 339, 342, 345, 348, 351, 354, 357, 360, 363, 366, 369, 372,
		375, 378, 381, 384, 387, 390, 393, 396, 399, 402, 405, 408, 411, 414, 417,
		420, 423, 426, 429, 432, 435, 438, 441, 444, 447, 450, 453, 456, 459, 462,
		465, 468, 471, 474, 477, 480, 483, 486, 489, 492, 495, 498, 501, 504, 507,
		510, 513, 516, 519, 522, 525, 528, 531, 534, 537, 540, 543, 546, 549, 552,
		555, 558, 561, 564, 567, 570, 573, 576, 579, 582, 585, 588, 591, 594, 597,
		600, 603, 606, 609, 612, 615, 618, 621, 624, 627, 630, 633, 636, 639, 642,
		645, 648, 651, 654, 657, 660, 663, 666, 669, 672, 675, 678, 681, 684, 687,
		690, 693, 696, 699, 702, 705, 708, 711, 714, 717, 720, 723, 726, 729, 732,
		735, 738, 741, 744, 747, 750, 753, 756, 759, 762, 765, 768, 771, 774, 777}
	print(a[n] + a[259-n])
	return 0
}

// k is only known to be a constant after simplification, so its
// elements are moved into the template by initialize's simplifier.
func arrayLiteralFolded(n int) int {
	k := 3
	a := [4]int{k + 1, n, k * 2, 0}
	print(a[0] + a[1] + a[2] + a[3])
	return 0
}

// Copies of literals are removed, but not a copy of an aggregate that is
// used afterwards, or of one made outside the loop that copies it.
func arrayLiteralCopies(n int) int {
	a := [3]int{1, 2, n} // the copy is removed
	b := a               // a is used after this, so it is copied
	b[0] = 9
	print(a[0] + b[0])
	for i := range 3 {
		c := a // a is made outside the loop, so it is copied
		c[0] += i
		a[1] += c[0]
	}
	print(a[1])
	sum := 0
	for i := range 3 {
		e := [2]int{i, 1} // made in the loop, so the copy is removed
		sum += e[0] + e[1]
	}
	print(sum)
	d := [2]int{n, 4}
	if n < 9 {
		d[0] = 0
	}
	print(d[0] + d[1])
	return 0
}

// The jump from the 'if' when n is not less than 9 needs no moves, so its
// block is empty, and it is the last block.  Assemble used to fail when an
// empty jump block had no block after it.
func emptyLastJump(n int) int {
	x := n
	if n < 9 {
		x = 0
	}
	print(x)
	return 0
}

// p points into a before b is made, so b must be a copy, not a itself.
// arrayIndex, which makes the pointer, does not say whether it keeps it.
func arrayCopyAliased(n int) int {
	a := [2]int{1, n}
	p := &a[0]
	b := a
	*p = 9
	print(b[0])
	return 0
}

// Copying an array to itself.
func arrayCopySelf(n int) int {
	a := [2]int{1, n}
	a = a
	print(a[1])
	return 0
}

func arrayFromProcMake(n int) [3]int {
	var a [3]int
	a[0] = n
	a[2] = 7
	return a
}

func arrayFromProcLiteral(n int) [3]int {
	return [3]int{n, 2, 3}
}

// Each procedure is called once, so it is inlined, and the copies of
// the arrays they return are removed.
func arrayFromProc(n int) int {
	b := arrayFromProcMake(n)
	c := arrayFromProcLiteral(n)
	print(b[0] + b[2] + c[0])
	return 0
}

// The procedure stores a pointer into its array where the caller can
// reach it, so the array is copied.
func arrayFromProcKeptMake(out *[1]*int) [3]int {
	var a [3]int
	a[1] = 4
	out[0] = &a[1]
	return a
}

func arrayFromProcKept(n int) int {
	var holder [1]*int
	b := arrayFromProcKeptMake(&holder)
	*holder[0] = 9
	print(b[1])
	return 0
}

func arrayFromProcNestedMake(n int) [2][3]int {
	var a [2][3]int
	a[1][2] = n
	row := &a[0]
	row[1] = 5
	return a
}

// The rows are reached through pointers to them, which do not keep the
// array, so the copy is removed.
func arrayFromProcNested(n int) int {
	b := arrayFromProcNestedMake(n)
	print(b[0][1] + b[1][2])
	return 0
}

// The procedure stores a pointer to a row where the caller can reach it,
// so the array is copied.
func arrayFromProcNestedKeptMake(out *[1]*[3]int) [2][3]int {
	var a [2][3]int
	a[1][2] = 4
	out[0] = &a[1]
	return a
}

func arrayFromProcNestedKept(n int) int {
	var holder [1]*[3]int
	b := arrayFromProcNestedKeptMake(&holder)
	holder[0][2] = 9
	print(b[1][2])
	return 0
}

// A slice of an array refers to the array's elements.
func sliceOfArray(n int) int {
	a := [5]int{10, 20, 30, 40, 50}
	s := a[1:4]
	s[0] = n
	print(a[1] + s[2] + len(s) + cap(s))
	return 0
}

// Slices of slices, up to the capacity, and with a capacity.
func sliceReslice(n int) int {
	s := make([]int, n, n+2)
	s[1] = 7
	t := s[1 : n+2]
	print(len(t) + cap(t) + t[0] + s[0])
	u := s[0:2:3]
	print(len(u) + cap(u))
	return 0
}

func sliceLiteralRange(n int) int {
	s := []int{1, n, 3}
	sum := 0
	for _, x := range s {
		sum += x
	}
	print(sum)
	b := []int8{-1, int8(n)}
	sum = 0
	for _, x := range b {
		sum += int(x)
	}
	print(sum)
	return 0
}

// make's elements are zeros.
func sliceMake(n int) int {
	s := make([]int, n)
	sum := 0
	for i := range s {
		sum += s[i]
	}
	print(sum)
	b := make([]int8, 2, n)
	b[1] = -3
	print(int(b[0]) + int(b[1]) + len(b) + cap(b))
	return 0
}

// Copying a slice copies only its pointer, length, and capacity.  A
// range loop uses the slice as it was when the loop started.
func sliceCopies(n int) int {
	s := []int{1, 2, n}
	t := s
	t[0] = 9
	print(s[0])
	u := s
	s = s[1:]
	print(len(u) + len(s))
	sum := 0
	for _, x := range u {
		u = s
		sum += x
	}
	print(sum + len(u))
	return 0
}

func sliceSum(s []int) int {
	sum := 0
	for _, x := range s {
		sum += x
	}
	return sum
}

func sliceTail(s []int) []int {
	s[0] = 100
	return s[1:]
}

// Each procedure is called twice, so neither is inlined.
func sliceArgs(n int) int {
	a := []int{1, 2, n}
	b := sliceTail(a)
	c := sliceTail(b)
	print(sliceSum(a) + sliceSum(c))
	return 0
}

// A constant stored in a narrow element is stored with the element's
// size.  It used to be stored with the constant's, overwriting a[2]
// and the rest.
func arrayNarrowConstStore(n int) int {
	var a [4]int8
	a[1] = -3
	print(int(a[0]) + int(a[1]) + int(a[2]) + int(a[3]))
	return 0
}

type point struct {
	x int8
	y int64
	z [2]int16
}

func pointCopy(p point, n int) (point, int) {
	q := p
	return q, n + 1
}

// Struct values are made, copied, passed, returned, and stored in
// arrays.
func structValues(n int) int {
	type pair struct {
		a point
		b []int
	}
	var p point
	q := p
	var a [3]point
	a[1] = q
	r, m := pointCopy(a[1], n)
	s, m := pointCopy(r, m)
	var pr pair
	pr2 := pr
	_ = pr2
	_ = s
	print(m)
	return 0
}

type inner struct {
	a int16
	b int8
}

type outer struct {
	inner
	*point
	big  [300]int
	last int32
}

// Fields are read and written, narrow ones sign-extended, through
// values, pointers (followed automatically), embedded structs and
// embedded pointers, and at an offset too large for an immediate.
// Copies are independent of the original.
func structFields(n int) int {
	var p point
	p.x = -2
	p.y = int64(n)
	p.z[1] = 7
	p.y += 3
	p.x++
	q := p
	q.x = 100
	print(int(p.x) + int(p.y) + int(p.z[1]) + int(q.x))
	pp := &p
	pp.y = 20
	py := &p.y
	*py += 1
	print(int(p.y) + int(pp.z[1]))
	var a [3]point
	a[2].z[0] = int16(n)
	print(int(a[2].z[0]) + int(a[0].z[0]))
	var o outer
	o.point = &p
	o.a = -5
	o.inner.b = 3
	o.big[299] = 9
	o.last = -1
	o.x = 50
	print(int(o.a) + int(o.b) + o.big[299] + int(o.last) + int(p.x))
	var n1, n2, n3 node
	n1.next = &n2
	n2.next = &n3
	n1.v, n2.v, n3.v = 1, 10, 100
	total := 0
	l := &n1
	for range 3 {
		total += l.v
		l = l.next
	}
	print(total)
	return 0
}

func pointSum(p point) int {
	return int(p.x) + int(p.y) + int(p.z[0]) + int(p.z[1])
}

// Struct literals, positional and keyed, with nested literals (some
// with the type left out, and one too large to copy with straight-line
// code) made in place, constant and computed fields, aggregate values
// copied into place, and fields at offsets too large for an
// immediate.  pointSum is called more
// than once, so it is not inlined.
func structLiterals(n int) int {
	p := point{-1, int64(n), [2]int16{3, int16(n)}}
	print(pointSum(p))
	q := point{y: 6}
	print(pointSum(q) + int(q.x))
	ps := []point{{x: 2}, {z: [2]int16{1: int16(n)}}, p}
	print(len(ps) + pointSum(ps[0]) + pointSum(ps[1]) + int(ps[2].x))
	type pair struct {
		a point
		b []int
	}
	pr := pair{b: []int{n, 2}}
	print(len(pr.b) + pr.b[0] + pr.b[1] + pointSum(pr.a))
	o := outer{inner: inner{a: -4}, last: int32(n)}
	o2 := outer{last: 8}
	print(int(o.a) + int(o.last) + int(o2.last) + o.big[299])
	o3 := outer{big: [300]int{5: n, 299: 2}, inner: inner{b: -3}}
	print(o3.big[5] + o3.big[299] + int(o3.b) + o3.big[0])
	// Aggregate values that are not literals are copied into place.
	var arr [300]int
	arr[7] = n
	o4 := outer{big: arr, last: 1}
	arr[7] = 0
	type farT struct {
		pad [300]int
		p   point
	}
	far := farT{p: p}
	p.y = 0
	print(o4.big[7] + int(o4.last) + pointSum(far.p))
	return 0
}

// Keyed array and slice literals, including constant-expression keys,
// elements without keys after keyed ones, and lengths set by the
// largest index.
func keyedLiterals(n int) int {
	const k = 2
	a := [5]int{1: n, k + 1: 7}
	print(a[0] + a[1] + a[2] + a[3] + a[4])
	b := [...]int{2: n, 9}
	print(len(b) + b[2] + b[3])
	c := [...]int{5: 1, 2, 0: n}
	print(len(c) + c[0] + c[5] + c[6])
	s := []int{4: n}
	print(len(s) + cap(s) + s[4] + s[0])
	return 0
}

type counterT struct {
	n    int
	step int8
}

func (c counterT) value() int { return c.n }

func (c *counterT) add(k int) { c.n += k * int(c.step) }

// Changes only its copy of the receiver.
func (c counterT) bumped() counterT {
	c.n++
	return c
}

func (counterT) kind() int { return 7 }

func (p point) value() int { return int(p.x) + int(p.y) }

type wrappedT struct {
	tag int
	counterT
}

type sharedT struct {
	*counterT
}

func (c counterT) plus(k int) int { return c.n + k }

func noisy(k int) int {
	print(k)
	return k
}

func makeCounter(k int) counterT {
	return counterT{n: k, step: 1}
}

// A receiver that is a call is evaluated before the arguments.
func methodOrder(n int) int {
	print(makeCounter(noisy(n)).plus(noisy(n + 1)))
	print(makeCounter(noisy(n + 2)).plus(noisy(n + 3)))
	return 0
}

// Methods with value and pointer receivers, called on values and on
// pointers, through embedded structs and embedded pointers, with an
// unnamed receiver, and with the same name on different types.
func methodCalls(n int) int {
	c := counterT{n: n, step: 2}
	c.add(1)
	c.add(2)
	b := c.bumped()
	print(c.value() + b.value() + c.kind())
	pc := &c
	pc.add(1)
	print(pc.value() + pc.bumped().value())
	w := wrappedT{tag: 100, counterT: counterT{step: 1}}
	w.add(n)
	w.counterT.add(1)
	print(w.value() + w.tag)
	sh := sharedT{&c}
	sh.add(-1)
	print(c.value() + sh.value())
	p := point{x: 3, y: int64(n)}
	print(p.value())
	return 0
}

// A closure reading a parameter and a local.
func closureRead(n int) int {
	m := n * 2
	f := func(x int) int { return x + n + m }
	print(f(1) + f(2))
	return 0
}

// A closure that assigns a variable it shares, which is then a cell.
func closureAssign(n int) int {
	total := 0
	add := func(x int) { total += x * n }
	add(1)
	add(2)
	print(total)
	return 0
}

// A closure sharing an array, and one sharing a narrow value and a
// struct.
func closureAggregate(n int) int {
	a := [3]int{n, 2 * n, 3 * n}
	get := func(i int) int { return a[i] }
	a[1] = 100
	print(get(0) + get(1) + get(2))
	b := int8(-n)
	p := point{x: 1, y: int64(n)}
	sum := func(k int) int { return int(b) + int(p.y) + k }
	p.y = 7
	print(sum(1) + sum(2))
	return 0
}

// A closure made inside a closure, and one that calls another.
func closureNested(n int) int {
	outer := func(x int) int {
		inner := func(y int) int { return x*y + n }
		return inner(1) + inner(2)
	}
	print(outer(3) + outer(4))
	twice := func(x int) int { return outer(x) * 2 }
	print(twice(1) + twice(2))
	return 0
}

// A closure called from a closure inside another one, which needs the
// first closure's struct only to make the inner one's.
func closureDeep(n int) int {
	g := func(x int) int { return x + n }
	h := func(y int) int {
		k := func(z int) int { return g(z) * y }
		return k(1) + k(2)
	}
	print(h(3) + h(4))
	return 0
}

func twice(f func(int) int, x int) int { return f(f(x)) }

// Procedures with no free variables as values: a package procedure,
// which is also called directly, and func literals, one of them
// assigned to a variable.  The last func literal is only called.
func procValues(n int) int {
	print(twice(square, n))
	print(twice(func(x int) int { return x + 3 }, n))
	print(square(n))
	f := square
	if n < 10 {
		f = func(x int) int { return -x }
	}
	print(f(n) + 100)
	print(func(x int) int { return x * 3 }(n))
	return 0
}

func adder(k int) func(int) int { return func(x int) int { return x + k } }

type opT struct {
	scale int
	apply func(int) int
}

// Closures as values: returned from a procedure, passed to one, called
// directly as well, and stored in a struct in a slice.
func closureValues(n int) int {
	add2 := adder(2)
	addN := adder(n)
	print(add2(1) + addN(1))
	total := 0
	inc := func(x int) int {
		total += x
		return total
	}
	print(twice(inc, n))
	print(total)
	print(inc(0))
	ops := []opT{{1, add2}, {2, inc}}
	sum := 0
	for _, op := range ops {
		sum += op.scale * op.apply(1)
	}
	print(sum)
	return 0
}

// A closure that is a free variable of another closure, which both
// calls it and passes it as a value.
func closureValueFree(n int) int {
	g := func(x int) int { return x * n }
	h := func(y int) int { return twice(g, y) + g(1) }
	print(h(2))
	print(h(1))
	return 0
}

// Calls 'f' three times, so that it is too big to be inlined.
func applyThrice(f func(int) int, x int) int {
	return f(x) + f(x+1) + f(x+2)
}

// Closures passed as values to a procedure that only calls them, which
// can be in the frame.  The procedure is called twice so that it isn't
// inlined.
func closureValueCalled(n int) int {
	m := n + 1
	print(applyThrice(func(x int) int { return x * m }, 1))
	print(applyThrice(func(x int) int { return x + n }, 2))
	return 0
}

// Method values, which bind the receiver when they are made, and
// method expressions, including promoted methods and value methods of
// pointer types.
func methodValues(n int) int {
	c := counterT{n: n, step: 2}
	get := c.value
	add := c.add
	add(3)
	print(get() + c.value())
	w := wrappedT{tag: 1, counterT: counterT{n: n, step: 1}}
	wadd := w.add
	wadd(2)
	print(w.value())
	value := counterT.value
	padd := (*counterT).add
	pvalue := (*counterT).value
	wvalue := wrappedT.value
	padd(&c, 1)
	print(value(c) + pvalue(&c) + wvalue(w))
	print(twice(c.plus, n))
	print(counterT.plus(c, 1))
	return 0
}

func applyAll(fs []func(int) int, x int) int {
	sum := 0
	for _, f := range fs {
		sum += f(x)
	}
	return sum
}

func callAll(fs []func(int), x int) {
	for _, f := range fs {
		f(x)
	}
}

// Called twice, so it is not inlined and 'f' stays a value.
func applyCounter(f func(*counterT) int, c *counterT) int { return f(c) }

func applyWrapped(f func(*wrappedT) int, w *wrappedT) int { return f(w) }

// Method values and method expressions that stay values, so that they
// are called through their closures: method values with value and
// pointer receivers, promoted ones, and method expressions, all of
// which have forwarders when they are values, one of them used twice.
func methodValuesStored(n int) int {
	c := counterT{n: n, step: 1}
	w := wrappedT{tag: 2, counterT: counterT{n: 10, step: 1}}
	fs := []func(int) int{c.plus, w.plus, square}
	c.n = 100
	print(applyAll(fs, 1))
	print(applyCounter((*counterT).value, &c) + applyCounter((*counterT).value, &c))
	print(applyWrapped((*wrappedT).value, &w) +
		applyWrapped(func(w *wrappedT) int { return w.tag }, &w))
	gs := []func(counterT) int{counterT.value, counterT.kind}
	total := 0
	for _, g := range gs {
		total += g(c)
	}
	print(total)
	callAll([]func(int){c.add, w.add}, 3)
	print(c.n + w.n)
	return 0
}

// Calls of method expressions, whose receivers the calls adjust: value
// methods called through pointers, pointer methods called with the
// address of a value, and promoted methods, through an embedded value
// and an embedded pointer.
func methodExprCalls(n int) int {
	c := counterT{n: n, step: 1}
	(*counterT).add(&c, 2)
	print((*counterT).value(&c))
	print(counterT.value(c) + (*counterT).plus(&c, 1))
	w := wrappedT{tag: 3, counterT: counterT{n: n, step: 2}}
	(*wrappedT).add(&w, 1)
	print(wrappedT.value(w) + (*wrappedT).value(&w))
	s := sharedT{&c}
	sharedT.add(s, 3)
	print(sharedT.value(s) + c.n)
	return 0
}

// Recursive local procedures, which Go writes as a variable that is
// assigned a func literal that refers to the variable: one that calls
// itself, two that call each other, and one that also has a free
// variable.
func localRecursion(n int) int {
	var fact func(int) int
	fact = func(x int) int {
		if x <= 1 {
			return 1
		}
		return x * fact(x-1)
	}
	print(fact(n))
	// Counting down from x to 0, alternating between them, the number
	// of steps 'down' takes.
	var up, down func(int) int
	up = func(x int) int {
		if x == 0 {
			return 0
		}
		return down(x - 1)
	}
	down = func(x int) int {
		if x == 0 {
			return 0
		}
		return 1 + up(x-1)
	}
	print(up(n) + 10*down(n))
	var sumTo func(int) int
	sumTo = func(x int) int {
		if x == 0 {
			return 0
		}
		return x*n + sumTo(x-1)
	}
	print(sumTo(n))
	return 0
}

type flagsT struct {
	on  bool
	val int
}

func isPositive(x int) bool { return 0 < x }

func countTrue(a bool, b bool) int {
	count := 0
	if a {
		count++
	}
	if b {
		count++
	}
	return count
}

// Comparisons as values, signed and unsigned.  Each true one adds its
// power of two.
func compareAll(x int, y int, u uint8, v uint8) int {
	bs := [...]bool{x < y, x >= y, x == y, x != y, u < v, u >= v}
	sum := 0
	weight := 1
	for _, b := range bs {
		if b {
			sum += weight
		}
		weight *= 2
	}
	return sum
}

// Bools that are not the results of comparisons: procedure results,
// negated ones, a struct field, an assigned variable, arguments, and
// the results of recursive local procedures.  Also comparisons whose
// results are values.
func boolValues(n int) int {
	if isPositive(n) {
		print(1)
	} else {
		print(0)
	}
	if !isPositive(n - 10) {
		print(2)
	}
	f := flagsT{on: isPositive(n), val: n}
	if f.on {
		print(f.val)
	}
	b := isPositive(n - 5)
	if n < 10 {
		b = !b
	}
	if b {
		print(3)
	} else {
		print(4)
	}
	var isEven, isOdd func(int) bool
	isEven = func(x int) bool { return x == 0 || isOdd(x-1) }
	isOdd = func(x int) bool { return x != 0 && isEven(x-1) }
	if isEven(n) {
		print(6)
	} else {
		print(7)
	}
	print(countTrue(isPositive(n), isOdd(n)))
	print(compareAll(n-6, 2, uint8(n+250), 1))
	print(compareAll(3, 3, 7, 7))
	return 0
}

type myInt int

type intTriple = [3]int

type node struct {
	next *node
	v    int
}

// Named, alias, and recursive types.
func namedTypes(n int) int {
	m := myInt(n)
	print(int(m) + 1)
	var t intTriple
	t[2] = n
	print(t[2] + len(t))
	var nd node
	p := &nd
	_ = p
	print(n * 2)
	return 0
}

func zeroSizeArg(e struct{}, x int) int {
	return x + 1
}

// Zero-size objects, made by new and by make, do not take the space of
// the objects allocated after them.  zeroSizeArg is called twice, so it
// is not inlined, and it copies its argument into a new struct{}.
func zeroSizeObjects(n int) int {
	var e struct{}
	var a [2]int
	a[0] = n
	s := make([]int, n-n)
	t := make([]int, 1)
	t[0] = zeroSizeArg(e, n)
	print(a[0] + zeroSizeArg(e, t[0]) + len(s) + cap(s))
	return 0
}

type nilNodeT struct {
	next *nilNodeT
	val  int
}

// The sum of the values in the list that starts at 'n'.
func nilListSum(n *nilNodeT) int {
	sum := 0
	for n != nil {
		sum += n.val
		n = n.next
	}
	return sum
}

func nilOrRest(s []int) []int {
	if nil == s {
		return nil
	}
	return s[1:]
}

// nil pointers, slices, and procedures, in comparisons, assignments,
// arguments, results, literals, and switch cases.
func nilValues(n int) int {
	a := nilNodeT{val: n}
	b := nilNodeT{next: &a, val: 2 * n}
	c := nilNodeT{&b, 3 * n}
	print(nilListSum(&c))
	print(nilListSum(nil))
	var p *int
	if p == nil {
		print(1)
	}
	x := n
	p = &x
	if p != nil {
		print(*p)
	}
	p = nil
	switch p {
	case nil:
		print(2)
	default:
		print(-1)
	}
	var s []int
	if s == nil {
		print(3)
	}
	s = []int{n, n + 1, n + 2}
	t := nilOrRest(s)
	if t != nil {
		print(len(t))
	}
	u := nilOrRest(nil)
	if u == nil {
		print(len(u))
	}
	// A capacity-zero slice of an array is not nil.
	e := s[3:]
	if e != nil {
		print(4)
	}
	var f func(int) int
	if f == nil {
		print(5)
	}
	f = func(y int) int { return y + n }
	if f != nil {
		print(f(1))
	}
	f = nil
	isNil := f == nil
	if isNil {
		print(6)
	}
	ps := []*int{nil, &x}
	if ps[0] == nil && ps[1] != nil {
		print(7)
	}
	return 0
}

// Exported procedures are compiled separately, even when called once.
func Twice(x int) int {
	return 2 * x
}

func Thrice(x int) int {
	return 3 * x
}

type exportedT struct {
	val int
}

func (e *exportedT) Scaled(scale func(int) int) int {
	return scale(e.val)
}

func exportedProcs(n int) int {
	print(Twice(n))
	f := Thrice
	print(f(n + 1))
	e := exportedT{val: n}
	print(e.Scaled(Thrice))
	g := e.Scaled
	print(g(f))
	return 0
}

type litNodeT struct {
	val  int
	next *litNodeT
}

func litSum(n *litNodeT) int {
	sum := 0
	for n != nil {
		sum += n.val
		n = n.next
	}
	return sum
}

// &T{...}, a pointer to a new composite literal.
func literalAddress(n int) int {
	p := &litNodeT{val: n}
	print(p.val)
	list := &litNodeT{val: 1, next: &litNodeT{val: 2, next: &litNodeT{val: n}}}
	print(litSum(list))
	// Each evaluation makes a new literal.
	var ps [3]*litNodeT
	for i := range 3 {
		ps[i] = &litNodeT{val: i}
	}
	ps[0].val = 10
	print(ps[0].val + ps[1].val + ps[2].val)
	if ps[0] != ps[1] {
		print(1)
	}
	a := &[3]int{n, 2, 3}
	a[1] = 7
	print(a[0] + a[1] + a[2])
	s := &[]int{1, n}
	print(len(*s) + (*s)[1])
	var head *litNodeT
	for i := range n {
		head = &litNodeT{val: i, next: head}
	}
	print(litSum(head))
	return 0
}

// goto, forward and backward, with several labels in one block and a
// closure made inside the loop.  Label variables used to have the
// label's types.Object type, Typ[Invalid], which can't be converted.
func gotoLabels(n int) int {
	i := 0
	sum := 0
loop:
	f := func(x int) int { return x + i }
	sum = f(sum)
	i++
	if i < n {
		goto loop
	}
	print(sum)
	if n == 5 {
		goto skip
	}
	print(-1)
skip:
	print(i)
	return 0
}

const deadLabelsOn = false

// A label that only goes to itself, as the one goto into it is removed
// when its test is folded.
func deadLabel(n int) int {
	if deadLabelsOn {
		goto a
	}
	print(n)
	return 0
a:
	n += 2
	if n < 100 {
		goto a
	}
	print(n)
	return 0
}

// Two labels that only go to each other, as the one goto into them is
// removed when its test is folded.
func deadLabels(n int) int {
	if deadLabelsOn {
		goto a
	}
	print(n)
	return 0
a:
	n += 2
	if n < 50 {
		goto b
	}
	n += 1
	goto b
b:
	n += 3
	if n < 100 {
		goto a
	}
	n += 5
	goto a
}

// Named results are local variables that start at zero.  A bare
// return returns their values; an explicit one returns its own.
type namedPairT struct {
	a int
	b int
}

func namedDivmod(x int, y int) (q int, r int) {
	q = x / y
	r = x % y
	return
}

func namedExplicit(x int) (a int, b int) {
	a = 100
	return x, x + 1
}

func namedZero(x int) (n int, ok bool, s []int) {
	if x < 0 {
		n = 1
	}
	return
}

func namedBlank(x int) (_ int, y int) {
	y = x * 3
	return
}

func namedAggregate(x int) (p namedPairT, a [3]int) {
	p.a = x
	p.b = 2 * x
	a[2] = 7
	return
}

func namedEarly(x int) (found int) {
	for i := range 10 {
		found = i
		if i == x {
			return
		}
	}
	found = -1
	return
}

func namedCaptured(x int) (total int) {
	add := func(k int) { total += k }
	add(x)
	add(10)
	return
}

func namedResults(n int) int {
	q, r := namedDivmod(17, n)
	print(q)
	print(r)
	a, b := namedExplicit(n)
	print(a + b)
	z, ok, s := namedZero(n)
	print(z)
	if !ok && s == nil {
		print(1)
	}
	_, y := namedBlank(n)
	print(y)
	p, arr := namedAggregate(n)
	print(p.a + p.b + arr[2])
	print(namedEarly(n))
	print(namedEarly(20))
	print(namedCaptured(n))
	f := func(k int) (m int) {
		m = k * k
		return
	}
	print(f(n))
	return 0
}

// A bool declared without a value is false.  Its zero value used to be
// the integer literal 0, which failed to compile.
func boolDefault(n int) int {
	var ok bool
	if !ok {
		print(1)
	}
	var flags [2]bool
	flags[1] = n == 5
	if !flags[0] && flags[1] {
		print(2)
	}
	return 0
}

// Copies of aggregates whose alignment is 2 or 4, with too many pieces
// to copy inline, call copyBytes, which used to be given the number of
// pieces rather than of bytes, and so copied a quarter or a half.
type copyWideT struct {
	v [24]uint32
	n int
}

type copyQuadT struct {
	a, b, c, d, e, f, g, h, i uint32
}

func (z *copyWideT) set(a *copyWideT) {
	z.v = a.v
	z.n = a.n
}

func copyNarrow(n int) int {
	var a, b [24]uint32
	for i := range 24 {
		a[i] = uint32(i + n)
	}
	b = a
	print(int(b[23]))
	sum := 0
	for i := range 24 {
		sum += int(b[i])
	}
	print(sum)
	var c, d [20]uint16
	for i := range 20 {
		c[i] = uint16(i + n)
	}
	d = c
	print(int(d[19]))
	var e, f [9]int32
	for i := range 9 {
		e[i] = int32(i - n)
	}
	f = e
	print(int(f[8]))
	q := copyQuadT{1, 2, 3, 4, 5, 6, 7, 8, uint32(n)}
	r := q
	print(int(r.a + r.i))
	var w, x copyWideT
	for i := range 24 {
		w.v[i] = uint32(10 * i)
	}
	w.n = n
	x.set(&w)
	print(int(x.v[23]) + x.n)
	return 0
}

// A value-receiver method called on a local aggregate needs no receiver
// conversion, and methodReceiver set the source position of the last
// call made anyway.  As the right operand of || or &&, converted into a
// new, empty list of calls, there was none, which crashed the compiler.
type condRecvT struct {
	v [2]int
}

func (c condRecvT) isZero() bool { return c.v[0] == 0 }

func methodInCondition(n int) int {
	var z condRecvT
	var nz condRecvT
	nz.v[0] = n
	if n == 7 || z.isZero() {
		print(1)
	}
	if n == 5 && nz.isZero() {
		print(-1)
	} else {
		print(2)
	}
	ok := n == 5 && z.isZero()
	if ok {
		print(3)
	}
	return 0
}

func loopReturn(n int) int {
	for _, x := range []int{n*3 + 1, 5} {
		return x
	}
	return -1
}

// Loops whose bodies end with a break, a continue or a return, which
// the front end once followed with a jump of its own.
// n = 3 -> 1, 3, 10
func loopEndings(n int) int {
	count := 0
	for i := 0; i < n; i++ {
		count++
		break
	}
	print(count)
	sum := 0
	for i := 0; i < n; i++ {
		sum += i
		continue
	}
	print(sum)
	print(loopReturn(n))
	return 0
}

// Labeled break and continue in for, range, and switch statements, and
// unlabeled ones in a loop after a labeled or unlabeled switch.
func labeledBranches(n int) int {
	// continue and break to an outer for loop.
	count := 0
outer:
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if j == i {
				continue outer
			}
			if i == 3 {
				break outer
			}
			count += 10*i + j
		}
	}
	print(count)
	// continue and break to an outer range loop, from an inner range loop.
	sum := 0
rows:
	for i, x := range []int{1, 2, 3, n} {
		for _, y := range []int{4, 5, 6} {
			if y == 5 && i == 1 {
				continue rows
			}
			if x == n {
				break rows
			}
			sum += x * y
		}
	}
	print(sum)
	// break to a labeled switch, and from a switch to its loop.
	got := 0
loop:
	for i := 0; i < 10; i++ {
	cases:
		switch i {
		case 2:
			if n < 10 {
				break cases
			}
			got += 1000
		case n:
			break loop
		default:
			got += i
		}
		got += 100
	}
	print(got)
	// continue an outer loop from inside a switch.
	odd := 0
next:
	for i := 0; i < n; i++ {
		switch i % 2 {
		case 0:
			continue next
		}
		odd += i
	}
	print(odd)
	// Unlabeled break and continue in a loop after a switch.
	k := 0
	for {
		switch k {
		case 1:
			k += 10
		}
		k++
		if k < n {
			continue
		}
		break
	}
	print(k)
	return 0
}

// Each iteration of a loop has its own loop variables, which closures
// and pointers made in that iteration keep (Go 1.22).
// n = 3
func loopVariables(n int) int {
	fs := make([]func() int, 6)
	for i := 0; i < n; i++ {
		fs[i] = func() int { return i }
	}
	print(fs[0]()*100 + fs[1]()*10 + fs[2]())
	// Assigning to a closure's variable after the loop leaves the others
	// alone.
	for i := 0; i < n; i++ {
		fs[i] = func() int { i += 10; return i }
	}
	print(fs[0]())
	print(fs[0]())
	print(fs[2]())
	// The body's changes carry over to the next iteration.
	k := 0
	for i := 0; i < 10; i++ {
		fs[k] = func() int { return i }
		k++
		i += 3
	}
	print(k)
	print(fs[0]()*10000 + fs[1]()*100 + fs[2]())
	// continue, also from an inner loop, and break, with no condition.
	k = 0
outer:
	for i := 0; ; i++ {
		if i == 4 {
			i++
			continue
		}
		if 6 < i {
			break
		}
		fs[k] = func() int { return i }
		k++
		for {
			i++
			continue outer
		}
	}
	print(k)
	print(fs[0]()*10000 + fs[1]()*100 + fs[2]())
	// Strings, pointers, two variables, and nested loops.
	var ss [3]func() string
	k = 0
	for s := "a"; len(s) <= n; s += "b" {
		ss[k] = func() string { return s }
		k++
	}
	print(len(ss[0]())*100 + len(ss[1]())*10 + len(ss[2]()))
	var ps [3]*int
	for i := 0; i < n; i++ {
		ps[i] = &i
	}
	print(*ps[0]*100 + *ps[1]*10 + *ps[2])
	for i, j := 0, 10; i < n; i, j = i+1, j-1 {
		fs[i] = func() int { return i * j }
	}
	print(fs[0]()*10000 + fs[1]()*100 + fs[2]())
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			fs[2*i+j] = func() int { return 10*i + j }
		}
	}
	print(fs[0]()*1000000 + fs[1]()*10000 + fs[2]()*100 + fs[3]())
	// range loops, over an integer, a slice, and an array.
	for i := range n {
		fs[i] = func() int { return i }
	}
	print(fs[0]()*100 + fs[1]()*10 + fs[2]())
	for i, v := range []int{5, 6, n} {
		fs[i] = func() int { return v*10 + i }
	}
	print(fs[0]()*10000 + fs[1]()*100 + fs[2]())
	for i, p := range [2]eqPairT{{1, 2}, {3, n}} {
		fs[i] = func() int { return p.a*10 + p.b }
	}
	print(fs[0]()*100 + fs[1]())
	for i := range n {
		ps[i] = &i
	}
	print(*ps[0]*100 + *ps[1]*10 + *ps[2])
	// Assigning to the key does not change the iterations, and with =
	// the key ends with the last iteration's.
	count := 0
	for i := range n {
		i += 10
		count += i
	}
	print(count)
	last := -1
	for last = range n + 2 {
	}
	print(last)
	// Struct and array variables declared by the init statement.
	k = 0
	for p := (eqPairT{0, n}); p.a < n; p.a++ {
		fs[k] = func() int { return p.a*10 + p.b }
		p.b++
		k++
	}
	print(fs[0]()*10000 + fs[1]()*100 + fs[2]())
	for a := [2]int{0, n}; a[0] < 2; a[0]++ {
		fs[a[0]] = func() int { return a[0]*10 + a[1] }
	}
	print(fs[0]()*100 + fs[1]())
	return 0
}

type eqPairT struct {
	a int
	b int
}

// Aligned to 2 bytes, so compared byte by byte.
type eqSmallT struct {
	flag  bool
	small int8
	mid   int16
}

type eqNestedT struct {
	pair eqPairT
	arr  [3]int16
	ptr  *int
}

// Structs and arrays are compared by their contents, not their
// addresses, whether the result is tested by an 'if' or used as a
// value.
func aggregateEquality(n int) int {
	x := eqPairT{1, n}
	y := eqPairT{1, 5}
	if x == y {
		print(1)
	} else {
		print(0)
	}
	y.b = 6
	results := [2]bool{x == y, x != y}
	print(useBool(results[0]) + 2*useBool(results[1]))
	s := eqSmallT{true, int8(n), -3}
	t := eqSmallT{true, 5, -3}
	print(useBool(s == t))
	t.flag = false
	print(useBool(s == t))
	k := n
	u := eqNestedT{eqPairT{1, 2}, [3]int16{3, 4, int16(n)}, &k}
	v := u
	print(useBool(u == v))
	v.arr[2] = 9
	print(useBool(u == v))
	v = u
	j := n
	v.ptr = &j
	print(useBool(u == v))
	print(useBool([2]eqPairT{x, y} == [2]eqPairT{x, y}))
	print(useBool(struct{}{} == struct{}{}))
	p, q := &x, &eqPairT{1, n}
	print(useBool(p == q) + 2*useBool(*p == *q))
	switch x {
	case y:
		print(10)
	case eqPairT{1, n}:
		print(11)
	}
	return 0
}

var emptyArmsCount int

// Both arms of each conditional leave 'total' as it was.  When they
// weren't removed by the simplifier they were empty and went to the same
// place, which came next, and the back end made the branch go to the
// start of the procedure when the test was false.  This counts how many
// times the procedure starts.  The tests are both true once it has
// started 34 times, so that it stops.
func emptyArms(n int) int {
	emptyArmsCount += 1
	total := emptyArmsCount * n
	zero := 0
	if 100 < total {
		total -= n * zero
	} else {
		total += n * zero
	}
	print(total)
	if total == 102 {
		total -= n * zero
	} else {
		total += n * zero
	}
	print(total + 1)
	print(emptyArmsCount)
	return 0
}
