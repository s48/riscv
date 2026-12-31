// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Tests of loop unrolling (see transform's loop/unroll.go).  The
// instruction counts check which loops were unrolled, and in unrollExits
// that the copies of a loop share the code that follows it.

// Loops that are done zero, one and several times, with counters that go
// up and down, that are used after the loop, that wrap, and that are the
// second input of the test.
// n = 3 -> 3, 30, 1, 1203, 3, 9630, -1, 5, 6, 49, 210
func unrollCounters(n int) int {
	sum := n
	for i := 5; i < 5; i++ {
		sum = sum*10 + i
	}
	print(sum)
	i := 0
	for ; i < 1; i++ {
		sum = sum*10 + i
	}
	print(sum)
	print(i)
	sum = 0
	for i = 0; i < 3; i++ {
		sum = sum*10 + i + 1
		if i == 2 {
			sum = sum*10 - 27
		}
	}
	print(sum)
	print(i)
	sum = 0
	for i = 9; 0 <= i; i -= 3 {
		sum = sum*10 + i
	}
	print(sum)
	print(i + 2)
	// 250, 252, 254, 0, 2
	trips := 0
	for j := uint8(250); j != 4; j += 2 {
		trips++
		sum += int(j) * n
	}
	print(trips)
	trips = 0
	for j := 1<<63 - 2; 0 < j; j++ {
		trips += n
	}
	print(trips)
	sum = 0
	for j := uint(4); 0 < j; j-- {
		sum = sum*2 + int(j)
	}
	print(sum)
	sum = 0
	for j := range 5 {
		sum += n * j * 7
	}
	print(sum)
	return 0
}

// Finds 'x' in 'xs', from a loop with a return in it.
func unrollFind(xs *[6]int, x int) int {
	for i := 0; i < 6; i++ {
		if xs[i] == x {
			return i
		}
	}
	return -1
}

// Loops with a continue, with a break whose code uses values from the
// iteration that it is in, with a return, and with a break out of the
// loop that they are in.
// n = 3 -> 27, 41, 180, 46, 4, 45, 2, -1, 13, 11
func unrollExits(n int) int {
	xs := [6]int{n, 2 * n, 3 * n, 4 * n, 5 * n, 6 * n}
	sum := 0
	for i := 0; i < 6; i++ {
		if xs[i]%2 == 0 {
			continue
		}
		sum += xs[i]
	}
	print(sum)
	last := 0
	sum = 0
	for i := 0; i < 6; i++ {
		square := xs[i] * n
		if 40 < square {
			last = i
			sum = square
			print(square - i)
			print(square * i)
			print(square ^ n)
			break
		}
	}
	print(last)
	print(sum)
	print(unrollFind(&xs, 3*n))
	print(unrollFind(&xs, 1))
	count := 0
	total := 0
outer:
	for i := 0; i < 4; i++ {
		for j := 0; j < 5; j++ {
			if i*j == 2*n {
				break outer
			}
			total += i
			count++
		}
	}
	print(count)
	print(total)
	return 0
}

// Loops with breaks where what follows uses 'i' and 'sum' as they are at
// the start of an iteration, and where the code for the break calls a
// procedure that is made in the loop.
// n = 3 -> 3, 18, -15, 318, 324, 28, 2
func unrollBreaks(n int) int {
	xs := [6]int{n, 2 * n, 3 * n, 4 * n, 5 * n, 6 * n}
	sum := 0
	i := 0
	for ; i < 6; i++ {
		if xs[i] == 4*n {
			break
		}
		sum += xs[i]
	}
	print(i)
	print(sum)
	print(i - sum)
	total := 0
	for i = 0; i < 5; i++ {
		x := xs[i]
		weigh := func(y int) int {
			if y < x {
				return x*n + y
			}
			if y == x {
				return x ^ n
			}
			return y*n + x*total
		}
		if x == 3*n {
			print(weigh(n) + weigh(4*n))
			print(weigh(5*n) + weigh(n-1) - i)
			break
		}
		total += weigh(i)
	}
	print(total)
	print(i)
	return 0
}

// The loops of a 3x3 filter, which are both unrolled.
// n = 3 -> 195
func unrollFilter(n int) int {
	filter := [9]int{1, 2, 3, 4, 5, 6, 7, 8, 9}
	image := [9]int{n, 2, n, 4, n, 6, n, 8, n}
	sum := 0
	for y := 0; y < 3; y++ {
		for x := 0; x < 3; x++ {
			sum += filter[y*3+x] * image[y*3+x]
		}
	}
	print(sum)
	return 0
}

// Loops that can't be replaced by copies, as the counter's first value
// isn't the same each time, it doesn't always go up by the same amount, or
// there is a loop in it.
// n = 3 -> 123, 145, 24
func unrollNot(n int) int {
	i := 0
	if n < 4 {
		i = 1
	}
	sum := 0
	for ; i < 4; i++ {
		sum = sum*10 + i
	}
	print(sum)
	sum = 0
	for i := 1; i < 6; {
		sum = sum*10 + i
		if i%n == 1 && sum < 10 {
			i += 3
		} else {
			i++
		}
	}
	print(sum)
	sum = 0
	for i := 0; i < 4; i++ {
		for j := range n + 1 {
			sum += i ^ j
		}
	}
	print(sum)
	return 0
}

// Procedures made in an unrolled loop, each with the variables of its own
// iteration.
// n = 3 -> 0, 3, 6, 9
func unrollClosures(n int) int {
	var fs [4]func() int
	for i := 0; i < 4; i++ {
		x := i * n
		fs[i] = func() int { return x }
	}
	for i := 0; i < 4; i++ {
		print(fs[i]())
	}
	return 0
}

// The largest number of times that this loop can be done and be unrolled.
func unrollLimit(n int) int {
	sum := 0
	for i := 0; i < 60; i++ {
		sum = (sum ^ n) * i
	}
	print(sum)
	return 0
}

// The same loop, done once more, which isn't replaced by copies.
func unrollOverLimit(n int) int {
	sum := 0
	for i := 0; i < 61; i++ {
		sum = (sum ^ n) * i
	}
	print(sum)
	return 0
}

// The largest number of times that this loop can be done and be unrolled,
// counting the code that makes the closures.
// n = 3 -> 37, 33, 37, 41
func unrollClosureLimit(n int) int {
	var fs [4]func() int
	for i := 0; i < 21; i++ {
		x := i * n
		y := i ^ n
		fs[i&3] = func() int { return x - y }
	}
	for i := 0; i < 4; i++ {
		print(fs[i]())
	}
	return 0
}

// The same loop, done once more, which isn't replaced by copies.
// n = 3 -> 37, 41, 37, 41
func unrollOverClosureLimit(n int) int {
	var fs [4]func() int
	for i := 0; i < 22; i++ {
		x := i * n
		y := i ^ n
		fs[i&3] = func() int { return x - y }
	}
	for i := 0; i < 4; i++ {
		print(fs[i]())
	}
	return 0
}

// Loops where some of the code that is moved out of the loop jumps to
// other code that is.  In the first the code that is jumped to uses 'sum',
// which the code with the jump doesn't.  In the second the code at the two
// labels jumps to each other, and each uses a value from the loop that the
// other doesn't.
// n = 3 -> 2, 9, 9, 14, 15, 20, 21, 26, 27, 32, 33
func unrollLifts(n int) int {
	xs := [6]int{n, 2 * n, 3 * n, 4 * n, 5 * n, 6 * n}
	sum := 0
	for i := 0; i < 6; i++ {
		if xs[i] == 3*n {
			print(i)
			break
		}
		sum += xs[i]
	}
	print(sum)
	total := 0
	x := 0
	y := 0
	for i := 0; i < 5; i++ {
		x = xs[i] ^ total
		y = x*n + i
		if x%5 == 1 {
			goto addX
		}
		if x%7 == 6 {
			goto addY
		}
		total += x
	}
	print(total)
	return 0
addX:
	total += x
	print(total)
	if 30 < total {
		return 0
	}
addY:
	total += y
	print(total)
	goto addX
}
