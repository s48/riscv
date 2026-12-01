// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"github.com/s48/transform/cps"
)

// Library routines are code that primops call, such as code that needs
// a loop, which a primop's straight-line code can't have.  Those here,
// written in assembly, are in the runtime library, after the runtime
// package's code (see BuildRuntime), with global symbols, and are
// called as procedures in other objects are, by an auipc and a jalr
// that the linker fills in.  Their symbols have the runtime package's
// prefix, like those of the package's own procedures.
//
// They do not use the standard calling convention.  Like a system
// call, each has its arguments in fixed registers and changes only
// the registers that it lists, plus rTemp.  The call changes ra as
// well.

type libraryRoutineT struct {
	name     string
	generate func(insts *riscvInstsT)
}

// In the order in which they appear in the runtime library.
var libraryRoutines = []libraryRoutineT{
	{"copyBytes", func(insts *riscvInstsT) { generateCopyLoop(insts, 1) }},
	{"copyDoublewords", generateCopyDoublewords},
	{"zeroDoublewords", generateZeroDoublewords},
	{"compareStrings", generateCompareStrings},
	{"allocateObject", generateAllocateObject},
	{"allocateArray", generateAllocateArray},
}

// Puts the library routines' code, which the runtime library has, in
// .text after the code of the runtime package's procedures, listing it
// if asked.
func (object *objectBuilderT) writeRoutines(module *moduleT) {
	bits := module.routines.bits()
	for i, routine := range libraryRoutines {
		// Each routine's code ends where the next routine's starts,
		// except for the last routine's, which ends at the end of the
		// code.
		end := len(bits)
		if i+1 < len(libraryRoutines) {
			end = module.routineOffsets[libraryRoutines[i+1].name]
		}
		start := module.routineOffsets[routine.name]
		object.writeWords(routineSymbol(routine.name), (module.instCount+start)*4, bits[start:end])
	}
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
	insts.instructions[len(insts.instructions)-1].callTo = &codeTargetT{symbol: routineSymbol(name)}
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
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

func generateAllocateArray(insts *riscvInstsT) {
	size, descriptor, count, next := reg(10), reg(11), reg(12), reg(13)
	start := rTemp
	insts.branch(1, size, r0, 12) // bne: skip the next two if the size is not zero
	insts.addImm(rThread, reg(10), threadZeroObject)
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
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
