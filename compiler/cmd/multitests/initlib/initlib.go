// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// An imported package that needs initialization, which is not supported
// yet.
package initlib

var Start = twice(4)

func twice(x int) int {
	return 2 * x
}
