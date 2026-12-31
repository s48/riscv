// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Tests of unrolling loops whose number of iterations isn't known (see
// transform's loop/unroll_groups.go).  Each loop is done with every number
// of iterations from zero to 20, as what matters is how many are left over
// from the groups.

// Each result is mixed into the ones before it, so that a missing,
// repeated, or misplaced iteration changes the final one.
func groupMix(sum int, value int) int {
	return sum*31 + value
}

func groupUp(xs []int32, start int, count int) int {
	sum := 0
	for i := 0; i < count; i++ {
		sum = groupMix(sum, int(xs[start+i]))
	}
	return sum
}

func groupDown(xs []int32, count int) int {
	sum := 0
	for i := count - 1; 0 <= i; i-- {
		sum = groupMix(sum, int(xs[i]))
	}
	return sum
}

func groupByThree(xs []int32, count int) int {
	sum := 0
	for i := 0; i < count; i += 3 {
		sum = groupMix(sum, int(xs[i]))
	}
	return sum
}

func groupStore(to []int32, from []int32, count int) {
	for i := 0; i < count; i++ {
		to[i+1] = from[i] + int32(i)
	}
}

// The test isn't at the top or the bottom.
func groupMiddle(xs []int32, count int) int {
	sum := 0
	i := 0
	for {
		sum = groupMix(sum, int(xs[i]))
		i++
		if count <= i {
			break
		}
		sum += i
	}
	return sum
}

// n = 3 -> 3144681697925056682, 6761277898518071705, -1553046611183983922,
// -3409867373980504913, -4453634672480091637
func groupCounts(n int) int {
	xs := factorSlice(n, 64)
	ys := factorSlice(n+1, 64)
	sum := 0
	for count := 0; count <= 20; count++ {
		sum = groupMix(sum, groupUp(xs, n, count))
	}
	print(sum)
	for count := 0; count <= 20; count++ {
		sum = groupMix(sum, groupDown(xs, count))
	}
	print(sum)
	for count := 0; count <= 40; count++ {
		sum = groupMix(sum, groupByThree(xs, count))
	}
	print(sum)
	for count := 0; count <= 20; count++ {
		groupStore(ys, xs, count)
		sum = groupMix(sum, groupUp(ys, 0, 24))
	}
	print(sum)
	for count := 0; count <= 20; count++ {
		sum = groupMix(sum, groupMiddle(xs, count))
	}
	print(sum)
	return 0
}

// Leaves the loop early, in two ways, or not at all.
func groupFind(xs []int32, count int, x int32, y int32) int {
	sum := 0
	for i := 0; i < count; i++ {
		if xs[i] == x {
			return groupMix(sum, i)
		}
		sum = groupMix(sum, int(xs[i]))
		if xs[i] == y {
			sum += 1000
			break
		}
	}
	return sum
}

// n = 3 -> -4884764501949010444
func groupExits(n int) int {
	xs := make([]int32, 24)
	for i := range xs {
		xs[i] = int32(i * n)
	}
	sum := 0
	for count := 0; count <= 20; count++ {
		for x := 0; x <= 21; x++ {
			sum = groupMix(sum, groupFind(xs, count, int32(x*n), -1))
			sum = groupMix(sum, groupFind(xs, count, -1, int32(x*n)))
		}
	}
	print(sum)
	return 0
}

func groupInts(start int, limit int) int {
	sum := 0
	for i := start; i < limit; i++ {
		sum = groupMix(sum, i)
	}
	return sum
}

func groupIntsDown(start int, limit int) int {
	sum := 0
	for i := start; limit < i; i-- {
		sum = groupMix(sum, i)
	}
	return sum
}

func groupUnsigned(start uint, limit uint) int {
	sum := 0
	for u := start; u < limit; u++ {
		sum = groupMix(sum, int(u))
	}
	return sum
}

func groupUnsignedDown(start uint, limit uint) int {
	sum := 0
	for u := start; limit < u; u-- {
		sum = groupMix(sum, int(u))
	}
	return sum
}

// This wraps around and goes on if stepping 'i' goes past the largest
// integer, so the number of iterations is limited as well.
func groupWraps(start int, limit int, most int) int {
	sum := 0
	done := 0
	for i := start; i < limit; i += 3 {
		sum = groupMix(sum, i)
		done++
		if sum&1023 == 1023 || most*done == 60 {
			break
		}
	}
	return groupMix(sum, done)
}

// Loops over integers that are close to the smallest or the largest one, so
// that subtracting from the limit wraps around.
// n = 3 -> 8853886346823677278, 3999409952960251198, 9115087265670687176,
// 6132466277979062245
func groupEdges(n int) int {
	smallest := -1 << 63
	largest := 1<<63 - 1
	sum := 0
	for count := 0; count <= 20; count++ {
		sum = groupMix(sum, groupInts(smallest, smallest+count))
		sum = groupMix(sum, groupInts(smallest+n, smallest+count))
		sum = groupMix(sum, groupInts(largest-count, largest))
		sum = groupMix(sum, groupInts(-count, n))
	}
	print(sum)
	for count := 0; count <= 20; count++ {
		sum = groupMix(sum, groupIntsDown(largest, largest-count))
		sum = groupMix(sum, groupIntsDown(largest-n, largest-count))
		sum = groupMix(sum, groupIntsDown(smallest+count, smallest))
		sum = groupMix(sum, groupIntsDown(n, -count))
	}
	print(sum)
	for count := uint(0); count <= 20; count++ {
		sum = groupMix(sum, groupUnsigned(0, count))
		sum = groupMix(sum, groupUnsigned(^count, ^uint(0)))
		sum = groupMix(sum, groupUnsigned(uint(largest)-5, uint(largest)-5+count))
		sum = groupMix(sum, groupUnsignedDown(count, 0))
		sum = groupMix(sum, groupUnsignedDown(^uint(0), ^count))
	}
	print(sum)
	for count := 0; count <= 40; count++ {
		sum = groupMix(sum, groupWraps(largest-count, largest-n%2, n))
		sum = groupMix(sum, groupWraps(smallest, smallest+count, n))
	}
	print(sum)
	return 0
}

func groupNotEqual(xs []int32, start int, limit int) int {
	sum := 0
	for i := start; i != limit; i++ {
		sum = groupMix(sum, int(xs[i]))
	}
	return sum
}

func groupNotEqualDown(xs []int32, start int, limit int) int {
	sum := 0
	for i := start; i != limit; i-- {
		sum = groupMix(sum, int(xs[i]))
	}
	return sum
}

// Seven iterations, which isn't enough for a group and another iteration.
func groupSeven(xs []int32, start int) int {
	sum := 0
	for i := start; i < start+7; i++ {
		sum = groupMix(sum, int(xs[i]))
	}
	return sum
}

// This ends when 'i' wraps around to the largest integer.
func groupAway(start int, limit int) int {
	sum := 0
	for i := start; i < limit; i-- {
		sum = groupMix(sum, i)
	}
	return sum
}

// Loops with tests that can't be used to unroll them in groups, or with too
// few iterations for a group of eight.
// n = 3 -> -5337736184570230180, -5564763521385352657, 3259208065547967423
func groupNot(n int) int {
	xs := factorSlice(n, 64)
	sum := 0
	for count := 0; count <= 20; count++ {
		sum = groupMix(sum, groupNotEqual(xs, n, n+count))
		sum = groupMix(sum, groupNotEqualDown(xs, n+count, n))
	}
	print(sum)
	for x := 0; x < n; x++ {
		sum = groupMix(sum, groupSeven(xs, x*x))
	}
	print(sum)
	smallest := -1 << 63
	for count := 0; count <= 20; count++ {
		sum = groupMix(sum, groupAway(smallest+count, n))
	}
	print(sum)
	return 0
}

// Loops that start at literals that are close to the smallest or the largest
// value of their type, so that adding steps to them wraps around.  The ones
// with a 'break' test 'i' before it is stepped, and have a conditional so
// that they are not rotated, which would change that.
// n = 3 -> -2257315455977364928, -8495526966949922285
func groupLiterals(n int) int {
	smallest := n - 3 + -1<<63
	largest := n - 3 + (1<<63 - 1)
	sum := 0
	for count := 0; count <= 20; count++ {
		for i := -1 << 63; ; i += 3 {
			if sum&4 == 0 {
				sum = groupMix(sum, i)
			} else {
				sum = groupMix(sum, i+1)
			}
			if smallest+count <= i {
				break
			}
		}
		for i := 1<<63 - 5; i < largest-count; i++ {
			sum = groupMix(sum, i)
		}
		for i := 1<<63 - 1; ; i -= 3 {
			if sum&4 == 0 {
				sum = groupMix(sum, i)
			} else {
				sum = groupMix(sum, i+1)
			}
			if i <= largest-count {
				break
			}
		}
	}
	print(sum)
	for count := 0; count <= 20; count++ {
		for u := uint8(250); u < uint8(235+count); u++ {
			sum = groupMix(sum, int(u))
		}
		for u := uint(5); uint(count) < u; u-- {
			sum = groupMix(sum, int(u))
		}
		for i := int8(-120); i < int8(count-125); i++ {
			sum = groupMix(sum, int(i))
		}
		for i := -4; i < count; i++ {
			sum = groupMix(sum, i)
		}
	}
	print(sum)
	return 0
}

// A loop that is large enough that it could only be unrolled by three, which
// isn't worth doing.  The size of the code shows that it isn't.
// n = 3 -> 135897195426826872
func groupLarge(n int) int {
	sum := 0
	for i := 0; i < n*n; i++ {
		x := sum ^ i
		x = x*33 + i
		x ^= x >> 7
		x = x*35 + i
		x ^= x >> 9
		x = x*37 + i
		x ^= x >> 11
		x = x*39 + i
		x ^= x >> 13
		x = x*41 + i
		x ^= x >> 15
		x = x*43 + i
		x ^= x >> 17
		x = x*45 + i
		x ^= x >> 19
		sum += x
	}
	print(sum)
	return 0
}
