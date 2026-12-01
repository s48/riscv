// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"github.com/s48/riscv/compiler/runtime"
)

// A top-level loop that alternates collections with code that builds
// and changes structures, and checks them after each collection.  The
// collector's only roots are the package variables, so everything that
// lives across a collection is in one: loopBuild's locals are dead by
// the time the loop collects, and loopCheck uses only package
// variables.

type loopTreeT struct {
	key   int
	left  *loopTreeT
	right *loopTreeT
}

type loopCounterT struct {
	n    int
	node *gcNodeT
}

func (counter *loopCounterT) value() int { return counter.n + counter.node.value }

type loopPairT struct {
	left  *gcNodeT
	right *gcNodeT
	count int
}

var loopCount int
var loopIteration int

var loopList *gcNodeT     // the newest eight nodes
var loopTree *loopTreeT   // a binary search tree
var loopKeySum int        // the sum of the tree's keys
var loopA []int           // elements 1-4 of a made array
var loopB []int           // elements 3-7 of the same array
var loopEnd []int         // just past the same array's end
var loopGarbage *gcNodeT
var loopItems []int       // elements 1-3 of an array in a struct
var loopField *int        // a field of the same struct
var loopElem *int         // an element of a made array
var loopClosure func(int) int
var loopMethod func() int
var loopString string // made at run time
var loopLiteral string
var loopPair loopPairT
var loopNodes [3]*gcNodeT

// The number of failed checks, the first one to fail, and the iteration
// it failed in.
var loopErrors int
var loopFirstError int
var loopErrorIteration int

// n = 10 -> 0, 0, 0, 44, 10, 1665, 106, 74, 57, 7
func collectLoop(n int) int {
	loopCount = n
	loopLiteral = "literal"
	for loopIteration = 0; loopIteration < loopCount; loopIteration++ {
		loopBuild(loopIteration)
		runtime.Collect()
		loopCheck(loopIteration)
	}
	loopReport()
	return 0
}

// The same, with enough iterations that the program allocates several
// times the size of a space, so that it runs out of heap unless the
// collector frees it.
// n = 300 -> 0, 0, 0, 2364, 300, 150995, 110, 78, 57, 7
func collectStress(n int) int {
	return collectLoop(n)
}

func loopReport() {
	print(loopErrors)
	print(loopFirstError)
	print(loopErrorIteration)
	sum := 0
	for node := loopList; node != nil; node = node.next {
		sum += node.value
	}
	print(sum)
	loopTreeCount = 0
	loopTreeSum = 0
	loopTreePrevious = -1
	loopWalk(loopTree)
	print(loopTreeCount)
	print(loopTreeSum)
	print(int(loopString[0]))
	print(int(loopString[1]))
	print(int(loopString[2]))
	print(len(loopLiteral))
}

func loopBuild(i int) {
	// Garbage.
	var garbage *gcNodeT
	for k := 0; k < 20; k++ {
		garbage = &gcNodeT{value: k, next: garbage}
	}

	loopList = &gcNodeT{value: i, next: loopList}
	node := loopList
	for k := 0; k < 7 && node != nil; k++ {
		node = node.next
	}
	if node != nil {
		node.next = nil
	}

	key := i * 37 % 1009
	loopTree = loopInsert(loopTree, key)
	loopKeySum += key

	array := make([]int, 8)
	// The object after the array, which loopEnd points to the start of,
	// is garbage.
	loopGarbage = &gcNodeT{value: -1}
	loopGarbage = nil
	for k := 0; k < 8; k++ {
		array[k] = i*10 + k
	}
	loopA = array[1:5]
	loopB = array[3:]
	loopEnd = array[8:]

	box := &gcBoxT{tag: i}
	for k := 0; k < 4; k++ {
		box.items[k] = i + k
	}
	loopItems = box.items[1:]
	loopField = &box.tag

	elements := make([]int, 5)
	elements[3] = i
	loopElem = &elements[3]

	count := i
	data := [2]int{i, 2 * i}
	loopClosure = func(k int) int {
		count += k
		return count + data[1]
	}
	if loopClosure(1) != 3*i+1 {
		loopFail(1)
	}

	counter := &loopCounterT{n: i, node: loopList}
	loopMethod = counter.value

	bytes := make([]byte, 3)
	bytes[0] = byte('a' + i%26)
	bytes[1] = byte('A' + i%26)
	bytes[2] = byte('0' + i%10)
	loopString = string(bytes)

	loopPair = loopPairT{left: &gcNodeT{value: 2 * i}, right: loopList, count: i}
	loopNodes[i%3] = &gcNodeT{value: i}
}

func loopCheck(i int) {
	k := 0
	for node := loopList; node != nil; node = node.next {
		if node.value != i-k {
			loopFail(2)
		}
		k++
	}
	length := i + 1
	if 8 < length {
		length = 8
	}
	if k != length {
		loopFail(3)
	}

	loopTreeCount = 0
	loopTreeSum = 0
	loopTreePrevious = -1
	loopWalk(loopTree)
	if loopTreeCount != i+1 || loopTreeSum != loopKeySum {
		loopFail(4)
	}

	if len(loopA) != 4 || len(loopB) != 5 || len(loopEnd) != 0 || loopA[2] != i*10+3 || loopB[0] != i*10+3 {
		loopFail(5)
	}
	loopA[2] = -i - 1
	if loopB[0] != -i-1 || loopB[4] != i*10+7 {
		loopFail(6)
	}

	if len(loopItems) != 3 || loopItems[0] != i+1 || loopItems[2] != i+3 || *loopField != i {
		loopFail(7)
	}
	if *loopElem != i {
		loopFail(8)
	}

	if loopClosure(1) != 3*i+2 {
		loopFail(9)
	}
	if loopMethod() != 2*i {
		loopFail(10)
	}

	if len(loopString) != 3 || int(loopString[0]) != 'a'+i%26 ||
		int(loopString[1]) != 'A'+i%26 || int(loopString[2]) != '0'+i%10 {
		loopFail(11)
	}
	if len(loopLiteral) != 7 || loopLiteral[0] != 'l' || loopLiteral[6] != 'l' {
		loopFail(12)
	}

	if loopPair.count != i || loopPair.left.value != 2*i || loopPair.right != loopList {
		loopFail(13)
	}
	for j := 0; j < 3 && j <= i; j++ {
		if loopNodes[(i-j)%3].value != i-j {
			loopFail(14)
		}
	}
}

func loopFail(check int) {
	if loopErrors == 0 {
		loopFirstError = check
		loopErrorIteration = loopIteration
	}
	loopErrors++
}

func loopInsert(tree *loopTreeT, key int) *loopTreeT {
	if tree == nil {
		return &loopTreeT{key: key}
	}
	if key < tree.key {
		tree.left = loopInsert(tree.left, key)
	} else {
		tree.right = loopInsert(tree.right, key)
	}
	return tree
}

var loopTreeCount int
var loopTreeSum int
var loopTreePrevious int

// Counts and sums the keys in 'tree', in order, failing a check if
// they aren't increasing.
func loopWalk(tree *loopTreeT) {
	if tree == nil {
		return
	}
	loopWalk(tree.left)
	if tree.key <= loopTreePrevious {
		loopFail(15)
	}
	loopTreePrevious = tree.key
	loopTreeCount++
	loopTreeSum += tree.key
	loopWalk(tree.right)
}
