// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"github.com/s48/transform/cps"
)

// Arguments and results after the first eight, which go in a0-a7, are
// passed on the stack, in the outgoing area at the bottom of the
// caller's frame (see frameT).  The arguments are not needed once the
// call is made, so the results go in the same place.
//
// Each one is stored or loaded by a call of its own: a call stores its
// extra arguments just before it is made and loads its extra results
// just after, a procedure loads its extra arguments at its start, once
// it has made its frame, and stores its extra results just before it
// returns.  The register allocator moves values to fixed registers
// without checking what else is in them, so a call with fixed inputs can
// have no other inputs that need registers (see checkFixedRegisters).
// The values passed on the stack are removed from the procCall's and
// return's inputs, the procCall's outputs, and the procedure's
// parameters, so that those have only the values passed in registers.
//
// The calls are made after closure conversion, which adds arguments,
// and just before register allocation.  Nothing between them and the
// call or return they are for can change the outgoing area.
//
// This keeps all of the values passed on the stack in registers at
// once, around the call or at the procedure's start, which can need
// many registers and spills.  The general fix is a pass before register
// allocation that reorders calls to reduce register pressure.

func init() {
	addPrimop(&stackArgPrimopT{"storeOutgoing", true, false})
	addPrimop(&stackArgPrimopT{"loadOutgoing", false, false})
	addPrimop(&stackArgPrimopT{"storeIncoming", true, true})
	addPrimop(&stackArgPrimopT{"loadIncoming", false, true})
}

// Adds the calls that pass arguments and results on the stack to 'proc'.
// Returns the size in bytes of the outgoing area that they need, enough
// for the most values passed on the stack by any one of its calls.
func passOnStack(proc *cps.CallNodeT) int {
	outgoing := 0 // in values
	// The parameters start after the continuation.
	if numArgRegs+1 < len(proc.Outputs) {
		for i, vart := range proc.Outputs[numArgRegs+1:] {
			if 0 < len(vart.Refs) {
				load := cps.MakeCall(cps.LookupPrimop("loadIncoming"), []*cps.VariableT{vart},
					stackArgOffsetNode(numArgRegs+i))
				cps.InsertCallParent(proc.Next[0], load)
			}
		}
		proc.Outputs = proc.Outputs[:numArgRegs+1]
	}
	for _, call := range procCalls(proc) {
		if call.IsProcCall() {
			outgoing = max(outgoing, storeStackValues(call, procCallFirstArg(call), "storeOutgoing"))
			if numArgRegs < len(call.Outputs) {
				outgoing = max(outgoing, len(call.Outputs)-numArgRegs)
				for i, vart := range call.Outputs[numArgRegs:] {
					if vart != nil && 0 < len(vart.Refs) {
						load := cps.MakeCall(cps.LookupPrimop("loadOutgoing"), []*cps.VariableT{vart},
							stackArgOffsetNode(numArgRegs+i))
						cps.InsertCallParent(call.Next[0], load)
					}
				}
				call.Outputs = call.Outputs[:numArgRegs]
			}
		} else {
			// A return.  The results start after the continuation.
			storeStackValues(call, 1, "storeIncoming")
		}
	}
	return outgoing * 8
}

// Removes the values that 'call' passes on the stack, those after the
// first eight from input 'first' on, and stores each one with a 'primop'
// call just before 'call'.  Returns how many there are.
func storeStackValues(call *cps.CallNodeT, first int, primop string) int {
	end := first + numArgRegs
	if len(call.Inputs) <= end {
		return 0
	}
	count := len(call.Inputs) - end
	for i, value := range call.Inputs[end:] {
		store := cps.MakeCall(cps.LookupPrimop(primop), nil,
			cps.DetachInput(value), stackArgOffsetNode(numArgRegs+i))
		cps.InsertCallParent(call, store)
	}
	call.Inputs = call.Inputs[:end]
	return count
}

func stackArgOffsetNode(i int) cps.NodeT {
	return cps.MakeLiteral(int64(stackArgOffset(i)), theInt64Type)
}

// The calls in 'proc' that pass values to or from other procedures.
// Those in procedures inside it are not included.
func procCalls(proc *cps.CallNodeT) []*cps.CallNodeT {
	calls := []*cps.CallNodeT{}
	var scan func(call *cps.CallNodeT)
	scan = func(call *cps.CallNodeT) {
		if call.IsProcCall() || call.Primop.Name() == "return" {
			cps.Push(&calls, call)
		}
		for _, input := range call.Inputs {
			if cps.IsJumpLambdaNode(input) {
				scan(input.(*cps.CallNodeT))
			}
		}
		for _, next := range call.Next {
			scan(next)
		}
	}
	scan(proc)
	return calls
}

// storeOutgoing(value, offset) and loadOutgoing(offset) store and load a
// value in this procedure's outgoing area, for a call it makes.
// storeIncoming and loadIncoming do so in the caller's outgoing area,
// which is just above this procedure's frame, for this procedure's
// arguments and results.  The offsets are literals.
type stackArgPrimopT struct {
	name       string
	isStore    bool
	isIncoming bool
}

func (primop *stackArgPrimopT) Name() string                                 { return primop.name }
func (primop *stackArgPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT { return cps.WritesState }
func (primop *stackArgPrimopT) Simplify(call *cps.CallNodeT)                 {}
func (primop *stackArgPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if primop.isStore {
		return uses(intIn, nil), nil
	}
	return uses(nil), uses(intOut)
}

// The caller's outgoing area is above this procedure's frame, which may
// be too large for the offset to fit in an immediate, when rTemp gets
// the address.
func (primop *stackArgPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	offset := valueAsInt(call.Inputs[len(call.Inputs)-1])
	if primop.isIncoming {
		offset += insts.generator.frame.size
	}
	address := any(rStack)
	if 12 < signedLen(offset) {
		insts.loadImmediate(offset, rTemp)
		insts.rFormat(0, rTemp, rStack, 0, rTemp, 0x33) // add
		address, offset = rTemp, 0
	}
	if primop.isStore {
		insts.store(call.Inputs[0], address, offset)
	} else {
		insts.load(address, offset, call.Outputs[0])
	}
}
