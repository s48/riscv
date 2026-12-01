// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package binary is the compiler's version of the standard library's
// encoding/binary package, which the compiler uses in its place (see
// substitutePackages in the compiler's compiler.go).  It has only the
// byte orders' conversions between integers and bytes, written in the
// compiler's subset, with the standard names and signatures.  The
// ByteOrder interface is left out, as the subset has no interfaces.
package binary

type bigEndianT struct{}
type littleEndianT struct{}

// The byte orders.
var BigEndian bigEndianT
var LittleEndian littleEndianT

// Each method reads or writes the first 2, 4 or 8 bytes of 'b', and,
// like the standard one, panics (traps) if 'b' is shorter.

func (order bigEndianT) Uint16(b []byte) uint16 {
	_ = b[1] // trap if short
	return uint16(b[1]) | uint16(b[0])<<8
}

func (order bigEndianT) PutUint16(b []byte, v uint16) {
	_ = b[1] // trap if short
	b[0] = byte(v >> 8)
	b[1] = byte(v)
}

func (order bigEndianT) Uint32(b []byte) uint32 {
	_ = b[3] // trap if short
	return uint32(b[3]) | uint32(b[2])<<8 | uint32(b[1])<<16 | uint32(b[0])<<24
}

func (order bigEndianT) PutUint32(b []byte, v uint32) {
	_ = b[3] // trap if short
	b[0] = byte(v >> 24)
	b[1] = byte(v >> 16)
	b[2] = byte(v >> 8)
	b[3] = byte(v)
}

func (order bigEndianT) Uint64(b []byte) uint64 {
	_ = b[7] // trap if short
	return uint64(b[7]) | uint64(b[6])<<8 | uint64(b[5])<<16 | uint64(b[4])<<24 |
		uint64(b[3])<<32 | uint64(b[2])<<40 | uint64(b[1])<<48 | uint64(b[0])<<56
}

func (order bigEndianT) PutUint64(b []byte, v uint64) {
	_ = b[7] // trap if short
	b[0] = byte(v >> 56)
	b[1] = byte(v >> 48)
	b[2] = byte(v >> 40)
	b[3] = byte(v >> 32)
	b[4] = byte(v >> 24)
	b[5] = byte(v >> 16)
	b[6] = byte(v >> 8)
	b[7] = byte(v)
}

func (order littleEndianT) Uint16(b []byte) uint16 {
	_ = b[1] // trap if short
	return uint16(b[0]) | uint16(b[1])<<8
}

func (order littleEndianT) PutUint16(b []byte, v uint16) {
	_ = b[1] // trap if short
	b[0] = byte(v)
	b[1] = byte(v >> 8)
}

func (order littleEndianT) Uint32(b []byte) uint32 {
	_ = b[3] // trap if short
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func (order littleEndianT) PutUint32(b []byte, v uint32) {
	_ = b[3] // trap if short
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func (order littleEndianT) Uint64(b []byte) uint64 {
	_ = b[7] // trap if short
	return uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
		uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56
}

func (order littleEndianT) PutUint64(b []byte, v uint64) {
	_ = b[7] // trap if short
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
	b[4] = byte(v >> 32)
	b[5] = byte(v >> 40)
	b[6] = byte(v >> 48)
	b[7] = byte(v >> 56)
}
