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

// A heap that checkHeap has checked: its objects, in order of
// address, and its roots, read with 'read'.
type heapT struct {
	read    func(uint64) uint64
	base    uint64 // the start of the current space
	pointer uint64 // the end of its allocated part
	objects []*heapObjectT
	roots   []*heapObjectT
}

// checkHeap checks the heap and the roots of a program that has run,
// reading its memory with 'read', given the address of its thread
// object, 'thread', and returns them, or nil if the program never set
// up its heap.
//
// Each object, from the start of the current space to the heap
// pointer, must have a well-formed descriptor, and its bit must be set
// in the bitmap.  No other bit for either space may be set.  The free
// memory, the rest of the current space and all of the other one, must
// be zeros.  Each root-table entry must have a well-formed descriptor
// and the address of a variable outside the heap.
//
// In both, each word that the descriptor lists must be zero or an
// address, and, if it is in the heap, an address in some object's data
// (or just past its end); and no word that is not listed may hold the
// address of an object's data.  The last is a heuristic, as an integer
// could equal such an address, but the heap's addresses are unlikely
// integers.
func checkHeap(read func(uint64) uint64, thread uint64) (*heapT, error) {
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
		return nil, nil // the program never set up its heap
	}
	isBitSet := func(address uint64) bool {
		index := (address - bitmapBase) / 8
		return read(bitmap+index/64*8)>>(index%64)&1 != 0
	}

	// Fills in the element size, count, and offsets of 'object' from
	// its descriptor.
	readDescriptor := func(object *heapObjectT) error {
		if object.descriptor < emulator.MemoryStart || object.descriptor%8 != 0 ||
			thread <= object.descriptor {

			return fmt.Errorf("%s has descriptor %X", object.name, object.descriptor)
		}
		object.elemSize = read(object.descriptor)
		object.count = read(object.descriptor + 8)
		nOffsets := read(object.descriptor + 16)
		if 1<<20 < object.elemSize || 1<<20 < nOffsets {
			return fmt.Errorf("%s has a malformed descriptor at %X", object.name,
				object.descriptor)
		}
		for i := range nOffsets {
			offset := read(object.descriptor + 24 + i*8)
			if offset%8 != 0 || object.elemSize < offset+8 {
				return fmt.Errorf(
					"%s: descriptor %X has offset %d in a %d-byte element",
					object.name, object.descriptor, offset, object.elemSize)
			}
			if 0 < i && offset <= object.offsets[i-1] {
				return fmt.Errorf("%s: descriptor %X's offsets are not increasing",
					object.name, object.descriptor)
			}
			object.offsets = append(object.offsets, offset)
		}
		return nil
	}

	objects := []*heapObjectT{}
	starts := map[uint64]bool{} // the objects' headers
	for at := heapBase; at < heapPointer; {
		object := &heapObjectT{name: fmt.Sprintf("object at %X", at),
			descriptor: read(at)}
		err := readDescriptor(object)
		if err != nil {
			return nil, err
		}
		object.dataStart = at + compiler.ObjectHeaderSize
		if object.count == 0 {
			object.count = read(at + 8)
			object.dataStart = at + compiler.ArrayHeaderSize
			if object.count == 0 {
				return nil, fmt.Errorf("made array at %X has no elements", at)
			}
		}
		object.dataEnd = object.dataStart + (object.elemSize*object.count+7)&^7
		if heapPointer < object.dataEnd || object.dataEnd == object.dataStart {
			return nil, fmt.Errorf("object at %X has %d bytes of data", at,
				object.dataEnd-object.dataStart)
		}
		if !isBitSet(at) {
			return nil, fmt.Errorf("object at %X: its bitmap bit is not set", at)
		}
		objects = append(objects, object)
		starts[at] = true
		at = object.dataEnd
	}
	// Allocation relies on free memory being zeros.
	for _, free := range [][2]uint64{{heapPointer, heapLimit},
		{otherBase, otherLimit}} {

		for address := free[0]; address < free[1]; address += 8 {
			if read(address) != 0 {
				return nil, fmt.Errorf("the free word at %X is %X, not zero",
					address, read(address))
			}
		}
	}
	for _, space := range [][2]uint64{{heapBase, heapLimit},
		{otherBase, otherLimit}} {

		for address := space[0]; address < space[1]; address += 8 {
			if isBitSet(address) && !starts[address] {
				return nil,
					fmt.Errorf("the bitmap bit for %X, which is not an object's header, is set", address)
			}
		}
	}

	if rootsStart == 0 || rootsEnd < rootsStart || (rootsEnd-rootsStart)%16 != 0 {
		return nil, fmt.Errorf("the root table is from %X to %X", rootsStart,
			rootsEnd)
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
			return nil, err
		}
		if root.count == 0 {
			return nil, fmt.Errorf("%s has a made array's descriptor", root.name)
		}
		root.dataEnd = address + (root.elemSize*root.count+7)&^7
		if address < emulator.MemoryStart || address%8 != 0 ||
			thread <= root.dataEnd {

			return nil, fmt.Errorf("%s is not a package variable's address",
				root.name)
		}
		roots = append(roots, root)
	}

	heap := &heapT{read: read, base: heapBase, pointer: heapPointer,
		objects: objects, roots: roots}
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
					return nil, fmt.Errorf(
						"%s: pointer word at %X holds %X, which is not an address",
						object.name, address, value)
				}
				if inHeap && heap.find(value) == nil {
					return nil,
						fmt.Errorf("%s: pointer word at %X holds %X, which is not in an object's data",
							object.name, address, value)
				}
			} else if inHeap && heap.find(value) != nil {
				return nil,
					fmt.Errorf("%s: word at %X holds the heap address %X but is not listed as a pointer",
						object.name, address, value)
			}
		}
	}
	return heap, nil
}

// The object whose data contains 'address', or ends at it, if any.
func (heap *heapT) find(address uint64) *heapObjectT {
	objects := heap.objects
	i, _ := slices.BinarySearchFunc(objects, address,
		func(object *heapObjectT, address uint64) int {
			if object.dataEnd < address {
				return -1
			}
			if address < object.dataStart {
				return 1
			}
			return 0
		})
	if i < len(objects) && objects[i].dataStart <= address &&
		address <= objects[i].dataEnd {

		return objects[i]
	}
	return nil
}

// compareHeaps checks that 'after', the heap after a collection, has
// what the roots reached in 'before': each root has the same words, and
// each object reachable from them has a copy with the same descriptor,
// count, and words, where a word that refers to an object refers to the
// same place in its copy.  Objects that are shared stay shared, and
// 'after' has nothing else.
func compareHeaps(before *heapT, after *heapT) error {
	if len(before.roots) != len(after.roots) {
		return fmt.Errorf("%d roots before the collection and %d after",
			len(before.roots), len(after.roots))
	}
	copies := map[*heapObjectT]*heapObjectT{} // each reached object's newObject
	originals := map[*heapObjectT]*heapObjectT{}
	pairs := [][2]*heapObjectT{}
	for i, root := range before.roots {
		pairs = append(pairs, [2]*heapObjectT{root, after.roots[i]})
	}
	// Checks that 'newValue' in 'after' refers to what 'oldValue' in
	// 'before' did, and queues the objects to be compared, if they are
	// new.
	compareValues := func(oldValue uint64, newValue uint64, where string) error {
		if oldValue < before.base || before.pointer < oldValue {
			if newValue != oldValue {
				return fmt.Errorf("%s: %X, which is not in the heap, became %X",
					where, oldValue, newValue)
			}
			return nil
		}
		old := before.find(oldValue)
		if old == nil {
			return fmt.Errorf("%s: %X is in the heap but not in an object's data",
				where, oldValue)
		}
		newObject := after.find(newValue)
		if newValue < after.base || after.pointer < newValue || newObject == nil {
			return fmt.Errorf("%s: %X became %X, which is not in an object's data",
				where, oldValue, newValue)
		}
		if newValue-newObject.dataStart != oldValue-old.dataStart {
			return fmt.Errorf("%s: %X is %d bytes into its object, but %X is %d bytes into its copy",
				where, oldValue, oldValue-old.dataStart, newValue,
				newValue-newObject.dataStart)
		}
		known, found := copies[old]
		if found && known != newObject {
			return fmt.Errorf(
				"%s: %X refers to an object that was copied to %X, not %X",
				where, oldValue, known.dataStart, newObject.dataStart)
		}
		original, found := originals[newObject]
		if found && original != old {
			return fmt.Errorf("%s: the copy at %X is of both %X and %X",
				where, newObject.dataStart, original.dataStart, old.dataStart)
		}
		if !found {
			copies[old] = newObject
			originals[newObject] = old
			pairs = append(pairs, [2]*heapObjectT{old, newObject})
		}
		return nil
	}
	for 0 < len(pairs) {
		old, newObject := pairs[0][0], pairs[0][1]
		pairs = pairs[1:]
		if old.descriptor != newObject.descriptor || old.count != newObject.count ||
			old.dataEnd-old.dataStart != newObject.dataEnd-newObject.dataStart {
			return fmt.Errorf(
				"the %s was copied as the %s, which is a different kind of object",
				old.name, newObject.name)
		}
		listed := map[uint64]bool{}
		for element := range old.count {
			for _, offset := range old.offsets {
				listed[element*old.elemSize+offset] = true
			}
		}
		for offset := uint64(0); old.dataStart+offset < old.dataEnd; offset += 8 {
			oldValue := before.read(old.dataStart + offset)
			newValue := after.read(newObject.dataStart + offset)
			where := fmt.Sprintf("%s, copied as the %s, offset %d", old.name,
				newObject.name, offset)
			if listed[offset] {
				err := compareValues(oldValue, newValue, where)
				if err != nil {
					return err
				}
			} else if oldValue != newValue {
				return fmt.Errorf("%s: %X became %X", where, oldValue, newValue)
			}
		}
	}
	if len(copies) != len(after.objects) {
		return fmt.Errorf(
			"the roots reach %d objects, but %d are left after the collection",
			len(copies), len(after.objects))
	}
	return nil
}
