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
