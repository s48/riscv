// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/constant"
	"slices"

	"github.com/s48/transform/backend"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/simplify"
)

// Vector values and the primops that use them.  Go code calls these through
// the primitives package, and vectorizing a loop makes calls to them (see
// transform's loop/vectorize.go).
//
// Each primop whose instruction works on only some of the lanes has the number
// of lanes as its last input, its length, even though that isn't in the
// instruction (see vector_length.go).
//
// Vectors can be only in registers.  The compiler panics if one has to be
// moved to memory, or is an argument to a procedure.

func init() {
	addPrimop(&vectorLengthPrimopT{"VectorLength", false})
	addPrimop(&vectorLengthPrimopT{"VectorLengthKeep", true})
	addPrimop(&setVectorLengthPrimopT{"setVectorLength", false})
	addPrimop(&setVectorLengthPrimopT{"setVectorLengthKeep", true})
	addPrimop(&vectorLoadPrimopT{"VectorLoad", 4})
	addPrimop(&vectorLoadPrimopT{"VectorLoadInt8", 1})
	addPrimop(&vectorStorePrimopT{})
	addPrimop(&vectorExtendPrimopT{})
	addPrimop(&vectorAddPrimopT{})
	addPrimop(&vectorMultiplyPrimopT{})
	addPrimop(&vectorSplatPrimopT{})
	addPrimop(&vectorAccumulatePrimopT{})
	addPrimop(&vectorMultiplyAccumulatePrimopT{})
	addPrimop(&vectorSumPrimopT{})
}

// The registers changed by a system call that changes the integer registers
// 'changed'.  Linux doesn't preserve the vector registers.
func systemCallClobbers(changed ...cps.RegisterT) []cps.RegisterT {
	return slices.Concat(changed, vectorRegs)
}

//----------------------------------------------------------------

// The vtype for int32 lanes that each take 32 bits of a register, so that a
// vector is one register.  This is also used for int8 vectors, which have as
// many lanes and so take up a quarter of a register.  All that is done with
// those is to load them, which has their width in the instruction, and extend
// them, which goes by the width of its output.
func vectorTypeBits(keepsLanes bool) int {
	vtype := 2<<3 | // the lanes' width is 8 << 2 bits
		1<<7 // the lanes that a mask leaves out may be changed
	if !keepsLanes {
		vtype |= 1 << 6 // as may those past vl
	}
	return vtype
}

// VectorLength(count) returns the number of lanes to use when 'count'
// elements are left to be done.  It also sets vl to that, but only
// setVectorLengths takes that into account.  setVectorLengths replaces it with
// VectorLengthKeep if the lanes past vl have to be kept.
type vectorLengthPrimopT struct {
	name       string
	keepsLanes bool
}

func (primop *vectorLengthPrimopT) Name() string { return primop.name }

// A literal's length is a literal, which a loop can use without it being passed
// around the loop in a register.
func (primop *vectorLengthPrimopT) Simplify(call *cps.CallNodeT) {
	literal, isLiteral := call.Inputs[0].(*cps.LiteralNodeT)
	if !isLiteral {
		simplify.DefaultSimplify(call)
		return
	}
	literal.Value = constant.MakeInt64(int64(min(valueAsInt(literal), vectorLanes)))
	call.Primop = cps.LookupPrimop("let")
	cps.MarkChanged(call)
}
func (primop *vectorLengthPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *vectorLengthPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	// vsetvli
	insts.iFormat(vectorTypeBits(primop.keepsLanes), call.Inputs[0], 7,
		call.Outputs[0], 0x57)
}

// setVectorLength(length) sets vl to 'length', which is no more than the number
// of lanes in a register.  setVectorLengthKeep also has the lanes past vl kept.
type setVectorLengthPrimopT struct {
	name       string
	keepsLanes bool
}

func (primop *setVectorLengthPrimopT) Name() string { return primop.name }
func (primop *setVectorLengthPrimopT) SideEffects(
	call *cps.CallNodeT,
) cps.EffectsT {
	return cps.WritesState
}
func (primop *setVectorLengthPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	if cps.IsLiteralNode(call.Inputs[0]) {
		return uses(nil), nil
	}
	return uses(intIn), nil
}
func (primop *setVectorLengthPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	vtype := vectorTypeBits(primop.keepsLanes)
	length := lengthOf(call.Inputs[0])
	if length.variable != nil {
		insts.iFormat(vtype, call.Inputs[0], 7, r0, 0x57) // vsetvli
		return
	}
	// vsetivli, which has the length where the number of its register otherwise
	// would be.  The top two bits of the immediate are ones.
	insts.iFormat(vtype-1<<10, reg(length.literal), 7, r0, 0x57)
}

// VectorLoad(from, length) loads the int32s that 'from' points to, and
// VectorLoadInt8(from, length) does the same for int8s.  In Go 'from' is a slice,
// whose length and capacity the simplifier removes.
type vectorLoadPrimopT struct {
	name        string
	elementSize int // in bytes
}

func (primop *vectorLoadPrimopT) Name() string { return primop.name }
func (primop *vectorLoadPrimopT) SideEffects(
	call *cps.CallNodeT,
) cps.EffectsT {
	return cps.ReadsState
}
func (primop *vectorLoadPrimopT) lengthUse() (int, bool) { return 1, false }
func (primop *vectorLoadPrimopT) Simplify(call *cps.CallNodeT) {
	simplifyVectorMemory(call, 2)
}
func (primop *vectorLoadPrimopT) InputKept(
	call *cps.CallNodeT,
	i int,
) bool {
	return false
}

// What is loaded has no pointers in it.
func (primop *vectorLoadPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
}
func (primop *vectorLoadPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, nil), uses(vectorOut)
}
func (primop *vectorLoadPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	// vle32.v or vle8.v
	insts.vectorMemory(0x07, primop.elementSize, call.Inputs[0], call.Outputs[0])
}

// VectorStore(to, value, length) stores 'value' in the elements that 'to'
// points to.  As with VectorLoad, 'to' is a slice in Go.
type vectorStorePrimopT struct{}

func (primop *vectorStorePrimopT) Name() string { return "VectorStore" }
func (primop *vectorStorePrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
func (primop *vectorStorePrimopT) lengthUse() (int, bool) { return 2, false }
func (primop *vectorStorePrimopT) Simplify(call *cps.CallNodeT) {
	simplifyVectorMemory(call, 3)
}
func (primop *vectorStorePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *vectorStorePrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
}
func (primop *vectorStorePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, vectorIn, nil), nil
}
func (primop *vectorStorePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.vectorMemory(0x27, 4, call.Inputs[0], call.Inputs[1]) // vse32.v
}

// Removes the length and capacity of the slice that is the first input of
// 'call', which has 'count' inputs once that is done.
func simplifyVectorMemory(call *cps.CallNodeT, count int) {
	if len(call.Inputs) == count {
		simplify.DefaultSimplify(call)
		return
	}
	dropInput(call, 2)
	dropInput(call, 1)
}

// Loads 'vector' from 'address', or stores it there, depending on 'op'.
// 'elementSize' is the size of its elements in bytes, which is 1 or 4.
func (insts *riscvInstsT) vectorMemory(
	op uint32,
	elementSize int,
	address any,
	vector any,
) {
	width := uint32(0) // 8 bits
	if elementSize == 4 {
		width = 6 // 32 bits
	}
	insts.rFormat(1, r0, address, width, vector, op) // 1 = no mask
}

// VectorExtend(x, length) converts the int8 in each lane of 'x' to an int32.
type vectorExtendPrimopT struct{}

func (primop *vectorExtendPrimopT) Name() string           { return "VectorExtend" }
func (primop *vectorExtendPrimopT) lengthUse() (int, bool) { return 1, false }

// 'x' is used late because the instruction isn't allowed to have the same
// register for its input and its output, as the lanes are not in the same places
// in the two.
func (primop *vectorExtendPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(vectorLateIn, nil), uses(vectorOut)
}
func (primop *vectorExtendPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	// vsext.vf4, whose number goes where that of a second input would.
	insts.rFormat(0x12<<1|1, call.Inputs[0], reg(5), 2, call.Outputs[0], 0x57)
}

// VectorAdd(x, y, length) adds the elements in each lane.  Either 'x' or 'y',
// but not both, can be an int32, which is added to every lane.
type vectorAddPrimopT struct{}

func (primop *vectorAddPrimopT) Name() string           { return "VectorAdd" }
func (primop *vectorAddPrimopT) lengthUse() (int, bool) { return 2, false }
func (primop *vectorAddPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(operandUse(call.Inputs[0]), operandUse(call.Inputs[1]), nil),
		uses(vectorOut)
}
func (primop *vectorAddPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	x, y := vectorFirst(call.Inputs[0], call.Inputs[1])
	insts.vectorArith(0, x, y, call.Outputs[0]) // vadd
}

// Returns 'x' and 'y', at least one of which is a vector, with one that is a
// vector first.
func vectorFirst(x cps.NodeT, y cps.NodeT) (cps.NodeT, cps.NodeT) {
	if isVectorType(nodeType(x)) {
		return x, y
	}
	return y, x
}

// VectorMultiply(x, y, length) multiplies the elements in each lane.  As with
// VectorAdd either 'x' or 'y' can be an int32.
type vectorMultiplyPrimopT struct{}

func (primop *vectorMultiplyPrimopT) Name() string           { return "VectorMultiply" }
func (primop *vectorMultiplyPrimopT) lengthUse() (int, bool) { return 2, false }

// If all that is done with the product is to add it to totals, one instruction
// can do both.  It uses the addition's length.  If that is more than this one's
// then the extra lanes of the product aren't defined, so it doesn't matter what
// is added in them.
func (primop *vectorMultiplyPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.DefaultSimplify(call)
	refs := call.Outputs[0].Refs
	if len(refs) != 1 {
		return
	}
	add := refs[0].Parent()
	if !(add.Primop.Name() == "VectorAccumulate" && refs[0].Index() == 1 &&
		isInSameTree(call, add)) {

		return
	}
	add.Primop = cps.LookupPrimop("VectorMultiplyAccumulate")
	cps.ReplaceInput(refs[0], cps.CopyNodeTree(call.Inputs[0]))
	cps.InsertInput(add, 2, cps.CopyNodeTree(call.Inputs[1]))
	cps.MarkChanged(add)
}

// Whether there are no lambdas between 'call' and 'below', which comes after it.
// If there were one then 'below' might be in a loop that 'call' isn't in.
func isInSameTree(call *cps.CallNodeT, below *cps.CallNodeT) bool {
	for below != call {
		if below.IsLambda() {
			return false
		}
		below = below.Parent()
	}
	return true
}
func (primop *vectorMultiplyPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(factorUse(call.Inputs[0], vectorIn),
		factorUse(call.Inputs[1], vectorIn), nil), uses(vectorOut)
}
func (primop *vectorMultiplyPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	// vmul
	insts.vectorMultiply(0x25, call.Inputs[0], call.Inputs[1], call.Outputs[0])
}

// The register usage of 'node', an input of a vector multiplication, which is
// 'vectorUse' if it is a vector.  The instructions have no immediates.
func factorUse(node cps.NodeT, vectorUse *cps.RegUseSpecT) *cps.RegUseSpecT {
	if isVectorType(nodeType(node)) {
		return vectorUse
	}
	return intIn
}

// Does the operation 'funct6', which multiplies 'x' and 'y', at least one of
// which is a vector, with no mask.
func (insts *riscvInstsT) vectorMultiply(
	funct6 uint32,
	x cps.NodeT,
	y cps.NodeT,
	out any,
) {
	x, y = vectorFirst(x, y)
	form := uint32(2) // .vv
	if !isVectorType(nodeType(y)) {
		form = 6 // .vx
	}
	insts.rFormat(funct6<<1|1, x, y, form, out, 0x57) // 1 = no mask
}

// VectorSplat(value, length) puts 'value', an int32, in each lane.
type vectorSplatPrimopT struct{}

func (primop *vectorSplatPrimopT) Name() string           { return "VectorSplat" }
func (primop *vectorSplatPrimopT) lengthUse() (int, bool) { return 1, false }
func (primop *vectorSplatPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(operandUse(call.Inputs[0]), nil), uses(vectorOut)
}
func (primop *vectorSplatPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.vectorArith(0x17, r0, call.Inputs[0], call.Outputs[0]) // vmv.v
}

// VectorAccumulate(totals, x, length) adds 'x' to 'totals' in the first
// 'length' lanes.  The other lanes are the same as in 'totals', unlike those
// of VectorAdd, where they are not defined.  'x' can be an int32.
type vectorAccumulatePrimopT struct{}

func (primop *vectorAccumulatePrimopT) Name() string           { return "VectorAccumulate" }
func (primop *vectorAccumulatePrimopT) lengthUse() (int, bool) { return 2, true }
func (primop *vectorAccumulatePrimopT) UpdatedInput(call *cps.CallNodeT) int {
	return 0
}

// 'x' is used late as 'totals' may be copied to the output's register before
// 'x' is read.
func (primop *vectorAccumulatePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	xUse := operandUse(call.Inputs[1])
	if xUse == vectorIn {
		xUse = vectorLateIn
	}
	return uses(vectorIn, xUse, nil), uses(vectorOut)
}
func (primop *vectorAccumulatePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	out := call.Outputs[0]
	insts.copyUpdated(call.Inputs[0], out)
	insts.vectorArith(0, out, call.Inputs[1], out) // vadd
}

// Copies 'input', which an instruction is about to change, to 'out', the
// register that it changes, if they aren't the same.
func (insts *riscvInstsT) copyUpdated(input any, out any) {
	if regNumber(input) != regNumber(out) {
		insts.vectorMove(input, out)
	}
}

// VectorMultiplyAccumulate(totals, x, y, length) is the same as
// VectorAccumulate(totals, VectorMultiply(x, y, length), length), and is only
// made from those.
type vectorMultiplyAccumulatePrimopT struct{}

func (primop *vectorMultiplyAccumulatePrimopT) Name() string {
	return "VectorMultiplyAccumulate"
}
func (primop *vectorMultiplyAccumulatePrimopT) lengthUse() (int, bool) {
	return 3, true
}
func (primop *vectorMultiplyAccumulatePrimopT) UpdatedInput(
	call *cps.CallNodeT,
) int {
	return 0
}

// 'x' and 'y' are used late for the same reason that VectorAccumulate's 'x' is.
func (primop *vectorMultiplyAccumulatePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(vectorIn, factorUse(call.Inputs[1], vectorLateIn),
		factorUse(call.Inputs[2], vectorLateIn), nil), uses(vectorOut)
}
func (primop *vectorMultiplyAccumulatePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	out := call.Outputs[0]
	insts.copyUpdated(call.Inputs[0], out)
	insts.vectorMultiply(0x2D, call.Inputs[1], call.Inputs[2], out) // vmacc
}

// VectorSum(x, length) returns the sum of the lanes, which is an int32.
type vectorSumPrimopT struct{}

func (primop *vectorSumPrimopT) Name() string           { return "VectorSum" }
func (primop *vectorSumPrimopT) lengthUse() (int, bool) { return 1, false }
func (primop *vectorSumPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(vectorIn, nil), uses(intOut)
}

// vredsum adds the lanes of its first input to the first lane of its second,
// and puts the sum in the first lane of its output.
func (primop *vectorSumPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	temp := rVectorTemp
	insts.rFormat(0x21, r0, r0, 6, temp, 0x57)               // vmv.s.x
	insts.rFormat(0x01, call.Inputs[0], temp, 2, temp, 0x57) // vredsum.vs
	insts.rFormat(0x21, temp, r0, 2, call.Outputs[0], 0x57)  // vmv.x.s
}

// Copies all of a vector register, whatever vl is.
func (insts *riscvInstsT) vectorMove(source any, dest any) {
	// The zero is one less than the number of registers to copy.
	insts.rFormat(0x4F, source, r0, 3, dest, 0x57) // vmv1r.v
}

// The register usage of 'node', an input of a vector operation that can be a
// vector or a value to use for every lane.
func operandUse(node cps.NodeT) *cps.RegUseSpecT {
	if isVectorType(nodeType(node)) {
		return vectorIn
	}
	_, isImmediate := vectorImmediate(node)
	if isImmediate {
		return nil
	}
	return intIn
}

// The value of 'node', and whether it is a literal that fits in the immediate
// field of a vector instruction, which has five bits and is signed.
func vectorImmediate(node cps.NodeT) (int, bool) {
	value, isImmediate := immediateValue(node)
	return value, isImmediate && signedLen(value) <= 5
}

// Does the operation 'funct6' on 'x', a vector, and 'y', which is as for
// operandUse, with no mask.
func (insts *riscvInstsT) vectorArith(funct6 uint32, x any, y cps.NodeT, out any) {
	funct7 := funct6<<1 | 1 // 1 = no mask
	immediate, isImmediate := vectorImmediate(y)
	switch {
	case isImmediate:
		// The immediate goes where the number of the register otherwise would.
		insts.rFormat(funct7, x, reg(immediate&31), 3, out, 0x57) // .vi
	case isVectorType(nodeType(y)):
		insts.rFormat(funct7, x, y, 0, out, 0x57) // .vv
	default:
		insts.rFormat(funct7, x, y, 4, out, 0x57) // .vx
	}
}

//----------------------------------------------------------------
// Vectorizing loops, for which these are cps.VectorizablePrimopTs.  Only
// loads, stores, additions, and multiplications of int32s, loads of int8s, and
// conversions from int8 to int32 can be vectorized.

// The number of lanes in a vector, whatever the type of its elements.  The
// compiler assumes that a vector register has 256 bits, which is eight int32s.
const vectorLanes = 8

// The vector version of a call that is done by 'primopName' and whose output, if
// it has one, is a vector of int32s.  'addressIndex' is the index of its input
// that is an address, or -1.
func int32VectorCall(primopName string, addressIndex int) *cps.VectorCallT {
	return &cps.VectorCallT{
		Primop:       cps.LookupPrimop(primopName),
		OutputType:   vectorTypes["Int32VectorT"],
		AddressIndex: addressIndex,
		TotalIndex:   -1,
		Lanes:        vectorLanes,
	}
}

// The statuses of the address of a different int32 or int8 in each lane, each
// just after the one in the lane before.
var int32Addresses = cps.VectorStatusT{Kind: cps.SteppedValue, Step: 4}
var int8Addresses = cps.VectorStatusT{Kind: cps.SteppedValue, Step: 1}

func (primop *pointerRefPrimopT) VectorCall(
	call *cps.CallNodeT,
	inputs []cps.VectorStatusT,
) *cps.VectorCallT {
	if len(call.Outputs) != 1 {
		return nil
	}
	switch {
	case call.Outputs[0].Type == theInt32Type && inputs[0] == int32Addresses:
		return int32VectorCall("VectorLoad", 0)
	case call.Outputs[0].Type == theInt8Type && inputs[0] == int8Addresses:
		vectorCall := int32VectorCall("VectorLoadInt8", 0)
		vectorCall.OutputType = vectorTypes["Int8VectorT"]
		return vectorCall
	}
	return nil
}

func (primop *pointerSetPrimopT) VectorCall(
	call *cps.CallNodeT,
	inputs []cps.VectorStatusT,
) *cps.VectorCallT {
	pointer := nodeType(call.Inputs[0]).(*nativePointerT)
	if pointer.contents == theInt32Type &&
		inputs[0] == int32Addresses && inputs[1].Kind == cps.VectorValue {

		return int32VectorCall("VectorStore", 0)
	}
	return nil
}

func (primop *convertIntPrimopT) VectorCall(
	call *cps.CallNodeT,
	inputs []cps.VectorStatusT,
) *cps.VectorCallT {
	if nodeType(call.Inputs[0]) == theInt8Type &&
		call.Outputs[0].Type == theInt32Type && inputs[0].Kind == cps.VectorValue {

		return int32VectorCall("VectorExtend", -1)
	}
	return nil
}

func (primop *binopPrimopT) VectorCall(
	call *cps.CallNodeT,
	inputs []cps.VectorStatusT,
) *cps.VectorCallT {
	if call.Outputs[0].Type != theInt32Type {
		return nil
	}
	if primop.name == "+" {
		for i, input := range inputs {
			if input.Kind == cps.TotalValue && isOperand(inputs[1-i]) {
				vectorCall := int32VectorCall("VectorAccumulate", -1)
				vectorCall.TotalIndex = i
				return vectorCall
			}
		}
	}
	if !(isOperand(inputs[0]) && isOperand(inputs[1]) &&
		(inputs[0].Kind == cps.VectorValue || inputs[1].Kind == cps.VectorValue)) {

		return nil
	}
	switch primop.name {
	case "+":
		return int32VectorCall("VectorAdd", -1)
	case "*":
		return int32VectorCall("VectorMultiply", -1)
	}
	return nil
}

// Whether a value with 'status' can be an input of a vector operation that
// has another input that is a vector (see operandUse).
func isOperand(status cps.VectorStatusT) bool {
	return status.Kind == cps.VectorValue || status.Kind == cps.UniformValue
}
