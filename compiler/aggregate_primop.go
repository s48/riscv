// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/constant"
	"go/types"
	"math/big"
	"math/bits"
	"slices"

	"github.com/s48/transform/cps"
)

// Primops for aggregates (arrays, slices, and structs): making
// them, indexing them, copying them, and making composite literals.
// The primops that only slices have are in slice_primop.go.

func init() {
	addPrimop(&arrayIndexPrimopT{})
	addPrimop(&fieldPointerPrimopT{})
	addPrimop(&newPrimopT{})
	addPrimop(&makeLiteralPrimopT{})
	addPrimop(&initializePrimopT{})
	addPrimop(&copyTemplatePrimopT{})
	addPrimop(&copyAggregatePrimopT{})
	addPrimop(&pointerConversionPrimopT{"pointerToAggregate"})
	addPrimop(&pointerConversionPrimopT{"aggregateToPointer"})
	addPrimop(&defaultValuePrimopT{})
}

type arrayIndexPrimopT struct{}

func (primop *arrayIndexPrimopT) Name() string                 { return "arrayIndex" }
func (primop *arrayIndexPrimopT) SideEffects() bool            { return false }
func (primop *arrayIndexPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *arrayIndexPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *arrayIndexPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intOut)
}

// arrayIndex(array, index) returns the address of array[index].  An
// index out of range (including a negative one, which is a large
// unsigned value) traps with an ebreak.  The output may be in the same
// register as either input, so it is written only by the last
// instruction.
func (primop *arrayIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	array := nodeArrayType(call.Inputs[0])
	index := call.Inputs[1]
	out := call.Outputs[0]
	insts.loadImmediate(array.length, rTemp)
	insts.branch(6, index, rTemp, 8)  // bltu: skip the ebreak if index < length
	insts.iFormat(1, r0, 0, r0, 0x73) // ebreak
	insts.addScaledIndex(call.Inputs[0], index, array.contents.sizeBytes(), out)
}

// out = base + index * elementSize, using rTemp.  'out' is written only
// by the last instruction, so it may be in the same register as either
// input.
func (insts *riscvInstsT) addScaledIndex(base any, index any, elementSize int, out any) {
	if elementSize == 1 {
		insts.rFormat(0, index, base, 0, out, 0x33) // add
		return
	}
	if bits.OnesCount(uint(elementSize)) == 1 {
		shift := bits.TrailingZeros(uint(elementSize))
		insts.iFormat(shift, index, 1, rTemp, 0x13) // slli
	} else {
		// An element that is itself an array may be any size.
		insts.loadImmediate(elementSize, rTemp)
		insts.rFormat(0x01, rTemp, index, 0, rTemp, 0x33) // mul
	}
	insts.rFormat(0, rTemp, base, 0, out, 0x33) // add
}

type fieldPointerPrimopT struct{}

func (primop *fieldPointerPrimopT) Name() string                 { return "fieldPointer" }
func (primop *fieldPointerPrimopT) SideEffects() bool            { return false }
func (primop *fieldPointerPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *fieldPointerPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0
}
func (primop *fieldPointerPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, nil), uses(intOut)
}

// fieldPointer(struct, i) returns the address of the struct's i'th
// field.  'i' is a literal.  A field that is itself an aggregate is
// stored in place, so its address is its value.
func (primop *fieldPointerPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	record, isStruct := nodeAggregateType(call.Inputs[0]).(*nativeStructT)
	if !isStruct {
		panicf("fieldPointer of %v, which is not a struct", call.Inputs[0])
	}
	offset, _ := fieldOffset(record, valueAsInt(call.Inputs[1]))
	base := call.Inputs[0]
	out := call.Outputs[0]
	if signedLen(offset) <= 12 {
		if offset != 0 || regNumber(base) != regNumber(out) {
			insts.addImm(base, out, offset)
		}
		return
	}
	insts.loadImmediate(offset, rTemp)
	insts.rFormat(0, rTemp, base, 0, out, 0x33) // add
}

type newPrimopT struct{}

func (primop *newPrimopT) Name() string                 { return "new" }
func (primop *newPrimopT) SideEffects() bool            { return false }
func (primop *newPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *newPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, uses(intOut)
}

// Allocate an aggregate's data.  Parts that are themselves aggregates
// are stored in place.
func (primop *newPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	typ := call.Outputs[0].Type.(nativeTypeT)
	if !isAggregate(typ) {
		panicf("new of non-aggregate type %s", typ)
	}
	insts.allocate(call.Outputs[0], typ.sizeBytes())
}

// The native type of a reference or literal.
func nodeType(node cps.NodeT) nativeTypeT {
	switch node := node.(type) {
	case *cps.ReferenceNodeT:
		return node.Variable.Type.(nativeTypeT)
	case *cps.LiteralNodeT:
		return node.Type.(nativeTypeT)
	}
	panicf("node %v has no type", node)
	return nil
}

func nodeAggregateType(node cps.NodeT) nativeTypeT {
	typ := nodeType(node)
	if !isAggregate(typ) {
		panicf("%v is not an aggregate", node)
	}
	return typ
}

func nodeArrayType(node cps.NodeT) *nativeArrayT {
	array, isArray := nodeAggregateType(node).(*nativeArrayT)
	if !isArray {
		panicf("%v is not an array", node)
	}
	return array
}

// An aggregate's value is a pointer to its data, so a pointer to an
// aggregate has the same bits as the aggregate.  These primops change
// only the type: pointerToAggregate is '*p', and aggregateToPointer is
// '&x', when the pointer's contents is an aggregate.  The move can
// later be removed by having the register allocator give the input and
// output the same register.
type pointerConversionPrimopT struct {
	name string
}

func (primop *pointerConversionPrimopT) Name() string                 { return primop.name }
func (primop *pointerConversionPrimopT) SideEffects() bool            { return false }
func (primop *pointerConversionPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *pointerConversionPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return true // the output is the input, with a different type
}
func (primop *pointerConversionPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *pointerConversionPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	if regNumber(call.Inputs[0]) != regNumber(call.Outputs[0]) {
		insts.move(call.Inputs[0], call.Outputs[0])
	}
}

// copyAggregate(dest, src) copies the aggregate 'src' into 'dest'.
// Small ones are copied by straight-line code, in pieces as large as
// their alignment allows.  Larger ones are copied by a library
// routine; see library.go.
type copyAggregatePrimopT struct{}

// The largest number of pieces copied by straight-line code.
const maxInlineCopies = 8

func (primop *copyAggregatePrimopT) Name() string                 { return "copyAggregate" }
func (primop *copyAggregatePrimopT) SideEffects() bool            { return true }
func (primop *copyAggregatePrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *copyAggregatePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

func copyAggregateSizes(call *cps.CallNodeT) (int, int) {
	typ := nodeAggregateType(call.Inputs[1])
	return typ.sizeBytes(), alignment(typ)
}

func copyAggregateIsInline(call *cps.CallNodeT) bool {
	size, piece := copyAggregateSizes(call)
	return size/piece <= maxInlineCopies
}

func (primop *copyAggregatePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if copyAggregateIsInline(call) {
		return uses(intIn, intIn), nil
	}
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), nil
}

func (primop *copyAggregatePrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	if copyAggregateIsInline(call) {
		return nil
	}
	return copyRoutineClobbers()
}

func (primop *copyAggregatePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	dest := call.Inputs[0]
	src := call.Inputs[1]
	size, piece := copyAggregateSizes(call)
	if copyAggregateIsInline(call) {
		for offset := 0; offset < size; offset += piece {
			insts.loadSized(src, offset, rTemp, piece, false)
			insts.storeSized(rTemp, dest, offset, piece)
		}
		return
	}
	routine := "copyBytes"
	if piece == 8 {
		routine = "copyDoublewords"
	}
	insts.loadImmediate(size/piece, reg(12)) // a2 is the count
	insts.callRoutine(routine)
}

// defaultValuePrimopT creates the default value for its output.  For
// non-heap types this is a literal (bound to a variable via 'let'),
// for heap types it is a call to 'new'.
//
// This is a macro primop, in that its ToCps method does not add a
// call to itself.

type defaultValuePrimopT struct{}

func (primop *defaultValuePrimopT) Name() string                 { return "defaultValue" }
func (primop *defaultValuePrimopT) SideEffects() bool            { return false }
func (primop *defaultValuePrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *defaultValuePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *defaultValuePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *defaultValuePrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT) {

	nativeType := convertType(resultVars[0].Type)
	var call *cps.CallNodeT
	if isAggregate(nativeType) {
		call = cps.MakeCall(cps.LookupPrimop("new"), resultVars)
	} else {
		value := cps.MakeLiteral(int64(0), nativeType)
		call = cps.MakeCall(cps.LookupPrimop("let"), resultVars, value)
	}
	calls.AppendCall(call)
}

// makeLiteral(x0, x1, ...) makes a composite literal, of the output's
// type, whose contents are the inputs.  It is a macro primop.  ToCps
// makes a template, the literal's bytes with every input that is a
// constant in place and zeros elsewhere, and puts it in the output's
// "template" flag.  It then allocates the literal with 'new', copies
// the template into it with 'copyTemplate', and stores each input that
// is not a constant with 'initialize'.  initialize's simplifier moves
// values that become constants into the template, so which values are
// copied is only settled once simplification is done.
//
// Arrays and slices are made.  A slice literal's data is an array
// literal.  Keyed elements are not handled, and nested literals are
// made separately and copied into place.
type makeLiteralPrimopT struct{}

func (primop *makeLiteralPrimopT) Name() string                 { return "makeLiteral" }
func (primop *makeLiteralPrimopT) SideEffects() bool            { return false }
func (primop *makeLiteralPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *makeLiteralPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *makeLiteralPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {}

func (primop *makeLiteralPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT) {

	result := resultVars[0]
	switch typ := convertType(result.Type).(type) {
	case *nativeArrayT:
		if typ.length < len(args) {
			panicf("makeLiteral has %d inputs for %s", len(args), typ)
		}
		buildAggregate(result, typ, args, calls)
	case *nativeSliceT:
		elemType := result.Type.Underlying().(*types.Slice).Elem()
		arrayType := types.NewArray(elemType, int64(len(args)))
		array := cps.MakeVariable("v", arrayType)
		buildAggregate(array, convertType(arrayType), args, calls)
		data := cps.MakeVariable("v", types.NewPointer(arrayType))
		calls.BuildVarCall("aggregateToPointer", data, array)
		length := cps.MakeLiteral(int64(len(args)), types.Typ[types.Int])
		buildSlice(result, cps.MakeReferenceNode(data), length, cps.CopyNodeTree(length), calls)
	default:
		panicf("makeLiteral of unsupported type %s", typ)
	}
}

// Makes the aggregate 'result', of native type 'typ', with field i set to
// fields[i].  Fields that are constants go in the template.
func buildAggregate(result *cps.VariableT, typ nativeTypeT, fields []cps.NodeT, calls *cps.CallsT) {
	// Padded to a whole number of doublewords, as allocated.
	template := make([]byte, (typ.sizeBytes()+7)&^7)
	calls.BuildVarCall("new", result)
	calls.BuildNoOutputCall("copyTemplate", result)
	for i, field := range fields {
		offset, fieldType := fieldOffset(typ, i)
		if !putInTemplate(template, offset, fieldType, field) {
			calls.BuildNoOutputCall("initialize", result, offset, field)
		}
	}
	result.Flags[templateFlag] = template
}

// The offset and type of an aggregate's i'th field.  An array's fields
// are its elements, and a slice's are its data pointer, length, and
// capacity.
func fieldOffset(typ nativeTypeT, i int) (int, nativeTypeT) {
	switch typ := typ.(type) {
	case *nativeArrayT:
		return i * typ.contents.sizeBytes(), typ.contents
	case *nativeSliceT:
		if i == 0 {
			return sliceData, &nativePointerT{typ.contents}
		}
		return []int{sliceData, sliceLength, sliceCapacity}[i], theInt64Type
	case *nativeStructT:
		field := typ.field(i)
		return field.offset, field.typ
	}
	panicf("%s has no fields", typ)
	return 0, nil
}

// The type of the field at 'offset' in an aggregate of type 'typ'.
func fieldTypeAt(typ nativeTypeT, offset int) nativeTypeT {
	switch typ := typ.(type) {
	case *nativeArrayT:
		return typ.contents
	case *nativeSliceT:
		_, fieldType := fieldOffset(typ, offset/8)
		return fieldType
	case *nativeStructT:
		// Fields of size zero share their offset with the next field.
		for i := range typ.numFields() {
			field := typ.field(i)
			if field.offset == offset && 0 < field.typ.sizeBytes() {
				return field.typ
			}
		}
	}
	panicf("%s has no field at offset %d", typ, offset)
	return nil
}

// The flag on a composite literal's variable that holds its template.
// A template is never changed once it is in a flag, as copying a
// variable copies its flags, and so two variables may share one.
// Adding a value makes a new template.
const templateFlag = "template"

func literalTemplate(node cps.NodeT) []byte {
	ref, isRef := node.(*cps.ReferenceNodeT)
	if !isRef {
		return nil
	}
	template, _ := ref.Variable.Flags[templateFlag].([]byte)
	return template
}

// Puts 'value' in 'template' at 'offset', if it is a constant of a type
// that can go there, and returns whether it did.
func putInTemplate(template []byte, offset int, typ nativeTypeT, value cps.NodeT) bool {
	literal, isLiteral := value.(*cps.LiteralNodeT)
	if !isLiteral || isAggregate(typ) {
		return false
	}
	var bits uint64
	switch constant.Val(literal.Constant()).(type) {
	case bool:
		if constant.BoolVal(literal.Constant()) {
			bits = 1
		}
	case int64, *big.Int:
		bits = uint64(valueAsInt(literal))
	default:
		return false
	}
	for i := 0; i < typ.sizeBytes(); i++ {
		template[offset+i] = byte(bits >> (8 * i))
	}
	return true
}

// copyTemplate(aggregate) copies the template of the newly made
// composite literal 'aggregate' into it.  The template is in the
// read-only data after the code.  Only the doublewords that are not
// zero need to be copied, as the aggregate starts out as zeros.  A
// few are copied by straight-line code, and more by the copyDoublewords
// library routine.  Either way the aggregate is in a0 and the
// template's address is put in a1.
type copyTemplatePrimopT struct{}

func (primop *copyTemplatePrimopT) Name() string                 { return "copyTemplate" }
func (primop *copyTemplatePrimopT) SideEffects() bool            { return true }
func (primop *copyTemplatePrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *copyTemplatePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}

// The offsets of the template's doublewords that are not zero.
func templateCopies(call *cps.CallNodeT) []int {
	template := literalTemplate(call.Inputs[0])
	offsets := []int{}
	for offset := 0; offset < len(template); offset += 8 {
		if slices.ContainsFunc(template[offset:offset+8], func(b byte) bool { return b != 0 }) {
			cps.Push(&offsets, offset)
		}
	}
	return offsets
}

func copyTemplateIsInline(call *cps.CallNodeT) bool {
	return len(templateCopies(call)) <= maxInlineCopies
}

func (primop *copyTemplatePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if len(templateCopies(call)) == 0 {
		return uses(nil), nil
	}
	return uses(argSpec(0, cps.EarlyRegUse)), nil
}

func (primop *copyTemplatePrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	copies := templateCopies(call)
	if len(copies) == 0 {
		return nil
	}
	if len(copies) <= maxInlineCopies {
		// a0 is not changed, but the register allocator requires fixed
		// inputs' registers to be clobbered; see checkFixedRegisters in
		// transform/cps/reg_alloc.go.
		return []cps.RegisterT{reg(10), reg(11)}
	}
	return copyRoutineClobbers()
}

func (primop *copyTemplatePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	copies := templateCopies(call)
	if len(copies) == 0 {
		return
	}
	template := literalTemplate(call.Inputs[0])
	dest, src := reg(10), reg(11)
	insts.loadDataAddress(template, src)
	if len(copies) <= maxInlineCopies {
		for _, offset := range copies {
			insts.load(src, offset, rTemp)
			insts.store(rTemp, dest, offset)
		}
		return
	}
	insts.loadImmediate(len(template)/8, reg(12)) // a2 is the count
	insts.callRoutine("copyDoublewords")
}

// initialize(aggregate, offset, value) stores 'value' at byte 'offset'
// in the newly made composite literal 'aggregate'.  The offset is a
// literal.  A value that is itself an aggregate is copied into place.
// A value that is a constant goes in the literal's template instead,
// and the call is removed.
type initializePrimopT struct{}

func (primop *initializePrimopT) Name() string      { return "initialize" }
func (primop *initializePrimopT) SideEffects() bool { return true }

func (primop *initializePrimopT) Simplify(call *cps.CallNodeT) {
	ref := call.Inputs[0].(*cps.ReferenceNodeT)
	template := literalTemplate(ref)
	if template != nil {
		template = slices.Clone(template)
		offset := valueAsInt(call.Inputs[1])
		value := call.Inputs[2]
		fieldType := fieldTypeAt(nodeAggregateType(ref), offset)
		if putInTemplate(template, offset, fieldType, value) {
			ref.Variable.Flags[templateFlag] = template
			cps.RemoveCall(call)
			return
		}
	}
	cps.DefaultSimplify(call)
}

// A value that is an aggregate is copied, but any other value is stored,
// and so kept if it is a pointer.
func (primop *initializePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return i == 2 && !isAggregate(nodeType(call.Inputs[2]))
}

func (primop *initializePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, nil, intIn), nil
}

func (primop *initializePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	address := any(call.Inputs[0])
	offset := valueAsInt(call.Inputs[1])
	value := call.Inputs[2]
	typ := nodeType(value)
	size := typ.sizeBytes()
	if !isAggregate(typ) {
		if 12 < signedLen(offset) {
			insts.loadImmediate(offset, rTemp)
			insts.rFormat(0, rTemp, address, 0, rTemp, 0x33) // add
			address, offset = rTemp, 0
		}
		insts.storeSized(value, address, offset, size)
		return
	}
	// rTemp holds the pieces, so the offsets have to fit.
	piece := alignment(typ)
	if maxInlineCopies < size/piece || 12 < signedLen(offset+size) {
		panicf("initialize of %s at offset %d is not supported", typ, offset)
	}
	for at := 0; at < size; at += piece {
		insts.loadSized(value, at, rTemp, piece, false)
		insts.storeSized(rTemp, address, offset+at, piece)
	}
}
