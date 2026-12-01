// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package main

import (
	"fmt"
	"slices"

	"github.com/s48/riscv/compiler"
	"github.com/s48/riscv/emulator"
)

// Checking a finished run's heap and roots (see compiler/library.go,
// compiler/heap_descriptor.go, and addGcRoots in compiler/object.go for
// their layout).

// A heap object, or a root, a package variable, found by checkHeap.
type heapObjectT struct {
	name       string // for errors
	dataStart  uint64
	dataEnd    uint64
	descriptor uint64
	elemSize   uint64
	count      uint64
	offsets    []uint64
}

// checkHeap checks the heap and the roots of a program that has run,
// reading its memory with 'read', given the address of its thread
// object, 'thread'.
//
// Each object, from the start of the current space to the heap
// pointer, must have a well-formed descriptor, and its bit must be set
// in the bitmap.  No other bit for either space may be set.  Each root-table entry must have a well-formed descriptor
// and the address of a variable outside the heap.
//
// In both, each word that the descriptor lists must be zero or an
// address, and, if it is in the heap, an address in some object's data
// (or just past its end); and no word that is not listed may hold the
// address of an object's data.  The last is a heuristic, as an integer
// could equal such an address, but the heap's addresses are unlikely
// integers.
func checkHeap(read func(uint64) uint64, thread uint64) error {
	heapBase := read(thread + compiler.ThreadHeapBase)
	heapPointer := read(thread + compiler.ThreadHeapPointer)
	heapLimit := read(thread + compiler.ThreadHeapLimit)
	bitmap := read(thread + compiler.ThreadBitmap)
	bitmapBase := read(thread + compiler.ThreadBitmapBase)
	otherBase := read(thread + compiler.ThreadOtherBase)
	otherLimit := read(thread + compiler.ThreadOtherLimit)
	rootsStart := read(thread + compiler.ThreadRootsStart)
	rootsEnd := read(thread + compiler.ThreadRootsEnd)
	if heapBase == 0 {
		return nil // the program never set up its heap
	}
	isBitSet := func(address uint64) bool {
		index := (address - bitmapBase) / 8
		return read(bitmap+index/64*8)>>(index%64)&1 != 0
	}

	// Fills in the element size, count, and offsets of 'object' from
	// its descriptor.
	readDescriptor := func(object *heapObjectT) error {
		if object.descriptor < emulator.MemoryStart || object.descriptor%8 != 0 || thread <= object.descriptor {
			return fmt.Errorf("%s has descriptor %X", object.name, object.descriptor)
		}
		object.elemSize = read(object.descriptor)
		object.count = read(object.descriptor + 8)
		nOffsets := read(object.descriptor + 16)
		if 1<<20 < object.elemSize || 1<<20 < nOffsets {
			return fmt.Errorf("%s has a malformed descriptor at %X", object.name, object.descriptor)
		}
		for i := range nOffsets {
			offset := read(object.descriptor + 24 + i*8)
			if offset%8 != 0 || object.elemSize < offset+8 {
				return fmt.Errorf("%s: descriptor %X has offset %d in a %d-byte element",
					object.name, object.descriptor, offset, object.elemSize)
			}
			if 0 < i && offset <= object.offsets[i-1] {
				return fmt.Errorf("%s: descriptor %X's offsets are not increasing", object.name, object.descriptor)
			}
			object.offsets = append(object.offsets, offset)
		}
		return nil
	}

	objects := []*heapObjectT{}
	starts := map[uint64]bool{} // the objects' headers
	for at := heapBase; at < heapPointer; {
		object := &heapObjectT{name: fmt.Sprintf("object at %X", at), descriptor: read(at)}
		err := readDescriptor(object)
		if err != nil {
			return err
		}
		object.dataStart = at + compiler.ObjectHeaderSize
		if object.count == 0 {
			object.count = read(at + 8)
			object.dataStart = at + compiler.ArrayHeaderSize
			if object.count == 0 {
				return fmt.Errorf("made array at %X has no elements", at)
			}
		}
		object.dataEnd = object.dataStart + (object.elemSize*object.count+7)&^7
		if heapPointer < object.dataEnd || object.dataEnd == object.dataStart {
			return fmt.Errorf("object at %X has %d bytes of data", at, object.dataEnd-object.dataStart)
		}
		if !isBitSet(at) {
			return fmt.Errorf("object at %X: its bitmap bit is not set", at)
		}
		objects = append(objects, object)
		starts[at] = true
		at = object.dataEnd
	}
	for _, space := range [][2]uint64{{heapBase, heapLimit}, {otherBase, otherLimit}} {
		for address := space[0]; address < space[1]; address += 8 {
			if isBitSet(address) && !starts[address] {
				return fmt.Errorf("the bitmap bit for %X, which is not an object's header, is set", address)
			}
		}
	}

	if rootsStart == 0 || rootsEnd < rootsStart || (rootsEnd-rootsStart)%16 != 0 {
		return fmt.Errorf("the root table is from %X to %X", rootsStart, rootsEnd)
	}
	roots := []*heapObjectT{}
	for entry := rootsStart; entry < rootsEnd; entry += 16 {
		address := read(entry)
		root := &heapObjectT{
			name:       fmt.Sprintf("root at %X (table entry %X)", address, entry),
			dataStart:  address,
			descriptor: read(entry + 8),
		}
		err := readDescriptor(root)
		if err != nil {
			return err
		}
		if root.count == 0 {
			return fmt.Errorf("%s has a made array's descriptor", root.name)
		}
		root.dataEnd = address + (root.elemSize*root.count+7)&^7
		if address < emulator.MemoryStart || address%8 != 0 || thread <= root.dataEnd {
			return fmt.Errorf("%s is not a package variable's address", root.name)
		}
		roots = append(roots, root)
	}

	// The object whose data contains 'address', or ends at it, if any.
	find := func(address uint64) *heapObjectT {
		i, _ := slices.BinarySearchFunc(objects, address, func(object *heapObjectT, address uint64) int {
			if object.dataEnd < address {
				return -1
			}
			if address < object.dataStart {
				return 1
			}
			return 0
		})
		if i < len(objects) && objects[i].dataStart <= address && address <= objects[i].dataEnd {
			return objects[i]
		}
		return nil
	}
	for _, object := range slices.Concat(objects, roots) {
		listed := map[uint64]bool{}
		for element := range object.count {
			for _, offset := range object.offsets {
				listed[object.dataStart+element*object.elemSize+offset] = true
			}
		}
		for address := object.dataStart; address < object.dataEnd; address += 8 {
			value := read(address)
			inHeap := heapBase <= value && value < heapPointer
			if listed[address] {
				if value != 0 && value < emulator.MemoryStart {
					return fmt.Errorf("%s: pointer word at %X holds %X, which is not an address",
						object.name, address, value)
				}
				if inHeap && find(value) == nil {
					return fmt.Errorf("%s: pointer word at %X holds %X, which is not in an object's data",
						object.name, address, value)
				}
			} else if inHeap && find(value) != nil {
				return fmt.Errorf("%s: word at %X holds the heap address %X but is not listed as a pointer",
					object.name, address, value)
			}
		}
	}
	return nil
}
