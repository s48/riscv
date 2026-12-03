// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"cmp"
	"slices"

	"github.com/s48/transform/cps"
)

// Jump lambdas' parameters of slice types, such as loop variables, are
// split into their fields, so that the slices passed to them need no
// records (see splitSliceParameters).  The reads of the fields of a
// split parameter are replaced with the fields themselves, as those of a
// slice made by makeSlice are (see replaceSliceUse and makeSlicePrimopT).

// The indexes of a slice's fields, as makeSlice's inputs.
const (
	sliceDataField = iota
	sliceLengthField
	sliceCapacityField
)

// The variables that replace a split parameter: its data pointer, its
// length, and its capacity, in the order of the field indexes.
type sliceFieldsT [3]*cps.VariableT

// Replaces each parameter of a slice type of the jump lambdas in
// cps.Lambdas with three parameters, the slice's fields.  Each jump to
// a split lambda, which is a reference to the variable that the lambda
// is bound to, passes the fields in place of the slice (see
// splitJumpArguments), and every other reference to a split parameter
// is replaced with a use of the fields (see replaceSplitReference).
func splitSliceParameters() {
	jumpLambdas := []*cps.CallNodeT{}
	for lambda := range cps.Lambdas {
		if lambda.CallType == cps.JumpLambda {
			jumpLambdas = append(jumpLambdas, lambda)
		}
	}
	// In the order they were made, so that the code is the same each time.
	slices.SortFunc(jumpLambdas, func(x, y *cps.CallNodeT) int { return cmp.Compare(x.Id, y.Id) })
	// The split parameters, in the order found, and their fields.
	splitParams := []*cps.VariableT{}
	split := map[*cps.VariableT]sliceFieldsT{}
	// The lambdas that are split, and the parameters that each had before.
	splitLambdas := []*cps.CallNodeT{}
	oldOutputs := map[*cps.CallNodeT][]*cps.VariableT{}
	for _, lambda := range jumpLambdas {
		outputs := []*cps.VariableT{}
		for _, param := range lambda.Outputs {
			sliceType, isSlice := param.Type.(*nativeSliceT)
			if !isSlice {
				outputs = append(outputs, param)
				continue
			}
			fields := sliceFieldsT{
				cps.MakeVariable(param.Name, &nativePointerT{sliceType.contents}, param.Source),
				cps.MakeVariable(param.Name+"Len", theInt64Type, param.Source),
				cps.MakeVariable(param.Name+"Cap", theInt64Type, param.Source),
			}
			for _, field := range fields {
				field.Binder = lambda
			}
			splitParams = append(splitParams, param)
			split[param] = fields
			outputs = append(outputs, fields[:]...)
		}
		if len(outputs) != len(lambda.Outputs) {
			splitLambdas = append(splitLambdas, lambda)
			oldOutputs[lambda] = lambda.Outputs
			lambda.Outputs = outputs
		}
	}
	for _, lambda := range splitLambdas {
		label := cps.LambdaBinding(lambda)
		if label == nil {
			panicf("jump lambda %s is not bound by a let or letrec", cps.CallString(lambda))
		}
		for _, ref := range slices.Clone(label.Refs) {
			splitJumpArguments(ref.Parent(), oldOutputs[lambda], split)
		}
	}
	for _, param := range splitParams {
		for _, ref := range slices.Clone(param.Refs) {
			replaceSplitReference(ref, split[param])
		}
	}
}

// Replaces each argument of 'jump' that goes to a split parameter with
// the slice's fields.  'params' are the parameters that the jump's
// lambda had before it was split, and 'split' has the fields of each
// split parameter.
func splitJumpArguments(jump *cps.CallNodeT, params []*cps.VariableT, split map[*cps.VariableT]sliceFieldsT) {
	inputs := []cps.NodeT{cps.DetachInput(jump.Inputs[0])}
	for i, param := range params {
		arg := cps.DetachInput(jump.Inputs[i+1])
		_, isSplit := split[param]
		if isSplit {
			inputs = append(inputs, sliceArgumentFields(jump, arg, split)...)
		} else {
			inputs = append(inputs, arg)
		}
	}
	jump.Inputs = make([]cps.NodeT, len(inputs))
	for i, input := range inputs {
		cps.AttachInput(jump, i, input)
	}
	cps.MarkChanged(jump)
}

// The fields of 'arg', a slice that 'jump' passes to a split parameter:
// those of a split parameter, zeros for a nil slice, which is the only
// literal one, and otherwise the outputs of sliceData, len, and cap of
// the slice, called just before the jump.  makeSlice's simplifier
// replaces those with the fields if makeSlice made the slice.
func sliceArgumentFields(jump *cps.CallNodeT, arg cps.NodeT, split map[*cps.VariableT]sliceFieldsT) []cps.NodeT {
	dataType := &nativePointerT{nodeType(arg).(*nativeSliceT).contents}
	ref, isRef := arg.(*cps.ReferenceNodeT)
	if !isRef {
		if valueAsInt(arg) != 0 {
			panicf("slice literal %v is not nil", arg)
		}
		return []cps.NodeT{
			cps.MakeLiteral(int64(0), dataType),
			cps.MakeLiteral(int64(0), theInt64Type),
			cps.MakeLiteral(int64(0), theInt64Type),
		}
	}
	fields, isSplit := split[ref.Variable]
	if isSplit {
		cps.Erase(arg)
	} else {
		slice := ref.Variable
		fields = sliceFieldsT{
			cps.MakeVariable(slice.Name, dataType),
			cps.MakeVariable(slice.Name+"Len", theInt64Type),
			cps.MakeVariable(slice.Name+"Cap", theInt64Type),
		}
		reads := []*cps.CallNodeT{
			cps.MakeCall(cps.LookupPrimop("sliceData"), fields[sliceDataField:sliceDataField+1], arg),
			cps.MakeCall(cps.LookupPrimop("len"), fields[sliceLengthField:sliceLengthField+1], cps.MakeReferenceNode(slice)),
			cps.MakeCall(cps.LookupPrimop("cap"), fields[sliceCapacityField:sliceCapacityField+1], cps.MakeReferenceNode(slice)),
		}
		for _, read := range reads {
			cps.InsertCallParent(jump, read)
		}
	}
	return []cps.NodeT{
		cps.MakeReferenceNode(fields[sliceDataField]),
		cps.MakeReferenceNode(fields[sliceLengthField]),
		cps.MakeReferenceNode(fields[sliceCapacityField]),
	}
}

// Replaces 'ref', a reference to a split parameter, whose fields are
// 'fields', that is not a jump's argument, with a use of the fields
// (see replaceSliceUse), or, if it needs the slice itself, with a
// reference to a new makeSlice of the fields, called just before the
// call that 'ref' is an input of.
func replaceSplitReference(ref *cps.ReferenceNodeT, fields sliceFieldsT) {
	field := func(i int) cps.NodeT { return cps.MakeReferenceNode(fields[i]) }
	if replaceSliceUse(ref, field) {
		return
	}
	param := ref.Variable
	slice := cps.MakeVariable(param.Name, param.Type)
	made := cps.MakeCall(cps.LookupPrimop("makeSlice"), []*cps.VariableT{slice},
		field(sliceDataField), field(sliceLengthField), field(sliceCapacityField))
	cps.InsertCallParent(ref.Parent(), made)
	cps.ReplaceInput(ref, cps.MakeReferenceNode(slice))
}

// If 'ref', a reference to a slice whose fields are known, is the slice
// input of sliceData, len, cap, sliceIndex, or slicePointer, replaces
// that use with the fields, made by 'field' from their indexes, and
// returns true.  sliceData, len, and cap become a 'let' of the data
// pointer, the length, or the capacity, sliceIndex becomes dataIndex of
// the data pointer and the length, and slicePointer's input becomes the
// data pointer.
func replaceSliceUse(ref *cps.ReferenceNodeT, field func(i int) cps.NodeT) bool {
	use := ref.Parent()
	switch use.Primop.Name() {
	case "sliceData":
		replaceWithLet(use, field(sliceDataField))
	case "len":
		replaceWithLet(use, field(sliceLengthField))
	case "cap":
		replaceWithLet(use, field(sliceCapacityField))
	case "sliceIndex":
		cps.ReplaceInput(ref, field(sliceDataField))
		cps.InsertInput(use, 1, field(sliceLengthField))
		use.Primop = cps.LookupPrimop("dataIndex")
		cps.MarkChanged(use)
	case "slicePointer":
		cps.ReplaceInput(ref, field(sliceDataField))
	default:
		return false
	}
	return true
}

// Replaces 'call', which has one input and one output, with a 'let' of
// 'value'.
func replaceWithLet(call *cps.CallNodeT, value cps.NodeT) {
	cps.ReplaceInput(call.Inputs[0], value)
	call.Primop = cps.LookupPrimop("let")
	cps.MarkChanged(call)
}
