// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/types"

	"github.com/s48/transform/cps"
)

// Primops for slices.  A slice is an aggregate, a record of a pointer to
// its data, its length, and its capacity (see nativeSliceT), so the
// aggregate primops also work for slices.
//
// A pointer into a slice's data is not a pointer into the slice, whose
// data pointer can be replaced by assigning to the slice.  The pointer
// stays valid, but it is into the data that the slice had when the
// pointer was made.

func init() {
	addPrimop(&lenPrimopT{})
	addPrimop(&capPrimopT{})
	addPrimop(&sliceIndexPrimopT{})
	addPrimop(&slicePrimopT{})
	addPrimop(&checkSliceBoundsPrimopT{})
	addPrimop(&slicePointerPrimopT{})
	addPrimop(&makePrimopT{})
	addPrimop(&newArrayPrimopT{})
	addPrimop(&stringConversionPrimopT{"bytesToString"})
	addPrimop(&stringConversionPrimopT{"stringToBytes"})
	addPrimop(&copyByteCountPrimopT{})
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
	insts.load(call.Inputs[0], sliceLength, call.Outputs[0])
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
	insts.load(call.Inputs[0], sliceCapacity, call.Outputs[0])
}

//----------------------------------------------------------------
// sliceIndex(s, index) returns the address of s[index], trapping if
// the index is not less than the length.  The address is into the
// slice's data, not into the slice, so the slice is not kept.  's' may
// be a string, whose bytes are only read.

type sliceIndexPrimopT struct{ cps.SliceIndexPrimopT }

func (primop *sliceIndexPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }
func (primop *sliceIndexPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intEarlyOut)
}
func (primop *sliceIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	slice := call.Inputs[0]
	index := call.Inputs[1]
	out := call.Outputs[0]
	insts.load(slice, sliceLength, rTemp)
	insts.branch(6, index, rTemp, 8) // bltu: skip the ebreak if index < length
	insts.trap()
	insts.load(slice, sliceData, out)
	insts.addScaledIndex(out, index, nodeElementSize(slice), out)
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

// Makes the slice 'result' with the given fields.  Fields that are
// constants go in its template.
func buildSlice(result *cps.VariableT, data, length, capacity cps.NodeT, calls *cps.CallsT) {
	buildAggregate(result, convertType(result.Type), [][]int{{0}, {1}, {2}}, []cps.NodeT{data, length, capacity}, calls)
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
// array, a slice, or a string, without checking 'low', which checkSliceBounds has
// done.  'low' may be the length.  For an array the address is into the
// array, but for a slice it is into the slice's data, not the slice.
type slicePointerPrimopT struct{}

func (primop *slicePointerPrimopT) Name() string                 { return "slicePointer" }
func (primop *slicePointerPrimopT) SideEffects() bool            { return false }
func (primop *slicePointerPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *slicePointerPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0 && nodeType(call.Inputs[0]).kind() == arrayType
}
func (primop *slicePointerPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }
func (primop *slicePointerPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if nodeType(call.Inputs[0]).kind() == arrayType {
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
	case *nativeSliceT:
		insts.load(x, sliceData, out)
		insts.addScaledIndex(out, low, typ.contents.sizeBytes(), out)
	case *nativeStringT:
		insts.load(x, sliceData, out)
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
// count is in a2, the size goes in a0, and the array is in a0.
type newArrayPrimopT struct{}

func (primop *newArrayPrimopT) Name() string                 { return "newArray" }
func (primop *newArrayPrimopT) SideEffects() bool            { return false }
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
