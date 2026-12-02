// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package strconv is the compiler's version of the standard library's
// strconv package, which the compiler uses in its place (see
// substitutePackages in the compiler's compiler.go).  It has only Itoa,
// for messages that include integers, written in the compiler's subset.
package strconv

// Itoa returns the decimal representation of i.
func Itoa(i int) string {
	var digits [20]byte // enough for any int64, with its sign
	at := len(digits)
	// The magnitude, as an unsigned value, which is right even for the
	// most negative int, whose negation overflows back to itself.
	magnitude := uint64(i)
	if i < 0 {
		magnitude = uint64(-i)
	}
	for {
		at--
		digits[at] = byte('0' + magnitude%10)
		magnitude /= 10
		if magnitude == 0 {
			break
		}
	}
	if i < 0 {
		at--
		digits[at] = '-'
	}
	return string(digits[at:])
}
