// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The entry point for the emulator, which sets sp.  a0 is passed to
// main, and main's result is the exit status.

	.section .text.start
	.globl _start
_start:
	call main
	li a7, 93
	ecall
