// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package main

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/s48/riscv/compiler"
	"github.com/s48/riscv/compiler/runtime/primitives"
	"github.com/s48/riscv/emulator"
)

// Heap dumps: the memory that the garbage collector reads, taken from a
// program that has run in the emulator, so that the collector can be
// run on it natively, with the simulated primitives (see
// runtime/primitives).  A dump has these regions:
//   - the program's loaded segments, which have the descriptors and the
//     root table, in .rodata and .gcroots, and the package variables, in
//     .data;
//   - the thread object;
//   - the object-start bitmap;
//   - both of the heap's spaces, whole.
//
// In a file, a dump is a sequence of little-endian 64-bit words: the
// thread object's address, and then each region's address, its length
// in words, and its words.

type heapDumpT struct {
	thread  uint64
	regions []primitives.RegionT
}

// The dump of the memory of 'cpu', after its program has run.
func makeHeapDump(cpu *emulator.CpuT) *heapDumpT {
	read := cpu.ReadDoubleWord
	thread := cpu.Registers[compiler.ThreadRegister]
	dump := &heapDumpT{thread: thread}
	// The region from 'start' to 'end', which are rounded out to words.
	add := func(start uint64, end uint64) {
		start &^= 7
		end = (end + 7) &^ 7
		region := primitives.RegionT{Address: start,
			Words: make([]uint64, (end-start)/8)}
		for i := range region.Words {
			region.Words[i] = read(start + uint64(i)*8)
		}
		dump.regions = append(dump.regions, region)
	}
	for _, segment := range cpu.Segments {
		add(segment.Address, segment.Address+segment.Size)
	}
	add(thread, thread+compiler.ThreadSize)
	// The bitmap has a bit for each word from its base to the end of the
	// higher space.
	bitmapBase := read(thread + compiler.ThreadBitmapBase)
	heapEnd := max(read(thread+compiler.ThreadHeapLimit),
		read(thread+compiler.ThreadOtherLimit))
	bitmap := read(thread + compiler.ThreadBitmap)
	add(bitmap, bitmap+(heapEnd-bitmapBase+63)/64)
	add(read(thread+compiler.ThreadHeapBase), read(thread+compiler.ThreadHeapLimit))
	add(read(thread+compiler.ThreadOtherBase),
		read(thread+compiler.ThreadOtherLimit))
	return dump
}

// The dump as a file's contents.
func (dump *heapDumpT) encode() []byte {
	words := []uint64{dump.thread}
	for _, region := range dump.regions {
		words = append(words, region.Address, uint64(len(region.Words)))
		words = append(words, region.Words...)
	}
	bytes := make([]byte, len(words)*8)
	for i, word := range words {
		binary.LittleEndian.PutUint64(bytes[i*8:], word)
	}
	return bytes
}

// The dump in a file's contents, 'bytes'.
func decodeHeapDump(bytes []byte) (*heapDumpT, error) {
	if len(bytes)%8 != 0 || len(bytes) == 0 {
		return nil, fmt.Errorf("a heap dump of %d bytes", len(bytes))
	}
	words := make([]uint64, len(bytes)/8)
	for i := range words {
		words[i] = binary.LittleEndian.Uint64(bytes[i*8:])
	}
	dump := &heapDumpT{thread: words[0]}
	for at := 1; at < len(words); {
		if len(words) < at+2 || uint64(len(words)-at-2) < words[at+1] {
			return nil, fmt.Errorf("the heap dump's region at word %d is cut off",
				at)
		}
		count := int(words[at+1])
		dump.regions = append(dump.regions, primitives.RegionT{
			Address: words[at],
			Words:   words[at+2 : at+2+count],
		})
		at += 2 + count
	}
	return dump, nil
}

// A copy of the dump, which shares none of its words.
func (dump *heapDumpT) copy() *heapDumpT {
	result := &heapDumpT{thread: dump.thread}
	for _, region := range dump.regions {
		region.Words = slices.Clone(region.Words)
		result.regions = append(result.regions, region)
	}
	return result
}

// The word at 'address' in the dump, which must be in one of its
// regions.
func (dump *heapDumpT) read(address uint64) uint64 {
	for _, region := range dump.regions {
		if region.Address <= address &&
			address-region.Address < uint64(len(region.Words))*8 {

			return region.Words[(address-region.Address)/8]
		}
	}
	panic(fmt.Sprintf("the heap dump has no word at %X", address))
}

// Makes the dump the simulated primitives' memory, which they change.
func (dump *heapDumpT) simulate() {
	primitives.Simulate(dump.thread, dump.regions)
}
