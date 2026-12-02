// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package rand is the compiler's version of the standard library's
// crypto/rand package, which the compiler uses in its place (see
// substitutePackages in the compiler's compiler.go).  It has only Read,
// written in the compiler's subset.
//
// The bytes come from a hash-based generator seeded from the RISC-V
// seed CSR (see Seed):
//   - On first use, 16 reads of 16 bits each, 256 bits in all, are
//     hashed into a 32-byte key.
//   - Output block i of a Read is SHA-256(key || counter || 0), with the
//     counter incremented for each block.
//   - At the end of each Read the key is replaced by
//     SHA-256(key || counter || 1), so that the bytes already returned
//     can't be recovered from the generator's state afterwards.
//
// The emulator's seed CSR is only pseudo-random, so in the emulator the
// bytes are the same in every run.  The generator is not reentrant,
// which suits the single-threaded device.
package rand

import "github.com/s48/riscv/compiler/runtime/primitives"

// The generator's state.
var key [32]byte
var counter uint64
var seeded bool

// The input to each hash: the key, the counter, big-endian, and a byte
// that tells output blocks from new keys.
const hashInputSize = 32 + 8 + 1

// Read fills b with random bytes.  It always returns len(b) and a nil
// error.
func Read(b []byte) (n int, err error) {
	if !seeded {
		setKey()
	}
	var input [hashInputSize]byte
	for done := 0; done < len(b); {
		makeHashInput(&input, 0)
		block := sum256(input[:])
		counter++
		done += copy(b[done:], block[:])
	}
	makeHashInput(&input, 1)
	key = sum256(input[:])
	counter++
	return len(b), nil
}

// The seed CSR's number.
const seedCSR = 0x015

// Seed returns 16 bits from the seed CSR, from the Zkr extension, an
// entropy source for seeding a random bit generator.  Zkr requires it
// to be read with csrrw rd, seed, zero, which SwapCSR with a zero value
// is.  The emulator implements only part of it: the low 16 bits are
// pseudo-random, the same in every run, and the rest are zero.  This is
// not part of the standard crypto/rand.
func Seed() uint64 {
	return primitives.SwapCSR(seedCSR, 0) & 0xFFFF
}

// Sets the key from 256 bits from the seed CSR.
func setKey() {
	var entropy [32]byte
	for i := 0; i < 16; i++ {
		bits := Seed()
		entropy[2*i] = byte(bits)
		entropy[2*i+1] = byte(bits >> 8)
	}
	key = sum256(entropy[:])
	seeded = true
}

// Puts the key, the counter and 'kind' in 'input'.
func makeHashInput(input *[hashInputSize]byte, kind byte) {
	copy(input[:32], key[:])
	for i := 0; i < 8; i++ {
		input[32+i] = byte(counter >> (56 - 8*i))
	}
	input[40] = kind
}
