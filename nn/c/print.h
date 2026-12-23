// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// print(), as in the Go benchmarks: in the emulator, its print system
// call (a7 = 1); natively, printf.

#ifndef PRINT_H_
#define PRINT_H_

#ifdef NATIVE
#include <stdio.h>
static inline void print(long value) { printf("print(%ld)\n", value); }
#else
static inline void print(long value) {
  register long a0 __asm__("a0") = value;
  register long a7 __asm__("a7") = 1;
  __asm__ volatile("ecall" : : "r"(a0), "r"(a7) : "memory");
}
#endif

#endif  // PRINT_H_
