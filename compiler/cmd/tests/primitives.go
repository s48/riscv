// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"github.com/s48/riscv/compiler/runtime"
	"github.com/s48/riscv/compiler/runtime/primitives"
)

type ptPairT struct {
	a int
	b *ptPairT
}

// The primitives, and the runtime package, which every program has.
// n = 5 -> 24, 16, 1, 8, 52, 0, 5
func primitiveOps(n int) int {
	thread := primitives.Thread()
	before := primitives.Load(thread + runtime.ThreadHeapPointer)
	used := runtime.HeapUsed()
	p := &ptPairT{a: n}
	print(int(runtime.HeapUsed() - used)) // an 8-byte header and 16 bytes
	// The new object's header holds its descriptor's address.
	descriptor := primitives.Load(before)
	print(int(primitives.Load(descriptor)))      // its size
	print(int(primitives.Load(descriptor + 16))) // one pointer
	print(int(primitives.Load(descriptor + 24))) // at offset 8
	// The other space is unused until there is a collector, so here it
	// is scratch memory, which is cleared afterwards.
	scratch := primitives.Load(thread + runtime.ThreadOtherBase)
	for i := range 4 {
		primitives.Store(scratch+uint64(i*8), uint64(n+i))
	}
	primitives.CopyWords(scratch+32, scratch, 4)
	primitives.CopyWords(scratch+64, scratch, 0)
	sum := 0
	for i := range 8 {
		sum += int(primitives.Load(scratch + uint64(i*8)))
		primitives.Store(scratch+uint64(i*8), 0)
	}
	print(sum)
	print(int(primitives.Load(scratch + 64)))
	print(p.a)
	return 0
}
