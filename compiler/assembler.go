// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"fmt"
	"go/token"
	"math/bits"

	"github.com/s48/transform/cps"
	"github.com/s48/transform/regs"
)

// The instructions for one call, as a primop generates them.
type riscvInstsT struct {
	instructions []instT
	// Has the frame of the procedure being generated, and records the
	// module's templates, string literals, and descriptors, and whether
	// it allocates.  It is nil for code that needs none of these.
	generator *codeGeneratorT
}

// Adds the instruction 'bits'.
func (insts *riscvInstsT) add(bits uint32) {
	insts.instructions = append(insts.instructions, instT{bits: bits})
}

// Sets the source position of all of the instructions to 'pos'.
func (insts *riscvInstsT) setSource(pos token.Pos) {
	for i := range insts.instructions {
		insts.instructions[i].pos = pos
	}
}

// The instructions' bits, for code that needs nothing filled in.
func (insts *riscvInstsT) bits() []uint32 {
	result := make([]uint32, len(insts.instructions))
	for i, inst := range insts.instructions {
		result[i] = inst.bits
	}
	return result
}

type instT struct {
	bits uint32
	pos  token.Pos
	// What link has to do to the instruction, if anything.  The fixup's
	// 'at' is set when the code is laid out (see makeObject).
	fixup *fixupT
	// For a callProc or codeAddress fixup, the procedure in this module
	// that it refers to.  Until the code is laid out the fixup's target
	// is an offset from the start of this procedure's code.
	proc *cps.CallNodeT
	// Whether this is the branch of a conditional, and if so the index of
	// the conditional's next call that is reached when it is taken (see
	// branch).
	isBranch  bool
	takenNext int
}

type codeGeneratorT struct {
	allocation *regs.RegAllocationT
	frame      *frameT  // for the procedure being generated
	usesHeap   bool     // some call allocates, so the heap prelude is needed
	templates  [][]byte // in the order first used
	strings    []string // string literals, in the order first used
	// heap objects' descriptors, in the order first used
	descriptors [][]byte
}

// The allocation is set for each package procedure as it is compiled.
func makeCodeGenerator() *codeGeneratorT {
	return &codeGeneratorT{}
}

// The frame has, from the bottom up, the outgoing area, the spill
// slots, if there are any, one more for use by parallelMove, the
// callee-saved registers that the procedure uses, and the objects that
// it makes that can be in its frame.
//
// The outgoing area holds the arguments and results of the procedure's
// calls that are not passed in a0-a7, so it is as large as the most that
// any one call needs (see passOnStack).
//
// The objects are those of the calls to 'new' that the escape analysis
// marks (see backend.FindEscapes), each with a place of its own.  They are
// last so that a large one leaves the slots' offsets small enough for
// loads and stores.  A frame larger than an immediate can reach is made
// and removed by way of rTemp (see adjustStack).
type frameT struct {
	size        int // in bytes, zero if there is no frame
	outgoing    int // in bytes
	scratchSlot int
	saved       []cps.RegisterT
	savedSlot   int // slot of the first saved register
	// The byte offsets of the objects, by the calls to 'new' that make
	// them.
	objects map[*cps.CallNodeT]int
}

// The byte offset of a slot from the bottom of the frame.
func (frame *frameT) slotOffset(slot int) int {
	return frame.outgoing + slot*8
}

// 'outgoing' is the size in bytes of the procedure's outgoing area (see
// passOnStack).
func (generator *codeGeneratorT) setProc(proc *cps.CallNodeT, outgoing int) {
	allocation := generator.allocation.Frames[proc]
	frame := &frameT{
		outgoing:    outgoing,
		scratchSlot: allocation.NumSlots,
		savedSlot:   allocation.NumSlots,
	}
	if 0 < allocation.NumSlots {
		frame.savedSlot += 1 // the scratch slot is only needed if there are slots
	}
	for _, register := range allocation.Registers {
		if isCalleeSaved(register) {
			frame.saved = append(frame.saved, register)
		}
	}
	objectsStart := frame.slotOffset(frame.savedSlot + len(frame.saved))
	objectsSize := 0
	frame.objects, objectsSize = frameObjects(proc, objectsStart)
	if 0 < frame.outgoing || 0 < allocation.NumSlots || 0 < len(frame.saved) ||
		0 < objectsSize {

		// keep the stack aligned
		frame.size = (objectsStart + objectsSize + 15) &^ 15
	}
	generator.frame = frame
}

// The offsets of the objects in the frame of 'proc', starting at
// 'start', by the calls to 'new' that make them, and the bytes that
// they take.  The calls are those in 'proc', and not in the procedures
// nested in it, which have frames of their own.
func frameObjects(proc *cps.CallNodeT, start int) (map[*cps.CallNodeT]int, int) {
	objects := map[*cps.CallNodeT]int{}
	size := 0
	var find func(call *cps.CallNodeT)
	find = func(call *cps.CallNodeT) {
		if isFrameNew(call) {
			objects[call] = start + size
			size += (call.Outputs[0].Type.(nativeTypeT).sizeBytes() + 7) &^ 7
		}
		for _, input := range call.Inputs {
			if cps.IsJumpLambdaNode(input) {
				find(input.(*cps.CallNodeT))
			}
		}
		for _, next := range call.Next {
			find(next)
		}
	}
	find(proc.Next[0])
	return objects, size
}

// sp += delta, by way of rTemp if 'delta' doesn't fit in an immediate.
func (insts *riscvInstsT) adjustStack(delta int) {
	if signedLen(delta) <= 12 {
		insts.addImm(rStack, rStack, delta)
		return
	}
	insts.loadImmediate(delta, rTemp)
	insts.rFormat(0, rTemp, rStack, 0, rStack, 0x33) // add
}

func (generator *codeGeneratorT) GenerateCall(call *cps.CallNodeT) ([]instT, int) {
	insts := &riscvInstsT{generator: generator}
	moves := generator.allocation.Moves[call]
	if moves != nil {
		parallelMove(insts, moves.Before)
		parallelMove(insts, moves.At)
	}
	call.Primop.(riscvPrimopT).generate(insts, call)
	insts.setSource(call.Source())
	return insts.instructions, len(insts.instructions)
}

func (generator *codeGeneratorT) JumpSize(
	call *cps.CallNodeT,
	offset int,
	offsets []int,
) int {
	return call.Primop.(riscvJumpPrimopT).jumpSize(call, offset, offsets)
}

func (generator *codeGeneratorT) GenerateJump(
	call *cps.CallNodeT,
	offset int,
	offsets []int,
	jumpSize int,
) []instT {
	insts := &riscvInstsT{}
	call.Primop.(riscvJumpPrimopT).generateJump(insts, call, offset, offsets,
		jumpSize)
	insts.setSource(call.Source())
	return insts.instructions
}

// funct7:7 rs2:5 rs1:5 funct3:3 rd:5 op:7
func (insts *riscvInstsT) rFormat(
	funct7 uint32,
	rs2 any,
	rs1 any,
	funct3 uint32,
	rd any,
	op uint32,
) {
	inst := makeInst([]int{7, 5, 5, 3, 5, 7},
		funct7, regNumber(rs2), regNumber(rs1), funct3, regNumber(rd), op)
	insts.add(inst)
}

// imm7:7 rs2:5 rs1:5 funct3:3 imm5:5 op:7
// imm7 11:5   imm5 4:0
func (insts *riscvInstsT) sFormat(
	imm12s int,
	rs2 any,
	rs1 any,
	funct3 uint32,
	op uint32,
) {
	if 12 < signedLen(imm12s) {
		panic("sFormat imm12 out of range")
	}
	imm7 := uint32((imm12s >> 5) & 0x7F)
	imm5 := uint32(imm12s & 0x1F)
	inst := makeInst([]int{7, 5, 5, 3, 5, 7},
		imm7, regNumber(rs2), regNumber(rs1), funct3, imm5, op)
	insts.add(inst)
}

// imm:12 rs1:5 funct3:3 rd:5 op:7
func (insts *riscvInstsT) iFormat(
	imm12s int,
	rs1 any,
	funct3 uint32,
	rd any,
	op uint32,
) {
	if 12 < signedLen(imm12s) {
		panic("iFormat imm12 out of range")
	}
	inst := makeInst([]int{12, 5, 3, 5, 7},
		uint32(imm12s&0xFFF), regNumber(rs1), funct3, regNumber(rd), op)
	insts.add(inst)
}

// imm7:7 rs2:5 rs1:5 funct3:3 imm5:5 op:7
// imm7[12|10:5]           imm5[4:1|11]
func (insts *riscvInstsT) bFormat(
	imm13s int,
	rs2 any,
	rs1 any,
	funct3 uint32,
	op uint32,
) {
	if 13 < signedLen(imm13s) {
		panic("bFormat imm13 out of range")
	}
	if imm13s&1 != 0 {
		panic("bFormat imm13 is odd")
	}
	imm13 := uint32(imm13s & 0x1FFE)
	imm7 := ((imm13 >> 12) << 6) | ((imm13 >> 5) & 0x3F)
	imm5 := (imm13 & 0x1E) | ((imm13 >> 11) & 1)
	inst := makeInst([]int{7, 5, 5, 3, 5, 7},
		imm7, regNumber(rs2), regNumber(rs1), funct3, imm5, op)
	insts.add(inst)
}

// imm:20 rd:5 op:7
// imm:20 is bits 31:12 of the result
func (insts *riscvInstsT) uFormat(imm20, rd, op uint32) {
	inst := makeInst([]int{20, 5, 7}, imm20, rd, op)
	insts.add(inst)
}

// imm21 bits are scrambled (and the low bit is dropped)
//
//	imm[20|10:1|11|19:12]
func (insts *riscvInstsT) jFormat(imm21s int, rd any, op uint32) {
	if 21 < signedLen(imm21s) {
		panic("bFormat imm20 out of range")
	}
	if imm21s&1 != 0 {
		panic("bFormat imm20 is odd")
	}
	imm20 := uint32(imm21s&0x1FFFFE) >> 1
	imm20 = (imm20 & 0x80000) |
		((imm20 & 0x003FF) << 9) |
		((imm20 & 0x00400) >> 2) |
		((imm20 & 0x7F800) >> 11)
	inst := makeInst([]int{20, 5, 7}, imm20, regNumber(rd), op)
	insts.add(inst)
}

func makeInst(widths []int, values ...uint32) uint32 {
	if len(widths) != len(values) {
		panic("widths and values don't match")
	}
	inst := uint32(0)
	totalWidth := 0
	for i, width := range widths {
		value := values[i]
		if width < bits.Len32(value) {
			panic("value too large")
		}
		inst = (inst << width) | uint32(value)
		totalWidth += width
	}
	if totalWidth != 32 {
		panic("instruction not 32 bits")
	}
	return inst
}

//----------------------------------------------------------------

func (insts *riscvInstsT) move(source any, dest any) {
	insts.iFormat(0, source, 0, dest, 0x13)
}

func (insts *riscvInstsT) addImm(source any, dest any, imm int) {
	insts.iFormat(imm, source, 0, dest, 0x13)
}

func (insts *riscvInstsT) store(source any, address any, offset int) {
	// 3 = 64-bit double word (2 would be a 32-bit word)
	insts.sFormat(offset, source, address, 3, 0x23)
}

func (insts *riscvInstsT) load(address any, offset int, dest any) {
	// 3 = 64-bit double word (2 would be a sign-extended 32-bit word)
	insts.iFormat(offset, address, 3, dest, 0x03)
}

// Load 'numBytes' (1, 2, 4, or 8) from 'offset(address)', sign- or
// zero-extending them.
func (insts *riscvInstsT) loadSized(
	address any,
	offset int,
	dest any,
	numBytes int,
	signed bool,
) {
	funct3 := uint32(bits.TrailingZeros(uint(numBytes))) // lb lh lw ld
	if !signed && numBytes < 8 {
		funct3 |= 4 // lbu lhu lwu
	}
	insts.iFormat(offset, address, funct3, dest, 0x03)
}

// Store the low 'numBytes' (1, 2, 4, or 8) of 'source' at 'offset(address)'.
func (insts *riscvInstsT) storeSized(
	source any,
	address any,
	offset int,
	numBytes int,
) {
	funct3 := uint32(bits.TrailingZeros(uint(numBytes))) // sb sh sw sd
	insts.sFormat(offset, source, address, funct3, 0x23)
}

// Branch to 'offset' bytes from this instruction if 'rs1 <funct3> rs2'.
// funct3 is 0 beq, 1 bne, 4 blt, 5 bge, 6 bltu, 7 bgeu.
func (insts *riscvInstsT) branch(funct3 uint32, rs1 any, rs2 any, offset int) {
	insts.bFormat(offset, rs2, rs1, funct3, 0x63)
}

// rd = imm20 << 12, sign-extended from 32 bits
func (insts *riscvInstsT) lui(imm20 uint32, rd any) {
	insts.uFormat(imm20, regNumber(rd), 0x37)
}

// rd = pc + (imm20 << 12), sign-extended from 32 bits
func (insts *riscvInstsT) auipc(imm20 uint32, rd any) {
	insts.uFormat(imm20, regNumber(rd), 0x17)
}

// Adds an 'auipc' and an 'addi' that load an address into 'dest', with
// 'fixup' on the 'auipc', and returns the 'auipc'.  The offsets are
// filled in by link, or by the linker.
func (insts *riscvInstsT) addressLoad(dest any, fixup *fixupT) *instT {
	insts.auipc(0, dest)
	insts.addImm(dest, dest, 0)
	auipc := &insts.instructions[len(insts.instructions)-2]
	auipc.fixup = fixup
	return auipc
}

// Load the address of 'template', which is put in the data section.
func (insts *riscvInstsT) loadDataAddress(template []byte, dest any) {
	insts.addressLoad(dest, &fixupT{kind: templateAddress, data: template})
	insts.generator.templates = append(insts.generator.templates, template)
}

// Load the address of the package variable 'vart', which is in the data
// section, and may be another module's.
func (insts *riscvInstsT) loadVariableAddress(vart *cps.VariableT, dest any) {
	symbol := packageSymbol(vart)
	insts.addressLoad(dest, &fixupT{kind: symbolAddress, symbol: symbol})
}

// Load the address of a heap object's descriptor, which is put in
// .rodata (see heap_descriptor.go).
func (insts *riscvInstsT) loadDescriptorAddress(descriptor []byte, dest any) {
	insts.addressLoad(dest, &fixupT{kind: descriptorAddress, data: descriptor})
	insts.generator.descriptors = append(insts.generator.descriptors, descriptor)
}

// Load the address of the bytes of the string literal 'value', which
// are in the data section.
func (insts *riscvInstsT) loadStringAddress(value string, dest any) {
	insts.addressLoad(dest, &fixupT{kind: stringAddress, stringValue: value})
	insts.generator.strings = append(insts.generator.strings, value)
}

// Load the address 'offset' bytes from the start of the code of 'proc'
// into 'dest'.  This is for code pointers, which procedure values'
// closures hold: codePointer loads a procedure's address, and
// methodValue loads the address of a method's method-value entry
// point, which is just before the method's code.
func (insts *riscvInstsT) loadCodeAddress(proc *codeTargetT, offset int, dest any) {
	if proc.proc == nil {
		insts.addressLoad(dest,
			&fixupT{kind: symbolAddress, symbol: proc.symbol, target: offset})
	} else {
		insts.addressLoad(dest, &fixupT{kind: codeAddress, target: offset}).proc = proc.proc
	}
}

//----------------------------------------------------------------

func regNumber(rawValue any) uint32 {
	switch value := rawValue.(type) {
	case *registerT:
		return uint32(value.number)
	case *cps.VariableT:
		switch reg := regs.Register(value).(type) {
		case *registerT:
			return uint32(reg.number)
		default:
			panic(fmt.Sprintf("Variable %s has no register '%v'", value, reg))
		}
	case *cps.ReferenceNodeT:
		return uint32(regs.ReferenceRegister(value.Variable, value).(*registerT).number)
	default:
		panic(fmt.Sprintf("Cannot coerce to register '%v' (%T)", rawValue, rawValue))
	}
}

// Returns the minimum field width needed to store 'n' as a signed integer.
func signedLen(n int) int {
	if n < 0 {
		n = -(n + 1)
	}
	// +1 for the sign bit at the front
	return 1 + bits.Len(uint(n))
}
