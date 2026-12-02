// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"bytes"
	"crypto/rand"

	"github.com/s48/riscv/compiler/runtime/primitives"
)

// The seed CSR, and the compiler's crypto/rand.  The emulator's seed is
// pseudo-random and the same in every run, as is the simulation's, so
// the bytes are known: the expected values came from running the
// compiler's crypto/rand natively, with the simulated seed.
// n = 3 -> 56347, 25840, 1, 221, 161, 215, 50, 20, 1, 1
func randomBytes(n int) int {
	// The seed CSR, read as Zkr requires, with csrrw rd, seed, zero.
	a := primitives.SwapCSR(0x015, 0) & 0xFFFF
	b := primitives.SwapCSR(0x015, 0) & 0xFFFF
	print(int(a))
	print(int(b))
	first := make([]byte, 100)
	count, err := rand.Read(first)
	printBool(count == 100 && err == nil)
	for i := 0; i < n; i++ {
		print(int(first[i]))
	}
	print(int(first[99]))
	second := make([]byte, 40)
	rand.Read(second)
	print(int(second[0]))
	printBool(!bytes.Equal(first[:40], second))
	count, err = rand.Read(nil)
	printBool(count == 0 && err == nil)
	return 0
}
