// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package primitives declares the operations that the compiler provides
// directly, for code such as the runtime's that works with raw memory.
// A call to one of these is compiled to the primop of the same name.
// Addresses are uint64s, as the compiler's subset has no
// unsafe.Pointer.
//
// The compiler never compiles the bodies here.  In a native Go build
// they simulate the primitives on a simulated memory, which Simulate
// sets up, so that code that uses them, such as the garbage collector,
// can be run and tested as an ordinary Go program.  Simulate and
// RegionT are only for native use; compiled code can't use them.
//
// The package imports nothing, to keep what the compiler's front end
// has to type check for it small, so the simulation formats its own
// messages.
package primitives

// Load returns the 64-bit word at 'address', which must be 8-byte
// aligned.
func Load(address uint64) uint64 { return *simulatedWord(address, "Load") }

// Store puts 'value' in the 64-bit word at 'address', which must be
// 8-byte aligned.
func Store(address uint64, value uint64) { *simulatedWord(address, "Store") = value }

// CopyWords copies 'count' 64-bit words from 'from' to 'to', in
// increasing order of address.  It does nothing if 'count' is zero.
func CopyWords(to uint64, from uint64, count uint64) {
	for i := range count {
		Store(to+i*8, Load(from+i*8))
	}
}

// ZeroWords sets 'count' 64-bit words, starting at 'address', to zero.
// It does nothing if 'count' is zero.
func ZeroWords(address uint64, count uint64) {
	for i := range count {
		Store(address+i*8, 0)
	}
}

// Thread returns the address of the thread object (see the runtime
// package for its fields).
func Thread() uint64 { return simulatedThread }

// SysRead reads up to len(buffer) bytes from the file descriptor 'fd'
// into buffer, with the read system call (63), and returns the number
// read, 0 at the end of the file, or -1 for an error.  The emulator's
// files are set up by whatever runs it.  The simulation reads from
// files that start empty.
func SysRead(fd uint64, buffer []byte) int {
	n := copy(buffer, simulatedFiles[fd])
	simulatedFiles[fd] = simulatedFiles[fd][n:]
	return n
}

// SysWrite writes buffer to the file descriptor 'fd', with the write
// system call (64), and returns the number of bytes written, or -1 for
// an error.  The simulation appends to the file.
func SysWrite(fd uint64, buffer []byte) int {
	simulatedFiles[fd] = append(simulatedFiles[fd], buffer...)
	return len(buffer)
}

// The simulated files' contents, by file descriptor.
var simulatedFiles = map[uint64][]byte{}

// ReadCSR returns the value of the control and status register 'csr',
// which must be a constant, without writing it (csrrs rd, csr, zero).
func ReadCSR(csr uint64) uint64 {
	if csr == simulatedSeedCSR {
		return simulatedSeed()
	}
	return simulatedCSRs[csr]
}

// SwapCSR sets the control and status register 'csr', which must be a
// constant, to 'value', and returns its old value (csrrw rd, csr, rs1).
// A constant zero value is the zero register, which is how the Zkr
// extension's seed CSR has to be read.
func SwapCSR(csr uint64, value uint64) uint64 {
	if csr == simulatedSeedCSR {
		return simulatedSeed()
	}
	old := simulatedCSRs[csr]
	simulatedCSRs[csr] = value
	return old
}

// The simulated CSRs, which start as zeros.
var simulatedCSRs = map[uint64]uint64{}

// The seed CSR, which, as in the emulator, has only 16 pseudo-random
// bits, from the same generator, starting the same way.
const simulatedSeedCSR = 0x015

var simulatedSeedState uint64 = 0x9E3779B97F4A7C15

func simulatedSeed() uint64 {
	x := simulatedSeedState
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	simulatedSeedState = x
	return x >> 48
}

// Trap stops the program with a breakpoint trap, for errors that it
// can't recover from.  The simulation panics.
func Trap() { panic("Trap") }

// The vector primitives.  A vector has a value in each of its lanes, which is
// what the vector instructions work on.  Each of these takes the number of
// lanes to use, which can be at most the number that a vector has.  Except
// where it says otherwise, the values in the other lanes are not defined.
//
// These are for testing the compiler's vector instructions.  For now a vector
// can't be passed to a procedure or be in use when one is called.

// An Int32VectorT is a vector of int32s.  In the simulation it is a pointer
// to an array that is not changed once it has been returned.
type Int32VectorT *[vectorLanes]int32

// An Int8VectorT is a vector of int8s.  It has as many lanes as an Int32VectorT,
// so it uses only part of a register.
type Int8VectorT *[vectorLanes]int8

// The compiler assumes that a vector register has 256 bits, which is eight
// int32s.
const vectorLanes = 8

// VectorLength returns the number of lanes to use when 'count' elements,
// which can't be negative, are left to be done.  It is zero only if 'count'
// is.
func VectorLength(count int) int { return min(count, vectorLanes) }

// VectorLoad returns a vector of the first 'length' elements of 'from',
// which must have that many.  The compiled code doesn't check this.
func VectorLoad(from []int32, length int) Int32VectorT {
	result := undefinedLanes()
	copy(result[:length], from[:length])
	return result
}

// VectorLoadInt8 is the same as VectorLoad but for int8s.
func VectorLoadInt8(from []int8, length int) Int8VectorT {
	result := new([vectorLanes]int8)
	for i := range result {
		result[i] = -1 // as undefinedLanes does for int32s
	}
	copy(result[:length], from[:length])
	return result
}

// VectorExtend returns the first 'length' lanes of 'x' as int32s.
func VectorExtend(x Int8VectorT, length int) Int32VectorT {
	result := undefinedLanes()
	for i := range length {
		result[i] = int32(x[i])
	}
	return result
}

// VectorStore puts the first 'length' lanes of 'value' in the first 'length'
// elements of 'to', which must have that many.  The compiled code doesn't
// check this.
func VectorStore(to []int32, value Int32VectorT, length int) {
	copy(to[:length], value[:length])
}

// VectorAdd returns the sums of the first 'length' lanes of 'x' and 'y'.
func VectorAdd(x Int32VectorT, y Int32VectorT, length int) Int32VectorT {
	result := undefinedLanes()
	for i := range length {
		result[i] = x[i] + y[i]
	}
	return result
}

// VectorSplat returns a vector with 'value' in its first 'length' lanes.
func VectorSplat(value int32, length int) Int32VectorT {
	result := undefinedLanes()
	for i := range length {
		result[i] = value
	}
	return result
}

// VectorAccumulate returns 'totals' with the first 'length' lanes of 'x' added
// to it.  Its other lanes are the same as in 'totals'.
func VectorAccumulate(totals Int32VectorT, x Int32VectorT, length int) Int32VectorT {
	result := new([vectorLanes]int32)
	*result = *totals
	for i := range length {
		result[i] += x[i]
	}
	return result
}

// VectorSum returns the sum of the first 'length' lanes of 'x'.  'length' can't
// be zero.
func VectorSum(x Int32VectorT, length int) int32 {
	if length == 0 {
		panic("VectorSum of no lanes")
	}
	sum := int32(0)
	for i := range length {
		sum += x[i]
	}
	return sum
}

// VectorMultiply returns the products of the first 'length' lanes of 'x' and
// 'y'.
func VectorMultiply(x Int32VectorT, y Int32VectorT, length int) Int32VectorT {
	result := undefinedLanes()
	for i := range length {
		result[i] = x[i] * y[i]
	}
	return result
}

// A new vector whose lanes all have a value that is unlikely to be right, for
// those that are not set.
func undefinedLanes() Int32VectorT {
	result := new([vectorLanes]int32)
	for i := range result {
		result[i] = -1
	}
	return result
}

// A region of simulated memory: its words, the first of which is at
// 'Address', which is 8-byte aligned.
type RegionT struct {
	Address uint64
	Words   []uint64
}

var simulatedMemory []RegionT
var simulatedThread uint64

// Simulate makes the simulated memory 'memory', whose regions are used,
// not copied, and makes 'thread' the address that Thread returns.
func Simulate(thread uint64, memory []RegionT) {
	simulatedThread = thread
	simulatedMemory = memory
}

// The simulated word at 'address', which 'operation' uses.  An
// unaligned address, or one outside the simulated memory, panics.
func simulatedWord(address uint64, operation string) *uint64 {
	if address%8 == 0 {
		for i := range simulatedMemory {
			region := &simulatedMemory[i]
			if region.Address <= address &&
				address-region.Address < uint64(len(region.Words))*8 {

				return &region.Words[(address-region.Address)/8]
			}
		}
	}
	panic(operation + ": no simulated word at " + hex(address))
}

// 'value' in hexadecimal, as there is no fmt here.
func hex(value uint64) string {
	digits := ""
	for {
		digits = string("0123456789ABCDEF"[value%16]) + digits
		value /= 16
		if value == 0 {
			return "0x" + digits
		}
	}
}
