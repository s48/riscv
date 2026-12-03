// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/types"
	"slices"

	"github.com/s48/transform/cps"
)

// Primops for slices and strings.  A slice's value is a pointer to its
// record, of a pointer to its data, its length, and its capacity, which
// is never changed once made (see nativeSliceT).  A string's is a
// pointer to a record with the same first two fields (see
// nativeStringT), so many of these primops work for both.  A nil slice
// and an empty string may be null pointers, so the code that reads a
// record treats a null one as all zeros (see loadRecordField).
//
// Slicing, make, append, the conversions to []byte, and slice literals
// make their slices with makeSlice, from the slices' fields.  sliceData,
// len, cap, sliceIndex, and slicePointer of such a slice use the fields
// themselves, and its record is made only if the slice is used in some
// other way (see makeSlicePrimopT).
//
// A pointer into a slice's data is not a pointer into the slice's
// record.  Assigning to the slice replaces the record, and the pointer
// stays valid, but it is into the data that the slice had when the
// pointer was made.

func init() {
	addPrimop(&lenPrimopT{})
	addPrimop(&capPrimopT{})
	addPrimop(&sliceDataPrimopT{})
	addPrimop(&sliceIndexPrimopT{})
	addPrimop(&dataIndexPrimopT{})
	addPrimop(&makeSlicePrimopT{})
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

// The size of the elements of the slice or string 'node'.
func nodeElementSize(node cps.NodeT) int {
	switch typ := nodeType(node).(type) {
	case *nativeSliceT:
		return typ.contents.sizeBytes()
	case *nativeStringT:
		return 1
	}
	panicf("%v is not a slice or a string", node)
	return 0
}

func nodeSliceType(node cps.NodeT) *nativeSliceT {
	slice, isSlice := nodeType(node).(*nativeSliceT)
	if !isSlice {
		panicf("%v is not a slice", node)
	}
	return slice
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

// Loads the field at 'offset' of the record of 'record', a slice or a
// string, into 'out', which may be the same register.  A nil slice or
// an empty string may be a null pointer, whose fields are all zero.
func (insts *riscvInstsT) loadRecordField(record any, offset int, out any) {
	if regNumber(record) != regNumber(out) {
		insts.addImm(record, out, 0) // zero if the pointer is null
	}
	insts.branch(0, record, r0, 8) // beq: skip the load if the pointer is null
	insts.load(record, offset, out)
}

//----------------------------------------------------------------
// len(s) and cap(s).  Those of arrays are constants, which the front
// end uses instead, as it does for constant strings.  len also works
// for strings.

type lenPrimopT struct{ cps.LenPrimopT }

func (primop *lenPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }
func (primop *lenPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *lenPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	nodeElementSize(call.Inputs[0])
	insts.loadRecordField(call.Inputs[0], sliceLength, call.Outputs[0])
}

type capPrimopT struct{}

func (primop *capPrimopT) Name() string                              { return "cap" }
func (primop *capPrimopT) SideEffects() bool                         { return false }
func (primop *capPrimopT) Simplify(call *cps.CallNodeT)              { cps.DefaultSimplify(call) }
func (primop *capPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }
func (primop *capPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *capPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	nodeSliceType(call.Inputs[0])
	insts.loadRecordField(call.Inputs[0], sliceCapacity, call.Outputs[0])
}

// sliceData(s) is the data pointer of the slice or string 's', which is
// null for a nil slice.
type sliceDataPrimopT struct{}

func (primop *sliceDataPrimopT) Name() string                              { return "sliceData" }
func (primop *sliceDataPrimopT) SideEffects() bool                         { return false }
func (primop *sliceDataPrimopT) Simplify(call *cps.CallNodeT)              { cps.DefaultSimplify(call) }
func (primop *sliceDataPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

// The output points into the slice's data (see backend.RefersToInputDataT).
func (primop *sliceDataPrimopT) RefersToInputData(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *sliceDataPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *sliceDataPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	nodeElementSize(call.Inputs[0])
	insts.loadRecordField(call.Inputs[0], sliceData, call.Outputs[0])
}

//----------------------------------------------------------------
// sliceIndex(s, index) returns the address of s[index], trapping if
// the index is not less than the length, as it never is for a nil
// slice.  The address is into the slice's data, not into its record, so
// the slice is not kept.  's' may be a string, whose bytes are only
// read.

type sliceIndexPrimopT struct{ cps.SliceIndexPrimopT }

func (primop *sliceIndexPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

// The output points into the slice's data (see backend.RefersToInputDataT).
func (primop *sliceIndexPrimopT) RefersToInputData(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *sliceIndexPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intEarlyOut)
}
func (primop *sliceIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	slice := call.Inputs[0]
	index := call.Inputs[1]
	out := call.Outputs[0]
	insts.loadRecordField(slice, sliceLength, rTemp)
	insts.branch(6, index, rTemp, 8) // bltu: skip the ebreak if index < length
	insts.trap()
	insts.load(slice, sliceData, out) // not nil, as the length is not zero
	insts.addScaledIndex(out, index, nodeElementSize(slice), out)
}

// dataIndex(data, length, index) is sliceIndex of a slice made by
// makeSlice, given the slice's data pointer and length: the address of
// element 'index' of 'data', trapping if the index is not less than the
// length.  The data pointer's type may be that of a pointer to an array
// (see makeLiteralPrimopT), so the element size comes from the output.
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
// makeSlice(data, length, capacity) is the slice with those fields.
// Slicing, make, append, the conversions to []byte, and slice literals
// make their slices with it (see buildSlice).  Its simplifier replaces the
// reads of the slice's fields with the fields themselves, so the record
// is needed only if the slice is used in some other way, such as being
// stored, passed, or returned.  Once the procedures are simplified,
// lowerMakeSlices replaces each makeSlice that is left with the calls
// that make the record.

type makeSlicePrimopT struct{}

func (primop *makeSlicePrimopT) Name() string      { return "makeSlice" }
func (primop *makeSlicePrimopT) SideEffects() bool { return false }

// The uses of the slice are simplified first, as a simplifier only looks
// at the code below it (see cps.PrimopT).  Then the reads of the slice's
// fields are replaced with the fields (see replaceSliceUse), and the
// call is removed if nothing else uses the slice.
func (primop *makeSlicePrimopT) Simplify(call *cps.CallNodeT) {
	cps.DefaultSimplify(call)
	slice := call.Outputs[0]
	field := func(i int) cps.NodeT { return cps.CopyNodeTree(call.Inputs[i]) }
	for _, ref := range slices.Clone(slice.Refs) {
		replaceSliceUse(ref, field)
	}
	if len(slice.Refs) == 0 {
		cps.RemoveCall(call)
	}
}
func (primop *makeSlicePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *makeSlicePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	panicf("makeSlice was not lowered: %s", cps.CallString(call))
}

// Replaces each makeSlice in 'procs', the package's procedures, and in
// the procedures nested in them, with the calls that make the slice's
// record: 'new', 'copyTemplate', and 'initialize' (see buildAggregate).
// This is done after simplification, which has removed those whose
// records are not needed, and before the escape analysis, which decides
// whether each record can be in the frame.
func lowerMakeSlices(procs []*cps.CallNodeT) {
	made := []*cps.CallNodeT{}
	var find func(call *cps.CallNodeT)
	find = func(call *cps.CallNodeT) {
		if call.Primop != nil && call.Primop.Name() == "makeSlice" {
			made = append(made, call)
		}
		for _, input := range call.Inputs {
			if cps.IsCallNode(input) {
				find(input.(*cps.CallNodeT))
			}
		}
		for _, next := range call.Next {
			find(next)
		}
	}
	for _, proc := range procs {
		find(proc)
	}
	for _, call := range made {
		lowerMakeSlice(call)
	}
}

// Replaces 'call', a makeSlice, with the calls that make its record,
// which have its source position.  They are marked as simplified if
// 'call' was, as cps.MarkChanged relies on no call above one that isn't
// simplified being marked as simplified.
func lowerMakeSlice(call *cps.CallNodeT) {
	result := call.Outputs[0]
	call.Outputs = nil
	fields := make([]cps.NodeT, len(call.Inputs))
	for i, input := range call.Inputs {
		fields[i] = cps.DetachInput(input)
	}
	calls := cps.MakeCalls()
	buildAggregate(result, result.Type.(nativeTypeT), [][]int{{0}, {1}, {2}}, fields, calls)
	simplified := call.IsSimplified()
	for record := calls.First; ; record = record.Next[0] {
		record.SetSource(call.Source())
		record.SetIsSimplified(simplified)
		for _, input := range record.Inputs {
			input.SetIsSimplified(simplified)
		}
		if record == calls.Last {
			break
		}
	}
	parent := call.Parent()
	index := call.Index()
	next := cps.DetachNext(call.Next[0])
	cps.DetachNext(call)
	cps.AttachNext(parent, calls.First, index)
	cps.AttachNext(calls.Last, next)
	cps.Erase(call)
}

//----------------------------------------------------------------
// slice(x, low, high, max) is x[low:high:max], where x is an array, a
// slice, or a string.  The front end fills in any bounds that are
// missing, and a string's 'max' is its length.  It is a
// macro primop: ToCps checks the bounds with checkSliceBounds, finds the
// new data pointer with slicePointer, and makes the new slice with
// buildSlice.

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
	calls *cps.CallsT) {

	x, low, high, max := args[0], args[1], args[2], args[3]
	result := resultVars[0]
	intType := types.Typ[types.Int]
	var capacity cps.NodeT
	switch xType := goNodeType(x).Underlying().(type) {
	case *types.Array:
		capacity = cps.MakeLiteral(xType.Len(), intType)
	case *types.Slice:
		capacityVar := cps.MakeVariable("v", intType)
		calls.BuildVarCall("cap", capacityVar, cps.CopyNodeTree(x))
		capacity = cps.MakeReferenceNode(capacityVar)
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
	var elemType types.Type = types.Typ[types.Byte] // for a string
	resultSlice, isSlice := result.Type.Underlying().(*types.Slice)
	if isSlice {
		elemType = resultSlice.Elem()
	}
	data := cps.MakeVariable("v", types.NewPointer(elemType))
	calls.BuildVarCall("slicePointer", data, x, cps.CopyNodeTree(low))
	length := cps.MakeVariable("v", intType)
	if !isSlice {
		// A string has no capacity, so 'max' is not used.
		calls.BuildVarCall("-", length, high, low)
		cps.Erase(max)
		buildString(result, cps.MakeReferenceNode(data), cps.MakeReferenceNode(length), calls)
		return
	}
	calls.BuildVarCall("-", length, high, cps.CopyNodeTree(low))
	newCapacity := cps.MakeVariable("v", intType)
	calls.BuildVarCall("-", newCapacity, max, low)
	buildSlice(result,
		cps.MakeReferenceNode(data),
		cps.MakeReferenceNode(length),
		cps.MakeReferenceNode(newCapacity),
		calls)
}

// Makes the slice 'result' with the given fields, with makeSlice.
func buildSlice(result *cps.VariableT, data, length, capacity cps.NodeT, calls *cps.CallsT) {
	calls.BuildVarCall("makeSlice", result, data, length, capacity)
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
// array, a slice, or a string, without checking 'low', which
// checkSliceBounds has done.  'low' may be the length.  For an array
// the address is into the array, but for a slice or a string it is into
// its data, not its record.  For a slice made by makeSlice, x becomes
// the slice's data pointer (see makeSlicePrimopT), whose type may be
// that of a pointer to an array (see makeLiteralPrimopT), so the element
// size comes from the output.
type slicePointerPrimopT struct{}

func (primop *slicePointerPrimopT) Name() string                 { return "slicePointer" }
func (primop *slicePointerPrimopT) SideEffects() bool            { return false }
func (primop *slicePointerPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }

// Whether x is the address of the elements, rather than a slice's or a
// string's record.
func isElementAddress(x cps.NodeT) bool {
	kind := nodeType(x).kind()
	return kind == arrayType || kind == pointerType
}

func (primop *slicePointerPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0 && isElementAddress(call.Inputs[0])
}
func (primop *slicePointerPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

// For a slice or a string the output points into its data (see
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
	case *nativeSliceT:
		insts.loadRecordField(x, sliceData, out)
		insts.addScaledIndex(out, low, typ.contents.sizeBytes(), out)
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
// 0 <= length <= capacity, allocates the data with newArray, and makes
// the slice with buildSlice.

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
	calls *cps.CallsT) {

	result := resultVars[0]
	sliceType, isSlice := result.Type.Underlying().(*types.Slice)
	if !isSlice {
		panicf("make of unsupported type %s", result.Type)
	}
	// args[0] is the type.
	length := args[1]
	var capacity cps.NodeT
	if len(args) == 3 {
		capacity = args[2]
	} else {
		capacity = cps.CopyNodeTree(length)
	}
	calls.BuildNoOutputCall("checkSliceBounds",
		0, cps.CopyNodeTree(length), cps.CopyNodeTree(capacity), cps.CopyNodeTree(capacity))
	data := cps.MakeVariable("v", types.NewPointer(sliceType.Elem()))
	calls.BuildVarCall("newArray", data, cps.CopyNodeTree(capacity))
	buildSlice(result, cps.MakeReferenceNode(data), length, capacity, calls)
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
// bytesToString(b) is string(b), for a []byte 'b', and stringToBytes(s)
// is []byte(s).  Both copy the bytes into a new array, as strings are
// never changed and slices can be.  These are macro primops: ToCps
// allocates the array with newArray, copies the bytes with
// copyByteCount, and makes the result with buildString or buildSlice.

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
	calls *cps.CallsT) {

	value := args[0]
	result := resultVars[0]
	intType := types.Typ[types.Int]
	pointerType := types.NewPointer(types.Typ[types.Byte])
	length := cps.MakeVariable("v", intType)
	calls.BuildVarCall("len", length, value)
	data := cps.MakeVariable("v", pointerType)
	calls.BuildVarCall("newArray", data, cps.MakeReferenceNode(length))
	source := cps.MakeVariable("v", pointerType)
	calls.BuildVarCall("slicePointer", source, cps.CopyNodeTree(value), cps.MakeLiteral(int64(0), intType))
	calls.BuildNoOutputCall("copyByteCount",
		cps.MakeReferenceNode(data), cps.MakeReferenceNode(source), cps.MakeReferenceNode(length))
	if primop.name == "bytesToString" {
		buildString(result, cps.MakeReferenceNode(data), cps.MakeReferenceNode(length), calls)
	} else {
		buildSlice(result,
			cps.MakeReferenceNode(data),
			cps.MakeReferenceNode(length),
			cps.MakeReferenceNode(length),
			calls)
	}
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
// count.  The two may overlap.  It is a macro primop: ToCps finds the
// count with minInt and copies the bytes with moveByteCount.  The CPS
// code, with 'size' the element size:
//
//	destLength := len(dest)
//	sourceLength := len(source)
//	count := minInt(destLength, sourceLength)
//	byteCount := count * size          // left out if size is 1
//	destData := slicePointer(dest, 0)
//	sourceData := slicePointer(source, 0)
//	moveByteCount(destData, sourceData, byteCount)
//
// 'count' is the result.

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
	calls *cps.CallsT) {

	dest, source := args[0], args[1]
	intType := types.Typ[types.Int]
	destSlice, isSlice := goNodeType(dest).Underlying().(*types.Slice)
	if !isSlice {
		panicf("copy to unsupported type %s", goNodeType(dest))
	}
	count := cps.MakeVariable("v", intType)
	if 0 < len(resultVars) {
		count = resultVars[0]
	}
	destLength := cps.MakeVariable("v", intType)
	calls.BuildVarCall("len", destLength, cps.CopyNodeTree(dest))
	sourceLength := cps.MakeVariable("v", intType)
	calls.BuildVarCall("len", sourceLength, cps.CopyNodeTree(source))
	calls.BuildVarCall("minInt", count, cps.MakeReferenceNode(destLength), cps.MakeReferenceNode(sourceLength))
	var byteCount cps.NodeT = cps.MakeReferenceNode(count)
	elementSize := convertType(destSlice.Elem()).sizeBytes()
	if elementSize != 1 {
		product := cps.MakeVariable("v", intType)
		calls.BuildVarCall("*", product, byteCount, cps.MakeLiteral(int64(elementSize), intType))
		byteCount = cps.MakeReferenceNode(product)
	}
	pointerType := types.NewPointer(destSlice.Elem())
	destData := cps.MakeVariable("v", pointerType)
	calls.BuildVarCall("slicePointer", destData, dest, cps.MakeLiteral(int64(0), intType))
	sourceData := cps.MakeVariable("v", pointerType)
	calls.BuildVarCall("slicePointer", sourceData, source, cps.MakeLiteral(int64(0), intType))
	calls.BuildNoOutputCall("moveByteCount",
		cps.MakeReferenceNode(destData), cps.MakeReferenceNode(sourceData), byteCount)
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
// elements e1, e2, ..., added.  It is a macro primop.  The library
// routines do the work on the slices' fields: appendSpread all of it for
// x..., and appendElements all but storing the new elements, which may
// be aggregates, for e1, ..., ek (see generateAppend).  The CPS code,
// with 'size' the element size, reads the fields of 's',
//
//	data := sliceData(s)
//	length := len(s)
//	capacity := cap(s)
//
// and is then either
//
//	xData := sliceData(x)
//	xLength := len(x)
//	newData, newLength, newCapacity := appendSpread(data, length, capacity, xData, xLength)
//	result := makeSlice(newData, newLength, newCapacity)
//
// or
//
//	newData, newLength, newCapacity, first := appendElements(data, length, capacity, k)
//	result := makeSlice(newData, newLength, newCapacity)
//	p0 := first
//	pi := aggregatePart(first, i*size) // for i > 0
//	pointerSet(pi, ei)                 // copyAggregate(pi, ei) for an aggregate
//
// If the fields of 's' or 'x' are known, the reads are replaced with
// them (see replaceSliceUse), and the result's record is made only if
// something needs it (see makeSlicePrimopT).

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
	calls *cps.CallsT) {

	slice := args[0]
	result := resultVars[0]
	sliceType, isSlice := goNodeType(slice).Underlying().(*types.Slice)
	if !isSlice {
		panicf("append to unsupported type %s", goNodeType(slice))
	}
	elemType := sliceType.Elem()
	intType := types.Typ[types.Int]
	dataType := types.NewPointer(elemType)
	data := cps.MakeVariable("v", dataType)
	calls.BuildVarCall("sliceData", data, slice)
	length := cps.MakeVariable("v", intType)
	calls.BuildVarCall("len", length, cps.CopyNodeTree(slice))
	capacity := cps.MakeVariable("v", intType)
	calls.BuildVarCall("cap", capacity, cps.CopyNodeTree(slice))
	inputs := []cps.NodeT{
		cps.MakeReferenceNode(data),
		cps.MakeReferenceNode(length),
		cps.MakeReferenceNode(capacity),
	}
	newFields := []*cps.VariableT{
		cps.MakeVariable("v", dataType),
		cps.MakeVariable("v", intType),
		cps.MakeVariable("v", intType),
	}
	makeResult := func() {
		buildSlice(result,
			cps.MakeReferenceNode(newFields[0]),
			cps.MakeReferenceNode(newFields[1]),
			cps.MakeReferenceNode(newFields[2]),
			calls)
	}
	// append(s, x...) is the only form with a single argument after 's'
	// that is a slice of the same type, or a string added to a []byte.
	if len(args) == 2 {
		x := args[1]
		xType := goNodeType(x)
		if types.Identical(xType.Underlying(), sliceType) ||
			(isStringNodeType(xType) && isByteType(elemType)) {
			xData := cps.MakeVariable("v", dataType)
			calls.BuildVarCall("sliceData", xData, x)
			xLength := cps.MakeVariable("v", intType)
			calls.BuildVarCall("len", xLength, cps.CopyNodeTree(x))
			inputs = append(inputs, cps.MakeReferenceNode(xData), cps.MakeReferenceNode(xLength))
			calls.AddPrimopVarsCall("appendSpread", newFields, inputs...)
			makeResult()
			return
		}
	}
	// An aggregate element is stored in place, so its address is its
	// value.
	isAggregateElement := isAggregate(convertType(elemType))
	pointerType := types.Type(types.NewPointer(elemType))
	if isAggregateElement {
		pointerType = elemType
	}
	first := cps.MakeVariable("v", pointerType)
	inputs = append(inputs, cps.MakeLiteral(int64(len(args)-1), intType))
	calls.AddPrimopVarsCall("appendElements", append(newFields, first), inputs...)
	makeResult()
	elementSize := convertType(elemType).sizeBytes()
	for i, element := range args[1:] {
		pointer := first
		if 0 < i {
			pointer = cps.MakeVariable("v", pointerType)
			calls.BuildVarCall("aggregatePart", pointer, cps.MakeReferenceNode(first), i*elementSize)
		}
		if isAggregateElement {
			calls.BuildNoOutputCall("copyAggregate", cps.MakeReferenceNode(pointer), element)
		} else {
			calls.BuildNoOutputCall("pointerSet", cps.MakeReferenceNode(pointer), element)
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
// sliceToArray(s) is [N]T(s): a new array with the first N elements of
// the slice 's', trapping if s has fewer than N.  The sliceToArray
// library routine does it all, given N, the array's size, and its
// descriptor.

type sliceToArrayPrimopT struct{}

func (primop *sliceToArrayPrimopT) Name() string                 { return "sliceToArray" }
func (primop *sliceToArrayPrimopT) SideEffects() bool            { return true }
func (primop *sliceToArrayPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *sliceToArrayPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *sliceToArrayPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse)), uses(argSpec(0, cps.LateRegUse))
}
func (primop *sliceToArrayPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return sliceToArrayClobbers()
}
func (primop *sliceToArrayPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	array, isArray := call.Outputs[0].Type.(*nativeArrayT)
	if !isArray {
		panicf("sliceToArray to %s", call.Outputs[0].Type)
	}
	insts.loadImmediate(array.length, reg(11))
	insts.loadImmediate(array.sizeBytes(), reg(12))
	insts.loadDescriptorAddress(objectDescriptor(array), reg(13))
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
