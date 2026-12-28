// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Package variables that never change, whose values replace the reads of
// them (see ../../constant_vars.go), and ones that do change, in each of
// the ways that the compiler has to notice.

type constPairT struct {
	small int8
	big   uint64
}

type constNestedT struct {
	pairs [2]constPairT
	last  int32
}

var constScalar = 11
var constZero int
var constFlag = true
var constNested = [2]constNestedT{
	{pairs: [2]constPairT{{small: -3}, {small: 4, big: 1<<64 - 2}}, last: -70000},
	{last: 9},
}

// Reads at known places, all of which become literals.
// -> 11, 0, -3, 4, 1<<64 - 2, -70000, 9, 0, 1
func constReads() int {
	print(constScalar)
	print(constZero)
	print(int(constNested[0].pairs[0].small))
	print(int(constNested[0].pairs[1].small))
	print(int(constNested[0].pairs[1].big))
	print(int(constNested[0].last))
	p := &constNested[1]
	print(int(p.last))
	print(int(p.pairs[1].small))
	if constFlag {
		print(1)
	}
	return 0
}

var constTable = [4]int{10, 20, 30, 40}

func constSum(table *[4]int, n int) int {
	sum := 0
	for i := 0; i < n; i++ {
		sum += table[i] * table[3]
	}
	return sum
}

func constRecursive(table *[4]int, n int) int {
	if n == 0 {
		return table[0]
	}
	return constRecursive(table, n-1) + table[n&3]
}

// A constant table that is read at places that aren't known, passed to
// procedures that read it, copied, and sliced.  Writing the copy doesn't
// change the table.
// n = 3 -> 2400, 100, 21, 10, 20, 40
func constTableUses(n int) int {
	print(constSum(&constTable, n))
	print(constRecursive(&constTable, n))
	mine := constTable
	mine[0] += n
	mine[1]++
	print(mine[1])
	print(constTable[0])
	print(constTable[1:][0])
	print(constTable[n])
	return 0
}

var setDirect = [2]int{1, 2}
var setPointer = [2]int{1, 2}
var setSlice = [2]int{1, 2}
var setStored = [2]int{1, 2}
var setReturned = [2]int{1, 2}
var setJoined = [2]int{1, 2}
var setOther = [2]int{1, 2}
var setCopied = [2]int{1, 2}
var setClosure = [2]int{1, 2}
var setRecursive = [2]int{1, 2}
var setValue = [2]int{1, 2}
var setBuiltin = [2]int{1, 2}
var setScalar = 1

func constSetFirst(p *[2]int, n int) {
	p[0] = n
}

func constSetAll(s []int, n int) {
	for i := range s {
		s[i] = n + i
	}
}

type constHolderT struct {
	p *[2]int
}

func constSetHeld(holder *constHolderT, n int) {
	holder.p[1] = n
}

func constSame(p *[2]int, n int) *[2]int {
	for i := 0; i < n; i++ {
		if p[0] == 100 {
			return nil
		}
	}
	return p
}

func constSetDeep(p *[2]int, n int) {
	if n == 0 {
		p[0] = 6
	} else {
		constSetDeep(p, n-1)
	}
}

// Each variable is changed in a different way, and then read at a known
// place.
// n = 5 -> 5, 5, 6, 5, 5, 5, 1, 5, 5, 6, 5, 7, 5
func constChanged(n int) int {
	setDirect[0] = n
	print(setDirect[0])
	constSetFirst(&setPointer, n)
	print(setPointer[0])
	constSetAll(setSlice[:], n)
	print(setSlice[1])
	holder := &constHolderT{p: &setStored}
	constSetHeld(holder, n)
	print(setStored[1])
	constSame(&setReturned, n)[0] = n
	print(setReturned[0])
	p := &setJoined
	if n < 0 {
		p = &setOther
	}
	for i := 0; i <= n; i++ {
		p[0] = i
	}
	print(setJoined[0])
	print(setOther[0])
	setCopied = [2]int{n, n}
	print(setCopied[0])
	change := func(k int) { setClosure[0] = k }
	change(n)
	print(setClosure[0])
	constSetDeep(&setRecursive, n)
	print(setRecursive[0])
	q := &setValue[1]
	*q = n
	print(setValue[1])
	copy(setBuiltin[:], []int{7, 8})
	print(setBuiltin[0])
	r := &setScalar
	*r = n
	print(setScalar)
	return 0
}
