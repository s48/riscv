// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// The builtins copy and append.

type builtinPairT struct {
	a int
	p *int
}

func sumBytes(b []byte) int {
	sum := 0
	for _, x := range b {
		sum += int(x)
	}
	return sum
}

// n = 3 -> 3, 6, 3, 6, 4, 1, 1, 2, 3, 4, 3, 3, 4, 5, 4, 5, 3, 102, 116, 0, 0,
// 0, 2, 0, 10, 20, 2, 7, 2, 1
func copyBuiltin(n int) int {
	a := []byte{1, 2, 3, 4, 5}
	b := make([]byte, n)
	print(copy(b, a)) // the destination is shorter
	print(sumBytes(b))
	c := make([]byte, 8)
	print(copy(c, b)) // the source is shorter
	print(sumBytes(c))

	// Overlapping, both ways.
	d := []byte{1, 2, 3, 4, 5}
	print(copy(d[1:], d)) // 1 1 2 3 4
	for _, x := range d {
		print(int(x))
	}
	e := []byte{1, 2, 3, 4, 5}
	print(copy(e, e[2:])) // 3 4 5 4 5
	for _, x := range e {
		print(int(x))
	}

	// A string source.
	f := make([]byte, 4)
	print(copy(f, "fat"))
	print(int(f[0]))
	print(int(f[2]))
	print(int(f[3]))

	// No elements.
	print(copy(f[:0], "xyz"))
	print(copy(f, f[:0]))

	// Larger elements.
	g := []int{10, 20, 30}
	h := make([]int, n)
	print(copy(h[1:], g))
	print(h[0])
	print(h[1])
	print(h[2])
	x := 7
	pairs := []builtinPairT{{1, &x}, {2, nil}}
	others := make([]builtinPairT, 2)
	print(copy(others, pairs))
	print(*others[0].p)
	print(others[1].a)
	if others[1].p == nil {
		print(1)
	}
	return 0
}

// n = 3 -> 3, 6, 7, 9, 121, 300, 44850, 1, 6, 6, 2, 6, 12, 3, 6, 7, 3, 7, 3, 2, 4, 4
func appendBuiltin(n int) int {
	var a []byte
	a = append(a, 1)
	a = append(a, 2, 3)
	print(len(a))
	print(sumBytes(a))
	b := []byte{4, 5}
	a = append(a, b...)
	a = append(a, "xy"...)
	print(len(a))
	print(int(a[3]) + int(a[4]))
	print(int(a[6]))

	// Growth.
	var c []int
	for i := 0; i < 100*n; i++ {
		c = append(c, i)
	}
	sum := 0
	for _, x := range c {
		sum += x
	}
	print(len(c))
	print(sum)
	if len(c) <= cap(c) {
		print(1)
	}

	// Within the capacity, appends share the array, as in Go.
	d := make([]int, 2, 10)
	e := append(d, 5)
	f := append(d, 6)
	print(e[2])
	print(f[2])
	print(len(d))

	// Appending a slice to itself.
	g := []byte{1, 2, 3}
	g = append(g, g...)
	print(len(g))
	print(sumBytes(g))

	// Larger elements.
	x := 7
	var pairs []builtinPairT
	pairs = append(pairs, builtinPairT{1, &x}, builtinPairT{2, nil})
	pairs = append(pairs, builtinPairT{a: 3})
	print(len(pairs))
	print(pairs[0].a + pairs[1].a + pairs[2].a)
	print(*pairs[0].p)
	var bufs [][]byte
	bufs = append(bufs, b, a)
	bufs = append(bufs, g[1:3])
	print(len(bufs))
	print(len(bufs[1]))
	print(int(bufs[2][1]))

	// A copy of a slice.
	h := append([]byte(nil), b...)
	h[0] = 9
	print(len(h))
	print(int(b[0]))

	// Elements of size zero.
	var z []struct{}
	z = append(z, struct{}{}, struct{}{})
	z = append(z, z...)
	print(len(z))
	return 0
}

func sumArray4(a [4]byte) int {
	return int(a[0]) + int(a[1]) + int(a[2]) + int(a[3])
}

// [N]T(s) copies the first N elements of s.
// n = 3 -> 10, 1, 9, 18, 50, 20, 0
func sliceToArray(n int) int {
	s := []byte{1, 2, 3, 4, 5, 6}
	a := [4]byte(s)
	s[0] = 9
	print(sumArray4(a))
	print(int(a[0]))
	print(int(s[0]))
	print(sumArray4([4]byte(s[n-1:])))
	ints := []int{10, 20, 30, 40}
	b := [2]int(ints[1:])
	ints[1] = 0
	print(b[0] + b[1])
	print(b[0])
	empty := [0]byte(s)
	print(len(empty))
	return 0
}

// The slice is shorter than the array.
// n = 3 -> 3, then a trap
func sliceToArrayShort(n int) int {
	s := []byte{1, 2, 3, 4, 5, 6}
	print(n)
	a := [4]byte(s[n:])
	print(int(a[0]))
	return 0
}

// min and max on integers.
// n = 3 -> -7, 3, -7, 7, 3, 8, 3, 8, -5, 3, 3, 200, 10, 20, 30, 30, 30
func minMaxBuiltin(n int) int {
	a := n - 10
	b := n
	print(min(a, b))
	print(max(a, b))
	print(min(b, a, 7))
	print(max(a, 7, b, -20))
	print(min(n, 8))
	print(max(8, n))
	var big uint64 = 1 << 63
	small := uint64(n)
	print(int(min(big, small)))
	print(int(max(big, small) >> 60))
	var x int8 = -5
	y := int8(n)
	print(int(min(x, y)))
	print(int(max(x, y)))
	var p uint8 = 200
	q := uint8(n)
	print(int(min(p, q)))
	print(int(max(p, q)))
	tags := []int{10, 20, 30}
	for i := 0; i < 5; i++ {
		print(tags[min(i, 2)])
	}
	return 0
}
