// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package slices is the compiler's version of the standard library's
// slices package, which the compiler uses in its place (see
// substitutePackages in the compiler's compiler.go).  It has only the
// functions that the TLS code uses, written in the compiler's subset.
// The standard ones are generic, and the subset has no generics, so
// these are for the element types that the TLS code uses.
package slices

// Concat returns a new slice with the bytes of each of 'slices', one
// after another.  As in the standard version, the result is nil if
// there are no bytes.  The TLS code calls it with a slice of slices,
// as Concat(x...).
func Concat(slices ...[]byte) []byte {
	total := 0
	for _, s := range slices {
		total += len(s)
	}
	if total == 0 {
		return nil
	}
	result := make([]byte, 0, total)
	for _, s := range slices {
		result = append(result, s...)
	}
	return result
}
