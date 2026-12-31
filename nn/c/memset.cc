// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// With vector instructions g++ clears some arrays by calling memset, and the
// programs aren't linked with a C library.  In these benchmarks that is only
// done while setting up, so it isn't part of the cost of a kernel.

#include <cstddef>

// The attribute stops g++ from turning the loop into a call to memset.
extern "C" __attribute__((optimize("no-tree-loop-distribute-patterns")))
void *memset(void *to, int value, size_t size) {
  unsigned char *bytes = static_cast<unsigned char *>(to);
  for (size_t i = 0; i < size; i++) {
    bytes[i] = value;
  }
  return to;
}
