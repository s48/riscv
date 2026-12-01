// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package main

import (
	"fmt"
	"slices"

	"github.com/s48/riscv/compiler"
	"github.com/s48/riscv/emulator"
)

// Checking a finished run's heap (see compiler/library.go and
// compiler/heap_descriptor.go for the heap's layout).

// A heap object found by checkHeap.
type heapObjectT struct {
	start      uint64 // the header
	dataStart  uint64
	dataEnd    uint64
	descriptor uint64
	elemSize   uint64
	count      uint64
	offsets    []uint64
}

// checkHeap checks the heap of a program that has run in 'cpu'.  Each
// object, from the start of the heap to the heap pointer, must have a
// well-formed descriptor; its bit, and no other, must be set in the
// bitmap; each word that its descriptor lists must be zero or an
// address, and, if it is in the heap, an address in some object's data
// (or just past its end); and no word that is not listed may hold the
// address of an object's data.  The last is a heuristic, as an integer
// could equal such an address, but the heap's addresses are unlikely
// integers.
func checkHeap(cpu *emulator.CpuT) error {
	read := cpu.ReadDoubleWord
	thread := cpu.Registers[compiler.ThreadRegister]
	heapPointer := read(thread + compiler.ThreadHeapPointer)
	heapBase := read(thread + compiler.ThreadHeapBase)
	bitmap := read(thread + compiler.ThreadBitmap)
	if heapBase == 0 {
		return nil // the program never set up its heap
	}
	isBitSet := func(address uint64) bool {
		index := (address - heapBase) / 8
		return read(bitmap+index/64*8)>>(index%64)&1 != 0
	}

	objects := []*heapObjectT{}
	for at := heapBase; at < heapPointer; {
		object := &heapObjectT{start: at, descriptor: read(at)}
		if object.descriptor < emulator.MemoryStart || object.descriptor%8 != 0 || thread <= object.descriptor {
			return fmt.Errorf("object at %X has descriptor %X", at, object.descriptor)
		}
		object.elemSize = read(object.descriptor)
		object.count = read(object.descriptor + 8)
		nOffsets := read(object.descriptor + 16)
		if 1<<20 < object.elemSize || 1<<20 < nOffsets {
			return fmt.Errorf("object at %X has a malformed descriptor at %X", at, object.descriptor)
		}
		for i := range nOffsets {
			offset := read(object.descriptor + 24 + i*8)
			if offset%8 != 0 || object.elemSize < offset+8 {
				return fmt.Errorf("object at %X: descriptor %X has offset %d in a %d-byte element",
					at, object.descriptor, offset, object.elemSize)
			}
			if 0 < i && offset <= object.offsets[i-1] {
				return fmt.Errorf("object at %X: descriptor %X's offsets are not increasing", at, object.descriptor)
			}
			object.offsets = append(object.offsets, offset)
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
		for address := at + 8; address < object.dataEnd; address += 8 {
			if isBitSet(address) {
				return fmt.Errorf("object at %X: the bitmap bit for %X, inside it, is set", at, address)
			}
		}
		objects = append(objects, object)
		at = object.dataEnd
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
	for _, object := range objects {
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
					return fmt.Errorf("object at %X: pointer word at %X holds %X, which is not an address",
						object.start, address, value)
				}
				if inHeap && find(value) == nil {
					return fmt.Errorf("object at %X: pointer word at %X holds %X, which is not in an object's data",
						object.start, address, value)
				}
			} else if inHeap && find(value) != nil {
				return fmt.Errorf("object at %X: word at %X holds the heap address %X but is not listed as a pointer",
					object.start, address, value)
			}
		}
	}
	return nil
}
