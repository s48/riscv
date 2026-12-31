// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Loops whose reads of memory don't change, which loop-invariant code
// motion (see transform's loop/licm.go) moves out of loops that write
// nothing.

type hoistT struct {
	k     int
	scale int
}

// A pointer to a new hoistT if 'm' isn't zero, and nil if it is.
func hoistPointer(m int) *hoistT {
	if m == 0 {
		return nil
	}
	return &hoistT{k: m, scale: m}
}

// Reads moved out of a loop that writes nothing; reads that stay in a
// loop that writes what they read; reads through a nil pointer in a
// conditional and in a loop that runs zero times, which must not be
// done; and a read moved out of an inner loop but not out of the outer
// loop, which writes it.
// n = 10, m = 0 -> 120, 75, 10, 0, 90
func hoistedReads(n int, m int) int {
	p := &hoistT{k: 3, scale: 2}
	sum := 0
	for i := 0; i < n; i++ {
		sum += i*p.scale + p.k
	}
	print(sum)
	sum = 0
	for i := 0; i < n; i++ {
		sum += p.k
		p.k++
	}
	print(sum)
	q := hoistPointer(m)
	sum = 0
	for i := 0; i < n; i++ {
		if q != nil {
			sum += q.k
		}
		sum += 1
	}
	print(sum)
	sum = 0
	for i := 0; i < m; i++ {
		sum += q.k
	}
	print(sum)
	sum = 0
	for j := 0; j < 3; j++ {
		for i := 0; i < n; i++ {
			sum += p.scale
		}
		p.scale++
	}
	print(sum)
	return 0
}
