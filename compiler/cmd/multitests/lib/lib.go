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

// CounterT embedded, so that WrappedT has its promoted methods.
type WrappedT struct {
	Tag int
	CounterT
}

func ApplyCounter(f func(*CounterT) int, c *CounterT) int {
	return f(c)
}

func ApplyWrapped(f func(*WrappedT) int, w *WrappedT) int {
	return f(w)
}

// Uses the same method expression as the package that imports this one.
func GetThroughValue(c *CounterT) int {
	return ApplyCounter((*CounterT).Get, c)
}

// Embeds a pointer, so that a forwarder for a promoted method loads it.
type PointingT struct {
	Tag int
	*WrappedT
}

func ApplyPointing(f func(PointingT) int, p PointingT) int {
	return f(p)
}

// Takes ten words, with its receiver, so that a forwarder for it moves
// some of them on the stack.
func (c *CounterT) Weigh(
	a int,
	b int,
	d int,
	e int,
	f int,
	g int,
	h int,
	i int,
	j int,
) int {
	return c.N + a + 2*b + 3*d + 4*e + 5*f + 6*g + 7*h + 8*i + 9*j
}

func ApplyWeigh(
	f func(*CounterT, int, int, int, int, int, int, int, int, int) int,
	c *CounterT,
) int {
	return f(c, 1, 2, 3, 4, 5, 6, 7, 8, 9)
}

// These call themselves, so that they aren't inlined.

// Reads p's data, and passes p only to itself.
func ReadDeep(p *[2]int, n int) int {
	if n == 0 {
		return p[0]
	}
	return ReadDeep(p, n-1) + p[1]
}

// Writes p's data.
func WriteDeep(p *[2]int, n int) {
	if n == 0 {
		p[0] = 6
	} else {
		WriteDeep(p, n-1)
	}
}

type FilterT struct {
	Stride int16
	Offset int32
	Scale  int64
}

var filterLimits = [2]int{-100, 1000}

// Filter and filterRow are too large to be inlined, so that a package that
// calls Filter with known values has a copy of it, and, as that passes
// 'step' on, one of filterRow too, which it can't refer to in its source.
// There are two calls of filterRow so that it isn't inlined here.
func Filter(filter *FilterT, xs []int, rows int, step int) int {
	total := 0
	width := len(xs) / rows
	for row := 0; row < rows; row++ {
		value := filterRow(filter, xs, row*width, width, step) -
			filterRow(filter, xs, 0, row, step)
		if value < filterLimits[0] {
			value = filterLimits[0]
		} else if filterLimits[1] < value {
			value = filterLimits[1]
		}
		total = total*int(filter.Scale) + value
		total ^= row * int(filter.Stride)
	}
	return total
}

func filterRow(filter *FilterT, xs []int, start int, width int, step int) int {
	total := 0
	for i := 0; i < width; i += step {
		x := xs[start+i] + int(filter.Offset)
		if x < 0 {
			total -= x * int(filter.Scale)
		} else {
			total += x / int(filter.Scale)
		}
		if step == 1 {
			total ^= i
		} else {
			total ^= i * step
		}
	}
	return total
}
