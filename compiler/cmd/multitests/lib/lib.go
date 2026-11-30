// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// A package that multitests imports, compiled separately and linked with
// it.  Its variables have static values, as imported packages'
// initialization is not run yet.
package lib

var Count = 10
var hidden = 3

type CounterT struct {
	N int
}

func (c *CounterT) Add(k int) {
	c.N += k + hidden
}

func (c CounterT) Get() int {
	return c.N
}

// helper is unexported and called once, so it is inlined.
func helper(x int) int {
	return x + 1
}

func Double(x int) int {
	return 2 * helper(x-1)
}

func Bump() int {
	Count++
	return Count
}

func Apply(f func(int) int, x int) int {
	return f(x)
}

// Ten arguments, the last three on the stack.
func Many(a int, b int, c int, d int, e int, f int, g int, h int, i int, j int) int {
	return a + 2*b + 3*c + 4*d + 5*e + 6*f + 7*g + 8*h + 9*i + 10*j
}
