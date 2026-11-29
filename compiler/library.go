// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"github.com/s48/transform/cps"
)

// Library routines are added to the end of the code when they are
// called, much as the heap prelude is added to the start.  Until
// there are separate object files and linking, this is how code that
// needs a loop, which a primop's straight-line code can't have, is
// shared.
//
// They do not use the standard calling convention.  Like a system
// call, each has its arguments in fixed registers and changes only
// the registers that it lists, plus rTemp.  They are called with
// 'jal ra', so ra is changed as well.

type libraryRoutineT struct {
	name     string
	generate func(insts *riscvInstsT)
}

// In the order in which they appear in the code.
var libraryRoutines = []libraryRoutineT{
	{"copyBytes", func(insts *riscvInstsT) { generateCopyLoop(insts, 1) }},
	{"copyDoublewords", func(insts *riscvInstsT) { generateCopyLoop(insts, 8) }},
	{"compareStrings", generateCompareStrings},
}

// Call a library routine.  The offset is filled in when the code is
// laid out.
func (insts *riscvInstsT) callRoutine(name string) {
	insts.jFormat(0, rReturn, 0x6f) // jal ra, <name>
	insts.routine = name
}

// The copy routines copy a2 pieces, each 'piece' bytes, from a1 to a0.
// a2 must be greater than zero.  a0, a1, and a2 are changed.
func copyRoutineClobbers() []cps.RegisterT {
	return []cps.RegisterT{rReturn, reg(10), reg(11), reg(12)}
}

func generateCopyLoop(insts *riscvInstsT, piece int) {
	dest, src, count := reg(10), reg(11), reg(12)
	insts.loadSized(src, 0, rTemp, piece, false)
	insts.storeSized(rTemp, dest, 0, piece)
	insts.addImm(src, src, piece)
	insts.addImm(dest, dest, piece)
	insts.addImm(count, count, -1)
	insts.branch(1, count, r0, -20)        // bne: loop while count != 0
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

// compareStrings compares the strings whose records are in a0 and a1,
// byte by byte, unsigned, and leaves -1, 0, or 1 in a0 as the first is
// less than, equal to, or greater than the second.  a0-a5 are changed.
func compareStringsClobbers() []cps.RegisterT {
	return []cps.RegisterT{rReturn, reg(10), reg(11), reg(12), reg(13), reg(14), reg(15)}
}

func generateCompareStrings(insts *riscvInstsT) {
	x, y := reg(10), reg(11)
	xLength, yLength, count, yByte := reg(12), reg(13), reg(14), reg(15)
	xByte := rTemp
	insts.load(x, sliceLength, xLength)
	insts.load(y, sliceLength, yLength)
	insts.load(x, sliceData, x)
	insts.load(y, sliceData, y)
	insts.addImm(xLength, count, 0)      // mv: count is the shorter length
	insts.branch(7, yLength, xLength, 8) // bgeu: skip if y is at least as long
	insts.addImm(yLength, count, 0)
	// loop:
	insts.branch(0, count, r0, 40) // beq: compare the lengths if no bytes are left
	insts.loadSized(x, 0, xByte, 1, false)
	insts.loadSized(y, 0, yByte, 1, false)
	insts.branch(1, xByte, yByte, 20) // bne: compare the bytes if they differ
	insts.addImm(x, x, 1)
	insts.addImm(y, y, 1)
	insts.addImm(count, count, -1)
	insts.jFormat(-28, r0, 0x6f) // j loop
	// The bytes differ: compare them as the lengths are compared.
	insts.addImm(xByte, xLength, 0)
	insts.addImm(yByte, yLength, 0)
	// Compare the lengths: (y < x) - (x < y).
	insts.rFormat(0, yLength, xLength, 3, rTemp, 0x33) // sltu: x < y
	insts.rFormat(0, xLength, yLength, 3, yByte, 0x33) // sltu: y < x
	insts.rFormat(0x20, rTemp, yByte, 0, x, 0x33)      // sub
	insts.iFormat(0, rReturn, 0, r0, 0x67)             // jalr zero, 0(ra)
}
