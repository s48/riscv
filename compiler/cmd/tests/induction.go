// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Loops whose indexes are induction variables (see transform's
// loop/induction.go).  These are run without runtime checks, which is
// when the index primops are linear arithmetic.

// A slice of 'n' bytes, 1, 2, 3, ...
func inductionBytes(n int) []byte {
	s := make([]byte, n)
	for i := range n {
		s[i] = byte(i + 1)
	}
	return s
}

// n = 10 -> 55, 385
func inductionSlice(n int) int {
	s := inductionBytes(n)
	sum := 0
	for i := 0; i < n; i++ {
		sum += int(s[i])
	}
	print(sum)
	words := make([]int, n)
	for i := 0; i < n; i++ {
		words[i] = int(s[i]) * int(s[i])
	}
	sum = 0
	for i := 0; i < n; i++ {
		sum += words[i]
	}
	print(sum)
	return 0
}

// Two slices with one index, and the indexes offset by a parameter and
// by a constant.
// n = 10, k = 3 -> 385, 49, 45
func inductionOffsets(n int, k int) int {
	x := inductionBytes(n)
	y := inductionBytes(n)
	dot := 0
	for i := 0; i < n; i++ {
		dot += int(x[i]) * int(y[i])
	}
	print(dot)
	sum := 0
	for i := 0; i < n-k; i++ {
		sum += int(x[i+k])
	}
	print(sum)
	sum = 0
	for i := 1; i < n; i++ {
		sum += int(x[i-1])
	}
	print(sum)
	return 0
}

// Indexes that are scaled, and loops that step by more than one or count
// down.
// n = 10 -> 25, 30, 55, 15, 880
func inductionSteps(n int) int {
	s := inductionBytes(n)
	sum := 0
	for i := 0; i < n/2; i++ {
		sum += int(s[2*i])
	}
	print(sum)
	sum = 0
	for i := 0; i < n/2; i++ {
		sum += int(s[i<<1+1])
	}
	print(sum)
	sum = 0
	for i := n - 1; 0 <= i; i-- {
		sum += int(s[i])
	}
	print(sum)
	sum = 0
	for i := 1; i < n; i += 3 {
		sum += int(s[i])
	}
	print(sum)
	// A value that is printed, not used as an index.
	sum = 0
	for i := 0; i < n; i++ {
		sum += (i + n) * (i + 1)
	}
	print(sum)
	return 0
}

// The index used after the loop, which a break leaves.
// n = 10 -> 6, 7, 3
func inductionAfter(n int) int {
	s := inductionBytes(n)
	i := 0
	for ; i < n; i++ {
		if s[i] == 7 {
			break
		}
	}
	print(i)
	print(int(s[i]))
	// A jump back that doesn't change the index: each element is
	// halved until it is even.
	t := inductionBytes(4)
	steps := 0
	for j := 0; j < len(t); {
		if t[j]%2 == 1 {
			t[j] /= 2
			steps++
			continue
		}
		j++
	}
	print(steps)
	return 0
}

// An array, and nested loops.
// n = 4 -> 30, 64, 84
func inductionNested(n int) int {
	var a [8]int
	for i := range 8 {
		a[i] = i + 1
	}
	sum := 0
	for i := 0; i < n; i++ {
		sum += a[i] * a[i]
	}
	print(sum)
	grid := make([]int, n*n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			grid[i*n+j] = i + j + 1
		}
	}
	sum = 0
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			sum += grid[i*n+j]
		}
	}
	print(sum)
	sum = 0
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			if i == j {
				sum += grid[i*n+j] * grid[i*n+j]
			}
		}
	}
	print(sum)
	return 0
}

// An int32 index wraps at 32 bits, so it is left alone.
// n = 10 -> 55, 2147483647
func inductionInt32(n int) int {
	s := inductionBytes(n)
	sum := 0
	for i := int32(0); i < int32(n); i++ {
		sum += int(s[i])
	}
	print(sum)
	last := int32(0)
	for i := int32(2147483640); 0 < i; i++ {
		last = i
	}
	print(int(last))
	return 0
}

// Values that aren't adds of a base and an index: products, shifts,
// a parameter subtracted from the index, and the index added to a
// multiple of itself.  These are stepped by adding to them.
// n = 10, k = 3 -> 360, 16, 112, 1650
func inductionNotAdds(n int, k int) int {
	sum := 0
	for i := 0; i < n; i++ {
		sum += i * 8
	}
	print(sum)
	sum = 0
	for i := n; 0 < i; i -= 2 {
		sum ^= i << 3
	}
	print(sum)
	x := inductionBytes(n)
	sum = 0
	for i := k; i < n; i++ {
		sum += int(x[i-k]) * (i - k)
	}
	print(sum)
	sum = 0
	for i := 0; i < n; i++ {
		sum += (i*4 + i) * int(x[i])
	}
	print(sum)
	return 0
}

// Loop tests that are replaced by tests of a reduced value (see
// transform's loop/test_replacement.go): i <= n, counting down to zero,
// i != n, a step of two that passes n, an index that goes down as 'i'
// goes up, and loops that run zero times, one with a negative bound.
// The last loop uses 'i' as a value, so its test is left alone.  The
// bounds are computed before the loops, as a bound such as n-1 in the
// loop's condition is computed in the loop.
// n = 10, k = -3 -> 55, 55, 55, 25, 220, 0, 0, 145
func inductionTests(n int, k int) int {
	x := inductionBytes(n + 1)
	m := n - 1
	sum := 0
	for i := 0; i <= m; i++ {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := n - 1; 0 <= i; i-- {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i != n; i++ {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < m; i += 2 {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < n; i++ {
		sum += int(x[n-1-i]) * int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < n-n; i++ {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < k; i++ {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < n; i++ {
		sum += int(x[i]) + i + i
	}
	print(sum)
	return 0
}

// Loops whose bounds and index offsets are computed in the loop and
// moved out of it by loop-invariant code motion (see transform's
// loop/licm.go), after which their tests are replaced as in
// inductionTests: bounds n-1 written in the loops' conditions, an index
// n-1-i, and an index b*k+d in an inner loop over d, in which b*k
// doesn't change, as in FullyConnected.
// n = 10, k = 3 -> 55, 25, 220, 21
func inductionHoisted(n int, k int) int {
	x := inductionBytes(n + 1)
	sum := 0
	for i := 0; i <= n-1; i++ {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < n-1; i += 2 {
		sum += int(x[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < n; i++ {
		sum += int(x[n-1-i]) * int(x[i])
	}
	print(sum)
	sum = 0
	for b := 0; b < 2; b++ {
		for d := 0; d < k; d++ {
			sum += int(x[b*k+d])
		}
	}
	print(sum)
	return 0
}

// Loops with their tests at the bottom, after the increment, so that
// the tests are of the incremented value: counting up, counting down to
// zero, i != n, a step of two, and unsigned indexes.  The first
// unsigned loop has a zero bound, and must stop after one iteration; its
// value u*3 + 1 is unsigned, so a limit computed from 0 - 1 would wrap.
// The bounds are computed before the loops, as in inductionTests.
// n = 10, z = 0 -> 55, 55, 55, 25, 1, 55
func inductionBottom(n int, z uint) int {
	x := inductionBytes(n + 1)
	m := n - 1
	sum := 0
	i := 0
	for {
		sum += int(x[i])
		i++
		if n <= i {
			break
		}
	}
	print(sum)
	sum = 0
	i = m
	for {
		sum += int(x[i])
		i--
		if i < 0 {
			break
		}
	}
	print(sum)
	sum = 0
	i = 0
	for {
		sum += int(x[i])
		i++
		if i == n {
			break
		}
	}
	print(sum)
	sum = 0
	i = 0
	for {
		sum += int(x[i])
		i += 2
		if m <= i {
			break
		}
	}
	print(sum)
	sum = 0
	var u uint
	for {
		sum += int(u*3 + 1)
		u++
		if z <= u {
			break
		}
	}
	print(sum)
	sum = 0
	u = 0
	for {
		sum += int(x[u])
		u++
		if u == uint(n) {
			break
		}
	}
	print(sum)
	return 0
}

// Indexes multiplied by a variable, so that the reduced values go up by
// a variable.  The loops' tests can't be replaced by tests of these, as
// the variable might be negative or zero.  If it is zero the values
// don't change, and the loops must still stop.
// n = 10, k = 3, z = 0
func inductionVariable(n int, k int, z int) int {
	inductionFactor(n, k)
	inductionFactor(n, z)
	inductionFactor(n, -k)
	return 0
}

// The indexes of 'x' are within 9*k of 32.
func inductionFactor(n int, k int) {
	x := inductionBytes(64)
	words := make([]int, 64)
	for i := range words {
		words[i] = i * i
	}
	sum := 0
	for i := 0; i < n; i++ {
		sum += int(x[32+i*k]) * i
	}
	print(sum)
	// The value goes up by k times the size of an element.
	sum = 0
	for i := 0; i < n; i++ {
		sum += words[k*i+32]
	}
	print(sum)
	// Subtracted, with a start that isn't a literal.
	sum = 0
	for i := n / 3; i < n; i++ {
		sum += words[32-i*k]
	}
	print(sum)
	// Counting down by twos.
	sum = 0
	for i := n - 1; 0 <= i; i -= 2 {
		sum += words[32+i*k]
	}
	print(sum)
	// Multiplied by constants before and after 'k'.
	sum = 0
	for i := 0; i < n; i++ {
		sum ^= (i * 5) * k
		sum += (i * k) << 4
	}
	print(sum)
	// Sums, whose coefficients are 2*k and k+1.  The second isn't a
	// constant times a variable.
	sum = 0
	for i := 0; i < n; i++ {
		sum += (i*k + k*i) * i
		sum ^= i*k + i
	}
	print(sum)
	// Two factors.
	sum = 0
	for i := 0; i < n; i++ {
		sum ^= i * k * n
	}
	print(sum)
	// The factor changes in an outer loop.
	sum = 0
	for j := 0; j < 3; j++ {
		for i := 0; i < n/2; i++ {
			sum += words[32+i*(k-j)] * i
		}
	}
	print(sum)
	// Two jumps back, with different steps.  No element of 'x' is zero;
	// the break keeps the loop's test at the top, as otherwise both of the
	// jumps are to a copy of the test, which has the only jump back.
	sum = 0
	for i := 0; i < n; {
		if x[i] == 0 {
			break
		}
		sum += words[32+i*k]
		if x[i]&3 == 0 {
			i += 3
			continue
		}
		i++
	}
	print(sum)
	// Used after the loop.
	last := 0
	for i := 0; i < n; i++ {
		last = i * k
		if 10 < last*last {
			break
		}
	}
	print(last)
}
