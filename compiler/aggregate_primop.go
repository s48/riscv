// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/constant"
	"go/types"
	"math/big"
	"math/bits"
	"slices"

	"github.com/s48/transform/backend"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/simplify"
)

// Primops for aggregates (arrays and structs): making them, indexing
// them, copying them, and making composite literals, which include
// slice literals.  The primops for slices and strings are in
// slice_primop.go.

func init() {
	addPrimop(&arrayIndexPrimopT{})
	addPrimop(&fieldPointerPrimopT{})
	addPrimop(&aggregatePartPrimopT{})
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

func (primop *arrayIndexPrimopT) Name() string { return "arrayIndex" }

// An index out of range traps if AddRuntimeChecks is set.
func (primop *arrayIndexPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	if *AddRuntimeChecks {
		return cps.MayTrap
	}
	return 0
}

func (primop *arrayIndexPrimopT) PointerIntoInput(call *cps.CallNodeT, i int) bool {
	return i == 0
}

func (primop *arrayIndexPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.PointsInto(call, 0)
}
func (primop *arrayIndexPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intOut)
}

// If AddRuntimeChecks is not set, or the index is a literal that is in
// range, then the index isn't checked, and arrayIndex(array, index) is
// dataIndex(array, index), which can't trap and so can be moved out of
// loops.
func (primop *arrayIndexPrimopT) Simplify(call *cps.CallNodeT) {
	index := call.Inputs[1]
	isInRange := cps.IsLiteralNode(index) &&
		0 <= valueAsInt(index) &&
		valueAsInt(index) < nodeArrayType(call.Inputs[0]).length
	if *AddRuntimeChecks && !isInRange {
		simplify.DefaultSimplify(call)
		return
	}
	call.Primop = cps.LookupPrimop("dataIndex")
	cps.MarkChanged(call)
}

// arrayIndex(array, index) returns the address of array[index].  An
// index out of range (including a negative one, which is a large
// unsigned value) traps with an ebreak, if AddRuntimeChecks is set.  The
// output may be in the same register as either input, so it is written
// only by the last instruction.
func (primop *arrayIndexPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	array := nodeArrayType(call.Inputs[0])
	index := call.Inputs[1]
	out := call.Outputs[0]
	if *AddRuntimeChecks {
		insts.loadImmediate(array.length, rTemp)
		insts.branch(6, index, rTemp, 8)  // bltu: skip the ebreak if index < length
		insts.iFormat(1, r0, 0, r0, 0x73) // ebreak
	}
	insts.addScaledIndex(call.Inputs[0], index, array.contents.sizeBytes(), out)
}

// out = base + index * elementSize, using rTemp.  'out' is written only
// by the last instruction, so it may be in the same register as either
// input.
func (insts *riscvInstsT) addScaledIndex(
	base any,
	index any,
	elementSize int,
	out any,
) {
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

func (primop *fieldPointerPrimopT) Name() string { return "fieldPointer" }
func (primop *fieldPointerPrimopT) PointerIntoInput(
	call *cps.CallNodeT,
	i int,
) bool {
	return i == 0
}

func (primop *fieldPointerPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.PointsInto(call, 0)
}
func (primop *fieldPointerPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, nil), uses(intOut)
}

// fieldPointer(struct, i) returns the address of the struct's i'th
// field.  'i' is a literal.  A field that is itself an aggregate is
// stored in place, so its address is its value.
func (primop *fieldPointerPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	record, isStruct := nodeAggregateType(call.Inputs[0]).(*nativeStructT)
	if !isStruct {
		panicf("fieldPointer of %v, which is not a struct", call.Inputs[0])
	}
	offset, _ := fieldOffset(record, valueAsInt(call.Inputs[1]))
	insts.addOffset(call.Inputs[0], offset, call.Outputs[0])
}

type aggregatePartPrimopT struct{}

func (primop *aggregatePartPrimopT) Name() string { return "aggregatePart" }
func (primop *aggregatePartPrimopT) PointerIntoInput(
	call *cps.CallNodeT,
	i int,
) bool {
	return i == 0
}

func (primop *aggregatePartPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.PointsInto(call, 0)
}
func (primop *aggregatePartPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, nil), uses(intOut)
}

// aggregatePart(aggregate, offset) returns the aggregate stored in place
// at byte 'offset' in 'aggregate', such as a nested array in a
// composite literal.  The offset is a literal.  As the part is an
// aggregate, its value is its address.
func (primop *aggregatePartPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	insts.addOffset(call.Inputs[0], valueAsInt(call.Inputs[1]), call.Outputs[0])
}

// out = base + offset, using rTemp if the offset does not fit in an
// immediate.  Nothing is done if the offset is zero and 'out' is
// 'base'.
func (insts *riscvInstsT) addOffset(base any, offset int, out any) {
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

func (primop *newPrimopT) Name() string {
	return "new"
}
func (primop *newPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.Allocates
}

func (primop *newPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.AddEdge(graph.Output(call, 0), graph.Object(call), -1, "")
}

// An object on the heap is allocated by the allocateObject routine, and
// is in a0.  One in the frame is zeroed by straight-line stores, when it
// can be in any register, or else by the zeroDoublewords routine, when it
// is in a0 too.
func (primop *newPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if isFrameNew(call) && frameNewIsInline(call) {
		return nil, uses(intOut)
	}
	return nil, uses(argSpec(0, cps.LateRegUse))
}

func (primop *newPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	if !isFrameNew(call) {
		return allocateObjectClobbers(call.Outputs[0].Type.(nativeTypeT).sizeBytes())
	}
	if frameNewIsInline(call) {
		return nil
	}
	return zeroRoutineClobbers()
}

// Whether 'call', a call to 'new', makes an object in the frame: one that
// the escape analysis marks (see backend.FindEscapes), which isn't of size
// zero.  Objects of size zero are all the zero-size object (see
// allocateObject).
func isFrameNew(call *cps.CallNodeT) bool {
	if call.Primop == nil || call.Primop.Name() != "new" {
		return false
	}
	output := call.Outputs[0]
	return output.HasFlag(backend.NoEscapeFlag) &&
		output.Type.(nativeTypeT).sizeBytes() != 0
}

// The number of doublewords in the object that 'call', a call to 'new',
// makes.
func newDoublewords(call *cps.CallNodeT) int {
	return (call.Outputs[0].Type.(nativeTypeT).sizeBytes() + 7) / 8
}

// Whether the frame object that 'call' makes is zeroed by straight-line
// stores.
func frameNewIsInline(call *cps.CallNodeT) bool {
	return newDoublewords(call) <= maxInlineCopies
}

// Allocate an aggregate's data.  Parts that are themselves aggregates
// are stored in place.  An object
// in the frame is zeroed, as one on the heap starts out as zeros, and
// copyTemplate relies on that.
func (primop *newPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	typ := call.Outputs[0].Type.(nativeTypeT)
	if !isAggregate(typ) {
		panicf("new of non-aggregate type %s", typ)
	}
	if !isFrameNew(call) {
		insts.allocateObject(typ.sizeBytes(), objectDescriptor(typ))
		return
	}
	offset, found := insts.generator.frame.objects[call]
	if !found {
		panicf("frame object %s has no place in the frame", call.Outputs[0])
	}
	if frameNewIsInline(call) {
		object := call.Outputs[0]
		insts.addOffset(rStack, offset, object)
		for i := range newDoublewords(call) {
			insts.store(r0, object, i*8)
		}
		return
	}
	insts.addOffset(rStack, offset, rArg0)
	insts.loadImmediate(newDoublewords(call), reg(11))
	insts.callRoutine("zeroDoublewords")
	insts.addOffset(rStack, offset, rArg0) // the routine changed a0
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

func (primop *pointerConversionPrimopT) Name() string { return primop.name }
func (primop *pointerConversionPrimopT) PointerIntoInput(
	call *cps.CallNodeT,
	i int,
) bool {
	return true // the output is the input, with a different type
}

func (primop *pointerConversionPrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.PointsInto(call, 0)
}
func (primop *pointerConversionPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *pointerConversionPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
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

func (primop *copyAggregatePrimopT) Name() string { return "copyAggregate" }
func (primop *copyAggregatePrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
func (primop *copyAggregatePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *copyAggregatePrimopT) InputWritten(call *cps.CallNodeT, i int) bool {
	return i == 0
}

func (primop *copyAggregatePrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.ContentsEscape(call)
}

func copyAggregateSizes(call *cps.CallNodeT) (int, int) {
	typ := nodeAggregateType(call.Inputs[1])
	return typ.sizeBytes(), alignment(typ)
}

func copyAggregateIsInline(call *cps.CallNodeT) bool {
	size, piece := copyAggregateSizes(call)
	return size/piece <= maxInlineCopies
}

func (primop *copyAggregatePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	if copyAggregateIsInline(call) {
		return uses(intIn, intIn), nil
	}
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), nil
}

func (primop *copyAggregatePrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	if copyAggregateIsInline(call) {
		return nil
	}
	return copyRoutineClobbers()
}

func (primop *copyAggregatePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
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
	// copyBytes counts bytes, whatever the aggregate's alignment, and
	// copyDoublewords counts doublewords.
	routine, routinePiece := "copyBytes", 1
	if piece == 8 {
		routine, routinePiece = "copyDoublewords", 8
	}
	insts.loadImmediate(size/routinePiece, reg(12)) // a2 is the count
	insts.callRoutine(routine)
}

// defaultValuePrimopT creates the default value for each of its
// outputs, which are the parts of the value.  For an aggregate this is a
// call to 'new', and for anything else it is a literal, bound to the
// output with 'let'.  A nil pointer or procedure value is a null
// pointer, a nil slice's parts are a null pointer and two zeros, and a
// string is "", whose record is static data.
//
// This is a macro primop, in that its ToCps method does not add a
// call to itself.

type defaultValuePrimopT struct{}

func (primop *defaultValuePrimopT) Name() string {
	return "defaultValue"
}
func (primop *defaultValuePrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *defaultValuePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *defaultValuePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
}

func (primop *defaultValuePrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT) {

	// A value with several parts, such as a slice, has a zero for each.
	for _, result := range resultVars {
		nativeType := convertType(result.Type)
		var call *cps.CallNodeT
		if isAggregate(nativeType) {
			call = cps.MakeCall(cps.LookupPrimop("new"), []*cps.VariableT{result})
		} else {
			// A bool's literal is a constant.Bool; an integer 0 would be
			// rejected wherever the literal is used as a bool.
			var zero any = int64(0)
			if nativeType == theBoolType {
				zero = constant.MakeBool(false)
			}
			value := cps.MakeLiteral(zero, nativeType)
			call = cps.MakeCall(cps.LookupPrimop("let"),
				[]*cps.VariableT{result}, value)
		}
		calls.AppendCall(call)
	}
}

// makeLiteral(k, i1, ..., ik, x, ...) makes a composite literal of
// the output's type.  The arguments contain the non-zero initial
// values within the literal.  Each value 'x' is preceded by the
// nested indexes giving its location in the literal.
//
// This a macro primop that constructs the CPS nodes required to
// construct the actual value at runtime.
//
// ToCps makes a template, the literal's bytes with every input that
// is a constant in place and zeros elsewhere, and puts it in the
// output's "template" flag.  It then allocates the literal with
// 'new', copies the template into it with 'copyTemplate', and stores
// each other input with 'initialize', or, for an aggregate, copies it
// into place with 'aggregatePart' and 'copyAggregate'.  initialize's
// simplifier moves values that become constants into the template, so
// which values are stored is only settled once simplification is
// done.
//
// Arrays, slices, and structs are made.  A slice literal's data is an
// array literal, whose length is one more than the largest first index,
// and the slice's parts are its address and its length, twice.  The
// front end makes nested array and struct literals in place, as values
// with longer paths, and gives a value with several parts, such as a
// slice, as a value for each part, whose path ends with the part's
// index.
type makeLiteralPrimopT struct{}

func (primop *makeLiteralPrimopT) Name() string {
	return "makeLiteral"
}
func (primop *makeLiteralPrimopT) Simplify(call *cps.CallNodeT) {}
func (primop *makeLiteralPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *makeLiteralPrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
}

func (primop *makeLiteralPrimopT) ToCps(
	args []cps.NodeT,
	resultVars []*cps.VariableT,
	calls *cps.CallsT) {

	paths := [][]int{}
	values := []cps.NodeT{}
	for i := 0; i < len(args); {
		k := valueAsInt(args[i])
		path := make([]int, k)
		for j, index := range args[i+1 : i+1+k] {
			path[j] = valueAsInt(index)
		}
		paths = append(paths, path)
		values = append(values, args[i+1+k])
		i += k + 2
	}
	if len(resultVars) == 3 {
		// A slice, whose first part is a pointer to its elements.
		length := 0
		for _, path := range paths {
			length = max(length, path[0]+1)
		}
		elemType := resultVars[0].Type.(*types.Pointer).Elem()
		arrayType := types.NewArray(elemType, int64(length))
		array := cps.MakeVariable("v", arrayType)
		buildAggregate(array, convertType(arrayType), paths, values, calls)
		calls.BuildVarCall("aggregateToPointer", resultVars[0], array)
		lengthNode := cps.MakeLiteral(int64(length), types.Typ[types.Int])
		calls.BuildVarCall("let", resultVars[1], lengthNode)
		calls.BuildVarCall("let", resultVars[2], cps.CopyNodeTree(lengthNode))
		return
	}
	result := resultVars[0]
	switch typ := convertType(result.Type).(type) {
	case *nativeArrayT:
		buildAggregate(result, typ, paths, values, calls)
	case *nativeStructT:
		buildAggregate(result, typ, paths, values, calls)
	default:
		panicf("makeLiteral of unsupported type %s", typ)
	}
}

// Makes the aggregate 'result', with
// values[j] in the field at paths[j], a path of field indexes into
// nested aggregates.  Fields that are not given are zero.
func buildAggregate(
	result *cps.VariableT,
	typ nativeTypeT,
	paths [][]int,
	values []cps.NodeT,
	calls *cps.CallsT) {

	// Padded to a whole number of doublewords, as allocated.
	template := make([]byte, (typ.sizeBytes()+7)&^7)
	fieldTypes := map[int]nativeTypeT{}
	calls.BuildVarCall("new", result)
	calls.BuildNoOutputCall("copyTemplate", result)
	for j, value := range values {
		offset, fieldType := pathOffset(typ, paths[j])
		if isAggregate(fieldType) {
			partType := goNodeType(value) // a string may be a literal
			part := cps.MakeVariable("v", partType)
			calls.BuildVarCall("aggregatePart", part, result, offset)
			calls.BuildNoOutputCall("copyAggregate", part, value)
		} else if !putInTemplate(template, offset, fieldType, value) {
			fieldTypes[offset] = fieldType
			calls.BuildNoOutputCall("initialize", result, offset, value)
		}
	}
	result.Flags[templateFlag] = template
	result.Flags[fieldTypesFlag] = fieldTypes
}

// The offset and type of the field at 'path' in 'typ', a path of
// field indexes into nested aggregates.
func pathOffset(typ nativeTypeT, path []int) (int, nativeTypeT) {
	offset := 0
	fieldType := typ
	for _, index := range path {
		if numFields(fieldType) <= index {
			panicf("makeLiteral index %d is out of range for %s", index, fieldType)
		}
		fieldStart, nextType := fieldOffset(fieldType, index)
		offset += fieldStart
		fieldType = nextType
	}
	return offset, fieldType
}

// The offset and type of an aggregate's i'th field.  An array's fields
// are its elements, a slice's are its data pointer, length, and
// capacity, and a string's are its data pointer and length.
func fieldOffset(typ nativeTypeT, i int) (int, nativeTypeT) {
	switch typ := typ.(type) {
	case *nativeStringT:
		if i == 0 {
			return sliceData, &nativePointerT{theUint8Type}
		}
		return sliceLength, theInt64Type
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

// The number of fields fieldOffset accepts.
func numFields(typ nativeTypeT) int {
	switch typ := typ.(type) {
	case *nativeArrayT:
		return typ.length
	case *nativeSliceT:
		return 3
	case *nativeStringT:
		return 2
	case *nativeStructT:
		return typ.numFields()
	}
	panicf("%s has no fields", typ)
	return 0
}

// The flag on a composite literal's variable that holds its template.
// A template is never changed once it is in a flag, as copying a
// variable copies its flags, and so two variables may share one.
// Adding a value makes a new template.
const templateFlag = "template"

// The flag on a composite literal's variable that maps the offset of
// each value stored by 'initialize' to the type of the field there.
// A constant value may have a larger type than its field.
const fieldTypesFlag = "fieldTypes"

func initializeFieldType(call *cps.CallNodeT) nativeTypeT {
	vart := call.Inputs[0].(*cps.ReferenceNodeT).Variable
	return vart.Flags[fieldTypesFlag].(map[int]nativeTypeT)[valueAsInt(call.Inputs[1])]
}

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
func putInTemplate(
	template []byte,
	offset int,
	typ nativeTypeT,
	value cps.NodeT,
) bool {
	literal, isLiteral := value.(*cps.LiteralNodeT)
	if !isLiteral {
		return false
	}
	return putConstantInTemplate(template, offset, typ, literal.Constant())
}

// Puts the bytes of 'value', a constant of type 'typ', at 'offset' in
// 'template'.  Returns false if 'value' is not a boolean or integer.
func putConstantInTemplate(
	template []byte,
	offset int,
	typ nativeTypeT,
	value constant.Value,
) bool {
	if isAggregate(typ) {
		return false
	}
	var bits uint64
	switch constant.Val(value).(type) {
	case bool:
		if constant.BoolVal(value) {
			bits = 1
		}
	case int64, *big.Int:
		bits = uint64(constantAsInt(value))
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
// few near the start are copied by straight-line code, and others by
// the copyDoublewords library routine.  Either way the aggregate is in
// a0 and the template's address is put in a1.
type copyTemplatePrimopT struct{}

func (primop *copyTemplatePrimopT) Name() string { return "copyTemplate" }
func (primop *copyTemplatePrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}
func (primop *copyTemplatePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *copyTemplatePrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
}

// The offsets of the template's doublewords that are not zero.
func templateCopies(call *cps.CallNodeT) []int {
	template := literalTemplate(call.Inputs[0])
	offsets := []int{}
	for offset := 0; offset < len(template); offset += 8 {
		if slices.ContainsFunc(template[offset:offset+8],
			func(b byte) bool { return b != 0 }) {

			cps.Push(&offsets, offset)
		}
	}
	return offsets
}

// Whether the copies are done by straight-line code.  The offsets are
// immediates there, so the last one has to fit in 12 bits.
func copiesAreInline(copies []int) bool {
	return len(copies) <= maxInlineCopies && signedLen(copies[len(copies)-1]) <= 12
}

func (primop *copyTemplatePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	if len(templateCopies(call)) == 0 {
		return uses(nil), nil
	}
	return uses(argSpec(0, cps.EarlyRegUse)), nil
}

func (primop *copyTemplatePrimopT) ClobberedRegisters(
	call *cps.CallNodeT,
) []cps.RegisterT {
	copies := templateCopies(call)
	if len(copies) == 0 {
		return nil
	}
	if copiesAreInline(copies) {
		// a0 is not changed, but the register allocator requires fixed
		// inputs' registers to be clobbered; see checkFixedRegisters in
		// transform/regs/reg_alloc.go.
		return []cps.RegisterT{reg(10), reg(11)}
	}
	return copyRoutineClobbers()
}

func (primop *copyTemplatePrimopT) generate(
	insts *riscvInstsT,
	call *cps.CallNodeT,
) {
	copies := templateCopies(call)
	if len(copies) == 0 {
		return
	}
	template := literalTemplate(call.Inputs[0])
	dest, src := reg(10), reg(11)
	insts.loadDataAddress(template, src)
	if copiesAreInline(copies) {
		for _, offset := range copies {
			insts.load(src, offset, rTemp)
			insts.store(rTemp, dest, offset)
		}
		return
	}
	insts.loadImmediate(len(template)/8, reg(12)) // a2 is the count
	insts.callRoutine("copyDoublewords")
}

// initialize(aggregate, offset, value) stores 'value', which is not an
// aggregate, at byte 'offset' in the newly made composite literal
// 'aggregate'.  The offset is a literal.  A value that is a constant
// goes in the literal's template instead, and the call is removed.
type initializePrimopT struct{}

func (primop *initializePrimopT) Name() string { return "initialize" }
func (primop *initializePrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	return cps.WritesState
}

func (primop *initializePrimopT) Simplify(call *cps.CallNodeT) {
	ref := call.Inputs[0].(*cps.ReferenceNodeT)
	template := literalTemplate(ref)
	value := call.Inputs[2]
	if template != nil && cps.IsLiteralNode(value) {
		template = slices.Clone(template)
		offset := valueAsInt(call.Inputs[1])
		if putInTemplate(template, offset, initializeFieldType(call), value) {
			ref.Variable.Flags[templateFlag] = template
			cps.RemoveCall(call)
			return
		}
	}
	simplify.DefaultSimplify(call)
}

// The value is stored, and so kept if it is a pointer.
func (primop *initializePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return i == 2
}

func (primop *initializePrimopT) AddEscapeEdges(
	graph *backend.EscapeGraphT,
	call *cps.CallNodeT,
) {
	graph.Stored(call, 2)
}

func (primop *initializePrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn, nil, intIn), nil
}

// The store is the size of the field, as a constant value may have a
// larger type.
func (primop *initializePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	address := any(call.Inputs[0])
	offset := valueAsInt(call.Inputs[1])
	if 12 < signedLen(offset) {
		insts.loadImmediate(offset, rTemp)
		insts.rFormat(0, rTemp, address, 0, rTemp, 0x33) // add
		address, offset = rTemp, 0
	}
	insts.storeSized(call.Inputs[2], address, offset,
		initializeFieldType(call).sizeBytes())
}
