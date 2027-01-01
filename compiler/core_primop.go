// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"math/bits"
	"slices"

	"github.com/s48/transform/backend"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
	"github.com/s48/transform/regs"
	"github.com/s48/transform/simplify"
)

type riscvPrimopT interface {
	cps.PrimopT
	generate(insts *riscvInstsT, call *cps.CallNodeT)
}

type riscvJumpPrimopT interface {
	// Returns the maximum size of a jump instruction at 'offset'
	// which jumps to locations at the given offsets.  The actual
	// offsets passed to generatJump may be smaller but will not be
	// larger.
	jumpSize(call *cps.CallNodeT, offset int, offsets []int) int
	// Offsets are known.  This must add jumpSize instructions.
	generateJump(
		insts *riscvInstsT,
		call *cps.CallNodeT,
		offset int,
		offsets []int,
		jumpSize int,
	)
}

func addPrimop(primop cps.PrimopT) {
	cps.PrimopTable[primop.Name()] = primop
}

func init() {
	// core CPS primops
	addPrimop(&procLambdaPrimopT{})
	addPrimop(&procCallPrimopT{})
	addPrimop(&methodCallPrimopT{})
	addPrimop(&returnPrimopT{})
	addPrimop(&jumpLambdaPrimopT{})
	addPrimop(&jumpPrimopT{})
	addPrimop(&ifPrimopT{})
	addPrimop(&ifEqPrimopT{})
	addPrimop(&ifLtPrimopT{})
	addPrimop(&compPrimopT{"<", "if<", false})
	addPrimop(&compPrimopT{">=", "if<", true})
	addPrimop(&compPrimopT{"==", "if=", false})
	addPrimop(&compPrimopT{"!=", "if=", true})
	addPrimop(&memoryComparePrimopT{})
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

type procLambdaPrimopT struct{}

func (primop *procLambdaPrimopT) Name() string { return "procLambda" }

// The continuation is in ra and the arguments in a0-a7.  passOnStack
// has removed any others, which are on the stack.
func (primop *procLambdaPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	checkNoVectors(call.Outputs)
	outputs := make(regUsesT, len(call.Outputs))
	outputs[0] = contOut
	for i := range outputs[1:] {
		outputs[i+1] = argSpec(i, cps.LateRegUse)
	}
	return nil, outputs
}

func (primop *procLambdaPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	frame := insts.generator.frame
	if frame.size != 0 {
		insts.adjustStack(-frame.size)
	}
	for i, register := range frame.saved {
		insts.store(register, rStack, frame.slotOffset(frame.savedSlot+i))
	}
}

type procCallPrimopT struct{}

func (primop *procCallPrimopT) Name() string {
	return "procCall"
}
func (primop *procCallPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
func (primop *procCallPrimopT) CalledArg(call *cps.CallNodeT) int { return 0 }
func (primop *procCallPrimopT) ArgumentStart() int                { return 1 }
func (primop *procCallPrimopT) InlineProcedureCall(
	call *cps.CallNodeT,
	proc *cps.CallNodeT,
) {
	simplify.TurnCallIntoLet(call, proc)
}

func (primop *procCallPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.AddCallEdges(call)
}

// A call to a procedure of a package compiled earlier that has a
// template is inlined.  The template was made after that package's own
// inlining, so the copy has no calls to inline.
func (primop *procCallPrimopT) Simplify(call *cps.CallNodeT) {
	callee := call.InputVariable(call.CalledArg())
	if callee != nil {
		binding := front.PackageBinding(callee)
		if binding != nil && binding.CopyProc != nil {
			cps.ReplaceInput(call.Inputs[call.CalledArg()], binding.CopyProc())
		}
	}
	simplify.SimplifyProcCall(call)
}

// A known procedure needs no register, as its code is jumped to
// directly, and the arguments, the first of which may be its closure,
// go in a0-a7.  Otherwise the procedure is a procedure value, a pointer
// to its closure, which is passed in a0, before the arguments.
func (primop *procCallPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	inputs := make(regUsesT, len(call.Inputs))
	first := procCallFirstArg(call)
	for i := range inputs[first:] {
		inputs[first+i] = argSpec(i, cps.EarlyRegUse)
		ref, isRef := call.Inputs[first+i].(*cps.ReferenceNodeT)
		if isRef {
			checkNoVectors([]*cps.VariableT{ref.Variable})
		}
	}
	checkNoVectors(call.Outputs)
	outputs := make(regUsesT, len(call.Outputs))
	for i := range outputs {
		outputs[i] = argSpec(i, cps.LateRegUse)
	}
	return inputs, outputs
}

// Panics if any of 'vars', which are passed to or from a procedure, is a vector.
func checkNoVectors(vars []*cps.VariableT) {
	for _, vart := range vars {
		if isVectorType(vart.Type) {
			panicf("passing a vector to or from a procedure is not supported yet")
		}
	}
}

// The index of the first input of 'call', a procedure call, that is
// passed: the procedure itself if it is not known, which is its closure,
// and otherwise its first argument (see cps.ProcCallPrimopT).
func procCallFirstArg(call *cps.CallNodeT) int {
	if knownProc(call) == nil {
		return 0
	}
	return call.ArgumentStart()
}

type returnPrimopT struct{}

func (primop *returnPrimopT) Name() string { return "return" }

// The values are the procedure's results.
func (primop *returnPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	for i := 1; i < len(call.Inputs); i++ {
		graph.AddEdge(graph.Result(i-1), graph.Input(call, i), 0, "")
	}
}

func (primop *returnPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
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
	frame := insts.generator.frame
	for i, register := range frame.saved {
		insts.load(rStack, frame.slotOffset(frame.savedSlot+i), register)
	}
	if frame.size != 0 {
		insts.adjustStack(frame.size)
	}
	insts.iFormat(0, rReturn, 0, r0, 0x67) // jalr zero, 0(ra)
}

func (primop *procCallPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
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
	at := len(insts.instructions)
	if proc.proc != nil {
		insts.jFormat(0, rReturn, 0x6f) // jal ra
		insts.instructions[at].fixup = &fixupT{kind: callProc}
		insts.instructions[at].proc = proc.proc
	} else {
		insts.auipc(0, rReturn)
		insts.iFormat(0, rReturn, 0, rReturn, 0x67) // jalr ra, 0(ra)
		insts.instructions[at].fixup = &fixupT{kind: callSymbol, symbol: proc.symbol}
	}
}

// methodCall(m, adjustment, receiver, arg0, ...) calls the method 'm',
// changing its receiver to the method's receiver type as the
// adjustment, a literal, says (see front.ReceiverAdjustmentT).  Taking
// the receiver's address or following it changes only its type, as an
// aggregate's value is a pointer to its data (see
// pointerConversionPrimopT), so the call is made as a procCall is, and
// the adjustment input needs no register.
type methodCallPrimopT struct{ procCallPrimopT }

func (primop *methodCallPrimopT) Name() string       { return "methodCall" }
func (primop *methodCallPrimopT) ArgumentStart() int { return 2 }

// The call is made a procCall, with a call just before it that
// adjusts the receiver, and then inlined.
func (primop *methodCallPrimopT) InlineProcedureCall(
	call *cps.CallNodeT,
	proc *cps.CallNodeT,
) {
	adjustment := front.ReceiverAdjustment(call)
	cps.Erase(cps.DetachInput(call.Inputs[1]))
	if adjustment != front.ReceiverAsIs {
		primop := "aggregateToPointer"
		if adjustment == front.ReceiverDereference {
			primop = "pointerToAggregate"
		}
		receiver := cps.DetachInput(call.Inputs[2])
		// The method's output 0 is its continuation and 1 its receiver.
		vart := cps.MakeVariable("v", proc.Outputs[1].Type)
		cps.InsertCallParent(call,
			cps.MakeCall(cps.LookupPrimop(primop), []*cps.VariableT{vart}, receiver))
		cps.AttachInput(call, 2, cps.MakeReferenceNode(vart))
	}
	cps.RemoveNullInputs(call, len(call.Inputs)-1)
	call.Primop = cps.LookupPrimop("procCall")
	simplify.TurnCallIntoLet(call, proc)
}

type jumpLambdaPrimopT struct{}

func (primop *jumpLambdaPrimopT) Name() string { return "jumpLambda" }

func (primop *jumpLambdaPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, lambdaOutRegSpecs(call)
}
func (primop *jumpLambdaPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

type jumpPrimopT struct{}

func (primop *jumpPrimopT) Name() string { return "jump" }
func (primop *jumpPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyJump(call)
}

// The values go to the parameters of the jump lambda.
func (primop *jumpPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	lambda := cps.CalledLambda(call)
	for i := 1; i < len(call.Inputs); i++ {
		graph.AddEdge(graph.Variable(lambda.Outputs[i-1]),
			graph.Input(call, i), 0, "")
	}
}

// if(x), for a bool 'x' that is not the result of a comparison, such as
// one returned by a procedure.  A comparison whose result is only tested
// by an 'if' is combined with it, becoming if< or if=.  This branches on
// whether x is nonzero.
type ifPrimopT struct{}

func (primop *ifPrimopT) Name() string                 { return "if" }
func (primop *ifPrimopT) Simplify(call *cps.CallNodeT) { simplify.SimplifyIf(call) }

func (primop *ifPrimopT) SimplifyInContext(
	call *cps.CallNodeT,
	context *simplify.ContextT,
) {
	simplify.SimplifyIfInContext(call, context)
}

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
	// bne, beq
	branch(insts, call.Inputs[0], r0, offset, offsets, jumpSize, 0x1, 0x0)
}

type letPrimopT struct{}

func (primop *letPrimopT) Name() string { return "let" }
func (primop *letPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyLet(call)
}

func (primop *letPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	letEscapeEdges(graph, call)
}

type letrecPrimopT struct{}

func (primop *letrecPrimopT) Name() string { return "letrec" }
func (primop *letrecPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyLetrec(call)
}

func (primop *letrecPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	letEscapeEdges(graph, call)
}

// Each of the values of 'call', a let or letrec, goes to its variable.
// Lambdas have no locations.
func letEscapeEdges(graph *backend.EscapeGraphT, call *cps.CallNodeT) {
	for i := range call.Outputs {
		graph.AddEdge(graph.Output(call, i), graph.Input(call, i), 0, "")
	}
}

type makeCellPrimopT struct{}

func (primop *makeCellPrimopT) Name() string {
	return "makeCell"
}
func (primop *makeCellPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.Allocates
}
func (primop *makeCellPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyMakeCell(call)
}

type cellRefPrimopT struct{}

func (primop *cellRefPrimopT) Name() string {
	return "cellRef"
}
func (primop *cellRefPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.ReadsState
}

type cellSetPrimopT struct{}

func (primop *cellSetPrimopT) Name() string {
	return "cellSet"
}
func (primop *cellSetPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}

type pointerRefPrimopT struct{}

func (primop *pointerRefPrimopT) Name() string {
	return "pointerRef"
}
func (primop *pointerRefPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.ReadsState
}

type pointerSetPrimopT struct{}

func (primop *pointerSetPrimopT) Name() string { return "pointerSet" }
func (primop *pointerSetPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}

// A cell is allocated in the heap, with a header (see library.go), and
// holds a 64-bit word, or, for a variable whose address is taken and
// whose type has several parts, such as a slice, all of the parts (see
// valueParts).  This is the size of a cell holding a value of type
// 'contents'.
func cellSize(contents nativeTypeT) int {
	return max(8, (contents.sizeBytes()+7)&^7)
}

// The type of the value that the cell made by 'call' holds.
func cellContents(call *cps.CallNodeT) nativeTypeT {
	return call.Outputs[0].Type.(*nativePointerT).contents
}

// The cell is allocated by the allocateObject routine, and is in a0.
func (primop *makeCellPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, uses(argSpec(0, cps.LateRegUse))
}

func (primop *makeCellPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return allocateObjectClobbers(cellSize(cellContents(call)))
}

func (primop *makeCellPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	contents := cellContents(call)
	insts.allocateObject(cellSize(contents), cellDescriptor(contents))
}

// The offsets in memory of the parts of a value that has several, a
// slice's data pointer, length, and capacity, or a string's data
// pointer and length (see valueParts).
var partOffsets = []int{sliceData, sliceLength, sliceCapacity}

// The register usage of the outputs of a call that loads a value's parts
// through a pointer, which is needed until the last part is loaded.
func partOutputUses(call *cps.CallNodeT) regUsesT {
	if len(call.Outputs) == 1 {
		return uses(intOut)
	}
	outputs := make(regUsesT, len(call.Outputs))
	for i := range outputs {
		outputs[i] = intEarlyOut
	}
	return outputs
}

// The register usage of the inputs of a call that stores a value's
// parts through the pointer that is its first input.
func partInputUses(call *cps.CallNodeT) regUsesT {
	inputs := make(regUsesT, len(call.Inputs))
	for i := range inputs {
		inputs[i] = intIn
	}
	return inputs
}

// Loads the parts of a value that has several, from 'offset' bytes after
// where 'pointer' points, into 'outputs'.
func (insts *riscvInstsT) loadParts(
	pointer any,
	offset int,
	outputs []*cps.VariableT,
) {
	for i, output := range outputs {
		insts.load(pointer, offset+partOffsets[i], output)
	}
}

// Stores the parts of a value that has several, 'values', from 'offset'
// bytes after where 'pointer' points.
func (insts *riscvInstsT) storeParts(values []cps.NodeT, pointer any, offset int) {
	for i, value := range values {
		insts.store(value, pointer, offset+partOffsets[i])
	}
}

// cellRef(cell) has an output for each part of the cell's value.
func (primop *cellRefPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn), partOutputUses(call)
}
func (primop *cellRefPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	if len(call.Outputs) == 1 {
		generateDeref(insts, call)
	} else {
		insts.loadParts(call.Inputs[0], 0, call.Outputs)
	}
}

// pointerRef(pointer) has an output for each part of the value.
func (primop *pointerRefPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn), partOutputUses(call)
}

// The load is the size of the value, and sign- or zero-extends it.
// A cell holds a 64-bit word, which is fine, as the low bytes of an
// extended value are the value.  The parts of a value that has several
// are words.
func (primop *pointerRefPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.loadValue(call.Inputs[0], 0, call.Outputs)
}

// Loads the value that is 'offset' bytes after where 'pointer' points into
// 'outputs', one for each of its parts.
func (insts *riscvInstsT) loadValue(
	pointer any,
	offset int,
	outputs []*cps.VariableT,
) {
	if 1 < len(outputs) {
		insts.loadParts(pointer, offset, outputs)
		return
	}
	typ := outputs[0].Type.(nativeTypeT)
	if isAggregate(typ) {
		panicf("pointerRef of an aggregate, %s; the front end should use pointerToAggregate", typ)
	}
	insts.loadSized(pointer, offset, outputs[0], typ.sizeBytes(), isSignedType(typ))
}

// The value is never an aggregate, so no pointer is kept.
func (primop *pointerRefPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// The value is loaded from what the pointer points to.
func (primop *pointerRefPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	for i := range call.Outputs {
		graph.AddEdge(graph.Output(call, i), graph.Input(call, 0), 1, "")
	}
}

// Load the value the first input points to.
func generateDeref(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.load(call.Inputs[0], 0, call.Outputs[0])
}

func (primop *pointerSetPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return partInputUses(call), nil
}

// The value's parts are kept, as they are stored.
func (primop *pointerSetPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return 0 < i
}

func (primop *pointerSetPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	for i := 1; i < len(call.Inputs); i++ {
		graph.Stored(call, i)
	}
}

// pointerSet(pointer, value...), with an input for each part of the value.
func (primop *pointerSetPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	size := 0
	if len(call.Inputs) == 2 {
		size = pointerSetSize(call)
	}
	insts.storeValue(call.Inputs[1:], call.Inputs[0], 0, size)
}

// The number of bytes that 'call', a pointerSet, stores, which is the size
// of what the pointer points to.  This comes from the pointer's type, not
// the value's, as a constant value may have a larger type than the
// location.
func pointerSetSize(call *cps.CallNodeT) int {
	typ := nodeType(call.Inputs[0]).(*nativePointerT).contents
	if isAggregate(typ) {
		panicf("pointerSet of an aggregate, %s; the front end should use copyAggregate", typ)
	}
	return typ.sizeBytes()
}

// Stores a value, whose parts are 'values', at 'offset' bytes after where
// 'pointer' points.  'size' is the number of bytes to store, which isn't
// used if the value has several parts, as those are words.
func (insts *riscvInstsT) storeValue(
	values []cps.NodeT,
	pointer any,
	offset int,
	size int,
) {
	if 1 < len(values) {
		insts.storeParts(values, pointer, offset)
	} else {
		insts.storeSized(values[0], pointer, offset, size)
	}
}

// cellSet(cell, value...), with an input for each part of the value.
func (primop *cellSetPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return partInputUses(call), nil
}
func (primop *cellSetPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	if 2 < len(call.Inputs) {
		insts.storeParts(call.Inputs[1:], call.Inputs[0], 0)
		return
	}
	insts.store(call.Inputs[1], call.Inputs[0], 0)
}

// A comparison whose result is only tested by an 'if' is combined with
// it, becoming if< or if=.  Otherwise the result is a bool value, 1 or 0.
type compPrimopT struct {
	name       string
	condPrimop string // the conditional that it becomes when combined with an 'if'
	condNegate bool   // whether the 'if' arms are swapped when combining
}

func (primop *compPrimopT) Name() string { return primop.name }
func (primop *compPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyBooleanOp(call, primop.condPrimop, primop.condNegate)
}

// The inputs, which may be pointers or strings, are only read.
func (primop *compPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func (primop *compPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}

func (primop *compPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isStringCompare(call) {
		panicf("a string comparison whose value is used, other than by an 'if', is not supported")
	}
	_, isImmediate := immediateValue(call.Inputs[1])
	if isImmediate {
		return uses(intIn, nil), uses(intOut)
	} else {
		return uses(intIn, intIn), uses(intOut)
	}
}

// Structs and arrays are compared by their contents, not by the
// addresses that are their values: x == y becomes
//
//	memoryCompare(x, y) -> diff
//	== (diff, 0)
//
// so that the comparison of 'diff' is combined with an 'if' that tests
// it, as any other comparison is.  Only == and != apply to aggregates.
func (primop *compPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	typ := goNodeType(args[0])
	if !isAggregateGoType(typ) {
		calls.AppendCall(cps.MakeCall(primop, resultVars, args...))
		return
	}
	if containsString(typ) {
		panicf("comparing values of type %s, which contain strings, is not supported", typ)
	}
	intType := types.Typ[types.Int]
	diff := cps.MakeVariable("diff", intType)
	calls.AppendCall(cps.MakeCall(cps.LookupPrimop("memoryCompare"),
		[]*cps.VariableT{diff}, args...))
	calls.AppendCall(cps.MakeCall(primop, resultVars, cps.MakeReferenceNode(diff),
		cps.MakeLiteral(int64(0), intType)))
}

// Whether the Go type 'typ' is an array or a struct.
func isAggregateGoType(typ types.Type) bool {
	switch typ.Underlying().(type) {
	case *types.Array, *types.Struct:
		return true
	}
	return false
}

// Whether the Go type 'typ' is a string or is an array or struct that
// has one in it.
func containsString(typ types.Type) bool {
	switch typ := typ.Underlying().(type) {
	case *types.Basic:
		return typ.Info()&types.IsString != 0
	case *types.Array:
		return containsString(typ.Elem())
	case *types.Struct:
		for i := range typ.NumFields() {
			if containsString(typ.Field(i).Type()) {
				return true
			}
		}
	}
	return false
}

// memoryCompare(x, y) is zero if the aggregates 'x' and 'y', which are
// of the same type, have the same contents, and not zero if they
// differ.  It compares their bytes with the compareBytes or
// compareDoublewords library routine.  Their padding is always zero,
// as aggregates start out as zeros and their fields are stored with
// their own sizes, so the bytes are the same when the fields are.  It
// does not apply to strings, whose data pointers would be compared.
type memoryComparePrimopT struct{}

func (primop *memoryComparePrimopT) Name() string { return "memoryCompare" }
func (primop *memoryComparePrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.ReadsState
}
func (primop *memoryComparePrimopT) Simplify(call *cps.CallNodeT) {
	simplify.DefaultSimplify(call)
}
func (primop *memoryComparePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func (primop *memoryComparePrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *memoryComparePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)),
		uses(argSpec(0, cps.LateRegUse))
}
func (primop *memoryComparePrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return compareRoutineClobbers()
}
func (primop *memoryComparePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	typ := nodeAggregateType(call.Inputs[0])
	routine, piece := "compareBytes", 1
	if alignment(typ) == 8 {
		routine, piece = "compareDoublewords", 8
	}
	insts.loadImmediate(typ.sizeBytes()/piece, reg(12)) // a2 is the count
	insts.callRoutine(routine)
}

// Whether 'call' compares strings, which are the only values with
// several parts that can be compared: its inputs are the parts of two
// strings, their data pointers and lengths.  The strings are compared by
// the compareStrings library routine, whose result if= and if< test.  A
// comparison used as a value would need more than that.
func isStringCompare(call *cps.CallNodeT) bool {
	return len(call.Inputs) == 4
}

// For if= and if< that compare strings, whose parts go in a0-a3.
func stringCompareUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse),
		argSpec(2, cps.EarlyRegUse), argSpec(3, cps.EarlyRegUse)), nil
}

// Each first instruction reads both inputs before writing the output,
// so the output can be in the same register as either of them.
// A literal second input that fits in the immediate field is compared
// with SLTI or SLTIU, or for == and != is xored with x instead of
// subtracted from it.
func (primop *compPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	x, y, out := call.Inputs[0], call.Inputs[1], call.Outputs[0]
	immediate, isImmediate := immediateValue(y)
	switch primop.Name() {
	case "<", ">=":
		funct3 := uint32(0x3) // sltu
		if isSignedType(nodeType(x)) {
			funct3 = 0x2 // slt
		}
		if isImmediate {
			insts.iFormat(immediate, x, funct3, out, 0x13) // slti, sltiu
		} else {
			insts.rFormat(0, y, x, funct3, out, 0x33)
		}
		if primop.Name() == ">=" {
			insts.iFormat(1, out, 0x4, out, 0x13) // xori out, out, 1
		}
	case "==", "!=":
		if isImmediate {
			insts.iFormat(immediate, x, 0x4, out, 0x13) // xori
		} else {
			insts.rFormat(0x20, y, x, 0, out, 0x33) // sub
		}
		if primop.Name() == "==" {
			insts.iFormat(1, out, 0x3, out, 0x13) // sltiu out, out, 1: out == 0
		} else {
			// sltu out, zero, out: out != 0
			insts.rFormat(0, out, r0, 0x3, out, 0x33)
		}
	default:
		panicf("unknown comparison %s", primop.Name())
	}
}

type ifLtPrimopT struct{}

func (primop *ifLtPrimopT) Name() string { return "if<" }
func (primop *ifLtPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyCond(call, token.LSS)
}

func (primop *ifLtPrimopT) SimplifyInContext(
	call *cps.CallNodeT,
	context *simplify.ContextT,
) {
	simplify.SimplifyCondInContext(call, token.LSS, context)
}

// The inputs, which may be strings, are only read.
func (primop *ifLtPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// generateJump chooses blt or bltu from the type of the inputs.
func (primop *ifLtPrimopT) Comparison(call *cps.CallNodeT) token.Token {
	if isStringCompare(call) {
		return token.ILLEGAL
	}
	return token.LSS
}

func (primop *ifLtPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}

func (primop *ifLtPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isStringCompare(call) {
		return stringCompareUsage(call)
	}
	return branchUsage(call), nil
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
		// blt, bge: a0 < 0
		branch(insts, reg(10), r0, offset, offsets, jumpSize, 0x4, 0x5)
	} else if isSignedType(nodeType(call.Inputs[0])) {
		// blt, bge
		branchGenerateJump(insts, call, offset, offsets, jumpSize, 0x4, 0x5)
	} else {
		// bltu, bgeu
		branchGenerateJump(insts, call, offset, offsets, jumpSize, 0x6, 0x7)
	}
}

type ifEqPrimopT struct{}

func (primop *ifEqPrimopT) Name() string { return "if=" }
func (primop *ifEqPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyCond(call, token.EQL)
}

func (primop *ifEqPrimopT) SimplifyInContext(
	call *cps.CallNodeT,
	context *simplify.ContextT,
) {
	simplify.SimplifyCondInContext(call, token.EQL, context)
}

// The inputs, which may be pointers or strings, are only read.
func (primop *ifEqPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func (primop *ifEqPrimopT) Comparison(call *cps.CallNodeT) token.Token {
	if isStringCompare(call) {
		return token.ILLEGAL
	}
	return token.EQL
}

func (primop *ifEqPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}

func (primop *ifEqPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isStringCompare(call) {
		return stringCompareUsage(call)
	}
	return branchUsage(call), nil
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
		// beq, bne: a0 == 0
		branch(insts, reg(10), r0, offset, offsets, jumpSize, 0x0, 0x1)
	} else {
		branchGenerateJump(insts, call, offset, offsets, jumpSize, 0x0, 0x1)
	}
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
	} else {
		distance := (target - offset) * 4
		return -branchReach <= distance && distance < branchReach
	}
}

// None if both arms fall through, which they do if they are empty and
// both jump to the block that comes next.  Otherwise, one instruction if
// one arm falls through and the branch reaches the other, and one more
// for each arm that needs a jal to reach it.
func branchJumpSize(call *cps.CallNodeT, offset int, offsets []int) int {
	if offsets[0] == 0 && offsets[1] == 0 {
		return 0
	}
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
	} else {
		return 3 // a branch over a jump, and a jump
	}
}

// The inputs of if= and if< that compare integers or pointers.  A
// literal zero is not put in a register, as the branch uses the zero
// register instead.
func branchUsage(call *cps.CallNodeT) regUsesT {
	inputs := uses(intIn, intIn)
	if isZeroLiteral(call.Inputs[0]) {
		inputs[0] = nil
	}
	if isZeroLiteral(call.Inputs[1]) {
		inputs[1] = nil
	}
	return inputs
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
	x, y := branchInput(call.Inputs[0]), branchInput(call.Inputs[1])
	branch(insts, x, y, offset, offsets, jumpSize, imm3Forward, imm3Reverse)
}

// The register to compare for a branch's input 'node': the zero
// register for a literal zero (see branchUsage).
func branchInput(node cps.NodeT) any {
	if isZeroLiteral(node) {
		return r0
	} else {
		return node
	}
}

// Branches to the first of 'offsets' if the comparison of x and y that
// imm3Forward selects is true, and to the second if it is not.  An
// offset of 0 is the next instruction, which needs no branch or jump.
// If both are 0 there is no code.
// imm3Reverse is the opposite comparison.  jumpSize, from
// branchJumpSize, says whether a target is too far for a branch, in
// which case a branch with the opposite comparison skips over a jal to
// it.
//
// If there is code, its first instruction is the branch, which is marked
// with the index of the next call that is reached when it is taken, for
// the profile map (see addProfileMap).  That is the first next call when the
// branch makes the imm3Forward comparison, either to it or over a jal to
// the second, and the second when it makes the imm3Reverse one.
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
	if offsets[0] == 0 && offsets[1] == 0 {
		return
	}
	// A jal at instruction 'at' to 'target'.
	jump := func(at int, target int) {
		insts.jFormat((target-at)*4, r0, 0x6f)
	}
	first := len(insts.instructions)
	taken := 0
	if offsets[0] == 0 {
		if jumpSize == 1 {
			insts.bFormat((offsets[1]-offset)*4, y, x, imm3Reverse, 0x63)
			taken = 1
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
			taken = 1
		}
	} else if jumpSize == 2 {
		insts.bFormat((offsets[0]-offset)*4, y, x, imm3Forward, 0x63)
		jump(offset+1, offsets[1])
	} else {
		insts.bFormat(8, y, x, imm3Reverse, 0x63) // skip the first jal
		jump(offset+1, offsets[0])
		jump(offset+2, offsets[1])
		taken = 1
	}
	insts.instructions[first].isBranch = true
	insts.instructions[first].takenNext = taken
}

// Primops that don't generate code and/or don't assign registers.
func (primop *letPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
}
func (primop *letPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *letrecPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
}
func (primop *letrecPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, nil
}

// The nil at the start is for the variable bound to the jump target.
func (primop *jumpPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	inputs := append(regUsesT{nil}, lambdaInRegSpecs(cps.CalledLambda(call))...)
	return inputs, nil
}

func lambdaInRegSpecs(lambda *cps.CallNodeT) regUsesT {
	specs := make(regUsesT, len(lambda.Outputs))
	for i := range specs {
		specs[i] = intIn
		if isVectorType(lambda.Outputs[i].Type) {
			specs[i] = vectorIn
		}
	}
	return specs
}

func lambdaOutRegSpecs(lambda *cps.CallNodeT) regUsesT {
	specs := make(regUsesT, len(lambda.Outputs))
	for i := range specs {
		specs[i] = intOut
		if isVectorType(lambda.Outputs[i].Type) {
			specs[i] = vectorOut
		}
	}
	return specs
}

// The moves for the arguments are done by the code generator.
func (primop *jumpPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *jumpPrimopT) jumpSize(
	call *cps.CallNodeT,
	offset int,
	offsets []int,
) int {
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
// then loops have to be broken using the extra slot.  A loop of vector registers,
// which can't have anything else in it, is broken using rVectorTemp.

func parallelMove(insts *riscvInstsT, moves []regs.RegMoveT) {
	count := len(moves)
	froms := make([]regs.RegLocationT, count)
	tos := make([]regs.RegLocationT, count)
	locations := make([]int, count)
	temp := regs.RegLocationT{Register: rTemp}
	for i, move := range moves {
		froms[i] = move.From
		tos[i] = move.To
		locations[i] = inSource
		if move.From.Register == nil && move.To.Register == nil {
			temp = regs.RegLocationT{Slot: insts.generator.frame.scratchSlot}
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
					loopTemp := temp
					if isVectorLocation(froms[j]) {
						loopTemp = regs.RegLocationT{Register: rVectorTemp}
					}
					insts.moveLocation(froms[j], loopTemp)
					froms[j] = loopTemp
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
// does not (uint8 200 + 100 folds to 300).  A literal whose value is a
// string is a string's data pointer, the address of its bytes (see
// constantPartsPrimopT).
func (insts *riscvInstsT) loadConstant(literal cps.NodeT, to cps.RegisterT) {
	constantValue := literal.(*cps.LiteralNodeT).Constant()
	if constantValue.Kind() == constant.String {
		insts.loadStringAddress(constant.StringVal(constantValue), to)
		return
	}
	insts.loadImmediate(integerValueBits(literal.(*cps.LiteralNodeT)), to)
}

// The value of the integer or boolean 'literal' as it is held in a
// register, with a narrow value sign- or zero-extended as its type
// requires.
func integerValueBits(literal *cps.LiteralNodeT) int {
	value := valueAsInt(literal)
	typ, isNative := literal.Type.(nativeTypeT)
	if isNative && typ.sizeBytes() < 8 {
		shift := 64 - 8*typ.sizeBytes()
		if isSignedType(typ) {
			return (value << shift) >> shift
		} else {
			return int(uint(value<<shift) >> shift)
		}
	}
	return value
}

// The value of 'node', and whether it is an integer or boolean literal
// that fits in an I-type instruction's 12-bit immediate field.  The
// immediate is sign-extended, so it gives the same 64 bits as loading
// the literal into a register would.
func immediateValue(node cps.NodeT) (int, bool) {
	literal, isLiteral := node.(*cps.LiteralNodeT)
	if !isLiteral {
		return 0, false
	}
	value, isConstant := literal.Value.(constant.Value)
	if isConstant &&
		(value.Kind() == constant.Int || value.Kind() == constant.Bool) {

		bits := integerValueBits(literal)
		return bits, signedLen(bits) <= 12
	} else {
		return 0, false
	}
}

// The value of 'node' sign-extended from the width of its type, and
// whether it is an integer literal that fits, so extended, in an I-type
// instruction's 12-bit immediate field.  Only the literal's low bits
// matter to an operation whose result is extended from that width
// afterwards, so for a uint32 the immediate for 0xFFFFFFFF is -1.
func wrappedImmediateValue(node cps.NodeT) (int, bool) {
	literal, isLiteral := node.(*cps.LiteralNodeT)
	if !isLiteral {
		return 0, false
	}
	value, isConstant := literal.Value.(constant.Value)
	if !isConstant || value.Kind() != constant.Int {
		return 0, false
	}
	bits := valueAsInt(literal)
	typ, isNative := literal.Type.(nativeTypeT)
	if isNative && typ.sizeBytes() < 8 {
		shift := 64 - 8*typ.sizeBytes()
		bits = (bits << shift) >> shift
	}
	return bits, signedLen(bits) <= 12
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

func isVectorLocation(location regs.RegLocationT) bool {
	return location.Register != nil && location.Register.Class() == vectorRegisters
}

func (insts *riscvInstsT) moveLocation(
	from regs.RegLocationT,
	to regs.RegLocationT,
) {
	if isVectorLocation(from) && isVectorLocation(to) {
		insts.vectorMove(from.Register, to.Register)
		return
	}
	if isVectorLocation(from) || isVectorLocation(to) {
		panicf("spilling a vector is not supported yet")
	}
	if from.Register != nil && to.Register != nil {
		insts.move(from.Register, to.Register)
	} else if from.Constant != nil && to.Register != nil {
		insts.loadConstant(from.Constant, to.Register)
	} else if from.Constant != nil {
		insts.loadConstant(from.Constant, rTemp)
		insts.store(rTemp, rStack, insts.generator.frame.slotOffset(to.Slot))
	} else if from.Register != nil {
		insts.store(from.Register, rStack, insts.generator.frame.slotOffset(to.Slot))
	} else if to.Register != nil {
		insts.load(rStack, insts.generator.frame.slotOffset(from.Slot), to.Register)
	} else {
		insts.load(rStack, insts.generator.frame.slotOffset(from.Slot), rTemp)
		insts.store(rTemp, rStack, insts.generator.frame.slotOffset(to.Slot))
	}
}

type loadRegPrimopT struct{}

func (primop *loadRegPrimopT) Name() string { return "loadReg" }

func (primop *loadRegPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) ([]*cps.RegUseSpecT, []*cps.RegUseSpecT) {
	return nil, uses(intOut)
}

func (primop *loadRegPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	// If it isn't in a register here then it is loaded where it is needed.
	register := regs.Register(call.Outputs[0])
	if register != nil {
		insts.loadConstant(call.Inputs[0], register)
	}
}

type syscallPrimopT struct{}

func (primop *syscallPrimopT) Name() string {
	return "syscall"
}
func (primop *syscallPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}

// The value is passed in a0 and the call number in a7.
func (primop *syscallPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(nil, nil, argSpec(0, cps.EarlyRegUse)), nil
}

func (primop *syscallPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return systemCallClobbers(rArg0, rArg7)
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
			panic(fmt.Sprintf("notPrimop has non-boolean argument '%s'",
				value.ExactString()))
		}
		literal.Value = constant.MakeBool(!constant.BoolVal(value))
		call.Primop = cps.LookupPrimop("let")
		cps.MarkChanged(call)
		return
	}
	simplify.SimplifyNext(call)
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
	addPrimop(&panicPrimopT{})
}

type printPrimopT struct{}

func (primop *printPrimopT) Name() string {
	return "print"
}
func (primop *printPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}

// The value is passed in a0.  Only the first part of a value with
// several is printed, which for a slice or a string is its data
// pointer.
func (primop *printPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	inputs := make(regUsesT, len(call.Inputs))
	inputs[0] = argSpec(0, cps.EarlyRegUse)
	return inputs, nil
}

func (primop *printPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return systemCallClobbers(rArg0, rArg7)
}

// The value has already been moved to a0.
func (primop *printPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.iFormat(1, r0, 0, rArg7, 0x13) // 1 = PrintInteger
	insts.iFormat(0, r0, 0, r0, 0x73)    // ecall
}

// panic(x) traps.  Its argument, which has an input for each of its
// parts, has already been evaluated, but there is nowhere to report
// it, so it is not used, and there is no recover.
type panicPrimopT struct{}

func (primop *panicPrimopT) Name() string {
	return "panic"
}
func (primop *panicPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.MayTrap
}
func (primop *panicPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	// The argument is not needed in a register.
	return make(regUsesT, len(call.Inputs)), nil
}
func (primop *panicPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.trap()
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
		return constantAsInt(value)
	}
}

// The integer 'value' as an int, with values that only fit in a uint64
// wrapped around.
func constantAsInt(value constant.Value) int {
	signed, exact := constant.Int64Val(value)
	if exact {
		return int(signed)
	}
	unsigned, exact := constant.Uint64Val(value)
	if exact {
		return int(unsigned)
	}
	panic("constant is not an int: " + value.ExactString())
}
