// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// An imported package that needs initialization: Start's initializer is
// code, and there is an init function.  It imports nothing, so it is
// initialized first.
package initlib

var Start = twice(4)

// Each package's init function adds a digit, to show the order in which
// they run.
var Order int

func twice(x int) int {
	return 2 * x
}

func init() {
	Order = Order*10 + 1
}
