// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"slices"

	"github.com/s48/transform/cps"
)

// Setting vl and vtype.
//
// A vector instruction works on the first vl lanes of its registers, and vtype
// has the width of the lanes and what happens to those past vl.  Until this pass
// the primops for vector instructions just have the number of lanes as an input,
// so they can be moved without regard to what is in vl.  This adds calls that
// set vl where it doesn't already have the right value.
//
// Each tree of calls is done separately.  The root of a tree is a procedure or a
// jump lambda and its leaves are jumps and returns.  Nothing is known about vl
// at the root, as a jump lambda can be jumped to from places that have different
// values in vl.  From there vl is known until something else changes it, along
// all of the arms of any conditionals.
//
// vl is set as late as possible, just before the first call that needs it, as
// there may be paths that don't get that far.  The exception is VectorLength,
// whose instruction sets vl to its output as well as returning it, so in the
// usual loop, where the calls that use a length follow the VectorLength that
// returned it, there is nothing to add.
//
// The lanes past vl are only kept if they have to be, as that makes the output's
// old value another input of the instruction, which then may have to wait for
// it.

// Implemented by the primops whose instructions depend on vl.
type usesVectorLengthT interface {
	// Returns the index of the input that is the number of lanes, and whether
	// the output's other lanes have to be kept as they were.
	lengthUse() (int, bool)
}

// A number of lanes, which is the value of 'variable' or, if that is nil,
// 'literal'.
type vectorLengthT struct {
	variable *cps.VariableT
	literal  int
}

// The length when what is in vl isn't known.
var unknownLength = vectorLengthT{literal: -1}

func lengthOf(node cps.NodeT) vectorLengthT {
	ref, isRef := node.(*cps.ReferenceNodeT)
	if isRef {
		return vectorLengthT{variable: ref.Variable}
	}
	literal := valueAsInt(node)
	if literal < 0 || vectorLanes < literal {
		panicf("a vector can't have %d lanes", literal)
	}
	return vectorLengthT{literal: literal}
}

// Adds calls to 'proc', a proc lambda, that set vl and vtype for the calls that
// depend on them.
func setVectorLengths(proc *cps.CallNodeT) {
	setTreeLengths(proc, unknownLength)
	for lambda := range proc.Lambda.JumpLambdas.All() {
		setTreeLengths(lambda, unknownLength)
	}
}

// Does this for 'call' and the calls after it.  vl has 'length' before 'call'.
func setTreeLengths(call *cps.CallNodeT, length vectorLengthT) {
	primop, isUser := call.Primop.(usesVectorLengthT)
	if isUser {
		index, _ := primop.lengthUse()
		needed := lengthOf(call.Inputs[index])
		if length != needed {
			name := "setVectorLength"
			if keepsLanes(call, needed) {
				name = "setVectorLengthKeep"
			}
			set := cps.MakeCall(cps.LookupPrimop(name), nil,
				cps.CopyNodeTree(call.Inputs[index]))
			set.SetSource(call.Source())
			cps.InsertCallParent(call, set)
			length = needed
		}
	} else if changesVectorLength(call) {
		length = unknownLength
		if call.Primop.Name() == "VectorLength" {
			length = vectorLengthT{variable: call.Outputs[0]}
			if keepsLanes(call.Next[0], length) {
				call.Primop = cps.LookupPrimop("VectorLengthKeep")
			}
		}
	}
	for _, next := range call.Next {
		setTreeLengths(next, length)
	}
}

// Returns true if vl is set to 'length' just before 'call' and some call that
// depends on that, which may be 'call' itself, needs the lanes past vl to be
// kept.
func keepsLanes(call *cps.CallNodeT, length vectorLengthT) bool {
	primop, isUser := call.Primop.(usesVectorLengthT)
	if isUser {
		index, keeps := primop.lengthUse()
		if lengthOf(call.Inputs[index]) != length {
			return false // vl will be set again before this
		}
		if keeps {
			return true
		}
	} else if changesVectorLength(call) {
		return false
	}
	return slices.ContainsFunc(call.Next, func(next *cps.CallNodeT) bool {
		return keepsLanes(next, length)
	})
}

// Returns true if 'call', which isn't one that this pass adds, changes vl.  A
// call that changes the vector registers, as calling a procedure may, can also
// change vl.
func changesVectorLength(call *cps.CallNodeT) bool {
	clobbers, isClobberer := call.Primop.(cps.ClobbersRegistersT)
	return call.Primop.Name() == "VectorLength" || isClobberer &&
		slices.Contains(clobbers.ClobberedRegisters(call), vectorRegs[0])
}
