// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Programs that must not compile.  Each is valid Go, but the error
// shows up once constants are propagated.

// The divisor is a constant zero after propagation.
func divZeroConst() int {
	x := 0
	print(7 / x)
	return 0
}

func remZeroConst() int {
	x := 0
	print(7 % x)
	return 0
}

func useBool(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A string comparison used as a value needs more than compareStrings.
// One passed to a procedure that is inlined is tested by an 'if', so
// this one is stored.
func stringCompareValue(n int) int {
	s := "abc"
	a := [1]bool{s[:n] == "ab"}
	print(useBool(a[0]))
	return 0
}

// So does concatenation.
func stringConcat(n int) int {
	s := "abc"
	t := s[:n] + "d"
	print(len(t))
	return 0
}
