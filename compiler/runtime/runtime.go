// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package runtime is the part of the run-time system that is written in
// Go.  The compiler links it into every program.  Its symbols share
// their prefix with the library routines that the compiler writes in
// assembly (see the compiler's library.go).
package runtime

import "github.com/s48/riscv/compiler/runtime/primitives"

// The thread object's fields, as byte offsets from its address.  These
// must match the compiler's (see its library.go), which a compiler test
// checks.
const (
	ThreadHeapBase    = 0  // the start of the current space
	ThreadHeapPointer = 8  // the next free byte in it
	ThreadHeapLimit   = 16 // the end of the current space
	ThreadZeroObject  = 24 // every object of size zero
	ThreadBitmap      = 32 // the object-start bitmap
	ThreadBitmapBase  = 40 // the address that the bitmap's first bit is for
	ThreadOtherBase   = 48 // the start of the other space
	ThreadOtherLimit  = 56 // the end of the other space
	ThreadRootsStart  = 64 // the start of the root table
	ThreadRootsEnd    = 72 // the end of the root table
)

// HeapUsed returns the number of bytes allocated in the current space,
// headers included.
func HeapUsed() uint64 {
	thread := primitives.Thread()
	return primitives.Load(thread+ThreadHeapPointer) -
		primitives.Load(thread+ThreadHeapBase)
}
