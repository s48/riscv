// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package initerror

import "example.com/multi/initlib"

// initlib needs initialization, which is not run yet for imported
// packages.
func importedInit() int {
	print(initlib.Start)
	return 0
}
