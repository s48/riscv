// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package variables.  These tests are in a package of their own, as
// every test runs its package's initialization, which would change the
// instruction counts of the other tests.
package vartests

var addressOfGlobal int

func addressOfPackageVar() int {
	p := &addressOfGlobal
	print(*p)
	return 0
}

// Every test here runs the package's initialization, so nothing in it
// prints.
var pvZero int
var pvConst = 7
var pvNarrow int8 = -3
var pvFlag = true
var pvSum = pvDouble(pvConst) + pvLater // initialized after pvLater
var pvLater = pvConst + 1
var pvQ, pvR = pvDivmod(17, 5)
var pvArray [4]int
var pvPoint = pvPointT{x: 2, y: 3}
var pvPtr *int
var pvNil *int = nil
var pvFunc = pvDouble
var pvInitDone int
var pvInitOrder int

type pvPointT struct {
	x int
	y int
}

func (p *pvPointT) pvScale(k int) {
	p.x *= k
	p.y *= k
}

func pvDouble(x int) int {
	return 2 * x
}

func pvDivmod(x int, y int) (int, int) {
	return x / y, x % y
}

func init() {
	pvInitDone = pvLater * 10
	pvInitOrder = pvInitOrder*10 + 2
}

// A package can have several init functions, even in one file.
func init() {
	pvInitOrder = pvInitOrder*10 + 3
}

func initOrder() int {
	print(pvInitOrder)
	return 0
}

// A blank variable's initializer is called, and its value discarded.
var pvBlankCalls int
var _ = pvBlankInit()

func pvBlankInit() int {
	pvBlankCalls += 1
	return 7
}

func blankVar() int {
	print(pvBlankCalls)
	return 0
}

func pvBump(p *int, k int) {
	*p += k
}

func packageVars(n int) int {
	print(pvZero)
	print(pvConst)
	print(int(pvNarrow))
	if pvFlag {
		print(1)
	}
	print(pvSum)
	print(pvQ*10 + pvR)
	print(pvInitDone)
	pvZero = n
	pvZero++
	pvZero += 2
	print(pvZero)
	pvBump(&pvZero, 3)
	print(pvZero)
	pvArray[n-3] = 9
	for i := range pvArray {
		pvArray[i] += i
	}
	print(pvArray[2] + pvArray[3])
	pvPoint.pvScale(n)
	print(pvPoint.x + pvPoint.y)
	p := &pvPoint
	p.x = 1
	print(pvPoint.x)
	if pvPtr == nil && pvNil == nil {
		print(2)
	}
	pvPtr = &pvConst
	*pvPtr = 40
	print(pvConst)
	print(pvFunc(n))
	a := pvArray
	a[0] = 100
	print(pvArray[0])
	pvArray = a
	print(pvArray[0])
	return 0
}

var pvName = "pkg"
var pvSub = pvName[1:]

func stringVars() int {
	print(len(pvName))
	print(int(pvName[2]))
	print(len(pvSub))
	pvName = "x"
	print(len(pvName))
	print(len(pvSub))
	return 0
}

// Package variables of each kind that can hold heap addresses, which
// are the garbage collector's roots, and one that can't.  The driver
// checks every pointer word of the roots after each test.
type rvNodeT struct {
	value int
	next  *rvNodeT
}

type rvMixedT struct {
	count int
	node  *rvNodeT
	name  string
	items []int
	nodes [2]*rvNodeT
}

var rvNode *rvNodeT
var rvSlice []int
var rvString string
var rvMixed rvMixedT
var rvArray [3]*rvNodeT
var rvProc func() int
var rvCount int

func rootVars(n int) int {
	rvNode = &rvNodeT{value: n}
	rvNode.next = &rvNodeT{value: n + 1}
	rvSlice = make([]int, n)
	rvSlice[n-1] = 7
	rvString = string([]byte("root"))
	rvMixed.count = n
	rvMixed.node = rvNode.next
	rvMixed.name = rvString[1:]
	rvMixed.items = rvSlice[2:]
	rvMixed.nodes[1] = rvNode
	rvArray[2] = &rvNodeT{value: 3 * n, next: rvNode}
	k := n
	rvProc = func() int { return k * 2 }
	rvCount = n * 100
	print(rvNode.value + rvNode.next.value)
	print(rvSlice[n-1])
	print(len(rvString))
	print(rvMixed.count + rvMixed.node.value)
	print(len(rvMixed.name))
	print(len(rvMixed.items) + rvMixed.items[n-3])
	print(rvMixed.nodes[1].value)
	print(rvArray[2].value + rvArray[2].next.value)
	print(rvProc())
	print(rvCount)
	return 0
}

// Composite literals of integer constants are static data.  The others
// are made by the initialization procedure.
type slPairT struct {
	a int8
	b uint16
	c int64
}

type slNestedT struct {
	flags [3]uint8
	pair  slPairT
	n     int32
}

type slNamedT struct {
	s string
	n int
}

var slBytes = [6]int8{-1, 2, -128, 127, 0, 5}
var slWords = [4]uint32{0xFFFFFFFF, 1, 2, 3}
var slKeyed = [8]int16{2: -300, 5: 1000, 7}
var slPairs = [2]slPairT{{-5, 65535, -1 << 40}, {c: 9}}
var slNested = slNestedT{flags: [3]uint8{255, 0, 7}, pair: slPairT{b: 3}, n: -70000}
var slGrid = [2][3]int64{{1, 2, 3}, {4, 5, 6}}
var slEmpty = [5]int{}
var slBig = [2]uint64{1 << 63, 0x0123456789ABCDEF}

// Not static: an element that is not a constant, a string, and slices.
var slMixed = [3]int{1, pvConst, 3}
var slNamed = slNamedT{"ab", 4}
var slSlices = [2][]int{{1}, {2, 3}}

func staticLiterals(n int) int {
	print(int(slBytes[0]) + int(slBytes[2]) + int(slBytes[3]) + int(slBytes[5]))
	print(int(slWords[0]))
	print(int(slKeyed[2]) + int(slKeyed[5]) + int(slKeyed[6]) + int(slKeyed[7]))
	print(int(slPairs[0].a) + int(slPairs[0].b))
	print(int(slPairs[0].c))
	print(int(slPairs[1].c) + int(slPairs[1].a))
	print(int(slNested.flags[0]) + int(slNested.flags[2]) + int(slNested.pair.b))
	print(int(slNested.n))
	print(int(slGrid[1][2])*10 + int(slGrid[0][1]))
	print(slEmpty[n-1])
	print(int(slBig[0]>>60) + int(slBig[1]&0xFF))
	print(slMixed[1])
	print(len(slNamed.s) + slNamed.n)
	print(len(slSlices[1]) + slSlices[1][1])
	slBytes[n] = 9
	print(int(slBytes[5]))
	return 0
}
