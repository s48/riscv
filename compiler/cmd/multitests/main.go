// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Programs of more than one package, each compiled to its own object.
package multitests

import (
	"example.com/multi/initlib"
	"example.com/multi/initmid"
	"example.com/multi/lib"
)

// Calls, variables, methods, and procedure values across packages.
func crossCalls(n int) int {
	print(lib.Double(n))
	print(lib.Count)
	lib.Count = 20
	print(lib.Bump())
	p := &lib.Count
	*p += 1
	print(lib.Count)
	c := lib.CounterT{N: n}
	c.Add(1)
	print(c.Get())
	f := lib.Double
	print(lib.Apply(f, 3))
	g := c.Get
	print(g())
	print(lib.Apply(func(x int) int { return x + n }, 1))
	print(lib.Many(1, 2, 3, 4, 5, 6, 7, 8, 9, 10))
	return 0
}

// Packages are initialized after those they import: initlib, then
// initmid, then this one.
func init() {
	initlib.Order = initlib.Order*10 + 3
}

func importedInit() int {
	print(initlib.Start)
	print(initmid.MidStart)
	print(initlib.Order)
	return 0
}
