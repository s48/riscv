// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// A slice is a pointer to a record that is never changed, and a nil
// slice is a null pointer.

var sliceValuesGlobal []byte

// Reads 's' after setting the package variable that the caller passes
// as 's'.
func lenAfterSet(s []byte) int {
	sliceValuesGlobal = nil
	return len(s)
}

// Reslices its parameter, which does not change the caller's slice.
func sumAdvancing(s []byte) int {
	sum := 0
	for 0 < len(s) {
		sum += int(s[0])
		s = s[1:]
	}
	return sum
}

type sliceHolderT struct {
	a   int
	buf []byte
	b   int
}

// n = 3 -> 0, 0, 1, 0, 0, 0, 3, 2, 10, 14, 3, 3, 3, 3, 1, 3, 0, 3, 0, 13, 21,
// 2, 8, 1
func sliceValues(n int) int {
	// Nil slices.
	var s []byte
	print(len(s))
	print(cap(s))
	for range s {
		print(-1)
	}
	t := s[0:0]
	if t == nil {
		print(1)
	}
	print(copy(s, []byte{1, 2}))
	print(copy([]byte{1, 2}, s))
	a := [0]byte(s)
	print(len(a))

	// Assigning to a slice replaces its record, and doesn't change other
	// slices that had the same value, though they share the array.
	s = make([]byte, n)
	for i := range s {
		s[i] = byte(i + 1)
	}
	u := s
	s = s[1:]
	print(len(u))
	print(len(s))
	s[0] = 10
	print(int(u[1]))

	// Parameters.
	print(sumAdvancing(u))
	print(len(u))
	sliceValuesGlobal = u
	print(lenAfterSet(sliceValuesGlobal))
	if sliceValuesGlobal == nil {
		print(3)
	}

	// Fields and elements.
	h := sliceHolderT{a: 1, b: 2}
	if h.buf == nil {
		h.buf = u
	}
	g := h
	h.buf = h.buf[2:]
	print(len(g.buf))
	print(len(h.buf))
	print(h.a + h.b)
	bufs := make([][]byte, 2)
	bufs[1] = u
	print(len(bufs[0]))
	print(len(bufs[1]))
	for i, b := range bufs {
		print(i*10 + len(b))
	}

	// Swapping.
	x, y := u[:1], u[:2]
	x, y = y, x
	print(len(x)*10 + len(y))

	// Pointers to slices, and a slice variable captured by a closure.
	p := &u
	*p = (*p)[1:]
	print(len(u))
	q := &[]int{n, 2}
	r := &[]int{n, 2}
	(*q)[0] = 5
	print((*q)[0] + (*r)[0])
	f := func() { u = u[1:] }
	f()
	print(len(u))
	return 0
}
