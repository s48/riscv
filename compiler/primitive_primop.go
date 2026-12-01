// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"github.com/s48/transform/cps"
)

// The primops that Go code calls through the primitives package (see
// runtime/primitives/primitives.go).  The front end compiles a call to
// a function in a builtin package to the primop of the same name.

// The import path of the package that declares them.
const primitivesPackage = runtimePackage + "/primitives"

func init() {
	addPrimop(&loadPrimopT{})
	addPrimop(&storePrimopT{})
	addPrimop(&copyWordsPrimopT{})
	addPrimop(&zeroWordsPrimopT{})
	addPrimop(&threadPrimopT{})
	addPrimop(&trapPrimopT{})
}

// Load(address) returns the 64-bit word at 'address'.
type loadPrimopT struct{}

func (primop *loadPrimopT) Name() string                 { return "Load" }
func (primop *loadPrimopT) SideEffects() bool            { return false }
func (primop *loadPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *loadPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *loadPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.load(call.Inputs[0], 0, call.Outputs[0])
}

// Store(address, value) puts 'value' in the 64-bit word at 'address'.
type storePrimopT struct{}

func (primop *storePrimopT) Name() string                 { return "Store" }
func (primop *storePrimopT) SideEffects() bool            { return true }
func (primop *storePrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *storePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), nil
}
func (primop *storePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.store(call.Inputs[1], call.Inputs[0], 0)
}

// CopyWords(to, from, count) copies 'count' 64-bit words with the
// copyDoublewords library routine, if 'count' is not zero.
type copyWordsPrimopT struct{}

func (primop *copyWordsPrimopT) Name() string                 { return "CopyWords" }
func (primop *copyWordsPrimopT) SideEffects() bool            { return true }
func (primop *copyWordsPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *copyWordsPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse), argSpec(2, cps.EarlyRegUse)), nil
}
func (primop *copyWordsPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return copyRoutineClobbers()
}
func (primop *copyWordsPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.branch(0, reg(12), r0, 4+routineCallSize*4) // beq: skip the call if the count is zero
	insts.callRoutine("copyDoublewords")
}

// ZeroWords(address, count) zeroes 'count' 64-bit words with the
// zeroDoublewords library routine, which allows a count of zero.
type zeroWordsPrimopT struct{}

func (primop *zeroWordsPrimopT) Name() string                 { return "ZeroWords" }
func (primop *zeroWordsPrimopT) SideEffects() bool            { return true }
func (primop *zeroWordsPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *zeroWordsPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), nil
}
func (primop *zeroWordsPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return zeroRoutineClobbers()
}
func (primop *zeroWordsPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.callRoutine("zeroDoublewords")
}

// Thread() returns the address of the thread object.
type threadPrimopT struct{}

func (primop *threadPrimopT) Name() string                 { return "Thread" }
func (primop *threadPrimopT) SideEffects() bool            { return false }
func (primop *threadPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *threadPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, uses(intOut)
}
func (primop *threadPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.addImm(rThread, call.Outputs[0], 0)
}

// Trap() stops the program with an ebreak.
type trapPrimopT struct{}

func (primop *trapPrimopT) Name() string                 { return "Trap" }
func (primop *trapPrimopT) SideEffects() bool            { return true }
func (primop *trapPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *trapPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *trapPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.trap()
}
