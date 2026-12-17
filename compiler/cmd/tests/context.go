// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import "errors"

// Tests of the context-dependent simplification in transform's
// cps/context.go, which removes conditionals whose tests are decided by
// the conditionals they are inside of.  The instruction counts check
// that the inner tests were removed.

// Each inner test repeats an outer one, possibly with its inputs
// swapped or its result negated.
// x = 3, y = 5 -> 1, 6, 8, 11
func repeatedTests(x int, y int) int {
	if x < y {
		if x < y {
			print(1)
		} else {
			print(2)
		}
	} else {
		if x < y {
			print(3)
		} else {
			print(4)
		}
	}
	if x < y {
		if x > y {
			print(5)
		} else {
			print(6)
		}
	}
	if x < y {
		if x >= y {
			print(7)
		} else {
			print(8)
		}
	}
	if x == y {
		print(9)
	} else {
		if y == x {
			print(10)
		} else {
			print(11)
		}
	}
	return 0
}

// A bool used twice stays a value, tested by 'if'.
// x = 3, y = 5 -> 1, 4
func repeatedBool(x int, y int) int {
	b := x < y
	if b {
		if b {
			print(1)
		} else {
			print(2)
		}
	}
	if b {
		if !b {
			print(3)
		} else {
			print(4)
		}
	}
	return 0
}

// The second y < x is in the false branch of the first.
// x = 3, y = 5 -> 0
func repeatedOr(x int, y int) int {
	r := 0
	if y < x || y < x {
		r = 1
	}
	print(r)
	return 0
}

// Inside x == 3, x is 3.
// x = 3 -> 2, 3, 6
func knownLiteral(x int) int {
	if x == 3 {
		if x == 4 {
			print(1)
		} else {
			print(2)
		}
		if x < 5 {
			print(3)
		} else {
			print(4)
		}
		if 5 < x {
			print(5)
		} else {
			print(6)
		}
	}
	return 0
}

// An unsigned literal with its top bit set is not less than 5.
// x = 1 << 63 -> 2
func knownLiteralUnsigned(x uint) int {
	if x == 1<<63 {
		if x < 5 {
			print(1)
		} else {
			print(2)
		}
	}
	return 0
}

// Inside s == nil, s is nil.
// s = nil -> 2
func repeatedNil(s []int) int {
	if s == nil {
		if s != nil {
			print(1)
		} else {
			print(2)
		}
	}
	return 0
}

// Inside err == nil, err is nil.
// -> 2
func repeatedErrorNil(x int) int {
	var err error
	if x == 3 {
		err = errors.New("three")
	}
	if err == nil {
		if err != nil {
			print(1)
		} else {
			print(2)
		}
	}
	return 0
}
