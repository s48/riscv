// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"github.com/s48/transform/cps"
)

// Library routines are code that primops call, such as code that needs
// a loop, which a primop's straight-line code can't have.  Those here,
// written in assembly, are generated for every program, as a module of
// their own (see routinesObject), with global symbols, and are called
// by an auipc and a jalr that the linker fills in.  Their symbols have
// the runtime package's prefix, like those of the package's own
// procedures.
//
// They do not use the standard calling convention.  Like a system
// call, each has its arguments in fixed registers and changes only
// the registers that it lists, plus rTemp.  The call changes ra as
// well.

type libraryRoutineT struct {
	name     string
	generate func(insts *riscvInstsT)
}

// In the order in which they appear in the routines' module.
var libraryRoutines = []libraryRoutineT{
	{"copyBytes", func(insts *riscvInstsT) { generateCopyLoop(insts, 1) }},
	{"copyDoublewords", generateCopyDoublewords},
	{"zeroDoublewords", generateZeroDoublewords},
	{"moveBytes", generateMoveBytes},
	{"appendElements", func(insts *riscvInstsT) { generateAppend(insts, false) }},
	{"appendSpread", func(insts *riscvInstsT) { generateAppend(insts, true) }},
	{"sliceToArray", generateSliceToArray},
	{"concatStrings", generateConcatStrings},
	{"compareStrings", generateCompareStrings},
	{"compareBytes", func(insts *riscvInstsT) { generateCompareLoop(insts, 1) }},
	{"compareDoublewords", func(insts *riscvInstsT) { generateCompareLoop(insts, 8) }},
	{"allocateObject", generateAllocateObject},
	{"allocateArray", generateAllocateArray},
}

// The library routines, as a module of their own, with no package.
// Their code needs nothing filled in.
func routinesObject() *moduleObjectT {
	insts := &riscvInstsT{}
	starts := []int{}
	for _, routine := range libraryRoutines {
		starts = append(starts, len(insts.instructions))
		routine.generate(insts)
	}
	for _, inst := range insts.instructions {
		if inst.fixup != nil {
			panic("a library routine has an instruction to be filled in")
		}
	}
	bits := insts.bits()
	object := &moduleObjectT{code: make([]uint32, len(bits)), initProc: -1}
	for i, routine := range libraryRoutines {
		// Each routine's code ends where the next routine's starts,
		// except for the last routine's, which ends at the end of the
		// code.
		end := len(bits)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		symbol := routineSymbol(routine.name)
		object.addWords(starts[i], symbol, bits[starts[i]:end])
		object.procs = append(object.procs, objectProcT{symbol: symbol, offset: starts[i], global: true})
	}
	return object
}

// The import path of the package that the library routines are in, as
// far as their symbols are concerned.
const runtimePackage = "github.com/s48/riscv/compiler/runtime"

func routineSymbol(name string) string {
	return pathToPrefix(runtimePackage) + "." + name
}

// The number of instructions in a call to a library routine.
const routineCallSize = 2

// Call a library routine, with an auipc and a jalr whose offsets the
// linker fills in.
func (insts *riscvInstsT) callRoutine(name string) {
	insts.auipc(0, rReturn)
	insts.instructions[len(insts.instructions)-1].fixup = &fixupT{kind: callSymbol, symbol: routineSymbol(name)}
	insts.iFormat(0, rReturn, 0, rReturn, 0x67) // jalr ra, 0(ra)
}

// The copy routines copy a2 pieces, each 'piece' bytes, from a1 to a0,
// in increasing order of address.  a2 must be greater than zero (though
// copyDoublewords also allows zero).  a0, a1, and a2 are changed.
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

// The number of doublewords that copyDoublewords and zeroDoublewords
// do in each iteration of their unrolled loops.
const unrolledWords = 8

// copyDoublewords, unrolled.  While at least unrolledWords doublewords
// are left, it copies that many in each iteration, and then copies the
// rest one at a time.  The count is kept unrolledWords lower than the
// number left in the unrolled loop, so that the test is against zero
// and needs no other register.  Each word is loaded and stored before
// the next, through rTemp, so the copy is the same as a doubleword
// loop's, even when the source and destination overlap.
func generateCopyDoublewords(insts *riscvInstsT) {
	dest, src, count := reg(10), reg(11), reg(12)
	unrolled := len(insts.instructions)
	insts.addImm(count, count, -unrolledWords)
	insts.branch(4, count, r0, (unrolledWords*2+4)*4) // blt: fewer than unrolledWords are left
	for i := range unrolledWords {
		insts.load(src, i*8, rTemp)
		insts.store(rTemp, dest, i*8)
	}
	insts.addImm(src, src, unrolledWords*8)
	insts.addImm(dest, dest, unrolledWords*8)
	insts.jFormat((unrolled-len(insts.instructions))*4, r0, 0x6f) // j: the next unrolledWords
	insts.addImm(count, count, unrolledWords)
	single := len(insts.instructions)
	insts.branch(0, count, r0, 7*4) // beq: done
	insts.load(src, 0, rTemp)
	insts.store(rTemp, dest, 0)
	insts.addImm(src, src, 8)
	insts.addImm(dest, dest, 8)
	insts.addImm(count, count, -1)
	insts.jFormat((single-len(insts.instructions))*4, r0, 0x6f) // j: the next one
	insts.iFormat(0, rReturn, 0, r0, 0x67)                      // jalr zero, 0(ra)
}

// The moveBytes routine copies a2 bytes from a1 to a0, where the two may
// overlap, as Go's copy allows.  a2 may be zero.  It changes the same
// registers as the copy routines (see copyRoutineClobbers).
func generateMoveBytes(insts *riscvInstsT) {
	generateMove(insts, reg(10), reg(11), reg(12))
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

// Copies 'count' bytes from 'src' to 'dest', which may overlap, changing
// all three and rTemp.  If the destination is above the source it
// copies from the end down, so that no byte is overwritten before it is
// copied.
func generateMove(insts *riscvInstsT, dest, src, count any) {
	byteLoop := func(step int) *riscvInstsT {
		loop := &riscvInstsT{}
		if step < 0 {
			loop.addImm(src, src, -1)
			loop.addImm(dest, dest, -1)
		}
		loop.loadSized(src, 0, rTemp, 1, false)
		loop.storeSized(rTemp, dest, 0, 1)
		if 0 < step {
			loop.addImm(src, src, 1)
			loop.addImm(dest, dest, 1)
		}
		loop.addImm(count, count, -1)
		// j: back to the beq that skips this loop, just before it
		loop.jFormat(-(len(loop.instructions)+1)*4, r0, 0x6f)
		return loop
	}
	up := &riscvInstsT{}
	up.skipIf(0, count, r0, byteLoop(1)) // beq: done
	down := &riscvInstsT{}
	down.rFormat(0, count, src, 0, src, 0x33)   // add: the end of the source
	down.rFormat(0, count, dest, 0, dest, 0x33) // add: the end of the destination
	down.skipIf(0, count, r0, byteLoop(-1))     // beq: done
	// j: past the downward copy, at the end of the upward one
	up.jFormat((len(down.instructions)+1)*4, r0, 0x6f)
	insts.skipIf(6, src, dest, up) // bltu: copy downward if the source is below the destination
	insts.instructions = append(insts.instructions, down.instructions...)
}

// The zeroDoublewords routine sets a1 doublewords, starting at a0, to
// zero.  a1 may be zero.  a0 and a1 are changed.  Like copyDoublewords
// it is unrolled.
func zeroRoutineClobbers() []cps.RegisterT {
	return []cps.RegisterT{rReturn, reg(10), reg(11)}
}

func generateZeroDoublewords(insts *riscvInstsT) {
	address, count := reg(10), reg(11)
	unrolled := len(insts.instructions)
	insts.addImm(count, count, -unrolledWords)
	insts.branch(4, count, r0, (unrolledWords+3)*4) // blt: fewer than unrolledWords are left
	for i := range unrolledWords {
		insts.store(r0, address, i*8)
	}
	insts.addImm(address, address, unrolledWords*8)
	insts.jFormat((unrolled-len(insts.instructions))*4, r0, 0x6f) // j: the next unrolledWords
	insts.addImm(count, count, unrolledWords)
	single := len(insts.instructions)
	insts.branch(0, count, r0, 5*4) // beq: done
	insts.store(r0, address, 0)
	insts.addImm(address, address, 8)
	insts.addImm(count, count, -1)
	insts.jFormat((single-len(insts.instructions))*4, r0, 0x6f) // j: the next one
	insts.iFormat(0, rReturn, 0, r0, 0x67)                      // jalr zero, 0(ra)
}

// compareStrings compares the string whose data pointer and length are
// in a0 and a1 with the one in a2 and a3, byte by byte, unsigned, and
// leaves -1, 0, or 1 in a0 as the first is less than, equal to, or
// greater than the second.  a0-a5 are changed.
func compareStringsClobbers() []cps.RegisterT {
	return []cps.RegisterT{rReturn, reg(10), reg(11), reg(12), reg(13), reg(14), reg(15)}
}

func generateCompareStrings(insts *riscvInstsT) {
	x, xLength, y, yLength := reg(10), reg(11), reg(12), reg(13)
	count, yByte := reg(14), reg(15)
	xByte := rTemp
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

// The compare routines compare a2 pieces, each 'piece' bytes, at a0
// with those at a1, and leave 0 in a0 if they are all the same and 1 if
// any differ.  a2 may be zero.  a0-a3 are changed.
func compareRoutineClobbers() []cps.RegisterT {
	return []cps.RegisterT{rReturn, reg(10), reg(11), reg(12), reg(13)}
}

func generateCompareLoop(insts *riscvInstsT, piece int) {
	x, y, count, yPiece := reg(10), reg(11), reg(12), reg(13)
	xPiece := rTemp
	// loop:
	insts.branch(0, count, r0, 32) // beq: equal if no pieces are left
	insts.loadSized(x, 0, xPiece, piece, false)
	insts.loadSized(y, 0, yPiece, piece, false)
	insts.branch(1, xPiece, yPiece, 28) // bne: they differ
	insts.addImm(x, x, piece)
	insts.addImm(y, y, piece)
	insts.addImm(count, count, -1)
	insts.jFormat(-28, r0, 0x6f) // j loop
	// equal:
	insts.addImm(r0, x, 0)                 // li a0, 0
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
	// differ:
	insts.addImm(r0, x, 1)                 // li a0, 1
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

//----------------------------------------------------------------
// Heap allocation.
//
// Every heap object starts with a header: the address of its type's
// descriptor (see heap_descriptor.go), and, for an array made by make,
// its element count after that.  The object's value, its address, is
// the address of its data, after the header, so only allocation sees
// the header.
//
//   fixed-size object:  descriptor | data
//   made array:         descriptor | count | data
//
// Allocation also sets the object's bit in the object-start bitmap: one
// bit for each 8 bytes of the heap, set for the address of each object's
// header, which is how the collector will find the object that an
// interior pointer points into.

const (
	ObjectHeaderSize = 8  // a fixed-size object's header
	ArrayHeaderSize  = 16 // a made array's header
)

// The thread object, pointed to by rThread, holds the bounds of the
// space that the program allocates from, the current space, and the
// heap pointer in it; the address of the object-start bitmap and the
// address that its first bit is for; the bounds of the other space,
// which the collector copies into; and the bounds of the program's root
// table (see addGcRoots).  _start sets them (see startObject).
//
// Every object of size zero, such as a struct{} or the data of a
// make([]int, 0), is at threadZeroObject in the thread object.  Nothing
// is ever stored there.  If zero-size objects were allocated from the
// heap, each would be at the address of the next object, and a garbage
// collector would take a pointer to it as a pointer to that object.  Go
// also uses a single shared location.
const (
	ThreadHeapBase    = 0 // the start of the current space
	ThreadHeapPointer = 8
	ThreadHeapLimit   = 16 // the end of the current space
	threadZeroObject  = 24
	ThreadBitmap      = 32
	ThreadBitmapBase  = 40 // the address that the bitmap's first bit is for
	ThreadOtherBase   = 48 // the start of the other space
	ThreadOtherLimit  = 56 // the end of the other space
	ThreadRootsStart  = 64
	ThreadRootsEnd    = 72
	ThreadSize        = 80 // in bytes
)

// Allocate 'size' bytes of data with the descriptor 'descriptor',
// leaving the object's address in a0.  An object of size zero is the
// thread's zero-size object, with no header.
func (insts *riscvInstsT) allocateObject(size int, descriptor []byte) {
	insts.generator.usesHeap = true
	if size == 0 {
		insts.addImm(rThread, rArg0, threadZeroObject)
		return
	}
	insts.loadImmediate((size+7)&^7, rArg0)
	insts.loadDescriptorAddress(descriptor, reg(11))
	insts.callRoutine("allocateObject")
}

// The registers that allocating 'size' bytes changes, which are the
// allocateObject routine's, or only a0, which holds the result, if
// 'size' is zero.
func allocateObjectClobbers(size int) []cps.RegisterT {
	if size == 0 {
		return []cps.RegisterT{rArg0}
	}
	return allocateClobbers()
}

// The allocateObject routine allocates an object with a one-word
// header: a0 is the size of its data, a multiple of 8 and not zero,
// and a1 the address of its descriptor.  It leaves the address of the
// data in a0, and traps if the heap runs out.  allocateArray is the same
// for an array made by make, with the element count in a2, which goes
// in the second header word; a size of zero gives the thread's zero-size
// object, with no header.  Both change a0-a3.  The new object is
// zeros, as the free part of the current space always is: the
// emulator's memory starts out zeroed, and the garbage collector zeroes
// the space that it has collected (see runtime/collector.go).
func allocateClobbers() []cps.RegisterT {
	return []cps.RegisterT{rReturn, reg(10), reg(11), reg(12), reg(13)}
}

func generateAllocateObject(insts *riscvInstsT) {
	generateObjectAllocation(insts)
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

// Allocates an object, as allocateObject does, leaving its data's
// address in a0.  It changes a0-a3 and rTemp.
func generateObjectAllocation(insts *riscvInstsT) {
	size, descriptor, next, limit := reg(10), reg(11), reg(12), reg(13)
	start := rTemp
	insts.load(rThread, ThreadHeapPointer, start)
	insts.rFormat(0, size, start, 0, next, 0x33) // add
	insts.addImm(next, next, ObjectHeaderSize)
	insts.load(rThread, ThreadHeapLimit, limit)
	insts.branch(7, limit, next, 8) // bgeu: skip the ebreak if limit >= next
	insts.trap()
	insts.store(next, rThread, ThreadHeapPointer)
	insts.store(descriptor, start, 0)
	generateSetStartBit(insts, start)
	insts.addImm(start, reg(10), ObjectHeaderSize)
}

func generateAllocateArray(insts *riscvInstsT) {
	size := reg(10)
	insts.branch(1, size, r0, 12) // bne: skip the next two if the size is not zero
	insts.addImm(rThread, reg(10), threadZeroObject)
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
	generateArrayAllocation(insts)
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

// Allocates an array, as allocateArray does, for a size that is not
// zero, leaving its data's address in a0.  It changes a0-a3 and rTemp.
func generateArrayAllocation(insts *riscvInstsT) {
	size, descriptor, count, next := reg(10), reg(11), reg(12), reg(13)
	start := rTemp
	insts.load(rThread, ThreadHeapPointer, start)
	insts.rFormat(0, size, start, 0, next, 0x33) // add
	insts.addImm(next, next, ArrayHeaderSize)
	insts.load(rThread, ThreadHeapLimit, size) // the size is no longer needed
	insts.branch(7, size, next, 8)             // bgeu: skip the ebreak if limit >= next
	insts.trap()
	insts.store(next, rThread, ThreadHeapPointer)
	insts.store(descriptor, start, 0)
	insts.store(count, start, 8)
	generateSetStartBit(insts, start)
	insts.addImm(start, reg(10), ArrayHeaderSize)
}

// Emits a branch that skips 'block' if 'rs1 <funct3> rs2' (see branch),
// followed by 'block'.
func (insts *riscvInstsT) skipIf(funct3 uint32, rs1 any, rs2 any, block *riscvInstsT) {
	insts.branch(funct3, rs1, rs2, (len(block.instructions)+1)*4)
	insts.instructions = append(insts.instructions, block.instructions...)
}

// The append routines do 'append' on the fields of a slice, and return
// the fields of the new one, of which the caller makes a record only if
// it needs one.  Both take the slice's data pointer in a0, which is null
// for a nil slice, its length in a1, its capacity in a2, the element
// size in a5, and the descriptor of a made array of the elements in a6.
// If the capacity is too small for the elements and the new ones they
// allocate a new array, of twice the capacity or the new length,
// whichever is more, and copy the slice's elements to it.  They leave
// the old or new data pointer in a0, the new length in a1, and the
// capacity in a2.  They trap if the new capacity or the array's size is
// 2^20 or more, as newArray does, and if the heap runs out.
//   - appendElements takes the number of new elements in a3, and leaves
//     the address of the first one in a3 for the caller to fill in.
//   - appendSpread, for append(s, x...), takes the data pointer of the
//     slice or string x in a3 and its length in a4, and copies its
//     elements, which may overlap the slice's.
//
// They change ra, a0-a7 and t1-t6.
func appendClobbers() []cps.RegisterT {
	clobbers := []cps.RegisterT{rReturn}
	for _, i := range []int{10, 11, 12, 13, 14, 15, 16, 17, 6, 7, 28, 29, 30, 31} {
		clobbers = append(clobbers, reg(i))
	}
	return clobbers
}

func generateAppend(insts *riscvInstsT, spread bool) {
	// Registers.  Allocation changes a0-a3, so everything that has to
	// last across an allocation is moved to a4-a7 or t1-t6 first.
	elementSize, arrayDescriptor := reg(6), reg(7) // t1, t2
	oldLength, newLength := reg(28), reg(29)       // t3, t4
	sourceData, byteCount := reg(30), reg(31)      // t5, t6
	added, capacity, data, newCapacity := reg(14), reg(15), reg(16), reg(17)

	// Move the inputs: the element size and the descriptor out of a5 and
	// a6 first, as the capacity and the data pointer go there.  The
	// number of elements being added is a3, or, for x..., x's length,
	// which is already in a4, with x's data pointer saved for the copy at
	// the end.
	insts.addImm(reg(15), elementSize, 0)
	insts.addImm(reg(16), arrayDescriptor, 0)
	if spread {
		insts.addImm(reg(13), sourceData, 0)
	} else {
		insts.addImm(reg(13), added, 0)
	}
	insts.addImm(reg(11), oldLength, 0)
	insts.addImm(reg(12), capacity, 0)
	insts.addImm(reg(10), data, 0)
	insts.rFormat(0, added, oldLength, 0, newLength, 0x33) // add: the new length

	// If there isn't room, replace 'data' and 'capacity' with a new,
	// larger array holding a copy of the old elements.  The code for
	// each conditional part is made separately, so that skipIf knows how
	// far to branch over it, and is then added after the branch.
	grow := &riscvInstsT{}

	// The new capacity: twice the old one, or the new length if that is
	// more.
	grow.rFormat(0, capacity, capacity, 0, newCapacity, 0x33) // add: twice the capacity
	more := &riscvInstsT{}
	more.addImm(newLength, newCapacity, 0)
	grow.skipIf(7, newCapacity, newLength, more) // bgeu: twice is enough

	// The array's size in bytes, trapping if it or the capacity is
	// unreasonably large, as newArray does, and rounding it up to a
	// whole number of words.
	grow.rFormat(0x01, elementSize, newCapacity, 0, byteCount, 0x33) // mul: the array's size
	for _, value := range []*registerT{newCapacity, byteCount} {
		grow.iFormat(20, value, 5, rTemp, 0x13) // srli
		trap := &riscvInstsT{}
		trap.trap()
		grow.skipIf(0, rTemp, r0, trap) // beq: it is less than 2^20
	}
	grow.addImm(byteCount, byteCount, 7)
	grow.iFormat(-8, byteCount, 7, byteCount, 0x13) // andi: round up to a multiple of 8

	// Allocate the new array and copy the old elements into it, after
	// which 'data' is the new array.  The old elements are copied from
	// the old 'data', so it is replaced only afterwards.
	allocate := &riscvInstsT{}
	allocate.addImm(byteCount, reg(10), 0)
	allocate.addImm(arrayDescriptor, reg(11), 0)
	allocate.addImm(newCapacity, reg(12), 0)
	generateArrayAllocation(allocate)
	allocate.rFormat(0x01, elementSize, oldLength, 0, byteCount, 0x33) // mul: the bytes to copy
	allocate.addImm(data, reg(11), 0)                                  // from the old array
	allocate.addImm(reg(10), data, 0)
	allocate.addImm(reg(10), reg(12), 0) // to the new one
	generateMove(allocate, reg(12), reg(11), byteCount)

	// If the size is zero, as for elements of size zero, there is
	// nothing to allocate or copy: they all share the zero-size object.
	// This is the 'else' of the allocation, which it jumps over.
	empty := &riscvInstsT{}
	empty.addImm(rThread, data, threadZeroObject)
	empty.jFormat((len(allocate.instructions)+1)*4, r0, 0x6f) // j: past the allocation
	grow.skipIf(1, byteCount, r0, empty)                      // bne: the size is not zero
	grow.instructions = append(grow.instructions, allocate.instructions...)
	grow.addImm(newCapacity, capacity, 0)

	// The growth is skipped if there is already room.
	insts.skipIf(7, capacity, newLength, grow) // bgeu: there is room

	// The address of the first new element, just past the old ones, is
	// returned in a3 by appendElements, for the caller to fill in the
	// elements.  appendSpread fills them in itself, by copying x's
	// elements there.  They may overlap the slice's own elements, as
	// in append(s[:1], s...), which generateMove allows for.
	insts.rFormat(0x01, elementSize, oldLength, 0, oldLength, 0x33) // mul: the old elements' bytes
	insts.rFormat(0, oldLength, data, 0, reg(13), 0x33)             // add: the first new element
	if spread {
		insts.rFormat(0x01, elementSize, added, 0, byteCount, 0x33) // mul: the new elements' bytes
		generateMove(insts, reg(13), sourceData, byteCount)
	}

	// The new slice's fields.
	insts.addImm(data, reg(10), 0)
	insts.addImm(newLength, reg(11), 0)
	insts.addImm(capacity, reg(12), 0)
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

// The concatStrings routine returns a new string with the bytes of the
// string whose data pointer and length are in a0 and a1 followed by
// those of the string in a2 and a3.  a4 is the descriptor of a made
// array of bytes.  It traps if the new length is 2^20 or more, as
// newArray does, and if the heap runs out.  The new string's data
// pointer and length are left in a0 and a1.  It changes the same
// registers as the append routines (see appendClobbers).
func generateConcatStrings(insts *riscvInstsT) {
	firstData, firstLength := reg(6), reg(7)        // t1, t2
	secondData, secondLength := reg(28), reg(29)    // t3, t4
	arrayDescriptor, length := reg(30), reg(31)     // t5, t6
	data, dest, copied := reg(14), reg(15), reg(16) // a4, a5, a6

	// Move the strings out of the way, and find the new length,
	// trapping if it is unreasonably large.
	insts.addImm(reg(10), firstData, 0)
	insts.addImm(reg(11), firstLength, 0)
	insts.addImm(reg(12), secondData, 0)
	insts.addImm(reg(13), secondLength, 0)
	insts.addImm(reg(14), arrayDescriptor, 0)
	insts.rFormat(0, secondLength, firstLength, 0, length, 0x33) // add
	insts.iFormat(20, length, 5, rTemp, 0x13)                    // srli
	trap := &riscvInstsT{}
	trap.trap()
	insts.skipIf(0, rTemp, r0, trap) // beq: it is less than 2^20

	// Allocate the new bytes and copy both strings into them, unless
	// there are none, when the data is the zero-size object.  The
	// copies are made with generateMove, which may copy from the end
	// down, so the second string's destination is found from the start
	// of the data, not from where the first copy ends.
	insts.addImm(rThread, data, threadZeroObject)
	allocate := &riscvInstsT{}
	allocate.addImm(length, reg(10), 7)
	allocate.iFormat(-8, reg(10), 7, reg(10), 0x13) // andi: round up to a multiple of 8
	allocate.addImm(arrayDescriptor, reg(11), 0)    // the array descriptor
	allocate.addImm(length, reg(12), 0)             // the count
	generateArrayAllocation(allocate)
	allocate.addImm(reg(10), data, 0)
	allocate.addImm(firstLength, copied, 0)
	allocate.addImm(data, dest, 0)
	generateMove(allocate, dest, firstData, firstLength)
	allocate.rFormat(0, copied, data, 0, dest, 0x33) // add: just past the first string's bytes
	generateMove(allocate, dest, secondData, secondLength)
	insts.skipIf(0, length, r0, allocate) // beq: there are no bytes

	// Return the new string's data pointer and length.
	insts.addImm(data, reg(10), 0)
	insts.addImm(length, reg(11), 0)
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

// The sliceToArray routine returns a new array with the first a2
// elements of the slice whose data pointer is in a0 and whose length is
// in a1, a3 bytes in all, and traps if the slice has fewer than a2
// elements.  a4 is the descriptor of the array.  The array is left in
// a0.  It changes ra and a0-a7.
func sliceToArrayClobbers() []cps.RegisterT {
	return []cps.RegisterT{rReturn, reg(10), reg(11), reg(12), reg(13), reg(14), reg(15), reg(16), reg(17)}
}

func generateSliceToArray(insts *riscvInstsT) {
	data, length, count, byteCount, descriptor := reg(10), reg(11), reg(12), reg(13), reg(14)
	sourceData, copyCount, dest := reg(15), reg(16), reg(17)
	trap := &riscvInstsT{}
	trap.trap()
	insts.skipIf(7, length, count, trap) // bgeu: the slice is long enough
	// Allocation changes a0-a3, so the data pointer and the size are
	// moved first.
	insts.addImm(data, sourceData, 0)
	insts.addImm(byteCount, copyCount, 0)
	// An array of size zero is the zero-size object.
	empty := &riscvInstsT{}
	empty.addImm(rThread, reg(10), threadZeroObject)
	empty.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
	insts.skipIf(1, byteCount, r0, empty)  // bne: the size is not zero
	insts.addImm(byteCount, reg(10), 7)
	insts.iFormat(-8, reg(10), 7, reg(10), 0x13) // andi: round up to a multiple of 8
	insts.addImm(descriptor, reg(11), 0)
	generateObjectAllocation(insts)
	insts.addImm(reg(10), dest, 0)
	generateMove(insts, dest, sourceData, copyCount)
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

// Sets the bitmap bit for 'start', an object's header address, changing
// a1-a3.
func generateSetStartBit(insts *riscvInstsT, start any) {
	index, word, mask := reg(13), reg(12), reg(11)
	insts.load(rThread, ThreadBitmapBase, index)
	insts.rFormat(0x20, index, start, 0, index, 0x33) // sub: the offset in the heap
	insts.iFormat(3, index, 5, index, 0x13)           // srli: the bit's index
	insts.iFormat(6, index, 5, word, 0x13)            // srli: its word's index
	insts.iFormat(3, word, 1, word, 0x13)             // slli: its word's byte offset
	insts.load(rThread, ThreadBitmap, mask)
	insts.rFormat(0, mask, word, 0, word, 0x33) // add: the word's address
	insts.iFormat(63, index, 7, index, 0x13)    // andi: the bit in the word
	insts.addImm(r0, mask, 1)
	insts.rFormat(0, index, mask, 1, mask, 0x33) // sll
	insts.load(word, 0, index)
	insts.rFormat(0, mask, index, 6, index, 0x33) // or
	insts.store(index, word, 0)
}
