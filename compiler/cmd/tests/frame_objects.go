// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Objects in the frame (see frameT in the compiler's assembler.go):
// made each time around a loop, in a recursive procedure, and in a frame
// too large for an immediate offset, with arguments on the stack.  The
// procedures are called more than once, so that they aren't inlined.

type framePairT struct {
	a int
	b int
}

// Reads what 'p' points to.
func frameSum(p *framePairT) int {
	return p.a + p.b
}

// Reads 'b'.
func frameSumBytes(b []byte) int {
	sum := 0
	for _, x := range b {
		sum += int(x)
	}
	return sum
}

// Each activation has its own array, set before the recursive call and
// read after it.
func frameRecurse(n int) int {
	var a [8]int
	for i := range a {
		a[i] = n
	}
	r := 0
	if 0 < n {
		r = frameRecurse(n - 1)
	}
	sum := 0
	for _, x := range a {
		sum += x
	}
	return r + sum
}

// A frame of more than 2047 bytes, with the ninth and tenth arguments on
// the stack, above it, and 'small' more than 2047 bytes into it.
func frameLarge(a1, a2, a3, a4, a5, a6, a7, a8, a9, a10 int) int {
	var big [300]int
	var small [2]int
	big[0] = a9
	big[299] = a10
	for i := 1; i < 299; i++ {
		big[i] = big[i-1] + 1
	}
	small[1] = a2
	return big[299] + big[298] + a1 + a8 + small[1]
}

// n = 3 -> 33, 33, 6, 6, 48, 342, 343
func frameObjects(n int) int {
	// A struct literal made each time around, whose 'b' starts as zero.
	total := 0
	for i := 0; i < n; i++ {
		p := framePairT{a: i}
		p.b += i * 10
		total += frameSum(&p)
	}
	print(total)
	total = 0
	for i := 0; i < n; i++ {
		p := framePairT{b: i * 10}
		p.a += i
		total += frameSum(&p)
	}
	print(total)

	// An array made each time around, which starts as zeros.
	total = 0
	for i := 0; i < n; i++ {
		var a [4]byte
		a[i%4] = byte(i + 1)
		total += frameSumBytes(a[:])
	}
	print(total)
	total = 0
	for i := 0; i < n; i++ {
		var a [4]byte
		a[(i+1)%4] = byte(i + 1)
		total += frameSumBytes(a[1:])
	}
	print(total)

	print(frameRecurse(n))
	print(frameLarge(1, 2, 3, 4, 5, 6, 7, 8, n, 10*n))
	print(frameLarge(2, 2, 3, 4, 5, 6, 7, 8, n, 10*n))
	return 0
}

// Holds a pointer to a pair, so that a pair can be stored in an object.
type frameHolderT struct {
	p *framePairT
}

var frameKept *framePairT

// Keeps the pair that 'h' holds, which then can't be in the frame.
func frameKeep(h *frameHolderT) {
	frameKept = h.p
}

// Returns a pair that is stored in a holder, which can be in the frame,
// and loaded from it, so the pair can't be.  It is recursive so that it
// isn't inlined.
func frameHeldPair(n int) *framePairT {
	if n < 0 {
		return frameHeldPair(n + 1)
	}
	p := framePairT{a: n, b: 2}
	h := &frameHolderT{p: &p}
	return h.p
}

// Stores a pair in a holder that is passed to frameKeep.  The holder can
// be in the frame, but the pair can't.  It is recursive so that it isn't
// inlined.
func frameKeepPair(n int) {
	if n < 0 {
		frameKeepPair(n + 1)
		return
	}
	p := framePairT{a: n, b: 3}
	h := &frameHolderT{p: &p}
	frameKeep(h)
}

// n = 3 -> 4, 3, 4, 5, 6
func frameStores(n int) int {
	// A pair stored in a holder and read back: both can be in the frame.
	p := framePairT{a: n, b: 1}
	h := &frameHolderT{p: &p}
	print(frameSum(h.p))

	// A pair made each time around a loop and stored in a holder made
	// before it, which reads the last time around's pair.  The pair can't
	// be in the frame, or the next one would be in the same place.
	h2 := &frameHolderT{}
	total := 0
	for i := 0; i < 2; i++ {
		q := framePairT{a: i + n}
		if h2.p != nil {
			total += h2.p.a
		}
		h2.p = &q
	}
	print(total)
	print(h2.p.a)

	// Pairs loaded from holders and kept or returned, which are read after
	// other calls have used the stack.
	frameKeepPair(n + 2)
	r := frameHeldPair(n + 3)
	frameRecurse(n)
	print(frameKept.a - frameKept.b)
	print(r.a - r.b + 2)
	return 0
}
