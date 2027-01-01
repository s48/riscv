// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/constant"
	"go/types"
	"slices"

	"github.com/s48/transform/backend"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/simplify"
)

// Primops for slices and strings.  A slice is three values, its parts:
// the address of its first element, its length, and its capacity (see
// valueParts and nativeSliceT), and a string is two, the address of its
// first byte and its length (see nativeStringT).  A primop that takes a
// slice or a string takes its parts, as an input for each, and one that
// makes one has an output for each.  The primops' simplifiers keep only
// the parts that they use: len and cap become a 'let' of the length or
// the capacity, and sliceIndex becomes dataIndex of the data pointer and
// the length, or of only the data pointer if AddRuntimeChecks is not
// set.  A string constant is split into its parts by constantParts.

func init() {
	addPrimop(&lenPrimopT{})
	addPrimop(&capPrimopT{})
	addPrimop(&constantPartsPrimopT{})
	addPrimop(&sliceIndexPrimopT{})
	addPrimop(&dataIndexPrimopT{})
	addPrimop(&pointerDifferencePrimopT{})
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
// end uses instead, as it does for constant strings.  Those of a slice
// or a string, given as its parts, are its length and capacity, so
// there is never any code to generate.

type lenPrimopT struct{}

func (primop *lenPrimopT) Name() string { return "len" }
func (primop *lenPrimopT) Simplify(call *cps.CallNodeT) {
	letInput(call, 1)
}
func (primop *lenPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

func (primop *lenPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *lenPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *lenPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	panicf("len was not simplified: %s", cps.CallString(call))
}

type capPrimopT struct{}

func (primop *capPrimopT) Name() string { return "cap" }
func (primop *capPrimopT) Simplify(call *cps.CallNodeT) {
	letInput(call, 2)
}
func (primop *capPrimopT) InputKept(call *cps.CallNodeT, i int) bool { return false }

func (primop *capPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *capPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *capPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	panicf("cap was not simplified: %s", cps.CallString(call))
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
// index is not less than the length.  'x' is a slice's three parts or a
// string's two, and the simplifier changes the call to dataIndex of the
// data pointer and the length, or of only the data pointer if the
// AddRuntimeChecks is not set, so there is never any code to generate.

type sliceIndexPrimopT struct{}

func (primop *sliceIndexPrimopT) Name() string { return "sliceIndex" }

// An index out of range traps if AddRuntimeChecks is set.
func (primop *sliceIndexPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	if *AddRuntimeChecks {
		return cps.MayTrap
	}
	return 0
}

func (primop *sliceIndexPrimopT) Simplify(call *cps.CallNodeT) {
	if len(call.Inputs) == 4 {
		dropInput(call, 2)
	}
	if !*AddRuntimeChecks {
		dropInput(call, 1)
	}
	call.Primop = cps.LookupPrimop("dataIndex")
	cps.MarkChanged(call)
}
func (primop *sliceIndexPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func (primop *sliceIndexPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *sliceIndexPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *sliceIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	panicf("sliceIndex was not simplified: %s", cps.CallString(call))
}

// dataIndex(data, length, index) is sliceIndex of a slice or a string,
// given its data pointer and length: the address of element 'index' of
// 'data', trapping if the index is not less than the length.  If
// AddRuntimeChecks is not set it is dataIndex(data, index), without the
// length.
type dataIndexPrimopT struct{}

func (primop *dataIndexPrimopT) Name() string { return "dataIndex" }

// An index that isn't less than the length, if there is one, traps.
func (primop *dataIndexPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	if len(call.Inputs) == 3 {
		return cps.MayTrap
	}
	return 0
}

func (primop *dataIndexPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// The output points into the object that the data pointer points into.
func (primop *dataIndexPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0
}

func (primop *dataIndexPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.PointsInto(call, 0)
}
func (primop *dataIndexPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	if len(call.Inputs) == 3 {
		return uses(intIn, intIn, intIn), uses(intOut)
	}
	_, isImmediate := dataIndexOffset(call)
	if isImmediate {
		return uses(intIn, nil), uses(intOut)
	}
	return uses(intIn, intIn), uses(intOut)
}

// If this is an unchecked dataIndex of a literal index, combines it with any
// others that index from its output, so that dataIndex(dataIndex(p, 1), 2)
// becomes dataIndex(p, 3).  Unrolling loops makes these.  The uses of the
// output can be changed only once the code below has been simplified.
func (primop *dataIndexPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyNext(call)
	if len(call.Inputs) != 2 || !cps.IsLiteralNode(call.Inputs[1]) {
		return
	}
	pointer := call.Outputs[0]
	for _, ref := range slices.Clone(pointer.Refs) {
		user := ref.Parent()
		if user.Primop == call.Primop && len(user.Inputs) == 2 &&
			ref.Index() == 0 && cps.IsLiteralNode(user.Inputs[1]) &&
			elementSizeAt(user.Outputs[0]) == elementSizeAt(pointer) {

			index := valueAsInt(call.Inputs[1]) + valueAsInt(user.Inputs[1])
			cps.ReplaceInput(user.Inputs[1], makeIntLiteral(index))
			cps.ReplaceInput(ref, cps.CopyNodeTree(call.Inputs[0]))
		}
	}
}

// Without the length, the address is data + index*size, which is linear
// arithmetic.  With it, the call may trap.
func (primop *dataIndexPrimopT) Expression(
	call *cps.CallNodeT,
) (cps.ExpressionT, int64) {
	if len(call.Inputs) == 3 {
		return cps.NoExpression, 0
	}
	return cps.ScaledAddExpression, int64(elementSizeAt(call.Outputs[0]))
}

// An unchecked dataIndex whose index is a literal adds the element's
// offset with ADDI, if the offset fits in its immediate field.
func (primop *dataIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	data := call.Inputs[0]
	index := call.Inputs[len(call.Inputs)-1]
	out := call.Outputs[0]
	if len(call.Inputs) == 3 {
		// bltu: skip the ebreak if index < length
		insts.branch(6, index, call.Inputs[1], 8)
		insts.trap()
	}
	offset, isImmediate := dataIndexOffset(call)
	if isImmediate {
		insts.iFormat(offset, data, 0, out, 0x13) // addi
	} else {
		insts.addScaledIndex(data, index, elementSizeAt(out), out)
	}
}

// The offset of the element from the data pointer, and whether 'call' is
// an unchecked dataIndex whose index is a literal and whose offset fits
// in an immediate field.
func dataIndexOffset(call *cps.CallNodeT) (int, bool) {
	if len(call.Inputs) != 2 {
		return 0, false
	}
	index, isImmediate := immediateValue(call.Inputs[1])
	offset := index * elementSizeAt(call.Outputs[0])
	return offset, isImmediate && signedLen(offset) <= 12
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

// pointerDifference(to, from) returns the number of bytes from 'from' to
// 'to'.  Vectorizing a loop uses this to find how many times the loop is done
// and whether the slices that it uses overlap.  This is not done with '-'
// because escape analysis takes an address that is an input to that as
// escaping.
type pointerDifferencePrimopT struct{}

func (primop *pointerDifferencePrimopT) Name() string { return "pointerDifference" }
func (primop *pointerDifferencePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// The output isn't a pointer.
func (primop *pointerDifferencePrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
}
func (primop *pointerDifferencePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intOut)
}
func (primop *pointerDifferencePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	// sub
	insts.rFormat(0x20, call.Inputs[1], call.Inputs[0], 0, call.Outputs[0], 0x33)
}

//----------------------------------------------------------------
// slice(x, low, high, max) is x[low:high:max], where x is an array, a
// slice, given as its three parts, or a string, given as its two.  The
// front end fills in any bounds that are missing, and a string's 'max'
// is its length.  It is a macro primop: ToCps checks the bounds with
// checkSliceBounds, if AddRuntimeChecks is set, and finds the new data
// pointer with slicePointer.  The result's parts are that pointer,
// high - low, and, for a slice, max - low.

type slicePrimopT struct{}

func (primop *slicePrimopT) Name() string                 { return "slice" }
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
	var capacity cps.NodeT
	switch n {
	case 1:
		// An array.
		xType, isArray := goNodeType(x).Underlying().(*types.Array)
		if !isArray {
			panicf("slice of unsupported type %s", goNodeType(x))
		}
		capacity = cps.MakeLiteral(xType.Len(), types.Typ[types.Int])
	case 2:
		// A string's parts, its data pointer and length.
		capacity = args[1]
	case 3:
		// A slice's parts, its data pointer, length, and capacity.
		cps.Erase(args[1])
		capacity = args[2]
	default:
		panicf("slice of a value with %d parts", n)
	}
	if *AddRuntimeChecks {
		calls.BuildNoOutputCall("checkSliceBounds",
			cps.CopyNodeTree(low), cps.CopyNodeTree(high), cps.CopyNodeTree(max),
			capacity)
	} else {
		cps.Erase(capacity)
	}
	calls.BuildVarCall("slicePointer", resultVars[0], x, cps.CopyNodeTree(low))
	if len(resultVars) == 2 {
		// A string has no capacity, so 'max' is not used.
		calls.BuildVarCall("-", resultVars[1], high, low)
		cps.Erase(max)
		return
	}
	calls.BuildVarCall("-", resultVars[1], high, cps.CopyNodeTree(low))
	calls.BuildVarCall("-", resultVars[2], max, low)
}

// checkSliceBounds(low, high, max, capacity) traps unless
// low <= high <= max <= capacity.  The comparisons are unsigned, so
// negative values trap too.
type checkSliceBoundsPrimopT struct{}

func (primop *checkSliceBoundsPrimopT) Name() string { return "checkSliceBounds" }
func (primop *checkSliceBoundsPrimopT) SideEffects(
	call *cps.CallNodeT,
) cps.EffectsT {
	return cps.MayTrap
}
func (primop *checkSliceBoundsPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, intIn, intIn, intIn), nil
}
func (primop *checkSliceBoundsPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	for i := range 3 {
		// bgeu: skip the ebreak if the next bound is at least this one
		insts.branch(7, call.Inputs[i+1], call.Inputs[i], 8)
		insts.trap()
	}
}

// slicePointer(x, low) returns the address of x[low], where x is an
// array, a slice, given as its three parts, or a string, given as its
// two, without checking 'low', which checkSliceBounds has done.  'low'
// may be the length.  The address is into the array, or the string's
// bytes.  The simplifier keeps only a slice's or a string's data
// pointer, and makes slicePointer of a data pointer and zero the
// pointer itself.  The element size comes from the output, a pointer to
// an element.
type slicePointerPrimopT struct{}

func (primop *slicePointerPrimopT) Name() string { return "slicePointer" }
func (primop *slicePointerPrimopT) Simplify(call *cps.CallNodeT) {
	if 2 < len(call.Inputs) {
		// The parts other than the data pointer, and 'low'.
		for i := len(call.Inputs) - 2; 0 < i; i-- {
			dropInput(call, i)
		}
		cps.MarkChanged(call)
		return
	}
	low := call.Inputs[1]
	if nodeType(call.Inputs[0]).kind() == pointerType && cps.IsLiteralNode(low) &&
		valueAsInt(low) == 0 {

		letInput(call, 0)
		return
	}
	simplify.DefaultSimplify(call)
}

// The output points into the array, or into the object that the data
// pointer points into.
func (primop *slicePointerPrimopT) PointerIntoInput(
	call *cps.CallNodeT,
	i int,
) bool {
	return i == 0
}
func (primop *slicePointerPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func (primop *slicePointerPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.PointsInto(call, 0)
}
func (primop *slicePointerPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intOut)
}
func (primop *slicePointerPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	x := call.Inputs[0]
	low := call.Inputs[1]
	out := call.Outputs[0]
	switch typ := nodeType(x).(type) {
	case *nativeArrayT:
		insts.addScaledIndex(x, low, typ.contents.sizeBytes(), out)
	case *nativePointerT:
		insts.addScaledIndex(x, low, elementSizeAt(out), out)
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
		0, cps.CopyNodeTree(length), cps.CopyNodeTree(capacity),
		cps.CopyNodeTree(capacity))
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

func (primop *newArrayPrimopT) Name() string { return "newArray" }
func (primop *newArrayPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.MayTrap | cps.Allocates
}
func (primop *newArrayPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(argSpec(2, cps.EarlyRegUse)), uses(argSpec(0, cps.LateRegUse))
}
func (primop *newArrayPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return allocateClobbers()
}
func (primop *newArrayPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	count := reg(12)
	size := rArg0
	element := call.Outputs[0].Type.(*nativePointerT).contents
	elementSize := element.sizeBytes()
	tooBig := func(value any) {
		insts.iFormat(20, value, 5, rTemp, 0x13) // srli
		// beq: skip the ebreak if it is zero
		insts.branch(0, rTemp, r0, 8)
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
// is []byte(s), each given as its parts.  Both copy the bytes into a new
// array, as strings are never changed and slices can be.  These are
// macro primops: ToCps allocates the array with newArray and copies the
// bytes with copyByteCount.  The result's parts are the array and the
// length, and, for []byte(s), the length again as the capacity.

type stringConversionPrimopT struct{ name string }

func (primop *stringConversionPrimopT) Name() string {
	return primop.name
}
func (primop *stringConversionPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *stringConversionPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *stringConversionPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
}

func (primop *stringConversionPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	source, length := args[0], args[1]
	if len(args) == 3 {
		cps.Erase(args[2]) // the slice's capacity
	}
	calls.BuildVarCall("newArray", resultVars[0], cps.CopyNodeTree(length))
	calls.BuildNoOutputCall("copyByteCount",
		cps.MakeReferenceNode(resultVars[0]), source, cps.CopyNodeTree(length))
	if len(resultVars) == 3 {
		calls.BuildVarCall("let", resultVars[2], cps.CopyNodeTree(length))
	}
	calls.BuildVarCall("let", resultVars[1], length)
}

// copyByteCount(dest, source, count) copies 'count' bytes from 'source'
// to 'dest' with the copyBytes library routine, if 'count' is not zero.
type copyByteCountPrimopT struct{}

func (primop *copyByteCountPrimopT) Name() string { return "copyByteCount" }
func (primop *copyByteCountPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
func (primop *copyByteCountPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *copyByteCountPrimopT) InputWritten(call *cps.CallNodeT, i int) bool {
	return i == 0
}

func (primop *copyByteCountPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *copyByteCountPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse),
		argSpec(2, cps.EarlyRegUse)), nil
}
func (primop *copyByteCountPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return copyRoutineClobbers()
}
func (primop *copyByteCountPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	// beq: skip the call if the count is zero
	insts.branch(0, reg(12), r0, 4+routineCallSize*4)
	insts.callRoutine("copyBytes")
}

//----------------------------------------------------------------
// copy(dest, source) copies min(len(dest), len(source)) elements from
// the slice or string 'source' to the slice 'dest', and returns that
// count.  The two may overlap, and are given as their parts.  It is a
// macro primop: ToCps finds the count with minInt and copies the bytes
// with moveByteCount.  The CPS code, with 'size' the element size:
//
//	count := minInt(destLength, sourceLength)
//	byteCount := count * size          // left out if size is 1
//	moveByteCount(destData, sourceData, byteCount)
//
// 'count' is the result.

type copyPrimopT struct{}

func (primop *copyPrimopT) Name() string {
	return "copy"
}
func (primop *copyPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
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
	// A slice source's parts, or a string's, which has no capacity.
	sourceData, sourceLength := args[3], args[4]
	if len(args) == 6 {
		cps.Erase(args[5])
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
		calls.BuildVarCall("*", product, byteCount,
			cps.MakeLiteral(int64(elementSize), intType))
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
func (primop *minMaxPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *minMaxPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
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
		panicf("%s of %s is not supported, only of integers", primop.name,
			result.Type)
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

func (primop *minMaxIntPrimopT) Name() string { return primop.name }
func (primop *minMaxIntPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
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

func (primop *moveByteCountPrimopT) Name() string { return "moveByteCount" }
func (primop *moveByteCountPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
func (primop *moveByteCountPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *moveByteCountPrimopT) InputWritten(call *cps.CallNodeT, i int) bool {
	return i == 0
}

func (primop *moveByteCountPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *moveByteCountPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse),
		argSpec(2, cps.EarlyRegUse)), nil
}
func (primop *moveByteCountPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return copyRoutineClobbers()
}
func (primop *moveByteCountPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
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
// or
//
//	result..., first := appendElements(data, length, capacity, k)
//	p0 := first
//	pi := aggregatePart(first, i*size) // for i > 0
//	pointerSet(pi, ei...)              // copyAggregate(pi, ei) for an aggregate
//
// The result's parts are the routine's first three outputs.

type appendPrimopT struct{}

func (primop *appendPrimopT) Name() string { return "append" }
func (primop *appendPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState | cps.Allocates
}
func (primop *appendPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *appendPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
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
	// append(s, x...) is the only form whose arguments after 's' are the
	// parts of a single value whose data pointer has the same type as
	// s's: a slice of the same type, or a string added to a []byte.
	if (len(rest) == 3 || len(rest) == 2) &&
		types.Identical(goNodeType(rest[0]), dataType) {

		if len(rest) == 3 {
			cps.Erase(rest[2]) // the slice's capacity
		}
		calls.AddPrimopVarsCall("appendSpread", resultVars, data, length, capacity,
			rest[0], rest[1])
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
			calls.BuildVarCall("aggregatePart", pointer,
				cps.MakeReferenceNode(first), i*elementSize)
		}
		if isAggregateElement {
			calls.BuildNoOutputCall("copyAggregate", cps.MakeReferenceNode(pointer),
				element[0])
		} else {
			inputs := append([]cps.NodeT{cps.MakeReferenceNode(pointer)}, element...)
			calls.AddPrimopVarsCall("pointerSet", nil, inputs...)
		}
	}
}

// appendElements(data, length, capacity, k) and appendSpread(data,
// length, capacity, xData, xLength) call the library routines of the
// same names (see generateAppend), with the slice's fields and, for
// appendSpread, x's data pointer and length.  Their outputs are the new
// slice's fields, followed, for appendElements, by the address of the
// first new element.  The element type is that of the first output, the
// data pointer.
type appendRoutinePrimopT struct{ name string }

func (primop *appendRoutinePrimopT) Name() string { return primop.name }
func (primop *appendRoutinePrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState | cps.Allocates
}
func (primop *appendRoutinePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// The new slice's data pointer, and appendElements' pointer to its first
// new element, may point into the slice's data, if there is room in it.
// Otherwise the elements are copied to a new array on the heap.
func (primop *appendRoutinePrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
	for i := range call.Outputs {
		graph.AddEdge(graph.Output(call, i), graph.Input(call, 0), 0, "")
	}
}
func (primop *appendRoutinePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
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
func (primop *appendRoutinePrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return appendClobbers()
}
func (primop *appendRoutinePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	dataType, isPointer := call.Outputs[0].Type.(*nativePointerT)
	if !isPointer {
		panicf("%s with a data pointer of type %s", primop.name,
			call.Outputs[0].Type)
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

func (primop *sliceToArrayPrimopT) Name() string { return "sliceToArray" }
func (primop *sliceToArrayPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.ReadsState | cps.MayTrap | cps.Allocates
}
func (primop *sliceToArrayPrimopT) Simplify(call *cps.CallNodeT) {
	if len(call.Inputs) == 3 {
		dropInput(call, 2)
		return
	}
	simplify.DefaultSimplify(call)
}
func (primop *sliceToArrayPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func (primop *sliceToArrayPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *sliceToArrayPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)),
		uses(argSpec(0, cps.LateRegUse))
}
func (primop *sliceToArrayPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return sliceToArrayClobbers()
}
func (primop *sliceToArrayPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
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
// errorType), a string, whose two parts are its outputs.

type errorMessagePrimopT struct{}

func (primop *errorMessagePrimopT) Name() string { return "errorMessage" }
func (primop *errorMessagePrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.ReadsState
}
func (primop *errorMessagePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn), partOutputUses(call)
}
func (primop *errorMessagePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	insts.loadParts(call.Inputs[0], 0, call.Outputs)
}

//----------------------------------------------------------------
// concatStrings(x, y) is x + y for strings, which the front end makes
// from + and += on strings, given the strings' parts.  The
// concatStrings library routine does it all, given the descriptor of
// the bytes, and returns the new string's parts.

type concatStringsPrimopT struct{}

func (primop *concatStringsPrimopT) Name() string { return "concatStrings" }
func (primop *concatStringsPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.ReadsState | cps.Allocates
}
func (primop *concatStringsPrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func (primop *concatStringsPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}
func (primop *concatStringsPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	inputs := uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse),
		argSpec(2, cps.EarlyRegUse), argSpec(3, cps.EarlyRegUse))
	return inputs, uses(argSpec(0, cps.LateRegUse), argSpec(1, cps.LateRegUse))
}
func (primop *concatStringsPrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	return appendClobbers()
}
func (primop *concatStringsPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	insts.loadDescriptorAddress(madeArrayDescriptor(theUint8Type), reg(14))
	insts.callRoutine("concatStrings")
	insts.generator.usesHeap = true
}

//----------------------------------------------------------------
// constantParts(c) has the parts of the constant 'c', a string: the
// address of its bytes, which are static data, and its length.  It is a
// macro primop: ToCps binds the parts to literals.  The address is a
// literal of a pointer type whose value is the string, which
// loadConstant loads as the address of its bytes, or zero for "".

type constantPartsPrimopT struct{}

func (primop *constantPartsPrimopT) Name() string {
	return "constantParts"
}
func (primop *constantPartsPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *constantPartsPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *constantPartsPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
}

func (primop *constantPartsPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT,
) {
	value := args[0].(*cps.LiteralNodeT).Constant()
	if value.Kind() != constant.String || len(resultVars) != 2 {
		panicf("constantParts of %s", value)
	}
	text := constant.StringVal(value)
	var data cps.NodeT = cps.MakeLiteral(value, resultVars[0].Type)
	if text == "" {
		data = cps.MakeLiteral(int64(0), resultVars[0].Type)
	}
	length := cps.MakeLiteral(int64(len(text)), resultVars[1].Type)
	calls.AddPrimopVarsCall("let", resultVars, data, length)
}
