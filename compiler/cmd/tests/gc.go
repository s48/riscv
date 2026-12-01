// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"github.com/s48/riscv/compiler/runtime"
)

// The garbage collector.  Nothing live across a collection may be in a
// local variable, so everything that the code uses afterwards is in a
// package variable.

type gcNodeT struct {
	value int
	next  *gcNodeT
}

type gcBoxT struct {
	items [4]int
	tag   int
}

var gcList *gcNodeT
var gcGarbage *gcNodeT
var gcMiddle []int  // interior to a made array
var gcMiddle2 []int // the same array, one element further on
var gcEnd []int     // just past the array's end
var gcItems []int   // an array inside a struct
var gcTag *int      // a struct's field
var gcUsed uint64

func gcListSum() int {
	sum := 0
	for node := gcList; node != nil; node = node.next {
		sum += node.value
	}
	return sum
}

// The array and the box are reached only through pointers into them.
// n = 10 -> 45, 1, 25, 5, 0, 11, 7, 1, 45, 100, 11, 7
func collectBasics(n int) int {
	for i := 0; i < n; i++ {
		gcList = &gcNodeT{value: i, next: gcList}
		gcGarbage = &gcNodeT{value: -i, next: gcGarbage}
	}
	gcGarbage = nil
	array := make([]int, n)
	// The object after the array, which gcEnd points to the start of, is
	// garbage.
	gcGarbage = &gcNodeT{value: -1}
	gcGarbage = nil
	for i := 0; i < n; i++ {
		array[i] = i * i
	}
	gcMiddle = array[n/2:]
	gcMiddle2 = array[n/2+1:]
	gcEnd = array[n:]
	box := &gcBoxT{tag: 7}
	box.items[1] = 11
	gcItems = box.items[1:]
	gcTag = &box.tag
	gcUsed = runtime.HeapUsed()
	runtime.Collect()
	print(gcListSum())
	if runtime.HeapUsed() < gcUsed {
		print(1)
	} else {
		print(0)
	}
	print(gcMiddle[0])
	print(len(gcMiddle))
	print(len(gcEnd))
	print(gcItems[0])
	print(*gcTag)

	// Nothing is allocated before the second collection, so it frees
	// nothing.
	gcUsed = runtime.HeapUsed()
	runtime.Collect()
	if runtime.HeapUsed() == gcUsed {
		print(1)
	} else {
		print(0)
	}
	print(gcListSum())
	gcMiddle[1] = 100
	print(gcMiddle2[0])
	print(gcItems[0])
	print(*gcTag)
	return 0
}
