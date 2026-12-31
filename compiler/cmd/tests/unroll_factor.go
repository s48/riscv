// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Tests of unrolling loops by a factor (see transform's
// loop/unroll_factor.go).  These loops are done too many times to be
// replaced by copies.  The instruction counts check which were unrolled.

func factorSlice(n int, length int) []int32 {
	xs := make([]int32, length)
	for i := range xs {
		xs[i] = int32((i*n)%17 - 5)
	}
	return xs
}

// A dot product of 64 elements of 'xs' and 'ys', starting at different
// places.
func factorDot(xs []int32, ys []int32, x int, y int) int32 {
	var sum int32
	for i := 0; i < 64; i++ {
		sum += xs[x+i] * ys[y+i]
	}
	return sum
}

// Loops that are unrolled: one that starts at a variable place in its
// slices, ones that go up and down and by more than one, one that stores,
// one whose counter is only counted, and ones whose counters are unsigned.
// n = 3 -> 745, 510, 69, 6486286574594944422, -8607922256047366194,
// 2737949888699107049, -6468018695603485239, -5396929241862612365,
// -2247630818512981405
func factorLoops(n int) int {
	xs := factorSlice(n, 200)
	ys := factorSlice(n+2, 200)
	for x := 0; x < n; x++ {
		print(int(factorDot(xs, ys, x, 2*x+1)))
	}
	sum := 0
	for i := 190; 0 < i; i -= 2 {
		sum = sum*3 + int(xs[i])
	}
	print(sum)
	sum = 0
	for i := 0; i < 190; i += 3 {
		sum = sum*5 + int(xs[i]^ys[i])
	}
	print(sum)
	for i := 0; i < 72; i++ {
		ys[i+n] = xs[i] * int32(n)
	}
	for u := uint(120); u != 0; u-- {
		sum = sum*3 + int(xs[u])*int(u)
	}
	print(sum)
	high := uint(n) + 400
	for u := high; u != high-320; u-- {
		sum = sum*3 + int(u)
	}
	print(sum)
	sum = 0
	for i := 0; i != 80; i++ {
		sum = sum*7 + int(ys[i])
	}
	print(sum)
	sum = n
	for i := 0; i < 400; i++ {
		sum = sum*n + 1
	}
	print(sum)
	return 0
}

// Loops with a continue, a break, and a return, which leave the loop in the
// middle of the iterations that are done together or not at all.
func factorFind(xs []int32, x int32) int {
	for i := 0; i < 96; i++ {
		if xs[i] == x {
			return i
		}
	}
	return -1
}

// n = 3 -> -3019467518913453132, 40, 41, 42, 43, 44, 45, 46, -1, 43, 420, 44
func factorExits(n int) int {
	xs := factorSlice(n, 100)
	sum := 0
	for i := 0; i < 96; i++ {
		if xs[i]%2 == 0 {
			continue
		}
		sum = sum*3 + int(xs[i])
	}
	print(sum)
	for i := 0; i < n+4; i++ {
		xs[40+i] = int32(100 + i)
	}
	for i := 0; i < n+4; i++ {
		print(factorFind(xs, int32(100+i)))
	}
	print(factorFind(xs, 1000))
	last := 0
	sum = 0
	for i := 0; i < 96; i++ {
		if xs[i] == 103 {
			last = i
			break
		}
		sum += int(xs[i])
	}
	print(last)
	print(sum)
	sum = 0
	for i := 0; i < 96; i++ {
		sum += int(xs[i])
		if 200*n < sum {
			print(i)
			return 0
		}
	}
	print(sum)
	return 0
}

// Loops whose number of iterations isn't a multiple of a factor, so that they
// are unrolled in groups (see unroll_groups.go).  The first is done a prime
// number of times.  The next two are done as many times as their limits say
// only if they don't wrap, which they do here, so these must not be treated
// as known.  (The first trip of each is done before the loop, as its test is
// at the bottom, which would leave 320.)  The last is done a number of times
// that isn't known.
// n = 3 -> 1547468745952154275, 1, 1, 7675903290902621504,
// 5614002483089614293
func factorNot(n int) int {
	xs := factorSlice(n, 200)
	sum := 0
	for i := 0; i < 97; i++ {
		sum = sum*3 + int(xs[i])
	}
	print(sum)
	start := 1<<63 - 1 - 10*n
	trips := 0
	i := start
	for {
		trips++
		sum ^= trips * i
		i++
		if start+321 <= i {
			break
		}
	}
	print(trips)
	low := uint(n) - 1
	trips = 0
	u := low
	for {
		trips++
		sum ^= trips * int(u&15)
		u--
		if u <= low-321 {
			break
		}
	}
	print(trips)
	print(sum)
	sum = 0
	for i := 0; i < 50*n; i++ {
		sum = sum*3 + int(xs[i])
	}
	print(sum)
	return 0
}

// The size of these is such that going down by one from 'xs' gives an
// offset that is too large for its data pointer but not for its capacity.
type factorBigT struct {
	xs  []int
	pad [254]int
}

// n = 3 -> -4423621922671684890
func factorDown(n int) int {
	bigs := make([]factorBigT, 21)
	for i := range bigs {
		bigs[i].xs = make([]int, i%5+n, i%5+n+i%3)
		bigs[i].xs[i%n] = i
	}
	sum := 0
	for i := 20; 0 < i; i-- {
		xs := bigs[i].xs
		sum = sum*3 + len(xs)*cap(xs) + xs[0]
		sum ^= (sum >> 7) + (sum << 3) + xs[1]*xs[2]
		sum += (sum >> 11) ^ xs[2] ^ (sum << 5)
	}
	print(sum)
	return 0
}

func factorOdd(i int) bool {
	return i*i%7 == 2
}

// Loops whose test isn't next to the jump back to the start, or whose
// counter goes through the code after a conditional.
// n = 3 -> 195, 2838056212856689372, 96, -3257832511935978366
func factorTests(n int) int {
	xs := make([]int, 200)
	for i := range xs {
		xs[i] = i*i%11 + n
	}
	i := 0
	x := 0
	for i < 96 {
		i += 1
		if factorOdd(i) {
			x += xs[i]
		}
	}
	print(x)
	i = 0
	x = 0
	for {
		i += 1
		if i == 96 {
			break
		}
		x = x*3 + xs[i]
		if factorOdd(x) {
			x += n
		}
	}
	print(x)
	print(i)
	x = 0
	for i := 0; i < 95; i++ {
		if xs[i] == n*1000 {
			x += 5
			break
		}
		x = x*3 + xs[i]
		if factorOdd(x) {
			x += n
		}
	}
	print(x)
	return 0
}

// Both of the ways out of the loop pass on the same value, which is
// computed in the loop.
// n = 3 -> -6, 36
func factorFound(n int) int {
	found := 0
	for i := n; ; i++ {
		x := i * i % 101
		if x == 79 {
			print(i)
			found = x
			break
		}
		if factorOdd(x + n) {
			print(-i)
			found = x
			break
		}
	}
	print(found)
	return 0
}

// 68 elements of a slice, which are 272 bytes.
func factorRun(xs []int32, x int) int {
	sum := 0
	for i := 0; i < 68; i++ {
		sum = sum*3 + int(xs[x+i])
	}
	return sum
}

// Loops whose number of trips could be mistaken for another one.  The
// first is over elements that aren't one byte.  The second goes from a + n
// to b + (n + 24), which isn't 24 trips.  In the third each counter gets its
// next value from the other one.  The last one's test isn't done on every
// trip.
// n = 3 -> 8664953890481370376, 2673130688887710120, 2380048488382480280,
// 1286819575591535, -4976705740277397147, -5619746377622253230, 101
func factorCounts(n int) int {
	xs := factorSlice(n, 200)
	for x := 0; x < n; x++ {
		print(factorRun(xs, x))
	}
	sum := 0
	a := n * n
	b := n * 5
	for i := a + n; i != b+(n+24); i++ {
		sum = sum*3 + i
	}
	print(sum)
	i := 0
	j := 40
	for i != 60 {
		sum = sum*3 + i
		i, j = j+1, i
	}
	print(sum)
	i = 0
	for {
		i++
		sum = sum*3 + int(xs[i])
		if factorOdd(i) {
			if 96 <= i {
				break
			}
			sum += n
		}
		sum ^= i
	}
	print(sum)
	print(i)
	return 0
}

// Loops with two tests that each limit the number of trips.  The first two
// are done 40 times, counting the one that only does the tests, which are
// at the top.  The other test would allow 49, which would be unrolled by
// seven.  In the last two loops both tests leave on the same trip, so it
// matters which is done first.
// n = 3 -> -7139288617282960595, -974774942386700772, 1,
// 8857493649877138578, 2, -9148201289782951544
func factorTwo(n int) int {
	xs := factorSlice(n, 200)
	sum := 0
	i := 0
	j := n
	for i < 39 && j != n+48 {
		sum = sum*3 + int(xs[i])
		i++
		j++
	}
	print(sum)
	i = 0
	j = n
	for i < 48 && j != n+39 {
		sum = sum*3 + int(xs[i])
		i++
		j++
	}
	print(sum)
	i = 0
	j = 200
	for {
		sum = sum*3 + int(xs[i])
		i++
		j -= 2
		if i == 48 {
			print(1)
			break
		}
		sum += n
		if j == 104 {
			print(2)
			break
		}
	}
	print(sum)
	i = 0
	j = 200
	for {
		sum = sum*3 + int(xs[i])
		i++
		j -= 2
		if j == 104 {
			print(2)
			break
		}
		sum += n
		if i == 48 {
			print(1)
			break
		}
	}
	print(sum)
	return 0
}
