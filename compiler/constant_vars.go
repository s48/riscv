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
)

// Finds the constant package variables, putting their values in
// constantVars, and which of the parameters of the package's procedures
// point to data that is only read.
func (module *moduleT) findConstantVars() {
	addresses := []*cps.VariableT{}
	for _, packageVar := range module.packageVars {
		if !token.IsExported(packageVar.Var.Name) {
			addresses = append(addresses, variableAddresses(packageVar.Var)...)
		}
	}
	readOnly := cps.FindReadOnly(module.procs, addresses)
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
// constant package variables with literals, and simplifies the procedures
// that this changes.
func (module *moduleT) foldConstantReads() {
	for _, packageVar := range module.packageVars {
		value, isConstant := module.constantVars[packageVar.Var]
		if isConstant {
			for _, address := range variableAddresses(packageVar.Var) {
				visitKnownReads(address, 0, func(read *cps.CallNodeT, offset int) {
					typ := readType(read)
					if typ == nil {
						return
					}
					literal := constantAt(typ, value, offset)
					if literal != nil {
						replaceRead(read, literal)
					}
				})
			}
		}
	}
	module.simplifyChanged()
}

// Calls 'visit' on each pointerRef that reads at a known place in the data
// that 'pointer', which points to 'offset' in it, points to, either through
// 'pointer' or through a pointer made from it, with the place's offset in
// the data.  'visit' may replace the read.
func visitKnownReads(
	pointer *cps.VariableT,
	offset int,
	visit func(read *cps.CallNodeT, offset int),
) {
	for _, ref := range slices.Clone(pointer.Refs) {
		call := ref.Parent()
		if call.Primop.Name() == "pointerRef" {
			visit(call, offset)
			continue
		}
		pointerOffset, isKnown := literalPointerOffset(call)
		if isKnown {
			visitKnownReads(call.Outputs[0], offset+pointerOffset, visit)
		}
	}
}

// The type of what 'read', a pointerRef, reads, or nil if it isn't an
// integer or a boolean.
func readType(read *cps.CallNodeT) *atomicTypeT {
	if len(read.Outputs) != 1 {
		return nil
	}
	typ, _ := read.Outputs[0].Type.(*atomicTypeT)
	return typ
}

// Replaces 'read', a pointerRef, with 'literal'.
func replaceRead(read *cps.CallNodeT, literal *cps.LiteralNodeT) {
	cps.ReplaceInput(read.Inputs[0], literal)
	letInput(read, 0)
}

// If 'call' makes a pointer a fixed distance from the one that is its
// first input, returns the distance and true.
func literalPointerOffset(call *cps.CallNodeT) (int, bool) {
	switch call.Primop.Name() {
	case "aggregateToPointer", "pointerToAggregate":
		return 0, true
	case "fieldPointer":
		offset, _ := fieldOffset(nodeAggregateType(call.Inputs[0]),
			valueAsInt(call.Inputs[1]))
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

// The literal for the value of type 'typ' at 'offset' in 'value', or nil if
// that isn't all in 'value', as an unchecked index can be out of range.
func constantAt(typ *atomicTypeT, value []byte, offset int) *cps.LiteralNodeT {
	if offset < 0 || len(value) < offset+typ.sizeBytes() {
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
