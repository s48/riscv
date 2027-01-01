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

// Method expressions of another package's methods as values, whose
// forwarders are made once for the program, one of them also used by
// lib, two for promoted methods, one through an embedded pointer, and
// one for a method with arguments on the stack.
func crossForwarders(n int) int {
	c := lib.CounterT{N: n}
	print(lib.ApplyCounter((*lib.CounterT).Get, &c))
	print(lib.GetThroughValue(&c))
	w := lib.WrappedT{Tag: 1, CounterT: lib.CounterT{N: n + 1}}
	print(lib.ApplyWrapped((*lib.WrappedT).Get, &w))
	p := lib.PointingT{Tag: 2,
		WrappedT: &lib.WrappedT{Tag: 3, CounterT: lib.CounterT{N: n + 2}}}
	print(lib.ApplyPointing(lib.PointingT.Get, p))
	print(lib.ApplyWeigh((*lib.CounterT).Weigh, &c))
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

var crossRead = [2]int{1, 2}
var crossWritten = [2]int{1, 2}

// Package variables whose addresses are passed to another package's
// procedures, one that only reads the data, so that crossRead is
// constant, and one that writes it.
func crossConstants(n int) int {
	print(lib.ReadDeep(&crossRead, n))
	print(crossRead[1])
	lib.WriteDeep(&crossWritten, n)
	print(crossWritten[0])
	return 0
}

var crossFilters = [2]lib.FilterT{
	{Stride: 1, Offset: -20, Scale: 3},
	{Stride: 2, Offset: 7, Scale: -2},
}

// Another package's procedures specialized to values known here (see
// specialize.go in the compiler).
func crossSpecialized(n int) int {
	xs := make([]int, 24)
	for i := range xs {
		xs[i] = i*n - i*i
	}
	print(lib.Filter(&crossFilters[0], xs, 4, 1))
	print(lib.Filter(&crossFilters[1], xs, 4, 1))
	print(lib.Filter(&crossFilters[1], xs, n, 1))
	filter := lib.FilterT{Stride: 3, Offset: int32(n), Scale: 5}
	print(lib.Filter(&filter, xs, 2, n))
	return 0
}
