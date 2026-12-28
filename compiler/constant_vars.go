// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package variables whose values never change, and replacing reads of
// them with literals.
//
// Go has no constant arrays or structs, so tables and parameters are
// package variables even when nothing changes them.  A package variable
// is constant here if
//   - it isn't exported, as another package, which may not have been
//     compiled yet, could set an exported one, and
//   - its data is only read (see cps.FindReadOnly).  One that is
//     initialized when the program starts is written by the package
//     initialization procedure, so it isn't constant.
// Its value is then the one that it has in the data section.
//
// This is a pass, and not part of the simplifier, because a read is far
// below the packageAddress call that gives the variable's address, and
// the simplifier doesn't look at what is above a call.

package compiler

import (
	"encoding/binary"
	"fmt"
	"go/constant"
	"go/token"
	"slices"

	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
	"github.com/s48/transform/util"
)

// Finds the constant package variables, putting their values in
// constantVars, and which of the parameters of the package procedures
// 'procs' point to data that is only read.
func (module *moduleT) findConstantVars(procs []cps.PackageProcT) {
	addresses := []*cps.VariableT{}
	for _, packageVar := range module.packageVars {
		if !token.IsExported(packageVar.Var.Name) {
			addresses = append(addresses, variableAddresses(packageVar.Var)...)
		}
	}
	readOnly := cps.FindReadOnly(procs, addresses)
	for _, packageVar := range module.packageVars {
		vart := packageVar.Var
		if token.IsExported(vart.Name) || len(vart.Refs) == 0 ||
			!cps.Every(readOnly.Contains, variableAddresses(vart)) {
			continue
		}
		// A string's value has an address, which isn't known yet.
		object := makeObjectVar(packageVar)
		if object.isString {
			continue
		}
		if object.value == nil {
			object.value = make([]byte, object.size)
		}
		module.constantVars[vart] = object.value
		if module.debug.Contains("constants") {
			fmt.Printf("package variable %s is constant\n", vart.Name)
		}
	}
}

// The variables bound to the address of the package variable 'vart',
// which is only referred to by calls to packageAddress.
func variableAddresses(vart *cps.VariableT) []*cps.VariableT {
	addresses := make([]*cps.VariableT, len(vart.Refs))
	for i, ref := range vart.Refs {
		addresses[i] = ref.Parent().Outputs[0]
	}
	return addresses
}

// Replaces the reads of integers and booleans at known places in the
// constant package variables with literals, and simplifies those of the
// package procedures 'procs' that this changes.
func (module *moduleT) foldConstantReads(procs []cps.PackageProcT) {
	changed := util.NewSet[*cps.CallNodeT]()
	for _, packageVar := range module.packageVars {
		value, isConstant := module.constantVars[packageVar.Var]
		if isConstant {
			for _, address := range variableAddresses(packageVar.Var) {
				foldReads(address, value, 0, changed)
			}
		}
	}
	// In the order of 'procs', as simplifying makes variables, whose
	// numbers affect the code.
	for _, proc := range procs {
		if changed.Contains(proc.Val) {
			front.SimplifyTopLevel(proc.Val)
		}
	}
}

// Replaces the reads through 'pointer', which points to 'offset' in the
// constant 'value', and through the pointers made from it.
func foldReads(
	pointer *cps.VariableT,
	value []byte,
	offset int,
	changed util.SetT[*cps.CallNodeT],
) {
	for _, ref := range slices.Clone(pointer.Refs) {
		call := ref.Parent()
		if call.Primop.Name() == "pointerRef" {
			literal := constantAt(call, value, offset)
			if literal != nil {
				cps.ReplaceInput(call.Inputs[0], literal)
				letInput(call, 0)
				changed.Add(topProc(call).(*cps.CallNodeT))
			}
			continue
		}
		pointerOffset, isKnown := literalPointerOffset(call)
		if isKnown {
			foldReads(call.Outputs[0], value, offset+pointerOffset, changed)
		}
	}
}

// If 'call' makes a pointer a fixed distance from the one that is its
// first input, returns the distance and true.
func literalPointerOffset(call *cps.CallNodeT) (int, bool) {
	switch call.Primop.Name() {
	case "aggregateToPointer", "pointerToAggregate":
		return 0, true
	case "fieldPointer":
		offset, _ := fieldOffset(nodeAggregateType(call.Inputs[0]), valueAsInt(call.Inputs[1]))
		return offset, true
	case "aggregatePart":
		return valueAsInt(call.Inputs[1]), true
	case "dataIndex":
		// With a length input, an index that is out of range must still trap.
		index := call.Inputs[len(call.Inputs)-1]
		if !cps.IsLiteralNode(index) ||
			(len(call.Inputs) == 3 && !isIndexInRange(index, call.Inputs[1])) {
			return 0, false
		}
		return valueAsInt(index) * elementSizeAt(call.Outputs[0]), true
	}
	return 0, false
}

// Whether 'index' and 'length' are both literals and 'index' is a valid
// index for that length.
func isIndexInRange(index cps.NodeT, length cps.NodeT) bool {
	return cps.IsLiteralNode(index) && cps.IsLiteralNode(length) &&
		0 <= valueAsInt(index) && valueAsInt(index) < valueAsInt(length)
}

// The literal for what 'call', a pointerRef, reads at 'offset' in
// 'value', or nil if it isn't an integer or a boolean.  An unchecked
// index can be out of range, in which case there is nothing there.
func constantAt(call *cps.CallNodeT, value []byte, offset int) *cps.LiteralNodeT {
	if len(call.Outputs) != 1 {
		return nil
	}
	typ, isAtomic := call.Outputs[0].Type.(*atomicTypeT)
	if !isAtomic || offset < 0 || len(value) < offset+typ.sizeBytes() {
		return nil
	}
	bytes := make([]byte, 8)
	copy(bytes, value[offset:offset+typ.sizeBytes()])
	bits := binary.LittleEndian.Uint64(bytes)
	if typ == theBoolType {
		return cps.MakeLiteral(constant.MakeBool(bits != 0), typ)
	}
	if isSignedType(typ) {
		unused := 64 - 8*typ.sizeBytes()
		return cps.MakeLiteral(constant.MakeInt64(int64(bits<<unused)>>unused), typ)
	}
	return cps.MakeLiteral(constant.MakeUint64(bits), typ)
}
