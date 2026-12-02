// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import "errors"

// Errors, which the compiler represents natively (see errorType in
// the compiler's type.go).

// A package-level error, as the TLS code has.  It is set by errorValues
// rather than by an initializer, as an initializer would add an
// initialization procedure to this package, which would change the
// instruction counts of other tests.
var errSentinel error

func mayFail(n int) error {
	if n < 0 {
		return errors.New("negative")
	}
	if n == 0 {
		return errSentinel
	}
	return nil
}

func divide(a int, b int) (int, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	return a / b, nil
}

type errorHolderT struct {
	err  error
	code int
}

// n = 3 -> 1, 1, 8, 110, 1, 0, 4, 1, 16, 100, 2, 1
func errorValues(n int) int {
	errSentinel = errors.New("sentinel")
	err := mayFail(n)
	printBool(err == nil)
	err = mayFail(-n)
	printBool(err != nil)
	print(len(err.Error()))
	print(int(err.Error()[0]))
	printBool(mayFail(0) == errSentinel)
	printBool(mayFail(-1) == mayFail(-1))
	q, err := divide(12, n)
	print(q)
	printBool(err == nil)
	_, err = divide(1, 0)
	print(len(err.Error()))
	holder := errorHolderT{err: err, code: n}
	print(int(holder.err.Error()[0]))
	errs := []error{nil, errSentinel, err}
	count := 0
	for _, e := range errs {
		if e != nil {
			count++
		}
	}
	print(count)
	var none error
	printBool(none == nil)
	return 0
}
