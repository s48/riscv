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
