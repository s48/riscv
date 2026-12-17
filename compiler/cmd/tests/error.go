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

type eqNamedT struct {
	name string
	n    int
}

// Comparing aggregates that hold strings would compare the strings'
// data pointers, so it is refused.
func stringStructCompare(n int) int {
	x := eqNamedT{"a", n}
	y := eqNamedT{"a", 5}
	print(useBool(x == y))
	return 0
}

// The arguments of a variadic call are not put in a slice.
func sumAll(xs ...int) int {
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum
}

func variadicCall() int {
	print(sumAll(1, 2, 3))
	return 0
}
