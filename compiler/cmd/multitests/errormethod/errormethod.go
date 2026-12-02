// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// A type with an Error method, which the compiler refuses, as
// errors.New has to be the only way to make an error.  It is a package
// of its own, as the compiler refuses the whole package.
package errormethod

type myErrorT struct {
	code int
}

func (e *myErrorT) Error() string {
	return "mine"
}

func errorMethod(n int) int {
	var err error = &myErrorT{n}
	return len(err.Error())
}
