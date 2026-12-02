// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import "errors"

// A string is a pointer to a record that is never changed.  The zero
// value is "" where the code makes it, and a null pointer in memory that
// has not been set.

var stringValuesGlobal string

// Reads 's' after setting the package variable that the caller passes
// as 's'.
func stringLenAfterSet(s string) int {
	stringValuesGlobal = ""
	return len(s)
}

type stringHolderT struct {
	a int
	s string
}

// n = 3 -> 0, 1, 2, 0, 2, 2, 0, 0, 0, 0, 0, 3, 2, 98, 3, 3, 3, 1, 30, 21, 2, 3, 4
func stringValues(n int) int {
	// The zero value, and a null pointer from a new slice's element.
	var e string
	s := make([]string, 1)[0]
	print(len(e) + len(s))
	if s == e {
		print(1)
	}
	if s < "a" {
		print(2)
	}
	t := s + s
	print(len(t))
	t = s + "xy"
	print(len(t))
	t = "xy" + s
	print(len(t))
	print(len(s[0:0]))
	print(len([]byte(s)))
	var b []byte
	print(len(string(b)))
	b = append(b, s...)
	print(len(b))
	print(copy(make([]byte, 2), s))

	// Assigning to a string replaces its record, and doesn't change
	// other strings that had the same value.
	s = "abc"[:n]
	u := s
	s = s[1:]
	print(len(u))
	print(len(s))
	print(int(s[0]))

	// Parameters, fields and elements.
	stringValuesGlobal = u
	print(stringLenAfterSet(stringValuesGlobal))
	if stringValuesGlobal == "" {
		print(3)
	}
	h := stringHolderT{a: 1}
	if h.s == "" {
		h.s = u
	}
	g := h
	h.s = h.s[2:]
	print(len(g.s))
	print(len(h.s))
	strs := make([]string, 2)
	strs[1] = u
	print(len(strs[0]) + 10*len(strs[1]))

	// Swapping.
	x, y := u[:1], u[:2]
	x, y = y, x
	print(len(x)*10 + len(y))

	// Pointers to strings, a captured string, and an error's message.
	p := &u
	*p = (*p)[1:]
	print(len(u))
	f := func() { u = u + "d" }
	f()
	print(len(u))
	err := errors.New(u)
	if err.Error() == "bcd" {
		print(4)
	}
	return 0
}
