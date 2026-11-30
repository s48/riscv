// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"fmt"
	"go/constant"
	"go/token"
	"math"
	"math/bits"
	"slices"

	"github.com/s48/transform/cps"
)

type instT struct {
	bits   uint32
	pos    token.Pos
	callTo *codeTargetT // procedure for a call that has to be filled in
	data   []byte       // a template for an 'auipc', 'addi' pair to fill in
	// a package variable for an 'auipc', 'addi' pair to fill in
	variable *cps.VariableT
	// a string literal for an 'auipc', 'addi' pair to fill in
	isString    bool
	stringValue string
	codeOf      *codeTargetT // procedure for an 'auipc', 'addi' pair to fill in
	// the offset in bytes from the start of codeOf's code
	codeOffset int
}

type codeGeneratorT struct {
	allocation *cps.RegAllocationT
	frame      *frameT  // for the procedure being generated
	usesHeap   bool     // some call allocates, so the heap prelude is needed
	data       [][]byte // templates, in the order first used
	strings    []string // string literals, in the order first used
}

// The allocation is set for each package procedure as it is compiled.
func makeCodeGenerator() *codeGeneratorT {
	return &codeGeneratorT{}
}

// The frame has, from the bottom up, the outgoing area, the spill
// slots, if there are any, one more for use by parallelMove, and the
// callee-saved registers that the procedure uses.
//
// The outgoing area holds the arguments and results of the procedure's
// calls that are not passed in a0-a7, so it is as large as the most that
// any one call needs (see passOnStack).
type frameT struct {
	size        int // in bytes, zero if there is no frame
	outgoing    int // in bytes
	scratchSlot int
	saved       []cps.RegisterT
	savedSlot   int // slot of the first saved register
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
		if isCalleeSaved(register.Number()) {
			frame.saved = append(frame.saved, register)
		}
	}
	if 0 < frame.outgoing || 0 < allocation.NumSlots || 0 < len(frame.saved) {
		// keep the stack aligned
		frame.size = (frame.slotOffset(frame.savedSlot+len(frame.saved)) + 15) &^ 15
	}
	generator.frame = frame
}

func (generator *codeGeneratorT) GenerateCall(call *cps.CallNodeT) ([]instT, int) {
	insts := &riscvInstsT{frame: generator.frame}
	moves := generator.allocation.Moves[call]
	if moves != nil {
		parallelMove(insts, moves.Before)
		parallelMove(insts, moves.At)
	}
	call.Primop.(riscvPrimopT).generate(insts, call)
	generator.usesHeap = generator.usesHeap || insts.usesHeap
	result := addSource(insts.instructions, call.Source())
	if insts.callTo != nil {
		result[insts.callAt].callTo = insts.callTo
	}
	if insts.data != nil {
		result[insts.dataAt].data = insts.data
		cps.Push(&generator.data, insts.data)
	}
	if insts.variable != nil {
		result[insts.variableAt].variable = insts.variable
	}
	for _, load := range insts.stringLoads {
		result[load.at].isString = true
		result[load.at].stringValue = load.value
		cps.Push(&generator.strings, load.value)
	}
	if insts.codeOf != nil {
		result[insts.codeAt].codeOf = insts.codeOf
		result[insts.codeAt].codeOffset = insts.codeOffset
	}
	return result, len(result)
}

func addSource(insts []uint32, pos token.Pos) []instT {
	result := make([]instT, len(insts))
	for i, bits := range insts {
		result[i] = instT{bits: bits, pos: pos}
	}
	return result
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
	call.Primop.(riscvJumpPrimopT).generateJump(insts, call, offset, offsets, jumpSize)
	return addSource(insts.instructions, call.Source())
}

type riscvPrimopT interface {
	cps.PrimopT
	generate(insts *riscvInstsT, call *cps.CallNodeT)
}

type riscvJumpPrimopT interface {
	jumpSize(call *cps.CallNodeT, offset int, offsets []int) int // have upper bounds on offsets
	// Offsets are known.  This must add jumpSize instructions.
	generateJump(insts *riscvInstsT, call *cps.CallNodeT, offset int, offsets []int, jumpSize int)
}

func addPrimop(primop cps.PrimopT) {
	cps.PrimopTable[primop.Name()] = primop
}

func init() {
	// core CPS primops
	addPrimop(&procLambdaPrimopT{})
	addPrimop(&procCallPrimopT{})
	addPrimop(&returnPrimopT{})
	addPrimop(&jumpLambdaPrimopT{})
	addPrimop(&jumpPrimopT{})
	addPrimop(&ifPrimopT{})
	addPrimop(&ifEqPrimopT{})
	addPrimop(&ifLtPrimopT{})
	addPrimop(&compPrimopT{cps.CompPrimopT{"<", "if<", false}})
	addPrimop(&compPrimopT{cps.CompPrimopT{">=", "if<", true}})
	addPrimop(&compPrimopT{cps.CompPrimopT{"==", "if=", false}})
	addPrimop(&compPrimopT{cps.CompPrimopT{"!=", "if=", true}})
	addPrimop(&letPrimopT{})
	addPrimop(&letrecPrimopT{})
	addPrimop(&makeCellPrimopT{})
	addPrimop(&cellRefPrimopT{})
	addPrimop(&cellSetPrimopT{})
	addPrimop(&pointerRefPrimopT{})
	addPrimop(&pointerSetPrimopT{})
	addPrimop(&loadRegPrimopT{})
	addPrimop(&syscallPrimopT{})
}

// These inherit simplifiers and other methods from the compiler core.

type procLambdaPrimopT struct{ cps.ProcLambdaPrimopT }

// The continuation is in ra and the arguments in a0-a7.  passOnStack
// has removed any others, which are on the stack.
func (primop *procLambdaPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	outputs := make(regUsesT, len(call.Outputs))
	outputs[0] = contOut
	for i := range outputs[1:] {
		outputs[i+1] = argSpec(i, cps.LateRegUse)
	}
	return nil, outputs
}

func (primop *procLambdaPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	frame := insts.frame
	if frame.size != 0 {
		insts.addImm(rStack, rStack, -frame.size)
	}
	for i, register := range frame.saved {
		insts.store(register, rStack, frame.slotOffset(frame.savedSlot+i))
	}
}

type procCallPrimopT struct{ cps.ProcCallPrimopT }

// A known procedure needs no register, as its code is jumped to
// directly, and the arguments, the first of which may be its closure,
// go in a0-a7.  Otherwise the procedure is a procedure value, a pointer
// to its closure, which is passed in a0, before the arguments.
func (primop *procCallPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	inputs := make(regUsesT, len(call.Inputs))
	first := procCallFirstArg(call)
	for i := range inputs[first:] {
		inputs[first+i] = argSpec(i, cps.EarlyRegUse)
	}
	outputs := make(regUsesT, len(call.Outputs))
	for i := range outputs {
		outputs[i] = argSpec(i, cps.LateRegUse)
	}
	return inputs, outputs
}

// The index of a procCall's first argument, after the procedure if it
// is known, which is not passed.
func procCallFirstArg(call *cps.CallNodeT) int {
	if knownProc(call) == nil {
		return 0
	}
	return 1
}

type returnPrimopT struct{ cps.ReturnPrimopT }

func (primop *returnPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	inputs := make(regUsesT, len(call.Inputs))
	inputs[0] = contIn // return pointer
	for i := range inputs[1:] {
		inputs[i+1] = argSpec(i, cps.EarlyRegUse)
	}
	return inputs, nil
}

// The return values and the continuation have already been moved to
// a0-a7 and ra, and any others stored by passOnStack's calls.
func (primop *returnPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	frame := insts.frame
	for i, register := range frame.saved {
		insts.load(rStack, frame.slotOffset(frame.savedSlot+i), register)
	}
	if frame.size != 0 {
		insts.addImm(rStack, rStack, frame.size)
	}
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

func (primop *procCallPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return callerSaved
}

// The arguments have already been moved to a0-a7, and any others
// stored, and any results after the first eight are loaded, by
// passOnStack's calls.  A known procedure in this module is called with
// a 'jal', whose offset is filled in once the code has been laid out.
// One in another object is called with an 'auipc' and a 'jalr', which
// the linker fills in, as a 'jal' reaches only a megabyte.  A procedure
// value's closure, in a0, has its code pointer first.
func (primop *procCallPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	proc := knownProc(call)
	if proc == nil {
		insts.load(reg(10), 0, rTemp)             // ld t0, 0(a0)
		insts.iFormat(0, rTemp, 0, rReturn, 0x67) // jalr ra, 0(t0)
		return
	}
	insts.callAt = len(insts.instructions)
	insts.callTo = proc
	if proc.proc != nil {
		insts.jFormat(0, rReturn, 0x6f) // jal ra
	} else {
		insts.auipc(0, rReturn)
		insts.iFormat(0, rReturn, 0, rReturn, 0x67) // jalr ra, 0(ra)
	}
}

type jumpLambdaPrimopT struct{ cps.JumpLambdaPrimopT }

func (primop *jumpLambdaPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, lambdaOutRegSpecs(call)
}
func (primop *jumpLambdaPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

type jumpPrimopT struct{ cps.JumpPrimopT }

// if(x), for a bool 'x' that is not the result of a comparison, such as
// one returned by a procedure.  A comparison whose result is only tested
// by an 'if' is combined with it, becoming if< or if=.  This branches on
// whether x is nonzero.
type ifPrimopT struct{ cps.IfPrimopT }

func (primop *ifPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), nil
}

func (primop *ifPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (ifPrimopT) jumpSize(call *cps.CallNodeT, offset int, offsets []int) int {
	return branchJumpSize(call, offset, offsets)
}

func (ifPrimopT) generateJump(
	insts *riscvInstsT,
	call *cps.CallNodeT,
	offset int,
	offsets []int,
	jumpSize int,
) {
	branch(insts, call.Inputs[0], r0, offset, offsets, jumpSize, 0x1, 0x0) // bne, beq
}

type letPrimopT struct{ cps.LetPrimopT }
type letrecPrimopT struct{ cps.LetrecPrimopT }

type makeCellPrimopT struct{ cps.MakeCellPrimopT }
type cellRefPrimopT struct{ cps.CellRefPrimopT }
type cellSetPrimopT struct{ cps.CellSetPrimopT }

type pointerRefPrimopT struct{ cps.PointerRefPrimopT }
type pointerSetPrimopT struct{ cps.PointerSetPrimopT }

// A cell is a single 64-bit word allocated in the heap.  The thread
// object, pointed to by rThread, holds the heap pointer at offset 0 and
// the heap limit at offset 8, and the heap starts after it.  See
// heapPrelude in compiler.go.
//
// Every object of size zero, such as a struct{} or the data of a
// make([]int, 0), is at offset 16 in the thread object.  Nothing is
// ever stored there.  If zero-size objects were allocated from the
// heap, each would be at the address of the next object, and a garbage
// collector would take a pointer to it as a pointer to that object.  Go
// also uses a single shared location.
const (
	threadHeapPointer = 0
	threadHeapLimit   = 8
	threadZeroObject  = 16
	threadSize        = 24
	cellSize          = 8
)

func (primop *makeCellPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, uses(intOut)
}

func (primop *makeCellPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.allocate(call.Outputs[0], cellSize)
}

// Bump-allocate 'size' bytes, rounded up to a multiple of 8, leaving
// the address in 'out'.  'out' holds the size and then the limit until
// the result is written to it.  There is no GC yet, so running out of
// heap traps with an ebreak.  The heap is never reused, so the new
// object is all zeros, as the emulator's memory starts out zeroed.
func (insts *riscvInstsT) allocate(out any, size int) {
	if size == 0 {
		insts.addImm(rThread, out, threadZeroObject)
		insts.usesHeap = true
		return
	}
	size = (size + 7) &^ 7
	insts.load(rThread, threadHeapPointer, rTemp)
	if signedLen(size) <= 12 {
		insts.addImm(rTemp, rTemp, size)
	} else {
		insts.loadImmediate(size, out)
		insts.rFormat(0, out, rTemp, 0, rTemp, 0x33) // add
	}
	insts.updateHeapPointer(out)
	if signedLen(-size) <= 12 {
		insts.addImm(rTemp, out, -size)
	} else {
		insts.loadImmediate(size, out)
		insts.rFormat(0x20, out, rTemp, 0, out, 0x33) // sub
	}
}

// Like allocate, but the size, a multiple of 8, is in the register
// 'size', which must not be 'out'.
func (insts *riscvInstsT) allocateDynamic(out any, size any) {
	insts.branch(0, size, r0, 9*4) // beq: a size of zero skips to the addi
	insts.load(rThread, threadHeapPointer, rTemp)
	insts.rFormat(0, size, rTemp, 0, rTemp, 0x33)  // add
	insts.updateHeapPointer(out)                   // four instructions
	insts.rFormat(0x20, size, rTemp, 0, out, 0x33) // sub
	insts.jFormat(8, r0, 0x6f)                     // jal zero: skip the addi
	insts.addImm(rThread, out, threadZeroObject)
}

// rTemp is the new heap pointer.  Trap if it is past the limit, which
// is loaded into 'out', and otherwise store it.
func (insts *riscvInstsT) updateHeapPointer(out any) {
	insts.load(rThread, threadHeapLimit, out)
	insts.branch(7, out, rTemp, 8)    // bgeu: skip the ebreak if limit >= new pointer
	insts.iFormat(1, r0, 0, r0, 0x73) // ebreak
	insts.store(rTemp, rThread, threadHeapPointer)
	insts.usesHeap = true
}

func (primop *cellRefPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *cellRefPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	generateDeref(insts, call)
}

func (primop *pointerRefPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}

// The load is the size of the value, and sign- or zero-extends it.
// A cell holds a 64-bit word, which is fine, as the low bytes of an
// extended value are the value.
func (primop *pointerRefPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	typ := call.Outputs[0].Type.(nativeTypeT)
	if isAggregate(typ) {
		panicf("pointerRef of an aggregate, %s; the front end should use pointerToAggregate", typ)
	}
	insts.loadSized(call.Inputs[0], 0, call.Outputs[0], typ.sizeBytes(), isSignedType(typ))
}

// The value is never an aggregate, so no pointer is kept.
func (primop *pointerRefPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// Load the value the first input points to.
func generateDeref(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.load(call.Inputs[0], 0, call.Outputs[0])
}

func (primop *pointerSetPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), nil
}

// The value is kept, as it is stored.
func (primop *pointerSetPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return i == 1
}

// pointerSet(pointer, value), storing as many bytes as the pointer
// points to.  These come from the pointer's type, not the value's, as a
// constant value may have a larger type than the location.
func (primop *pointerSetPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	typ := nodeType(call.Inputs[0]).(*nativePointerT).contents
	if isAggregate(typ) {
		panicf("pointerSet of an aggregate, %s; the front end should use copyAggregate", typ)
	}
	size := typ.sizeBytes()
	insts.storeSized(call.Inputs[1], call.Inputs[0], 0, size)
}

// cellSet(cell, value)
func (primop *cellSetPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), nil
}
func (primop *cellSetPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.store(call.Inputs[1], call.Inputs[0], 0)
}

// A comparison whose result is only tested by an 'if' is combined with
// it, becoming if< or if=.  Otherwise the result is a bool value, 1 or 0.
type compPrimopT struct{ cps.CompPrimopT }

func (primop *compPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isStringCompare(call) {
		panicf("a string comparison whose value is used, other than by an 'if', is not supported")
	}
	return uses(intIn, intIn), uses(intOut)
}

// Whether 'call' compares strings.  The strings are compared by the
// compareStrings library routine, whose result if= and if< test.  A
// comparison used as a value would need more than that.
func isStringCompare(call *cps.CallNodeT) bool {
	return nodeType(call.Inputs[0]).kind() == stringType
}

// For if= and if< that compare strings.
func stringCompareUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), nil
}

// Each first instruction reads both inputs before writing the output,
// so the output can be in the same register as either of them.
func (primop *compPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	x, y, out := call.Inputs[0], call.Inputs[1], call.Outputs[0]
	switch primop.Name() {
	case "<", ">=":
		funct3 := uint32(0x3) // sltu
		if isSignedType(nodeType(x)) {
			funct3 = 0x2 // slt
		}
		insts.rFormat(0, y, x, funct3, out, 0x33)
		if primop.Name() == ">=" {
			insts.iFormat(1, out, 0x4, out, 0x13) // xori out, out, 1
		}
	case "==":
		insts.rFormat(0x20, y, x, 0, out, 0x33) // sub
		insts.iFormat(1, out, 0x3, out, 0x13)   // sltiu out, out, 1: out == 0
	case "!=":
		insts.rFormat(0x20, y, x, 0, out, 0x33)   // sub
		insts.rFormat(0, out, r0, 0x3, out, 0x33) // sltu out, zero, out: out != 0
	default:
		panicf("unknown comparison %s", primop.Name())
	}
}

type ifLtPrimopT struct{ cps.IfLtPrimopT }

func (primop *ifLtPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isStringCompare(call) {
		return stringCompareUsage(call)
	}
	return uses(intIn, intIn), nil
}

func (primop *ifLtPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	if isStringCompare(call) {
		return compareStringsClobbers()
	}
	return nil
}

func (primop *ifLtPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	if isStringCompare(call) {
		insts.callRoutine("compareStrings")
	}
}

func (ifLtPrimopT) jumpSize(call *cps.CallNodeT, offset int, offsets []int) int {
	return branchJumpSize(call, offset, offsets)
}

func (ifLtPrimopT) generateJump(
	insts *riscvInstsT,
	call *cps.CallNodeT,
	offset int,
	offsets []int,
	jumpSize int,
) {
	if isStringCompare(call) {
		branch(insts, reg(10), r0, offset, offsets, jumpSize, 0x4, 0x5) // blt, bge: a0 < 0
	} else if isSignedType(nodeType(call.Inputs[0])) {
		branchGenerateJump(insts, call, offset, offsets, jumpSize, 0x4, 0x5) // blt, bge
	} else {
		branchGenerateJump(insts, call, offset, offsets, jumpSize, 0x6, 0x7) // bltu, bgeu
	}
}

type ifEqPrimopT struct{ cps.IfEqPrimopT }

func (primop *ifEqPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isStringCompare(call) {
		return stringCompareUsage(call)
	}
	return uses(intIn, intIn), nil
}

func (primop *ifEqPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	if isStringCompare(call) {
		return compareStringsClobbers()
	}
	return nil
}

func (primop *ifEqPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	if isStringCompare(call) {
		insts.callRoutine("compareStrings")
	}
}

func (ifEqPrimopT) jumpSize(call *cps.CallNodeT, offset int, offsets []int) int {
	return branchJumpSize(call, offset, offsets)
}

func (ifEqPrimopT) generateJump(
	insts *riscvInstsT,
	call *cps.CallNodeT,
	offset int,
	offsets []int,
	jumpSize int,
) {
	if isStringCompare(call) {
		branch(insts, reg(10), r0, offset, offsets, jumpSize, 0x0, 0x1) // beq, bne: a0 == 0
		return
	}
	branchGenerateJump(insts, call, offset, offsets, jumpSize, 0x0, 0x1)
}

// A conditional branch's offset is 13 bits, signed, so it reaches
// targets less than this many bytes away, forward or back.  A jal
// reaches 1 MB.
const branchReach = 4096

// Whether a conditional branch at instruction 'offset' reaches the
// instruction at 'target'.  A target of math.MaxInt is not yet known,
// which assembling's first, upper-bound, pass gives.  The blocks only
// shrink after that, so a branch that reaches its target in the second
// pass also reaches it in the final layout.
func branchReaches(offset int, target int) bool {
	if target == math.MaxInt {
		return false
	}
	distance := (target - offset) * 4
	return -branchReach <= distance && distance < branchReach
}

// One instruction if one arm falls through and the branch reaches the
// other, and one more for each arm that needs a jal to reach it.
func branchJumpSize(call *cps.CallNodeT, offset int, offsets []int) int {
	if offsets[0] == 0 || offsets[1] == 0 {
		// One arm is a fall through.
		target := offsets[0]
		if target == 0 {
			target = offsets[1]
		}
		if branchReaches(offset, target) {
			return 1 // just a branch
		}
		return 2 // a branch over a jump
	}
	if branchReaches(offset, offsets[0]) {
		return 2 // a branch and a jump
	}
	return 3 // a branch over a jump, and a jump
}

func branchGenerateJump(
	insts *riscvInstsT,
	call *cps.CallNodeT,
	offset int,
	offsets []int,
	jumpSize int,
	imm3Forward uint32,
	imm3Reverse uint32,
) {
	branch(insts, call.Inputs[0], call.Inputs[1], offset, offsets, jumpSize, imm3Forward, imm3Reverse)
}

// Branches to the first of 'offsets' if the comparison of x and y that
// imm3Forward selects is true, and to the second if it is not.  An
// offset of 0 is the next instruction, which needs no branch or jump.
// imm3Reverse is the opposite comparison.  jumpSize, from
// branchJumpSize, says whether a target is too far for a branch, in
// which case a branch with the opposite comparison skips over a jal to
// it.
func branch(
	insts *riscvInstsT,
	x any,
	y any,
	offset int,
	offsets []int,
	jumpSize int,
	imm3Forward uint32,
	imm3Reverse uint32,
) {
	// A jal at instruction 'at' to 'target'.
	jump := func(at int, target int) {
		insts.jFormat((target-at)*4, r0, 0x6f)
	}
	if offsets[0] == 0 {
		if jumpSize == 1 {
			insts.bFormat((offsets[1]-offset)*4, y, x, imm3Reverse, 0x63)
		} else {
			insts.bFormat(8, y, x, imm3Forward, 0x63) // skip the jal
			jump(offset+1, offsets[1])
		}
	} else if offsets[1] == 0 {
		if jumpSize == 1 {
			insts.bFormat((offsets[0]-offset)*4, y, x, imm3Forward, 0x63)
		} else {
			insts.bFormat(8, y, x, imm3Reverse, 0x63) // skip the jal
			jump(offset+1, offsets[0])
		}
	} else if jumpSize == 2 {
		insts.bFormat((offsets[0]-offset)*4, y, x, imm3Forward, 0x63)
		jump(offset+1, offsets[1])
	} else {
		insts.bFormat(8, y, x, imm3Reverse, 0x63) // skip the first jal
		jump(offset+1, offsets[0])
		jump(offset+2, offsets[1])
	}
}

// Primops that don't generate code and/or don't assign registers.
func (primop *letPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT)          {}
func (primop *letPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT)    { return nil, nil }
func (primop *letrecPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT)       {}
func (primop *letrecPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) { return nil, nil }

// The nil at the start is for the variable bound to the jump target.
func (primop *jumpPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	inputs := append(regUsesT{nil}, lambdaInRegSpecs(cps.CalledLambda(call))...)
	return inputs, nil
}

func lambdaInRegSpecs(lambda *cps.CallNodeT) regUsesT {
	specs := make(regUsesT, len(lambda.Outputs))
	for i := range specs {
		specs[i] = intIn // all we have at this point
	}
	return specs
}

func lambdaOutRegSpecs(lambda *cps.CallNodeT) regUsesT {
	specs := make(regUsesT, len(lambda.Outputs))
	for i := range specs {
		specs[i] = intOut // all we have at this point
	}
	return specs
}

// The moves for the arguments are done by the code generator.
func (primop *jumpPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *jumpPrimopT) jumpSize(call *cps.CallNodeT, offset int, offsets []int) int {
	if offsets[0] == 0 {
		return 0 // fall through
	} else {
		return 1 // jump
	}
}

func (primop *jumpPrimopT) generateJump(
	insts *riscvInstsT,
	call *cps.CallNodeT,
	offset int,
	offsets []int,
	jumpSize int,
) {
	if offsets[0] != 0 {
		insts.jFormat((offsets[0]-offset)*4, r0, 0x6f)
	}
}

// Algorithm from:
//   Tilting at windmills with Coq: formal verification of a
//   compilation algorithm for parallel moves
//   Laurence Rideau, Bernard P. Serpette, Xavier Leroy
//   https://hal.inria.fr/inria-00289709/document

// Could have an initial phase where unobstructed moves
// are done and the locations are changed to the destination.
// If anything is left then move something to a temp and
// repeat, at which point the thing in the temp can go in
// its destination (is this guaranteed, or would it be
// better to find the loop?).  Then repeat the inital
// phase.

const (
	inSource = iota // value is in its 'from' register
	inDest          // value is in its 'to' register
	pending         // value is pending in an earlier recursive call
)

// Moving from a slot or a constant to a slot uses rTemp.  If there are any of these
// then loops have to be broken using the extra slot.

func parallelMove(insts *riscvInstsT, moves []cps.RegMoveT) {
	count := len(moves)
	froms := make([]cps.RegLocationT, count)
	tos := make([]cps.RegLocationT, count)
	locations := make([]int, count)
	temp := cps.RegLocationT{Register: rTemp}
	for i, move := range moves {
		froms[i] = move.From
		tos[i] = move.To
		locations[i] = inSource
		if move.From.Register == nil && move.To.Register == nil {
			temp = cps.RegLocationT{Slot: insts.frame.scratchSlot}
		}
	}
	// Recursive function that moves the 'i'th value to its target
	// location.
	var move func(int)
	move = func(i int) {
		if froms[i] == tos[i] {
			return
		}
		locations[i] = pending
		for j := range count {
			if froms[j] == tos[i] {
				if locations[j] == inSource {
					move(j)
				} else if locations[j] == pending {
					// Found a loop, put this in temp.
					insts.moveLocation(froms[j], temp)
					froms[j] = temp
				}
			}
		}
		insts.moveLocation(froms[i], tos[i])
		locations[i] = inDest
	}
	for i := range count {
		if locations[i] == inSource {
			move(i)
		}
	}
}

// A narrow literal is wrapped to its type's size, as constant folding
// does not (uint8 200 + 100 folds to 300).
// A string literal's value is the address of its record.
func (insts *riscvInstsT) loadConstant(literal cps.NodeT, to cps.RegisterT) {
	constantValue := literal.(*cps.LiteralNodeT).Constant()
	if constantValue.Kind() == constant.String {
		insts.loadStringAddress(constant.StringVal(constantValue), to)
		return
	}
	value := valueAsInt(literal)
	typ, isNative := literal.(*cps.LiteralNodeT).Type.(nativeTypeT)
	if isNative && typ.sizeBytes() < 8 {
		value = wrapInt(value, typ.sizeBytes(), isSignedType(typ))
	}
	insts.loadImmediate(value, to)
}

// Load any 64-bit value into 'dest', using only 'dest'.
//   - 12 bits: addi dest, zero, value
//   - 32 bits: lui dest, hi20; addiw dest, dest, lo12.  addiw, not
//     addi, as hi20 may be 0x80000 (lui gives -2^31), and the 32-bit
//     wraparound then gives the right value.
//   - otherwise: load the value without its low 12 bits, shifted right
//     as far as its trailing zeros allow, then slli and addi lo12.
//
// lo12 is the sign-extended low 12 bits, so the part above it is
// 'value - lo12', which may round up.
func (insts *riscvInstsT) loadImmediate(value int, dest any) {
	if signedLen(value) <= 12 {
		insts.addImm(r0, dest, value)
		return
	}
	lo12 := (value << 52) >> 52
	if signedLen(value) <= 32 {
		hi20 := (value - lo12) >> 12
		insts.lui(uint32(hi20&0xFFFFF), dest)
		if lo12 != 0 {
			insts.iFormat(lo12, dest, 0, dest, 0x1B) // addiw
		}
		return
	}
	hi := (value - lo12) >> 12
	shift := 12 + bits.TrailingZeros64(uint64(hi))
	insts.loadImmediate((value-lo12)>>shift, dest)
	insts.iFormat(shift, dest, 1, dest, 0x13) // slli
	if lo12 != 0 {
		insts.addImm(dest, dest, lo12)
	}
}

// Sign- or zero-extend the low 'numBytes' of 'value'.
func wrapInt(value int, numBytes int, signed bool) int {
	shift := 64 - 8*numBytes
	if signed {
		return (value << shift) >> shift
	}
	return int(uint(value<<shift) >> shift)
}

func (insts *riscvInstsT) moveLocation(from cps.RegLocationT, to cps.RegLocationT) {
	if from.Register != nil && to.Register != nil {
		insts.move(from.Register, to.Register)
	} else if from.Constant != nil && to.Register != nil {
		insts.loadConstant(from.Constant, to.Register)
	} else if from.Constant != nil {
		insts.loadConstant(from.Constant, rTemp)
		insts.store(rTemp, rStack, insts.frame.slotOffset(to.Slot))
	} else if from.Register != nil {
		insts.store(from.Register, rStack, insts.frame.slotOffset(to.Slot))
	} else if to.Register != nil {
		insts.load(rStack, insts.frame.slotOffset(from.Slot), to.Register)
	} else {
		insts.load(rStack, insts.frame.slotOffset(from.Slot), rTemp)
		insts.store(rTemp, rStack, insts.frame.slotOffset(to.Slot))
	}
}

type loadRegPrimopT struct{ cps.LoadRegPrimopT }

func (primop *loadRegPrimopT) RegisterUsage(call *cps.CallNodeT) ([]*cps.RegUseSpecT, []*cps.RegUseSpecT) {
	return nil, uses(intOut)
}

func (primop *loadRegPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	// If it isn't in a register here then it is loaded where it is needed.
	register := call.Outputs[0].Register()
	if register != nil {
		insts.loadConstant(call.Inputs[0], register)
	}
}

type syscallPrimopT struct{}

func (primop *syscallPrimopT) Name() string                 { return "syscall" }
func (primop *syscallPrimopT) SideEffects() bool            { return true }
func (primop *syscallPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }

// The value is passed in a0 and the call number in a7.
func (primop *syscallPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(nil, nil, argSpec(0, cps.EarlyRegUse)), nil
}

func (primop *syscallPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return []cps.RegisterT{rArg0, rArg7}
}

// The value has already been moved to a0.
func (primop *syscallPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.iFormat(valueAsInt(call.Inputs[1]), r0, 0, rArg7, 0x13)
	insts.iFormat(0, r0, 0, r0, 0x73) // ecall
}

//----------------------------------------------------------------

func init() {
	addPrimop(&notPrimopT{})
}

type notPrimopT struct{}

func (primop *notPrimopT) Name() string                 { return "!" }
func (primop *notPrimopT) SideEffects() bool            { return false }
func (primop *notPrimopT) Simplify(call *cps.CallNodeT) { simplifyNot(call) }
func (primop *notPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}

func (primop *notPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.iFormat(
		1, // imm
		call.Inputs[0],
		0x4, // xor
		call.Outputs[0],
		0x13)
}

// 1. !true -> false, !false -> true
// 2. !!A -> A
// 3. if !A then C0 else C1 -> if A then C1 else C0
func simplifyNot(call *cps.CallNodeT) {
	arg := call.Inputs[0]
	if cps.IsLiteralNode(arg) {
		literal := arg.(*cps.LiteralNodeT)
		value := literal.Constant()
		if value.Kind() != constant.Bool {
			panic(fmt.Sprintf("notPrimop has non-boolean argument '%s'", value.ExactString()))
		}
		literal.Value = constant.MakeBool(!constant.BoolVal(value))
		call.Primop = cps.LookupPrimop("let")
		cps.MarkChanged(call)
		return
	}
	cps.SimplifyNext(call)
	refs := slices.Clone(call.Outputs[0].Refs)
	for _, ref := range refs {
		parent := ref.Parent()
		if parent.Primop.Name() == "!" {
			for _, ref := range parent.Outputs[0].Refs {
				cps.ReplaceInput(ref, cps.CopyNodeTree(arg))
			}
		} else if parent.Primop.Name() == "if" {
			cps.ReplaceInput(parent.Inputs[0], cps.CopyNodeTree(arg))
			temp := cps.DetachNext(parent.Next[0])
			cps.AttachNext(parent, cps.DetachNext(parent.Next[1]), 0)
			cps.AttachNext(parent, temp, 1)
		}
	}
	if len(call.Outputs[0].Refs) == 0 {
		cps.RemoveCall(call)
	}
}

//----------------------------------------------------------------

func init() {
	addPrimop(&printPrimopT{})
}

type printPrimopT struct{}

func (primop *printPrimopT) Name() string                 { return "print" }
func (primop *printPrimopT) SideEffects() bool            { return true }
func (primop *printPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }

// The value is passed in a0.
func (primop *printPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse)), nil
}

func (primop *printPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return []cps.RegisterT{rArg0, rArg7}
}

// The value has already been moved to a0.
func (primop *printPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.iFormat(1, r0, 0, rArg7, 0x13) // 1 = PrintInteger
	insts.iFormat(0, r0, 0, r0, 0x73)    // ecall
}

//----------------------------------------------------------------

func valueAsInt(node cps.NodeT) int {
	value := node.(*cps.LiteralNodeT).Constant()
	typ := node.(*cps.LiteralNodeT).Type
	if typ == theBoolType {
		if constant.BoolVal(value) {
			return 1
		} else {
			return 0
		}
	} else {
		signed, exact := constant.Int64Val(value)
		if exact {
			return int(signed)
		}
		unsigned, exact := constant.Uint64Val(value)
		if exact {
			return int(unsigned)
		}
		panic("literal node's value is not an int: " + value.ExactString())
	}
}
