// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package runtime

import "github.com/s48/riscv/compiler/runtime/primitives"

// The garbage collector, a Cheney two-space copying collector (see the
// compiler's GC_DESIGN.md).
//
// Every heap object has a header, the address of its descriptor, and,
// for an array made by make, the element count after it.  A value
// that refers to an object is the address of some word in its data, or
// just past its end.  A descriptor is a sequence of words: the element
// size in bytes, the element count (zero for a made array), the
// number of pointer words in each element, and those words' byte
// offsets in the element.  The object-start bitmap has a bit set for
// each object's header.
//
// The roots are the package variables in the program's root table,
// whose entries are a variable's address and its descriptor.  Nothing
// else may hold a heap address when the collector is called: the
// program saves its live values in package variables first.
//
// The collector copies each object reachable from the roots to the
// other space, leaving a forwarding pointer, the new header's address
// with the low bit set, in the old header, and then swaps the spaces.
// Afterwards it clears the old space's bitmap bits and zeroes its
// allocated part, so that the free part of each space is always zeros,
// which allocation relies on.
//
// It does not allocate, and keeps its state in package variables.

// The words of a descriptor, as byte offsets.
const (
	descriptorElemSize     = 0
	descriptorCount        = 8
	descriptorPointerCount = 16
	descriptorOffsets      = 24
)

// The sizes of objects' headers, in bytes, which must match the
// compiler's.
const (
	ObjectHeaderSize = 8  // a fixed-size object's header
	ArrayHeaderSize  = 16 // a made array's header
)

// The state of a collection.
var (
	fromBase    uint64 // the space being collected
	fromPointer uint64 // the end of its allocated part
	toBase      uint64 // the space that objects are copied to
	toPointer   uint64 // the end of what has been copied
	toLimit     uint64
	bitmap      uint64
	bitmapBase  uint64 // the address that the bitmap's first bit is for
	// The bitmap word with the bit for fromBase.
	fromBitmapWord uint64
)

// Collect copies the objects that the roots reach to the other space,
// which then becomes the one allocated from.
func Collect() {
	thread := primitives.Thread()
	fromBase = primitives.Load(thread + ThreadHeapBase)
	fromPointer = primitives.Load(thread + ThreadHeapPointer)
	fromLimit := primitives.Load(thread + ThreadHeapLimit)
	toBase = primitives.Load(thread + ThreadOtherBase)
	toPointer = toBase
	toLimit = primitives.Load(thread + ThreadOtherLimit)
	bitmap = primitives.Load(thread + ThreadBitmap)
	bitmapBase = primitives.Load(thread + ThreadBitmapBase)
	fromBitmapWord = bitmapWord(fromBase)

	rootsEnd := primitives.Load(thread + ThreadRootsEnd)
	for entry := primitives.Load(thread +
		ThreadRootsStart); entry < rootsEnd; entry += 16 {

		descriptor := primitives.Load(entry + 8)
		forwardPointers(primitives.Load(entry), descriptor,
			primitives.Load(descriptor+descriptorCount))
	}
	// The copies are scanned in order, which copies what they refer to
	// after them, until the scan catches up.
	for scan := toBase; scan < toPointer; {
		descriptor := primitives.Load(scan)
		data, count := objectData(scan, descriptor)
		forwardPointers(data, descriptor, count)
		scan = data + dataSize(descriptor, count)
	}

	if fromBase < fromPointer {
		first := bitmapWord(fromBase)
		primitives.ZeroWords(first, (bitmapWord(fromPointer-8)-first)/8+1)
		primitives.ZeroWords(fromBase, (fromPointer-fromBase)/8)
	}
	primitives.Store(thread+ThreadHeapBase, toBase)
	primitives.Store(thread+ThreadHeapPointer, toPointer)
	primitives.Store(thread+ThreadHeapLimit, toLimit)
	primitives.Store(thread+ThreadOtherBase, fromBase)
	primitives.Store(thread+ThreadOtherLimit, fromLimit)
}

// The address of the data of the object whose header is at 'start' and
// holds 'descriptor', and its element count.
func objectData(start uint64, descriptor uint64) (uint64, uint64) {
	count := primitives.Load(descriptor + descriptorCount)
	if count == 0 {
		return start + ArrayHeaderSize, primitives.Load(start + 8)
	}
	return start + ObjectHeaderSize, count
}

// The size in bytes of the data of 'count' elements described by
// 'descriptor', which is rounded up to a whole number of words.
func dataSize(descriptor uint64, count uint64) uint64 {
	return (primitives.Load(descriptor+descriptorElemSize)*count + 7) / 8 * 8
}

// Forwards the pointer words of 'count' elements, starting at 'data',
// that 'descriptor' lists.
func forwardPointers(data uint64, descriptor uint64, count uint64) {
	elemSize := primitives.Load(descriptor + descriptorElemSize)
	pointerCount := primitives.Load(descriptor + descriptorPointerCount)
	for element := uint64(0); element < count; element++ {
		for i := uint64(0); i < pointerCount; i++ {
			offset := primitives.Load(descriptor + descriptorOffsets + i*8)
			forward(data + element*elemSize + offset)
		}
	}
}

// If the word at 'address' refers to an object in from-space, copies
// the object, if it hasn't been already, and changes the word to refer
// to the same place in the copy.
func forward(address uint64) {
	value := primitives.Load(address)
	// A value equal to fromBase would be the first object's header,
	// which nothing refers to.  One equal to fromPointer is just past the
	// end of the last object.
	if value <= fromBase || fromPointer < value {
		return
	}
	start := objectStart(value)
	header := primitives.Load(start)
	newStart := header - header&1
	if header&1 == 0 {
		newStart = copyObject(start, header)
	}
	primitives.Store(address, newStart+(value-start))
}

// Copies the object whose header is at 'start' and holds 'descriptor'
// to to-space, and leaves a forwarding pointer in its old header.
// Returns the copy's header's address.
func copyObject(start uint64, descriptor uint64) uint64 {
	data, count := objectData(start, descriptor)
	size := data - start + dataSize(descriptor, count)
	newStart := toPointer
	if toLimit-newStart < size {
		primitives.Trap() // can't happen, as the spaces are the same size
	}
	primitives.CopyWords(newStart, start, size/8)
	toPointer += size
	word := bitmapWord(newStart)
	primitives.Store(word, primitives.Load(word)|bitmapBit(newStart))
	primitives.Store(start, newStart|1)
	return newStart
}

// The address of the object whose data contains 'value', or ends at
// it: the nearest object start strictly below 'value', as no value
// refers to a header.
func objectStart(value uint64) uint64 {
	index := (value - 8 - bitmapBase) / 8 // the highest possible start's bit
	word := bitmap + index/64*8
	// The search starts at the highest possible start's bit, as the
	// higher ones are masked off, and then at the top of each earlier
	// word.  A value usually refers to the start of its object's data,
	// in which case the first bit tried is the object's, or, for a made
	// array, with its two-word header, the second one.
	bit := index % 64
	bits := primitives.Load(word) & (^uint64(0) >> (63 - bit))
	for bits == 0 {
		if word == fromBitmapWord {
			primitives.Trap() // no object starts below 'value'
		}
		word -= 8
		bits = primitives.Load(word)
		bit = 63
	}
	for bits>>bit == 0 {
		bit--
	}
	return bitmapBase + ((word-bitmap)/8*64+bit)*8
}

// The address of the bitmap word that has the bit for 'address'.
func bitmapWord(address uint64) uint64 {
	return bitmap + (address-bitmapBase)/8/64*8
}

// The bit for 'address' in its bitmap word.
func bitmapBit(address uint64) uint64 {
	return 1 << ((address - bitmapBase) / 8 % 64)
}
