// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"fmt"
	"go/types"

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
	types.Bool:        theBoolType,
	types.UntypedBool: theBoolType,
	types.UntypedInt:  theInt64Type,
	types.Int8:        theInt8Type,
	types.Uint8:       theUint8Type,
	types.Int16:       theInt16Type,
	types.Uint16:      theUint16Type,
	types.Int32:       theInt32Type,
	types.Uint32:      theUint32Type,
	types.Int:         theInt64Type,
	types.Int64:       theInt64Type,
	types.Uint:        theUint64Type,
	types.Uint64:      theUint64Type,
}

func convertType(rawGoType types.Type) nativeTypeT {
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
	default:
		panicf("Can't convert Go type: '%s' with type %T", goType, goType)
	}
	return nil
}

//----------------------------------------------------------------
// Native types

// Aggregates (arrays, slices, and later structs) are referred to by
// pointers to their data.
func isAggregate(typ nativeTypeT) bool {
	return typ.kind() == arrayType || typ.kind() == sliceType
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
	tupleType // only used for return values
)

type nativeTypeT interface {
	kind() nativeTypeKindT
	// The size of the value's data.  For a value that refers to a
	// heap object (an array, so far) this is the object's size; the
	// reference itself is always a pointer.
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

// A slice is a record of three words that refers to part of an
// underlying array of its contents:
//   - data: a pointer to the slice's first element in the array.
//   - length: the number of elements in the slice, which are the ones
//     that can be indexed: s[i] is the element 'i' after 'data', for
//     0 <= i < length.
//   - capacity: the number of elements from 'data' to the end of the
//     array.  length <= capacity, and slicing can extend a slice up to
//     its capacity, as s[low:high:max] needs high <= max <= capacity.
//
// Slices can share an array: s[low:high] is a new record whose data is
// s's data plus 'low' elements, whose length is high - low, and whose
// capacity is s's capacity minus 'low', referring to the same array.
// The array is only reached through slices and pointers into it; it has
// no record of its own length.  A nil slice is all zeros.
//
// Like an array, a slice is an aggregate, and its value is a pointer to
// the record.  Assigning to a slice copies another slice's record into
// it, which changes which array it refers to but not the array.
type nativeSliceT struct {
	contents nativeTypeT
}

// The offsets of a slice's fields.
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

type nativeTupleT struct {
	contents []nativeTypeT
}

func (tuple *nativeTupleT) kind() nativeTypeKindT  { return tupleType }
func (tuple *nativeTupleT) sizeBytes() int         { return 0 }
func (tuple *nativeTupleT) Underlying() types.Type { return tuple }
func (tuple *nativeTupleT) String() string         { return "tuple" }
