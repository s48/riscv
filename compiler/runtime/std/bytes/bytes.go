// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package bytes is the compiler's version of the standard library's
// bytes package, which the compiler uses in its place (see
// substitutePackages in the compiler's compiler.go).  It has only the
// functions that the TLS code uses, written in the compiler's subset,
// with the standard names and signatures.
package bytes

// Equal reports whether a and b have the same length and bytes.  A nil
// slice equals an empty one.
func Equal(a []byte, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
