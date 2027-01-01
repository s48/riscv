// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Every kind of heap object, for the heap check that the test driver
// runs after each test (compiler.CheckHeap).  It checks each object's
// header, descriptor, and bitmap bit, and that the words a descriptor
// lists as pointers hold addresses, and the others do not hold heap
// addresses.  Every field that is not a pointer is given a value that
// is not zero, so that a descriptor that listed it would be caught.

type hpNodeT struct {
	id    int
	next  *hpNodeT
	name  string
	vals  []int
	ptrs  [3]*int
	inner hpInnerT
	flag  bool
}

type hpInnerT struct {
	a int32
	p *hpNodeT
	b int32
	s []byte
}

type hpCountT int

func (c hpCountT) twice() int { return 2 * int(c) }

func (n *hpNodeT) idPlus(k int) int { return n.id + k }

func (in hpInnerT) sum() int { return int(in.a) + int(in.b) + len(in.s) }

func heapObjects(n int) int {
	x, y, z := n, n+1, n+2
	first := &hpNodeT{id: 7, name: "first", flag: true}
	first.vals = []int{n, n + 1}
	first.ptrs = [3]*int{&x, &y, &z}
	first.inner = hpInnerT{a: 3, p: first, b: 4, s: []byte("abc")}
	second := &hpNodeT{id: 9, next: first, name: string([]byte("second")),
		flag: true}
	second.inner = hpInnerT{a: 5, p: second, b: 6, s: make([]byte, n)}

	// Made arrays of pointers, of structs with pointers, of integers,
	// and of nothing.
	nodes := make([]*hpNodeT, n)
	inners := make([]hpInnerT, n)
	ints := make([]int, n)
	for i := range n {
		nodes[i] = &hpNodeT{id: 100 + i, next: second, name: "node", flag: true}
		inners[i] = hpInnerT{a: int32(i + 1), p: nodes[i], b: 2, s: []byte("xy")}
		ints[i] = 1000 + i
	}
	empty := make([]byte, 0)
	grid := [2][2]*hpNodeT{{first, second}, {nodes[0], nodes[1]}}

	// Closures: a captured variable that is assigned, so in a cell; a
	// captured pointer; and a captured aggregate.
	count := 0
	bump := func(k int) int {
		count += k
		return count + first.id + len(ints) + grid[1][0].id
	}
	// Method values with pointer, struct, and integer receivers.
	idPlus := second.idPlus
	sum := inners[1].sum
	twice := hpCountT(n).twice
	funcs := make([]func() int, 3)
	funcs[0] = func() int { return idPlus(1) }
	funcs[1] = sum
	funcs[2] = func() int { return twice() }

	total := 0
	for _, f := range funcs {
		total += f()
	}
	print(total)
	print(bump(3) + bump(4))
	print(second.next.inner.p.ptrs[2] == &z)
	print(len(empty) + len(second.inner.s) + nodes[n-1].next.id + inners[0].p.id)
	print(*first.ptrs[0] + first.vals[1] + len(second.name) + int(second.inner.b))
	return 0
}
