// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package errors is the compiler's version of the standard library's
// errors package, which the compiler uses in its place (see
// substitutePackages in the compiler's compiler.go).  It has only New.
//
// The compiler has no interfaces.  It gives Go's built-in error type
// the representation of New's result, a pointer to an errorString, so
// that an error's Error method is just its errorString's message (see
// errorType in the compiler's type.go).  The front end refuses any
// Error method outside this package, so New is the only way to make an
// error.
package errors

// The message must stay the first field: an error's message is read
// from the start of the record that the error points to.
type errorString struct {
	s string
}

func (e *errorString) Error() string {
	return e.s
}

// New returns an error whose message is 'text'.  Each call makes a
// distinct error, even if the texts are the same.
func New(text string) error {
	return &errorString{text}
}
