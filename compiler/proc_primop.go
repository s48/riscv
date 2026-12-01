// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"github.com/s48/transform/cps"
)

// Primops for procedure values.  Calls to them are procCalls whose
// procedure is a code pointer; see procCallPrimopT.

func init() {
	addPrimop(&codePointerPrimopT{})
	addPrimop(&methodValuePrimopT{})
	addPrimop(&packageAddressPrimopT{})
}

// codePointer(proc) is the address of the code of 'proc', a variable
// bound to a procedure, for the procedure's closure.  The offsets are
// filled in once the code for all procedures has been laid out.
type codePointerPrimopT struct{}

func (primop *codePointerPrimopT) Name() string                 { return "codePointer" }
func (primop *codePointerPrimopT) SideEffects() bool            { return false }
func (primop *codePointerPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *codePointerPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, uses(intOut) // the procedure is not in a register
}
func (primop *codePointerPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.loadCodeAddress(knownProc(call), 0, call.Outputs[0])
}

// methodValue(m, x) makes the method value x.m, whose closure is
// {m's method-value entry point, x}.  A call through the closure has
// the closure in a0 and the arguments in a1-a7.  The method has its
// receiver in a0, where a procedure value's closure goes, and the
// arguments after it, so the entry point only has to replace the
// closure with the receiver.  It is just before the method's code,
// which it falls into.  Every method has one, so that a method value can
// be made without knowing whether its method has one.  The closure is
// allocated by the allocateObject routine, and is in a0; the receiver is
// in a4, which the routine does not change.
type methodValuePrimopT struct{ cps.MethodValuePrimopT }

const methodValueSize = 16

func (primop *methodValuePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	// The method is not in a register.
	return uses(nil, argSpec(4, cps.EarlyRegUse)), uses(argSpec(0, cps.LateRegUse))
}

// The register allocator requires a fixed input's register to be
// clobbered, so a4 is listed too.
func (primop *methodValuePrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return append(allocateObjectClobbers(methodValueSize), reg(14))
}
func (primop *methodValuePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	closure := rArg0
	insts.allocateObject(methodValueSize, methodValueDescriptor(nodeType(call.Inputs[1])))
	insts.loadCodeAddress(knownProc(call), -methodEntrySize*4, rTemp)
	insts.store(rTemp, closure, 0)
	insts.store(reg(14), closure, 8)
}

// The method-value entry point, which loads the receiver from the
// closure into a0.
func methodEntry() []uint32 {
	insts := &riscvInstsT{}
	insts.load(reg(10), 8, reg(10)) // ld a0, 8(a0)
	return insts.instructions
}

const methodEntrySize = 1 // the instructions in methodEntry()

// packageAddress(x) is the address of the package variable 'x', which is
// in the data section.  For an aggregate this is its value.
type packageAddressPrimopT struct{}

func (primop *packageAddressPrimopT) Name() string                 { return "packageAddress" }
func (primop *packageAddressPrimopT) SideEffects() bool            { return false }
func (primop *packageAddressPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *packageAddressPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, uses(intOut) // the variable is not in a register
}
func (primop *packageAddressPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	vart := call.Inputs[0].(*cps.ReferenceNodeT).Variable
	insts.loadVariableAddress(vart, call.Outputs[0])
}
