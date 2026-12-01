// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package primitives declares the operations that the compiler provides
// directly, for code such as the runtime's that works with raw memory.
// A call to one of these is compiled to the primop of the same name;
// the bodies here are never used, and exist only so that the package is
// valid Go.  Addresses are uint64s, as the compiler's subset has no
// unsafe.Pointer.
package primitives

// Load returns the 64-bit word at 'address', which must be 8-byte
// aligned.
func Load(address uint64) uint64 { panic("primitive") }

// Store puts 'value' in the 64-bit word at 'address', which must be
// 8-byte aligned.
func Store(address uint64, value uint64) { panic("primitive") }

// CopyWords copies 'count' 64-bit words from 'from' to 'to', in
// increasing order of address.  It does nothing if 'count' is zero.
func CopyWords(to uint64, from uint64, count uint64) { panic("primitive") }

// Thread returns the address of the thread object (see the runtime
// package for its fields).
func Thread() uint64 { panic("primitive") }

// Trap stops the program with a breakpoint trap, for errors that it
// can't recover from.
func Trap() { panic("primitive") }
