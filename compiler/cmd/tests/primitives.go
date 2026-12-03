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

// The pair that primitiveOps keeps, so that it is on the heap and not
// in its frame (see the escape analysis, in transform's backend/escape.go).
var primitiveKept *ptPairT

// The primitives, and the runtime package, which every program has.
// n = 5 -> 24, 16, 1, 8, 52, 0, 5
func primitiveOps(n int) int {
	thread := primitives.Thread()
	before := primitives.Load(thread + runtime.ThreadHeapPointer)
	used := runtime.HeapUsed()
	p := &ptPairT{a: n}
	primitiveKept = p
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

// The sum of the 'count' words from 'start'.
func sumWords(start uint64, count int) int {
	sum := 0
	for i := 0; i < count; i++ {
		sum += int(primitives.Load(start + uint64(i*8)))
	}
	return sum
}

// CopyWords and ZeroWords with counts that use both the routines'
// unrolled loops, which do eight words at a time, and their loops for
// the rest, in the other space, which is cleared afterwards.
// n = 5 -> 266, 0, 68, 52, 5, 0
func primitiveBlocks(n int) int {
	scratch := primitives.Load(primitives.Thread() + runtime.ThreadOtherBase)
	for i := 0; i < 20; i++ {
		primitives.Store(scratch+uint64(i*8), uint64(n+i))
	}
	primitives.CopyWords(scratch+20*8, scratch, 19)
	print(sumWords(scratch+20*8, 19))
	print(int(primitives.Load(scratch + 39*8)))
	primitives.CopyWords(scratch+40*8, scratch, 8)
	print(sumWords(scratch+40*8, 8))
	primitives.ZeroWords(scratch+8, 17)
	print(sumWords(scratch, 20))
	primitives.ZeroWords(scratch, 0)
	print(int(primitives.Load(scratch)))
	primitives.ZeroWords(scratch, 48)
	print(sumWords(scratch, 48))
	return 0
}

// ReadCSR and SwapCSR, on mhartid (0xF14), whose number is too large
// for a signed 12-bit immediate, and on mscratch (0x340).
// n = 3 -> 0, 0, 3, 3, 0
func primitiveCSRs(n int) int {
	print(int(primitives.ReadCSR(0xF14)))
	print(int(primitives.SwapCSR(0x340, uint64(n))))
	print(int(primitives.ReadCSR(0x340)))
	print(int(primitives.SwapCSR(0x340, 0)))
	print(int(primitives.ReadCSR(0x340)))
	return 0
}
