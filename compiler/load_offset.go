// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/constant"
	"slices"

	"github.com/s48/transform/cps"
)

// Loads and stores at a fixed offset from a pointer.
//
// RISC-V's load and store instructions add a 12-bit offset to the address,
// so reading a field or an array element with a constant index needs no
// instruction to compute its address.  foldPointerOffsets makes these calls
// from pointerRefs and pointerSets.  It is done once nothing but register
// allocation and code generation is left, so that the rest of the compiler
// has only one kind of load and one kind of store to know about.

func init() {
	addPrimop(&loadOffsetPrimopT{})
	addPrimop(&storeOffsetPrimopT{})
}

// Puts the offsets of the pointers made in 'call' and the calls after it,
// including those in lambdas, into the loads and stores that use them, and
// removes the calls that made the pointers.
//
// A pointer with any other use is left alone, along with its loads and
// stores, as it has to be computed anyway and is then the only pointer that
// they need.
//
// The calls after a call are done before it is.  If a pointer is made from
// another one, its offset is then already in its loads and stores, which
// have become uses of the other one.
func foldPointerOffsets(call *cps.CallNodeT) {
	for _, input := range call.Inputs {
		if cps.IsCallNode(input) {
			foldPointerOffsets(input.(*cps.CallNodeT))
		}
	}
	for _, next := range call.Next {
		foldPointerOffsets(next)
	}
	offset, isKnown := literalPointerOffset(call)
	if !isKnown {
		return
	}
	refs := slices.Clone(call.Outputs[0].Refs)
	for _, ref := range refs {
		if !canAddOffset(ref, offset) {
			return
		}
	}
	for _, ref := range refs {
		addOffsetTo(ref.Parent(), offset)
		cps.ReplaceInput(ref, cps.CopyNodeTree(call.Inputs[0]))
	}
	cps.RemoveCall(call)
}

// Whether 'ref' is the address of a load or a store that can have 'offset'
// added to its offset.
func canAddOffset(ref *cps.ReferenceNodeT, offset int) bool {
	call := ref.Parent()
	if ref.Index() != 0 {
		return false
	}
	parts := 0 // how many parts the value has: three for a slice, two for a string, otherwise one
	switch call.Primop.Name() {
	case "pointerRef":
		parts = len(call.Outputs)
	case "loadOffset":
		parts = len(call.Outputs)
		offset += valueAsInt(call.Inputs[1])
	case "pointerSet":
		parts = len(call.Inputs) - 1
	case "storeOffset":
		parts = len(call.Inputs) - 3
		offset += valueAsInt(call.Inputs[1])
	default:
		return false
	}
	// The first and last parts' offsets both have to fit.  Checking only the
	// last isn't enough, as the offset can be negative.
	return signedLen(offset) <= 12 && signedLen(offset+partOffsets[parts-1]) <= 12
}

// Adds 'offset' to that of 'call', a load or a store, which becomes a
// loadOffset or a storeOffset if it isn't one already.
func addOffsetTo(call *cps.CallNodeT, offset int) {
	switch call.Primop.Name() {
	case "pointerRef":
		call.Primop = cps.LookupPrimop("loadOffset")
		cps.InsertInput(call, 1, makeIntLiteral(offset))
	case "pointerSet":
		size := 0
		if len(call.Inputs) == 2 {
			size = pointerSetSize(call)
		}
		call.Primop = cps.LookupPrimop("storeOffset")
		cps.InsertInput(call, 1, makeIntLiteral(offset))
		cps.InsertInput(call, 2, makeIntLiteral(size))
	default:
		offset += valueAsInt(call.Inputs[1])
		cps.ReplaceInput(call.Inputs[1], makeIntLiteral(offset))
	}
}

func makeIntLiteral(value int) *cps.LiteralNodeT {
	return cps.MakeLiteral(constant.MakeInt64(int64(value)), theInt64Type)
}

// loadOffset(pointer, offset) is a pointerRef of the address 'offset' bytes
// after 'pointer'.  'offset' is a literal.
type loadOffsetPrimopT struct{}

func (primop *loadOffsetPrimopT) Name() string                                 { return "loadOffset" }
func (primop *loadOffsetPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT { return cps.ReadsState }
func (primop *loadOffsetPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, nil), partOutputUses(call)
}
func (primop *loadOffsetPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.loadValue(call.Inputs[0], valueAsInt(call.Inputs[1]), call.Outputs)
}

// storeOffset(pointer, offset, size, value...) is a pointerSet of the
// address 'offset' bytes after 'pointer'.  'offset' and 'size' are
// literals.  'size' is the number of bytes to store, which isn't used if
// the value has several parts, as those are words.  A pointerSet gets the
// size from its pointer's type, but this pointer is to something else, such
// as the struct that the value is a field of.
type storeOffsetPrimopT struct{}

func (primop *storeOffsetPrimopT) Name() string { return "storeOffset" }
func (primop *storeOffsetPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
func (primop *storeOffsetPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	inputs := partInputUses(call)
	inputs[1] = nil
	inputs[2] = nil
	return inputs, nil
}
func (primop *storeOffsetPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.storeValue(call.Inputs[3:], call.Inputs[0], valueAsInt(call.Inputs[1]), valueAsInt(call.Inputs[2]))
}
