// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/types"
	"slices"

	"github.com/s48/transform/cps"
)

// Primops for slices and strings.  A slice is three values, its parts:
// the address of its first element, its length, and its capacity (see
// valueParts and nativeSliceT).  A primop that takes a slice takes its
// parts, as an input for each, and one that makes a slice has an output
// for each.  The primops' simplifiers keep only the parts that they use:
// len and cap become a 'let' of the length or the capacity, and
// sliceIndex becomes dataIndex of the data pointer and the length.
//
// A string's value is a pointer to its record, of a pointer to its
// bytes and its length (see nativeStringT), so len, sliceIndex,
// slicePointer, and sliceData of a string read its record.  An empty
// string may be a null pointer, so the code that reads a record treats
// a null one as all zeros (see loadRecordField).

func init() {
	addPrimop(&lenPrimopT{})
	addPrimop(&capPrimopT{})
	addPrimop(&sliceDataPrimopT{})
	addPrimop(&sliceIndexPrimopT{})
	addPrimop(&dataIndexPrimopT{})
	addPrimop(&slicePrimopT{})
	addPrimop(&checkSliceBoundsPrimopT{})
	addPrimop(&slicePointerPrimopT{})
	addPrimop(&makePrimopT{})
	addPrimop(&newArrayPrimopT{})
	addPrimop(&stringConversionPrimopT{"bytesToString"})
	addPrimop(&stringConversionPrimopT{"stringToBytes"})
	addPrimop(&copyByteCountPrimopT{})
	addPrimop(&copyPrimopT{})
	addPrimop(&minMaxIntPrimopT{"minInt"})
	addPrimop(&minMaxIntPrimopT{"maxInt"})
	addPrimop(&minMaxPrimopT{"min"})
	addPrimop(&minMaxPrimopT{"max"})
	addPrimop(&moveByteCountPrimopT{})
	addPrimop(&appendPrimopT{})
	addPrimop(&appendRoutinePrimopT{"appendElements"})
	addPrimop(&appendRoutinePrimopT{"appendSpread"})
	addPrimop(&sliceToArrayPrimopT{})
	addPrimop(&errorMessagePrimopT{})
	addPrimop(&concatStringsPrimopT{})
}

// Panics unless 'node' is a string.
func checkString(node cps.NodeT) {
	_, isString := nodeType(node).(*nativeStringT)
	if !isString {
		panicf("%v is not a string", node)
	}
}

// The Go type of a node, before types are converted, as when ToCps is
// called.
func goNodeType(node cps.NodeT) types.Type {
	switch node := node.(type) {
	case *cps.ReferenceNodeT:
		return node.Variable.Type
	case *cps.LiteralNodeT:
		return node.Type
	}
	panicf("node %v has no type", node)
	return nil
}

// Trap with an ebreak.
func (insts *riscvInstsT) trap() {
	insts.iFormat(1, r0, 0, r0, 0x73)
}

// Loads the field at 'offset' of the record of 'record', a string, into
// 'out', which may be the same register.  An empty string may be a null
// pointer, whose fields are all zero.
func (insts *riscvInstsT) loadRecordField(record any, offset int, out any) {
	if regNumber(record) != regNumber(out) {
		insts.addImm(record, out, 0) // zero if the pointer is null
	}
	insts.branch(0, record, r0, 8) // beq: skip the load if the pointer is null
	insts.load(record, offset, out)
}

//----------------------------------------------------------------
// len(s) and cap(s).  Those of arrays are constants, which the front
// end uses instead, as it does for constant strings.  Those of a slice,
// given as its three parts, are its length and capacity, and len of a
// string reads its record.

type lenPrimopT struct{ cps.LenPrimopT }

// len of a slice's parts is its length.
func (primop *lenPrimopT) Simplify(call *cps.CallNodeT) {
	if len(call.Inputs) == 3 {
		letInput(call, 1)
		return
	}
	cps.DefaultSimplify(call)
}
func (primop *lenPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }
func (primop *lenPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *lenPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	checkString(call.Inputs[0])
	insts.loadRecordField(call.Inputs[0], sliceLength, call.Outputs[0])
}

// cap of a slice's parts is its capacity, so there is never any code to
// generate.
type capPrimopT struct{}

func (primop *capPrimopT) Name() string                              { return "cap" }
func (primop *capPrimopT) SideEffects() bool                         { return false }
func (primop *capPrimopT) Simplify(call *cps.CallNodeT)              { letInput(call, 2) }
func (primop *capPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }
func (primop *capPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *capPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	panicf("cap was not simplified: %s", cps.CallString(call))
}

// sliceData(s) is the data pointer of the string 's', which is null for
// an empty string that is a null pointer.
type sliceDataPrimopT struct{}

func (primop *sliceDataPrimopT) Name() string                              { return "sliceData" }
func (primop *sliceDataPrimopT) SideEffects() bool                         { return false }
func (primop *sliceDataPrimopT) Simplify(call *cps.CallNodeT)              { cps.DefaultSimplify(call) }
func (primop *sliceDataPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

// The output points into the string's bytes (see
// backend.RefersToInputDataT).
func (primop *sliceDataPrimopT) RefersToInputData(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *sliceDataPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *sliceDataPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	checkString(call.Inputs[0])
	insts.loadRecordField(call.Inputs[0], sliceData, call.Outputs[0])
}

// Replaces 'call', which has one output, with a 'let' of its input 'i',
// erasing the others.
func letInput(call *cps.CallNodeT, i int) {
	for j, input := range call.Inputs {
		if j != i {
			cps.Erase(cps.DetachInput(input))
		}
	}
	cps.RemoveNullInputs(call, 1)
	call.Primop = cps.LookupPrimop("let")
	cps.MarkChanged(call)
}

// Removes input 'i' of 'call', erasing it.
func dropInput(call *cps.CallNodeT, i int) {
	cps.Erase(cps.DetachInput(call.Inputs[i]))
	cps.RemoveNullInputs(call, len(call.Inputs)-1)
}

//----------------------------------------------------------------
// sliceIndex(x, index) returns the address of x[index], trapping if the
// index is not less than the length.  'x' is either a slice's three
// parts, which the simplifier changes to dataIndex of the data pointer
// and the length, or a string, whose record is read.  The address is
// into a string's bytes, not its record, so the string is not kept, and
// the bytes are only read.

type sliceIndexPrimopT struct{ cps.SliceIndexPrimopT }

func (primop *sliceIndexPrimopT) Simplify(call *cps.CallNodeT) {
	if len(call.Inputs) == 4 {
		dropInput(call, 2)
		call.Primop = cps.LookupPrimop("dataIndex")
		cps.MarkChanged(call)
		return
	}
	cps.DefaultSimplify(call)
}
func (primop *sliceIndexPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

// The output points into the string's bytes (see
// backend.RefersToInputDataT).
func (primop *sliceIndexPrimopT) RefersToInputData(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *sliceIndexPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intEarlyOut)
}
func (primop *sliceIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	str := call.Inputs[0]
	index := call.Inputs[1]
	out := call.Outputs[0]
	checkString(str)
	insts.loadRecordField(str, sliceLength, rTemp)
	insts.branch(6, index, rTemp, 8) // bltu: skip the ebreak if index < length
	insts.trap()
	insts.load(str, sliceData, out) // not null, as the length is not zero
	insts.addScaledIndex(out, index, 1, out)
}

// dataIndex(data, length, index) is sliceIndex of a slice, given its data
// pointer and length: the address of element 'index' of 'data', trapping
// if the index is not less than the length.
type dataIndexPrimopT struct{}

func (primop *dataIndexPrimopT) Name() string                              { return "dataIndex" }
func (primop *dataIndexPrimopT) SideEffects() bool                         { return false }
func (primop *dataIndexPrimopT) Simplify(call *cps.CallNodeT)              { cps.DefaultSimplify(call) }
func (primop *dataIndexPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

// The output points into the object that the data pointer points into.
func (primop *dataIndexPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *dataIndexPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn, intIn), uses(intOut)
}
func (primop *dataIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	data, length, index := call.Inputs[0], call.Inputs[1], call.Inputs[2]
	out := call.Outputs[0]
	insts.branch(6, index, length, 8) // bltu: skip the ebreak if index < length
	insts.trap()
	insts.addScaledIndex(data, index, elementSizeAt(out), out)
}

// The size of the element whose address is 'pointer'.  An aggregate
// element's value is its address, so the pointer's type may be the
// element's type (see PointerLhsT).
func elementSizeAt(pointer *cps.VariableT) int {
	typ := pointer.Type.(nativeTypeT)
	pointerType, isPointer := typ.(*nativePointerT)
	if isPointer {
		return pointerType.contents.sizeBytes()
	}
	return typ.sizeBytes()
}

//----------------------------------------------------------------
// slice(x, low, high, max) is x[low:high:max], where x is an array, a
// slice, given as its three parts, or a string.  The front end fills in
// any bounds that are missing, and a string's 'max' is its length.  It
// is a macro primop: ToCps checks the bounds with checkSliceBounds and
// finds the new data pointer with slicePointer.  A slice result's parts
// are that pointer, high - low, and max - low, and a string result is a
// new record (see buildString).

type slicePrimopT struct{}

func (primop *slicePrimopT) Name() string                 { return "slice" }
func (primop *slicePrimopT) SideEffects() bool            { return false }
func (primop *slicePrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *slicePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *slicePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *slicePrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	x := args[0]
	n := len(args) - 3
	low, high, max := args[n], args[n+1], args[n+2]
	intType := types.Typ[types.Int]
	var capacity cps.NodeT
	switch xType := goNodeType(x).Underlying().(type) {
	case *types.Array:
		capacity = cps.MakeLiteral(xType.Len(), intType)
	case *types.Pointer:
		// A slice's parts: its data pointer, length, and capacity.
		cps.Erase(args[1])
		capacity = args[2]
	case *types.Basic:
		if xType.Info()&types.IsString == 0 {
			panicf("slice of unsupported type %s", xType)
		}
		capacityVar := cps.MakeVariable("v", intType)
		calls.BuildVarCall("len", capacityVar, cps.CopyNodeTree(x))
		capacity = cps.MakeReferenceNode(capacityVar)
	default:
		panicf("slice of unsupported type %s", xType)
	}
	calls.BuildNoOutputCall("checkSliceBounds",
		cps.CopyNodeTree(low), cps.CopyNodeTree(high), cps.CopyNodeTree(max), capacity)
	if len(resultVars) == 1 {
		// A string has no capacity, so 'max' is not used.
		data := cps.MakeVariable("v", types.NewPointer(types.Typ[types.Byte]))
		calls.BuildVarCall("slicePointer", data, x, cps.CopyNodeTree(low))
		length := cps.MakeVariable("v", intType)
		calls.BuildVarCall("-", length, high, low)
		cps.Erase(max)
		buildString(resultVars[0], cps.MakeReferenceNode(data), cps.MakeReferenceNode(length), calls)
		return
	}
	calls.BuildVarCall("slicePointer", resultVars[0], x, cps.CopyNodeTree(low))
	calls.BuildVarCall("-", resultVars[1], high, cps.CopyNodeTree(low))
	calls.BuildVarCall("-", resultVars[2], max, low)
}

// Makes the string 'result' with the given data pointer and length.
func buildString(result *cps.VariableT, data, length cps.NodeT, calls *cps.CallsT) {
	buildAggregate(result, theStringType, [][]int{{0}, {1}}, []cps.NodeT{data, length}, calls)
}

// checkSliceBounds(low, high, max, capacity) traps unless
// low <= high <= max <= capacity.  The comparisons are unsigned, so
// negative values trap too.
type checkSliceBoundsPrimopT struct{}

func (primop *checkSliceBoundsPrimopT) Name() string                 { return "checkSliceBounds" }
func (primop *checkSliceBoundsPrimopT) SideEffects() bool            { return true }
func (primop *checkSliceBoundsPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *checkSliceBoundsPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn, intIn, intIn), nil
}
func (primop *checkSliceBoundsPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	for i := range 3 {
		// bgeu: skip the ebreak if the next bound is at least this one
		insts.branch(7, call.Inputs[i+1], call.Inputs[i], 8)
		insts.trap()
	}
}

// slicePointer(x, low) returns the address of x[low], where x is an
// array, a slice, given as its three parts, or a string, without
// checking 'low', which checkSliceBounds has done.  'low' may be the
// length.  For an array or a slice the address is into the array, but
// for a string it is into its bytes, not its record.  The simplifier
// keeps only a slice's data pointer, and makes slicePointer of a data
// pointer and zero the pointer itself.  The element size comes from the
// output, a pointer to an element.
type slicePointerPrimopT struct{}

func (primop *slicePointerPrimopT) Name() string      { return "slicePointer" }
func (primop *slicePointerPrimopT) SideEffects() bool { return false }
func (primop *slicePointerPrimopT) Simplify(call *cps.CallNodeT) {
	if len(call.Inputs) == 4 {
		dropInput(call, 2)
		dropInput(call, 1)
		cps.MarkChanged(call)
		return
	}
	low := call.Inputs[1]
	if nodeType(call.Inputs[0]).kind() == pointerType && cps.IsLiteralNode(low) && valueAsInt(low) == 0 {
		letInput(call, 0)
		return
	}
	cps.DefaultSimplify(call)
}

// Whether x is the address of the elements, an array or a slice's data
// pointer, rather than a string's record.
func isElementAddress(x cps.NodeT) bool {
	kind := nodeType(x).kind()
	return kind == arrayType || kind == pointerType
}

func (primop *slicePointerPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0 && isElementAddress(call.Inputs[0])
}
func (primop *slicePointerPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

// For a string the output points into its bytes (see
// backend.RefersToInputDataT).
func (primop *slicePointerPrimopT) RefersToInputData(call *cps.CallNodeT, i int) bool {
	return i == 0 && !isElementAddress(call.Inputs[0])
}
func (primop *slicePointerPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isElementAddress(call.Inputs[0]) {
		return uses(intIn, intIn), uses(intOut)
	}
	return uses(intIn, intIn), uses(intEarlyOut)
}
func (primop *slicePointerPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	x := call.Inputs[0]
	low := call.Inputs[1]
	out := call.Outputs[0]
	switch typ := nodeType(x).(type) {
	case *nativeArrayT:
		insts.addScaledIndex(x, low, typ.contents.sizeBytes(), out)
	case *nativePointerT:
		insts.addScaledIndex(x, low, elementSizeAt(out), out)
	case *nativeStringT:
		insts.loadRecordField(x, sliceData, out)
		insts.addScaledIndex(out, low, 1, out)
	default:
		panicf("slicePointer of %s", typ)
	}
}

//----------------------------------------------------------------
// make(T, length[, capacity]), for a slice type T.  The capacity
// defaults to the length.  It is a macro primop: ToCps checks that
// 0 <= length <= capacity and allocates the data with newArray.  The
// result's parts are the data, the length, and the capacity.

type makePrimopT struct{}

func (primop *makePrimopT) Name() string                 { return "make" }
func (primop *makePrimopT) SideEffects() bool            { return false }
func (primop *makePrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *makePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *makePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *makePrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	// args[0] is the type.
	if len(resultVars) != 3 {
		panicf("make of unsupported type %s", goNodeType(args[0]))
	}
	length := args[1]
	var capacity cps.NodeT
	if len(args) == 3 {
		capacity = args[2]
	} else {
		capacity = cps.CopyNodeTree(length)
	}
	calls.BuildNoOutputCall("checkSliceBounds",
		0, cps.CopyNodeTree(length), cps.CopyNodeTree(capacity), cps.CopyNodeTree(capacity))
	calls.BuildVarCall("newArray", resultVars[0], cps.CopyNodeTree(capacity))
	calls.BuildVarCall("let", resultVars[1], length)
	calls.BuildVarCall("let", resultVars[2], capacity)
}

// newArray(count) allocates 'count' elements of the type its output
// points to, with the allocateArray routine.  The heap is never reused,
// so they are zeros.  It traps if 'count' or the size is 2^20 or more,
// which also catches a negative count, and if the heap runs out.  The
// count is in a2, the size goes in a0, and the array is in a0.  The
// trap is a side effect, so it is kept when the array isn't used, as
// when only the length of a slice made by make is.
type newArrayPrimopT struct{}

func (primop *newArrayPrimopT) Name() string                 { return "newArray" }
func (primop *newArrayPrimopT) SideEffects() bool            { return true }
func (primop *newArrayPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *newArrayPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(2, cps.EarlyRegUse)), uses(argSpec(0, cps.LateRegUse))
}
func (primop *newArrayPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return allocateClobbers()
}
func (primop *newArrayPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	count := reg(12)
	size := rArg0
	element := call.Outputs[0].Type.(*nativePointerT).contents
	elementSize := element.sizeBytes()
	tooBig := func(value any) {
		insts.iFormat(20, value, 5, rTemp, 0x13) // srli
		insts.branch(0, rTemp, r0, 8)            // beq: skip the ebreak if it is zero
		insts.trap()
	}
	tooBig(count)
	insts.loadImmediate(elementSize, rTemp)
	insts.rFormat(0x01, rTemp, count, 0, size, 0x33) // mul
	tooBig(size)
	insts.addImm(size, size, 7)
	insts.iFormat(-8, size, 7, size, 0x13) // andi: round up to a multiple of 8
	insts.loadDescriptorAddress(madeArrayDescriptor(element), reg(11))
	insts.callRoutine("allocateArray")
	insts.generator.usesHeap = true
}

//----------------------------------------------------------------
// bytesToString(b) is string(b), for a []byte 'b', given as its parts,
// and stringToBytes(s) is []byte(s).  Both copy the bytes into a new
// array, as strings are never changed and slices can be.  These are
// macro primops: ToCps allocates the array with newArray and copies the
// bytes with copyByteCount.  string(b) is a new record (see
// buildString), and []byte(s)'s parts are the array and the length,
// twice.

type stringConversionPrimopT struct{ name string }

func (primop *stringConversionPrimopT) Name() string                 { return primop.name }
func (primop *stringConversionPrimopT) SideEffects() bool            { return false }
func (primop *stringConversionPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *stringConversionPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *stringConversionPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *stringConversionPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	intType := types.Typ[types.Int]
	pointerType := types.NewPointer(types.Typ[types.Byte])
	if primop.name == "bytesToString" {
		source, length := args[0], args[1]
		cps.Erase(args[2])
		data := cps.MakeVariable("v", pointerType)
		calls.BuildVarCall("newArray", data, cps.CopyNodeTree(length))
		calls.BuildNoOutputCall("copyByteCount", cps.MakeReferenceNode(data), source, cps.CopyNodeTree(length))
		buildString(resultVars[0], cps.MakeReferenceNode(data), length, calls)
		return
	}
	value := args[0]
	length := cps.MakeVariable("v", intType)
	calls.BuildVarCall("len", length, value)
	calls.BuildVarCall("newArray", resultVars[0], cps.MakeReferenceNode(length))
	source := cps.MakeVariable("v", pointerType)
	calls.BuildVarCall("slicePointer", source, cps.CopyNodeTree(value), cps.MakeLiteral(int64(0), intType))
	calls.BuildNoOutputCall("copyByteCount",
		cps.MakeReferenceNode(resultVars[0]), cps.MakeReferenceNode(source), cps.MakeReferenceNode(length))
	calls.BuildVarCall("let", resultVars[1], cps.MakeReferenceNode(length))
	calls.BuildVarCall("let", resultVars[2], cps.MakeReferenceNode(length))
}

// copyByteCount(dest, source, count) copies 'count' bytes from 'source'
// to 'dest' with the copyBytes library routine, if 'count' is not zero.
type copyByteCountPrimopT struct{}

func (primop *copyByteCountPrimopT) Name() string                 { return "copyByteCount" }
func (primop *copyByteCountPrimopT) SideEffects() bool            { return true }
func (primop *copyByteCountPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *copyByteCountPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *copyByteCountPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse), argSpec(2, cps.EarlyRegUse)), nil
}
func (primop *copyByteCountPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return copyRoutineClobbers()
}
func (primop *copyByteCountPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.branch(0, reg(12), r0, 4+routineCallSize*4) // beq: skip the call if the count is zero
	insts.callRoutine("copyBytes")
}

//----------------------------------------------------------------
// copy(dest, source) copies min(len(dest), len(source)) elements from
// the slice or string 'source' to the slice 'dest', and returns that
// count.  The two may overlap.  Slices are given as their parts.  It is
// a macro primop: ToCps finds the count with minInt and copies the
// bytes with moveByteCount.  The CPS code, with 'size' the element size:
//
//	count := minInt(destLength, sourceLength)
//	byteCount := count * size          // left out if size is 1
//	moveByteCount(destData, sourceData, byteCount)
//
// A string source's data pointer and length are slicePointer(source, 0)
// and len(source).  'count' is the result.

type copyPrimopT struct{}

func (primop *copyPrimopT) Name() string                 { return "copy" }
func (primop *copyPrimopT) SideEffects() bool            { return true }
func (primop *copyPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *copyPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *copyPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *copyPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	destData, destLength := args[0], args[1]
	dataType, isPointer := goNodeType(destData).Underlying().(*types.Pointer)
	if !isPointer {
		panicf("copy to unsupported type %s", goNodeType(destData))
	}
	cps.Erase(args[2])
	intType := types.Typ[types.Int]
	var sourceData, sourceLength cps.NodeT
	if len(args) == 6 {
		sourceData, sourceLength = args[3], args[4]
		cps.Erase(args[5])
	} else {
		source := args[3]
		lengthVar := cps.MakeVariable("v", intType)
		calls.BuildVarCall("len", lengthVar, source)
		dataVar := cps.MakeVariable("v", dataType)
		calls.BuildVarCall("slicePointer", dataVar, cps.CopyNodeTree(source), cps.MakeLiteral(int64(0), intType))
		sourceData, sourceLength = cps.MakeReferenceNode(dataVar), cps.MakeReferenceNode(lengthVar)
	}
	count := cps.MakeVariable("v", intType)
	if 0 < len(resultVars) {
		count = resultVars[0]
	}
	calls.BuildVarCall("minInt", count, destLength, sourceLength)
	var byteCount cps.NodeT = cps.MakeReferenceNode(count)
	elementSize := convertType(dataType.Elem()).sizeBytes()
	if elementSize != 1 {
		product := cps.MakeVariable("v", intType)
		calls.BuildVarCall("*", product, byteCount, cps.MakeLiteral(int64(elementSize), intType))
		byteCount = cps.MakeReferenceNode(product)
	}
	calls.BuildNoOutputCall("moveByteCount", destData, sourceData, byteCount)
}

// min(x, ...) and max(x, ...), Go's builtins, for integers only.  Those
// whose arguments are all constants are folded by the type checker.
// They are macro primops: ToCps chains minInt or maxInt over the
// arguments, so that min(x, y, z) is minInt(minInt(x, y), z).
type minMaxPrimopT struct{ name string }

func (primop *minMaxPrimopT) Name() string                 { return primop.name }
func (primop *minMaxPrimopT) SideEffects() bool            { return false }
func (primop *minMaxPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *minMaxPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *minMaxPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *minMaxPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT) {

	result := resultVars[0]
	basic, isBasic := result.Type.Underlying().(*types.Basic)
	if !isBasic || basic.Info()&types.IsInteger == 0 {
		panicf("%s of %s is not supported, only of integers", primop.name, result.Type)
	}
	if len(args) == 1 {
		calls.BuildVarCall("let", result, args[0])
		return
	}
	// Each step's output is the next one's first input, and the last
	// step's is the result.
	value := args[0]
	for _, arg := range args[1 : len(args)-1] {
		output := cps.MakeVariable("v", result.Type)
		calls.BuildVarCall(primop.name+"Int", output, value, arg)
		value = cps.MakeReferenceNode(output)
	}
	calls.BuildVarCall(primop.name+"Int", result, value, args[len(args)-1])
}

// minInt(x, y) and maxInt(x, y) are the smaller and the larger of the
// integers x and y, which are compared as signed or unsigned values
// according to the output's type.
type minMaxIntPrimopT struct{ name string }

func (primop *minMaxIntPrimopT) Name() string                 { return primop.name }
func (primop *minMaxIntPrimopT) SideEffects() bool            { return false }
func (primop *minMaxIntPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *minMaxIntPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	// The output is written while the inputs are still needed.
	return uses(intIn, intIn), uses(intEarlyOut)
}
func (primop *minMaxIntPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	x, y, out := call.Inputs[0], call.Inputs[1], call.Outputs[0]
	lessThan := uint32(6) // bltu
	if isSignedType(out.Type.(nativeTypeT)) {
		lessThan = 4 // blt
	}
	insts.addImm(x, out, 0)
	if primop.name == "minInt" {
		insts.branch(lessThan, x, y, 8) // x is the smaller
	} else {
		insts.branch(lessThan, y, x, 8) // x is the larger
	}
	insts.addImm(y, out, 0)
}

// moveByteCount(dest, source, count) copies 'count' bytes from 'source'
// to 'dest', which may overlap, with the moveBytes library routine.
type moveByteCountPrimopT struct{}

func (primop *moveByteCountPrimopT) Name() string                 { return "moveByteCount" }
func (primop *moveByteCountPrimopT) SideEffects() bool            { return true }
func (primop *moveByteCountPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *moveByteCountPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *moveByteCountPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse), argSpec(2, cps.EarlyRegUse)), nil
}
func (primop *moveByteCountPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return copyRoutineClobbers()
}
func (primop *moveByteCountPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.callRoutine("moveBytes")
}

//----------------------------------------------------------------
// append(s, x...) and append(s, e1, e2, ...) return the slice 's' with
// the elements of the slice 'x', or a string if 's' is a []byte, or the
// elements e1, e2, ..., added.  Slices, and any elements that have
// several parts, are given as their parts.  It is a macro primop.  The
// library routines do the work on the slices' parts: appendSpread all of
// it for x..., and appendElements all but storing the new elements,
// which may be aggregates, for e1, ..., ek (see generateAppend).  With
// 'data', 'length', and 'capacity' the parts of 's', and 'size' the
// element size, the CPS code is either
//
//	result... := appendSpread(data, length, capacity, xData, xLength)
//
// where a string x's data pointer and length are sliceData(x) and len(x),
// or
//
//	result..., first := appendElements(data, length, capacity, k)
//	p0 := first
//	pi := aggregatePart(first, i*size) // for i > 0
//	pointerSet(pi, ei...)              // copyAggregate(pi, ei) for an aggregate
//
// The result's parts are the routine's first three outputs.

type appendPrimopT struct{}

func (primop *appendPrimopT) Name() string                 { return "append" }
func (primop *appendPrimopT) SideEffects() bool            { return true }
func (primop *appendPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *appendPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *appendPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *appendPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	data, length, capacity := args[0], args[1], args[2]
	dataType, isPointer := goNodeType(data).Underlying().(*types.Pointer)
	if !isPointer || len(resultVars) != 3 {
		panicf("append to unsupported type %s", goNodeType(data))
	}
	elemType := dataType.Elem()
	intType := types.Typ[types.Int]
	rest := args[3:]
	// append(s, x...) is the only form whose arguments after 's' are a
	// slice of the same type, whose data pointer has the same type, or a
	// string added to a []byte.
	if len(rest) == 3 && types.Identical(goNodeType(rest[0]), dataType) {
		cps.Erase(rest[2])
		calls.AddPrimopVarsCall("appendSpread", resultVars, data, length, capacity, rest[0], rest[1])
		return
	}
	if len(rest) == 1 && isStringNodeType(goNodeType(rest[0])) && isByteType(elemType) {
		x := rest[0]
		xData := cps.MakeVariable("v", dataType)
		calls.BuildVarCall("sliceData", xData, x)
		xLength := cps.MakeVariable("v", intType)
		calls.BuildVarCall("len", xLength, cps.CopyNodeTree(x))
		calls.AddPrimopVarsCall("appendSpread", resultVars,
			data, length, capacity, cps.MakeReferenceNode(xData), cps.MakeReferenceNode(xLength))
		return
	}
	// An aggregate element is stored in place, so its address is its
	// value.
	isAggregateElement := isAggregate(convertType(elemType))
	pointerType := types.Type(types.NewPointer(elemType))
	if isAggregateElement {
		pointerType = elemType
	}
	partCount := len(valueParts(elemType))
	elementCount := len(rest) / partCount
	first := cps.MakeVariable("v", pointerType)
	count := cps.MakeLiteral(int64(elementCount), intType)
	outputs := append(slices.Clone(resultVars), first)
	calls.AddPrimopVarsCall("appendElements", outputs, data, length, capacity, count)
	elementSize := convertType(elemType).sizeBytes()
	for i := range elementCount {
		element := rest[i*partCount : (i+1)*partCount]
		pointer := first
		if 0 < i {
			pointer = cps.MakeVariable("v", pointerType)
			calls.BuildVarCall("aggregatePart", pointer, cps.MakeReferenceNode(first), i*elementSize)
		}
		if isAggregateElement {
			calls.BuildNoOutputCall("copyAggregate", cps.MakeReferenceNode(pointer), element[0])
		} else {
			inputs := append([]cps.NodeT{cps.MakeReferenceNode(pointer)}, element...)
			calls.AddPrimopVarsCall("pointerSet", nil, inputs...)
		}
	}
}

func isStringNodeType(typ types.Type) bool {
	basic, isBasic := typ.Underlying().(*types.Basic)
	return isBasic && basic.Info()&types.IsString != 0
}

func isByteType(typ types.Type) bool {
	basic, isBasic := typ.Underlying().(*types.Basic)
	return isBasic && basic.Kind() == types.Byte
}

// appendElements(data, length, capacity, k) and appendSpread(data,
// length, capacity, xData, xLength) call the library routines of the
// same names (see generateAppend), with the slice's fields and, for
// appendSpread, x's data pointer and length.  Their outputs are the new
// slice's fields, followed, for appendElements, by the address of the
// first new element.  The element type is that of the first output, the
// data pointer.
type appendRoutinePrimopT struct{ name string }

func (primop *appendRoutinePrimopT) Name() string                 { return primop.name }
func (primop *appendRoutinePrimopT) SideEffects() bool            { return true }
func (primop *appendRoutinePrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *appendRoutinePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// The new slice's data pointer, and appendElements' pointer to its first
// new element, may point into the slice's data, if there is room in it
// (see backend.RefersToInputDataT).
func (primop *appendRoutinePrimopT) RefersToInputData(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *appendRoutinePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	inputs := regUsesT{}
	for i := range call.Inputs {
		inputs = append(inputs, argSpec(i, cps.EarlyRegUse))
	}
	outputs := regUsesT{}
	for i := range call.Outputs {
		outputs = append(outputs, argSpec(i, cps.LateRegUse))
	}
	return inputs, outputs
}
func (primop *appendRoutinePrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return appendClobbers()
}
func (primop *appendRoutinePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	dataType, isPointer := call.Outputs[0].Type.(*nativePointerT)
	if !isPointer {
		panicf("%s with a data pointer of type %s", primop.name, call.Outputs[0].Type)
	}
	element := dataType.contents
	insts.loadImmediate(element.sizeBytes(), reg(15))
	insts.loadDescriptorAddress(madeArrayDescriptor(element), reg(16))
	insts.callRoutine(primop.name)
	insts.generator.usesHeap = true
}

//----------------------------------------------------------------
// sliceToArray(data, length, capacity) is [N]T(s), given the slice's
// parts: a new array with the first N elements of the slice, trapping if
// it has fewer than N.  The simplifier drops the capacity, which isn't
// needed.  The sliceToArray library routine does it all, given the data
// pointer, the length, N, the array's size, and its descriptor.

type sliceToArrayPrimopT struct{}

func (primop *sliceToArrayPrimopT) Name() string      { return "sliceToArray" }
func (primop *sliceToArrayPrimopT) SideEffects() bool { return true }
func (primop *sliceToArrayPrimopT) Simplify(call *cps.CallNodeT) {
	if len(call.Inputs) == 3 {
		dropInput(call, 2)
		return
	}
	cps.DefaultSimplify(call)
}
func (primop *sliceToArrayPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *sliceToArrayPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), uses(argSpec(0, cps.LateRegUse))
}
func (primop *sliceToArrayPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return sliceToArrayClobbers()
}
func (primop *sliceToArrayPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	array, isArray := call.Outputs[0].Type.(*nativeArrayT)
	if !isArray {
		panicf("sliceToArray to %s", call.Outputs[0].Type)
	}
	insts.loadImmediate(array.length, reg(12))
	insts.loadImmediate(array.sizeBytes(), reg(13))
	insts.loadDescriptorAddress(objectDescriptor(array), reg(14))
	insts.callRoutine("sliceToArray")
	insts.generator.usesHeap = true
}

//----------------------------------------------------------------
// errorMessage(err) is err.Error(), for Go's built-in error type.  An
// error points to a record whose first field is the message (see
// errorType), a string, which is a pointer to the string's record.

type errorMessagePrimopT struct{}

func (primop *errorMessagePrimopT) Name() string                 { return "errorMessage" }
func (primop *errorMessagePrimopT) SideEffects() bool            { return false }
func (primop *errorMessagePrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *errorMessagePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *errorMessagePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.load(call.Inputs[0], 0, call.Outputs[0])
}

//----------------------------------------------------------------
// concatStrings(x, y) is x + y for strings, which the front end makes
// from + and += on strings.  The concatStrings library routine does it
// all, given the descriptors of the bytes and of the string record.

type concatStringsPrimopT struct{}

func (primop *concatStringsPrimopT) Name() string                 { return "concatStrings" }
func (primop *concatStringsPrimopT) SideEffects() bool            { return false }
func (primop *concatStringsPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *concatStringsPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *concatStringsPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), uses(argSpec(0, cps.LateRegUse))
}
func (primop *concatStringsPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return appendClobbers()
}
func (primop *concatStringsPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.loadDescriptorAddress(madeArrayDescriptor(theUint8Type), reg(12))
	insts.loadDescriptorAddress(objectDescriptor(theStringType), reg(13))
	insts.callRoutine("concatStrings")
	insts.generator.usesHeap = true
}
