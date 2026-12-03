// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/types/typeutil"

	"github.com/s48/transform/cps"
)

func convertTypes(call *cps.CallNodeT) {
	for _, vart := range call.Outputs {
		if vart != nil && vart.Type != nil {
			vart.Type = convertType(vart.Type)
		}
	}
	for _, input := range call.Inputs {
		if cps.IsLiteralNode(input) {
			node := input.(*cps.LiteralNodeT)
			if node.Type == nil {
				panic("literal has nil type")
			}
			_, converted := node.Type.(nativeTypeT)
			if !converted {
				node.Type = convertType(node.Type)
			}
		}
	}
	for _, next := range call.Next {
		convertTypes(next)
	}
}

var basicTypes = map[types.BasicKind]nativeTypeT{
	types.Bool:          theBoolType,
	types.UntypedBool:   theBoolType,
	types.UntypedInt:    theInt64Type,
	types.Int8:          theInt8Type,
	types.Uint8:         theUint8Type,
	types.Int16:         theInt16Type,
	types.Uint16:        theUint16Type,
	types.Int32:         theInt32Type,
	types.Uint32:        theUint32Type,
	types.Int:           theInt64Type,
	types.Int64:         theInt64Type,
	types.Uint:          theUint64Type,
	types.Uint64:        theUint64Type,
	types.String:        theStringType,
	types.UntypedString: theStringType,
}

// The Go types that have been converted, keyed by type identity, so
// that identical types, wherever they are written, are converted once to
// the same native type.  A named struct is put here before its fields'
// types are converted, so that a recursive type, or mutually recursive
// ones, find it.  Any other named type is 'converting' here while it is
// being converted.
var typeCache typeutil.Map

var converting = new(int) // a marker, not a native type

// Called at the start of each compilation.
func resetTypeCache() {
	typeCache = typeutil.Map{}
}

// The parts of a value of the Go type 'typ', the types of the CPS
// values that represent it (see front.FrontEndT).  A slice has three:
// the address of its first element, its length, and its capacity (see
// nativeSliceT).  Every other type has one part, the type itself.
func valueParts(typ types.Type) []types.Type {
	slice, isSlice := typ.Underlying().(*types.Slice)
	if !isSlice {
		return []types.Type{typ}
	}
	intType := types.Typ[types.Int]
	return []types.Type{types.NewPointer(slice.Elem()), intType, intType}
}

func convertType(goType types.Type) nativeTypeT {
	cached := typeCache.At(goType)
	if cached == converting {
		panicf("recursive type %s is not supported", goType)
	}
	if cached != nil {
		return cached.(nativeTypeT)
	}
	native := convertNewType(goType)
	typeCache.Set(goType, native)
	return native
}

// Converts a type that is not in the cache.
func convertNewType(rawGoType types.Type) nativeTypeT {
	switch goType := rawGoType.(type) {
	case *types.Basic:
		nativeType, found := basicTypes[goType.Kind()]
		if found {
			return nativeType
		}
		panicf("can't convert Go type '%s'", goType)
	case *types.Tuple:
		native := &nativeTupleT{make([]nativeTypeT, goType.Len())}
		for i := range goType.Len() {
			native.contents[i] = convertType(goType.At(i).Type())
		}
		return native
	case *types.Pointer:
		return &nativePointerT{convertType(goType.Elem())}
	case *types.Array:
		return &nativeArrayT{convertType(goType.Elem()), int(goType.Len())}
	case *types.Slice:
		return &nativeSliceT{convertType(goType.Elem())}
	case *types.Alias:
		return convertType(types.Unalias(goType))
	case *types.Named:
		return convertNamed(goType)
	case *types.Struct:
		return &nativeStructT{fields: convertFields(goType)}
	case *types.Signature:
		return theProcType
	default:
		panicf("Can't convert Go type: '%s' with type %T", goType, goType)
	}
	return nil
}

// Go's built-in error type.  There are no interfaces, so an error is
// represented as what the compiler's errors.New returns (see
// runtime/std/errors): a pointer to a record whose first field is the
// message.  The front end allows Error methods only in the errors
// package (see its error.go), so New is the only way to make an error,
// and an error's message is the string at the start of the record.
var errorType = types.Universe.Lookup("error").Type()

// The native type of an error, the same as that of a pointer to the
// errors package's errorString.
func errorNativeType() nativeTypeT {
	message := types.NewField(token.NoPos, nil, "s", types.Typ[types.String], false)
	return convertType(types.NewPointer(types.NewStruct([]*types.Var{message}, nil)))
}

// A named type, which is not in the cache yet.
func convertNamed(named *types.Named) nativeTypeT {
	if named.TypeArgs().Len() != 0 || named.TypeParams().Len() != 0 {
		panicf("generic type %s is not supported", named)
	}
	if types.Identical(named, errorType) {
		return errorNativeType()
	}
	goStruct, isStruct := named.Underlying().(*types.Struct)
	if !isStruct {
		typeCache.Set(named, converting)
		return convertType(named.Underlying())
	}
	record := &nativeStructT{name: named.Obj().Name()}
	typeCache.Set(named, record)
	record.fields = convertFields(goStruct)
	return record
}

// The fields' names and types.  Their offsets are found by layout(),
// once all of the types they refer to have been converted.
func convertFields(goStruct *types.Struct) []structFieldT {
	fields := make([]structFieldT, goStruct.NumFields())
	for i := range fields {
		field := goStruct.Field(i)
		fields[i] = structFieldT{name: field.Name(), typ: convertType(field.Type())}
	}
	return fields
}

//----------------------------------------------------------------
// Native types

// Aggregates (arrays and structs) are referred to by pointers to their
// data, and are stored in place in other aggregates.  Slices and
// strings are not aggregates: a slice is its parts, which are stored in
// place (see nativeSliceT), and a string is a pointer to its record,
// which is stored like any other pointer (see nativeStringT).
func isAggregate(typ nativeTypeT) bool {
	kind := typ.kind()
	return kind == arrayType || kind == structType
}

// Whether a value of type 'typ' is a pointer to a string's record.
func isRecordPointer(typ nativeTypeT) bool {
	return typ.kind() == stringType
}

// The size of the heap object that 'new' makes for a value of type
// 'typ': an aggregate's data, or a string's record.
func objectSize(typ nativeTypeT) int {
	if typ.kind() == stringType {
		return stringRecordSize
	}
	return typ.sizeBytes()
}

// The alignment of a value's data.
func alignment(typ nativeTypeT) int {
	switch typ := typ.(type) {
	case *nativeArrayT:
		return alignment(typ.contents)
	case *nativeSliceT, *nativeStringT:
		return 8
	case *nativeStructT:
		return typ.alignment()
	}
	return max(1, typ.sizeBytes())
}

type nativeTypeKindT int

const (
	boolType = iota
	int8Type
	uint8Type
	int16Type
	uint16Type
	int32Type
	uint32Type
	int64Type
	uint64Type
	pointerType
	arrayType
	sliceType
	stringType
	structType
	tupleType // only used for return values
	procType
)

type nativeTypeT interface {
	kind() nativeTypeKindT
	// The size of the value's data.  For a value that refers to a
	// heap object (an aggregate) this is the object's size; the
	// reference itself is always a pointer.  A slice's or a string's
	// value is the pointer to its record, so its size is the
	// pointer's.
	sizeBytes() int

	// Implement the types.Type interface.
	Underlying() types.Type
	String() string
}

type atomicTypeT struct {
	nativeKind nativeTypeKindT
	name       string
	size       int
}

func (atomic *atomicTypeT) kind() nativeTypeKindT  { return atomic.nativeKind }
func (atomic *atomicTypeT) sizeBytes() int         { return atomic.size }
func (atomic *atomicTypeT) Underlying() types.Type { return atomic }
func (atomic *atomicTypeT) String() string         { return atomic.name }

// For cps.IntegerTypeT.  Bool is atomic too, but its literals are not
// integers, so they are never wrapped.
func (atomic *atomicTypeT) IntegerSize() (int, bool) {
	return atomic.size, isSignedType(atomic)
}

var theBoolType = &atomicTypeT{boolType, "bool", 1}
var theInt8Type = &atomicTypeT{int8Type, "int8", 1}
var theUint8Type = &atomicTypeT{uint8Type, "uint8", 1}
var theInt16Type = &atomicTypeT{int16Type, "int16", 2}
var theUint16Type = &atomicTypeT{uint16Type, "uint16", 2}
var theInt32Type = &atomicTypeT{int32Type, "int32", 4}
var theUint32Type = &atomicTypeT{uint32Type, "uint32", 4}
var theInt64Type = &atomicTypeT{int64Type, "int64", 8}
var theUint64Type = &atomicTypeT{uint64Type, "uint64", 8}

type nativePointerT struct {
	contents nativeTypeT
}

func (pointer *nativePointerT) kind() nativeTypeKindT  { return pointerType }
func (pointer *nativePointerT) sizeBytes() int         { return 8 }
func (pointer *nativePointerT) Underlying() types.Type { return pointer }
func (pointer *nativePointerT) String() string {
	return fmt.Sprintf("pointer(%s)", pointer.contents)
}

// For cps.PointerTypeT.
func (pointer *nativePointerT) Elem() types.Type { return pointer.contents }

type nativeArrayT struct {
	contents nativeTypeT
	length   int
}

func (array *nativeArrayT) kind() nativeTypeKindT { return arrayType }

// An array value is referenced by a pointer to its data in the heap.
// sizeBytes is the size of the data, as that is what is needed for
// allocation and for arrays of arrays; the pointer is 8 bytes, like
// every other value that refers to an object.
func (array *nativeArrayT) sizeBytes() int {
	return array.length * array.contents.sizeBytes()
}
func (array *nativeArrayT) Underlying() types.Type { return array }
func (array *nativeArrayT) String() string {
	return fmt.Sprintf("array(%s, %d)", array.contents, array.length)
}

// A slice is three values, its parts, which refer to part of an
// underlying array of its contents:
//   - data: a pointer to the slice's first element in the array.
//   - length: the number of elements in the slice, which are the ones
//     that can be indexed: s[i] is the element 'i' after 'data', for
//     0 <= i < length.
//   - capacity: the number of elements from 'data' to the end of the
//     array.  length <= capacity, and slicing can extend a slice up to
//     its capacity, as s[low:high:max] needs high <= max <= capacity.
//
// Slices can share an array: s[low:high]'s data is s's data plus 'low'
// elements, its length is high - low, and its capacity is s's capacity
// minus 'low', referring to the same array.  The array is only reached
// through slices and pointers into it; it has no record of its own
// length.
//
// A slice whose capacity is zero, such as a[len(a):], has a data
// pointer just past the end of the array, which may be the header of
// whatever object follows it.  Go's compiler keeps the original data
// pointer when the new capacity is zero instead, but that would cost a
// test in every slicePointer.  The garbage collector takes a pointer
// as belonging to the nearest object that starts strictly below it, as
// nothing points to an object's header, so such a pointer is taken as
// belonging to its array (see objectStart in runtime/collector.go).
//
// The front end represents a slice by its parts (see valueParts): a
// variable of a slice type is three variables, a procedure has three
// parameters for a slice parameter, and a primop has three inputs for a
// slice input and three outputs for a slice output.  In memory, as a
// field, an element, a package variable, or the cell of a variable whose
// address is taken, a slice's parts are stored in place, one after
// another, which is the size that sizeBytes gives.  A slice is therefore
// not an aggregate: assigning one copies its three parts.
//
// A nil slice's data pointer is null, and its length and capacity are
// zero.  Slicing a nil slice gives a slice whose data pointer is null,
// which is also nil, as 's == nil' compares the data pointer.
type nativeSliceT struct {
	contents nativeTypeT
}

// The offsets of a slice's parts in memory.
const (
	sliceData     = 0
	sliceLength   = 8
	sliceCapacity = 16
)

func (slice *nativeSliceT) kind() nativeTypeKindT  { return sliceType }
func (slice *nativeSliceT) sizeBytes() int         { return 24 }
func (slice *nativeSliceT) Underlying() types.Type { return slice }
func (slice *nativeSliceT) String() string {
	return fmt.Sprintf("slice(%s)", slice.contents)
}

// A string's value is a pointer to its record, of a pointer to its
// bytes and its length, which are at the same offsets as a slice's data
// pointer and length, so that len, indexing, and slicing work the same
// way for both.  As for a slice (see nativeSliceT), the record is never
// changed once made, and a variable, field or element of a string type
// holds the pointer, which assigning to it replaces, so strings are
// never copied.  A string's bytes are never changed either, so they can
// be shared, as they are by slicing, and a literal's bytes and record
// are static data (see loadStringAddress).
//
// The zero value is "", which the code makes as the literal "", whose
// record is static data (see defaultValuePrimopT).  A string location
// that is zero in memory, such as a new struct's field, is a null
// pointer, which is also "", as the code that reads a record treats a
// null pointer as a record of zeros (see loadRecordField).
type nativeStringT struct{}

var theStringType = &nativeStringT{}

func (str *nativeStringT) kind() nativeTypeKindT  { return stringType }
func (str *nativeStringT) sizeBytes() int         { return 8 }
func (str *nativeStringT) Underlying() types.Type { return str }
func (str *nativeStringT) String() string         { return "string" }

// A struct's fields are laid out in order, each at the next offset that
// is a multiple of its alignment.  The struct's alignment is the largest
// of its fields' alignments, and its size is padded to a multiple of that,
// so that the fields of every element of an array of structs are aligned.
// A field that is an aggregate is stored in place, so it takes the size
// of its data, as an array's elements do.  A struct whose last field has
// size zero gets a byte of padding, unless the whole struct has size
// zero (see layout).
//
// The layout is found when it is first needed, not when the struct is
// converted, as a struct may contain a struct whose fields have not yet
// been converted, as with mutually recursive types.  Go rejects types of
// infinite size, so laying out the structs that a struct contains always
// ends.
type nativeStructT struct {
	name   string // empty if the struct type is not named
	fields []structFieldT
	// Set by layout().
	size        int
	align       int
	layoutState int
}

type structFieldT struct {
	name   string
	typ    nativeTypeT
	offset int // set by layout()
}

const (
	notLaidOut = iota
	layingOut
	laidOut
)

func (record *nativeStructT) layout() {
	switch record.layoutState {
	case laidOut:
		return
	case layingOut:
		panicf("struct %s contains itself", record)
	}
	record.layoutState = layingOut
	offset := 0
	align := 1
	for i := range record.fields {
		field := &record.fields[i]
		fieldAlign := alignment(field.typ)
		offset = (offset + fieldAlign - 1) / fieldAlign * fieldAlign
		field.offset = offset
		offset += field.typ.sizeBytes()
		align = max(align, fieldAlign)
	}
	last := len(record.fields) - 1
	if 0 < offset && 0 <= last && record.fields[last].typ.sizeBytes() == 0 {
		// A pointer to the last field would otherwise point just past the
		// end of the struct, into whatever follows it, which a garbage
		// collector would take as a pointer into that object.  Go's gc
		// compiler pads these structs too.
		offset += 1
	}
	record.size = (offset + align - 1) / align * align
	record.align = align
	record.layoutState = laidOut
}

func (record *nativeStructT) kind() nativeTypeKindT { return structType }
func (record *nativeStructT) sizeBytes() int {
	record.layout()
	return record.size
}
func (record *nativeStructT) alignment() int {
	record.layout()
	return record.align
}
func (record *nativeStructT) numFields() int { return len(record.fields) }

// The i'th field, with its offset.
func (record *nativeStructT) field(i int) structFieldT {
	record.layout()
	return record.fields[i]
}
func (record *nativeStructT) Underlying() types.Type { return record }
func (record *nativeStructT) String() string {
	if record.name == "" {
		return "struct"
	}
	return fmt.Sprintf("struct(%s)", record.name)
}

type nativeTupleT struct {
	contents []nativeTypeT
}

func (tuple *nativeTupleT) kind() nativeTypeKindT  { return tupleType }
func (tuple *nativeTupleT) sizeBytes() int         { return 0 }
func (tuple *nativeTupleT) Underlying() types.Type { return tuple }
func (tuple *nativeTupleT) String() string         { return "tuple" }

// A procedure value, which is a pointer to the procedure's closure,
// whose first field is the procedure's code pointer.  A variable bound
// to a procedure that is only called has this type too, but it only
// names the procedure called, and is not a value that is stored or in
// a register.
type nativeProcT struct{}

var theProcType = &nativeProcT{}

func (proc *nativeProcT) kind() nativeTypeKindT  { return procType }
func (proc *nativeProcT) sizeBytes() int         { return 8 }
func (proc *nativeProcT) Underlying() types.Type { return proc }
func (proc *nativeProcT) String() string         { return "proc" }

// The types for closure conversion; see transform/backend/closure.go.
type closureTypesT struct{}

func (closureTypesT) StructType(fieldTypes []types.Type) types.Type {
	fields := make([]structFieldT, len(fieldTypes))
	for i, typ := range fieldTypes {
		fields[i] = structFieldT{name: fmt.Sprintf("f%d", i), typ: typ.(nativeTypeT)}
	}
	return &nativeStructT{fields: fields}
}

func (closureTypesT) PointerType(contents types.Type) types.Type {
	return &nativePointerT{contents.(nativeTypeT)}
}

func (closureTypesT) IsAggregate(typ types.Type) bool { return isAggregate(typ.(nativeTypeT)) }

func (closureTypesT) IntType() types.Type { return theInt64Type }

func (closureTypesT) SizeBytes(typ types.Type) int { return typ.(nativeTypeT).sizeBytes() }

func (closureTypesT) ProcType() types.Type { return theProcType }

func (closureTypesT) CodeType() types.Type { return theUint64Type }
