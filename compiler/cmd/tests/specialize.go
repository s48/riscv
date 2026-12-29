// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Specializing procedures to the values that their callers know (see
// ../../specialize.go).

var specialA = [3]int{3, 10, 2}
var specialSameAsA = [3]int{3, 10, 2}
var specialB = [3]int{5, 20, 3}
var specialC = [3]int{7, 30, 3}
var specialD = [3]int{9, 40, 3}
var specialE = [3]int{11, 50, 3}
var specialF = [3]int{13, 60, 3}
var specialChanged = [3]int{3, 10, 2}

// Too large to be inlined, and uses all of its parameters in a loop.
func specialSum(weights *[3]int, xs []int, n int) int {
	total := 0
	for i := 0; i < n; i++ {
		x := xs[i] * weights[0]
		if x < weights[1] {
			total += x / weights[2]
		} else if x < 2*weights[1] {
			total -= x % weights[2]
		} else {
			total = total*weights[2] + x
		}
	}
	return total
}

func specialData(n int) []int {
	xs := make([]int, 8)
	for i := range xs {
		xs[i] = n + i*i
	}
	return xs
}

// The first two calls pass the same values, and share a copy.  The next
// two pass the variable that is changed, whose values can't be built in.
// n = 3 -> 2686, 2686, 2686, 3240
func specialShared(n int) int {
	xs := specialData(n)
	print(specialSum(&specialA, xs, 8))
	print(specialSum(&specialSameAsA, xs, 8))
	print(specialSum(&specialChanged, xs, 8))
	specialChanged[0] = n + 1
	print(specialSum(&specialChanged, xs, 8))
	return 0
}

// More sets of values than there can be copies, so the calls share one with
// what they agree on, which is the last weight and the length.
func specialMany(n int) int {
	xs := specialData(n)
	print(specialSum(&specialB, xs, 8))
	print(specialSum(&specialC, xs, 8))
	print(specialSum(&specialD, xs, 8))
	print(specialSum(&specialE, xs, 8))
	print(specialSum(&specialF, xs, 8))
	return 0
}

// The same, but the calls agree on nothing.
func specialNoneShared(n int) int {
	xs := specialData(n)
	print(specialSum(&specialA, xs, 4))
	print(specialSum(&specialB, xs, 5))
	print(specialSum(&specialC, xs, 6))
	print(specialSum(&specialD, xs, 7))
	print(specialSum(&specialE, xs, 8))
	return 0
}

// Calls itself with a depth that is known once its own is, and each known
// depth makes the loop smaller, so that only the limit on the number of
// copies ends the copying.
func specialDeep(weights *[3]int, xs []int, depth int) int {
	total := depth
	for i := 0; i < depth; i++ {
		total = total*weights[2] + xs[i]/weights[0]
		if weights[1] < total {
			total -= weights[1]
		}
		if depth%2 == 0 {
			total ^= i
		}
	}
	if depth == 0 {
		return weights[1]
	}
	return total + specialDeep(weights, xs, depth-1)
}

func specialRecursive(n int) int {
	xs := specialData(n)
	print(specialDeep(&specialA, xs, 8))
	print(specialDeep(&specialA, xs, n))
	return 0
}

type specialFilterT struct {
	scale  int32
	offset int8
	small  uint16
}

var specialFilter = specialFilterT{scale: -3, offset: -5, small: 65535}

// The receiver stays, although its values are built in.
func (filter *specialFilterT) apply(xs []int, step int) int {
	total := 0
	for i := 0; i < len(xs); i += step {
		x := xs[i]*int(filter.scale) + int(filter.offset)
		if x < -int(filter.small) {
			total += 1
		} else {
			total += x * step
		}
		total ^= i * int(filter.small)
	}
	return total
}

func specialMethod(n int) int {
	xs := specialData(n)
	print(specialFilter.apply(xs, 1))
	print(specialFilter.apply(xs, 3))
	print(specialFilter.apply(xs, n))
	other := specialFilterT{scale: int32(n), offset: 2, small: 1}
	print(other.apply(xs, 1))
	f := specialFilter.apply
	print(f(xs, 1))
	return 0
}

// A procedure that is also used as a value is still needed itself.
func specialValue(n int) int {
	xs := specialData(n)
	f := specialSum
	if n < 0 {
		f = nil
	}
	print(specialSum(&specialA, xs, 8))
	print(f(&specialB, xs, 8))
	return 0
}

// Passes 'mode' on to another, where it is known only in the copy.  There
// are two calls so that it isn't inlined.
func specialOuter(weights *[3]int, scale int, mode int) int {
	total := 0
	for i := 0; i < 4; i++ {
		total = total*scale + specialMode(mode, 5+i) - specialMode(mode, i)
		if weights[1]*scale < total {
			total -= weights[0] * i
		} else {
			total += scale * i
		}
		total ^= weights[2] + scale
	}
	return total
}

func specialNested(n int) int {
	print(specialOuter(&specialA, 2, 1))
	print(specialOuter(&specialB, -1, 2))
	print(specialOuter(&specialB, n, n))
	return 0
}

func specialMode(mode int, n int) int {
	total := 1
	for i := 0; i < n; i++ {
		if mode == 0 {
			total += i
		} else if mode == 1 {
			total = total*n + i*i
		} else if mode == 2 {
			total = total ^ (i * n)
		} else {
			total = total/mode - i%mode
		}
	}
	return total
}

// Only the code for one mode is left in the one copy, which the size of the
// code shows.  It includes the original, which nothing calls any more.
// n = 5 -> 11, 16
func specialSize(n int) int {
	print(specialMode(0, n))
	print(specialMode(0, n+1))
	return 0
}

// A known length makes a loop no smaller, so there is no copy.
// n = 3 -> 3, 44
func specialUseless(n int) int {
	xs := specialData(n)
	print(specialTotal(xs, 5))
	print(specialTotal(xs, 8))
	return 0
}

func specialTotal(xs []int, count int) int {
	total := 0
	for i := 0; i < count; i++ {
		x := xs[i]
		if x%2 == 0 {
			total += x
		} else if x%3 == 0 {
			total -= x
		} else {
			total ^= x + i
		}
	}
	return total
}
