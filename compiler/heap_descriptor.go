// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"encoding/binary"
)

// Descriptors of heap objects, for the garbage collector (see
// GC_DESIGN.md, and library.go for the objects' headers).
//
// A descriptor, in the module's .rodata, is a sequence of 64-bit words:
//
//   element size, in bytes
//   element count, or 0 for a made array, whose count is in its header
//   the number of pointer words in each element
//   the byte offsets of those words in the element, in increasing order
//
// An object that is not an array has one element.  The data is the
// elements, one after another, rounded up to a multiple of 8 bytes.
// Arrays nested in other types are expanded: each of their pointer
// words is listed.
//
// The words listed are those that can hold the address of a heap
// object: pointers, procedure values (pointers to closures), slices
// (pointers to their records), and the data pointers of slice records
// and of strings stored in place.  Code addresses, such as a closure's
// first word, are not listed, as they never point into the heap.

// The descriptor of a heap object of the type 'typ', which is not a
// made array.  An array's elements are its elements; anything else is
// one element.  The object for a slice is its record, whose data
// pointer is the only pointer.
func objectDescriptor(typ nativeTypeT) []byte {
	switch typ := typ.(type) {
	case *nativeArrayT:
		return descriptorBytes(typ.contents.sizeBytes(), typ.length, pointerOffsets(typ.contents))
	case *nativeSliceT:
		return descriptorBytes(sliceRecordSize, 1, []int{sliceData})
	}
	return descriptorBytes(typ.sizeBytes(), 1, pointerOffsets(typ))
}

// The descriptor of a package variable of type 'typ', which is that of
// a heap object of the type, except that a slice variable holds a
// pointer to the slice's record, not the record.
func variableDescriptor(typ nativeTypeT) []byte {
	if typ.kind() == sliceType {
		return descriptorBytes(typ.sizeBytes(), 1, pointerOffsets(typ))
	}
	return objectDescriptor(typ)
}

// The descriptor of an array made by make, of elements of type 'elem'.
func madeArrayDescriptor(elem nativeTypeT) []byte {
	return descriptorBytes(elem.sizeBytes(), 0, pointerOffsets(elem))
}

// The descriptor of a cell holding a value of type 'contents', which is
// never an aggregate.
func cellDescriptor(contents nativeTypeT) []byte {
	return descriptorBytes(cellSize, 1, pointerOffsets(contents))
}

// The descriptor of a method value's closure, {entry, receiver}.  The
// receiver is a heap address if it is a pointer, a procedure value, a
// slice, or an aggregate, whose value is its address.
func methodValueDescriptor(receiver nativeTypeT) []byte {
	offsets := []int{}
	if isAddress(receiver) {
		offsets = append(offsets, 8)
	}
	return descriptorBytes(methodValueSize, 1, offsets)
}

// Whether a value of type 'typ', held in a word, is an address.
func isAddress(typ nativeTypeT) bool {
	kind := typ.kind()
	return kind == pointerType || kind == procType || kind == sliceType || isAggregate(typ)
}

func descriptorBytes(elemSize int, count int, offsets []int) []byte {
	words := []uint64{uint64(elemSize), uint64(count), uint64(len(offsets))}
	for _, offset := range offsets {
		words = append(words, uint64(offset))
	}
	bytes := make([]byte, len(words)*8)
	for i, word := range words {
		binary.LittleEndian.PutUint64(bytes[i*8:], word)
	}
	return bytes
}

// The byte offsets of the words in a value of type 'typ', stored in
// place, that can hold heap addresses.
func pointerOffsets(typ nativeTypeT) []int {
	offsets := []int{}
	addPointerOffsets(typ, 0, &offsets)
	return offsets
}

func addPointerOffsets(typ nativeTypeT, base int, offsets *[]int) {
	switch typ := typ.(type) {
	case *nativePointerT, *nativeProcT, *nativeSliceT:
		*offsets = append(*offsets, base)
	case *nativeStringT:
		*offsets = append(*offsets, base+sliceData)
	case *nativeArrayT:
		size := typ.contents.sizeBytes()
		for i := range typ.length {
			addPointerOffsets(typ.contents, base+i*size, offsets)
		}
	case *nativeStructT:
		for i := range typ.numFields() {
			field := typ.field(i)
			addPointerOffsets(field.typ, base+field.offset, offsets)
		}
	}
}
