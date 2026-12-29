// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Tests of loads and stores at fixed offsets from pointers (see
// load_offset.go in the compiler).

type offsetInnerT struct {
	a int16
	b [3]int32
}

type offsetOuterT struct {
	x     int64
	inner [2]offsetInnerT
	small [4]int8
	next  *int32
	name  string
}

// Fields of several sizes, of structs in arrays in structs.  The negative
// values and those that don't fit check the sizes and the extensions.  The
// address of an element is stored and is used for a store as well.
// n = 3 -> -3, -32765, 7, 70, 9, 13, -126, 3, 5, 99, 99, 4, 111
func offsetFields(n int) int {
	p := &offsetOuterT{}
	p.x = int64(-n)
	p.inner[1].a = int16(n + 32768)
	p.inner[0].b[2] = int32(n + 4)
	p.inner[1].b[1] = p.inner[0].b[2] * 10
	p.inner[1].b[2] = int32(n * n)
	p.small[1] = 13
	p.small[2] = int8(n + 127)
	p.small[3] = int8(n)
	print(int(p.x))
	print(int(p.inner[1].a))
	print(int(p.inner[0].b[2]))
	print(int(p.inner[1].b[1]))
	print(int(p.inner[1].b[2]))
	print(int(p.small[1]))
	print(int(p.small[2]))
	print(int(p.small[3]))
	element := &p.inner[1].b[0]
	*element = int32(n + 2)
	p.next = element
	print(int(p.inner[1].b[0]))
	*p.next = 99
	print(int(p.inner[1].b[0]))
	print(int(*element))
	p.name = "good"
	print(len(p.name))
	print(int(p.name[n-1]))
	return 0
}

// The last places that can be reached with a 12-bit offset, and the first
// ones that can't.  A slice's last part is 16 bytes after its first one.
type offsetFarT struct {
	pad   [2015]int8
	near  int8     // 2015
	name  string   // 2016
	last  [15]int8 // 2032
	edge  int8     // 2047
	past  int8     // 2048
	word  int32    // 2052
	slice []int    // 2056
}

type offsetSliceT struct {
	pad   [253]int64
	fits  []int // 2024
	pad2  int64
	halfs [4]int64
}

type offsetSplitT struct {
	pad  [254]int64
	xs   []int  // 2032, so its capacity is at 2048
	name string // 2056
}

// n = 3 -> 1, 2, 3, 4, 5, 6, 7, 3, 5, 8, 9, 4, 7, 6
func offsetLimits(n int) int {
	p := &offsetFarT{}
	p.near = int8(n - 2)
	p.last[14] = int8(n - 1)
	p.edge = int8(n)
	p.past = int8(n + 1)
	p.word = int32(n + 2)
	p.name = "abcdef"
	p.slice = make([]int, 7, 20)
	print(int(p.near))
	print(int(p.last[14]))
	print(int(p.edge))
	print(int(p.past))
	print(int(p.word))
	print(len(p.name))
	print(len(p.slice))
	q := &offsetSliceT{}
	q.fits = make([]int, n, n+2)
	print(len(q.fits))
	print(cap(q.fits))
	q.halfs[3] = int64(n + 5)
	print(int(q.halfs[3]))
	r := &offsetSplitT{}
	r.pad[253] = int64(n * n)
	r.xs = make([]int, n+1, n+4)
	r.name = "uvwxyz"
	print(int(r.pad[253]))
	print(len(r.xs))
	print(cap(r.xs))
	print(len(r.name))
	return 0
}
