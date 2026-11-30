// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// A package that imports initlib, so that initlib is initialized first,
// and whose initialization uses initlib's.
package initmid

import "example.com/multi/initlib"

var MidStart = initlib.Start + 1

func init() {
	initlib.Order = initlib.Order*10 + 2
}
