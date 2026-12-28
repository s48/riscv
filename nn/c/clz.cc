// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// g++ compiles __builtin_clz, which TFLite Micro's softmax uses, into a
// call to libgcc's __clzdi2, as rv64im has no instruction for it.  The
// toolchain's libgcc is only built for hardware floating point, which
// can't be linked with rv64im code, so this is one for the emulator.

// Returns the number of zero bits above the highest one bit in x, which
// must not be zero.  This is a binary search, not a loop over the bits,
// which g++ could turn back into a call to __clzdi2.
extern "C" int __clzdi2(unsigned long x) {
  int zeros = 0;
  if (x >> 32 == 0) {
    zeros += 32;
    x <<= 32;
  }
  if (x >> 48 == 0) {
    zeros += 16;
    x <<= 16;
  }
  if (x >> 56 == 0) {
    zeros += 8;
    x <<= 8;
  }
  if (x >> 60 == 0) {
    zeros += 4;
    x <<= 4;
  }
  if (x >> 62 == 0) {
    zeros += 2;
    x <<= 2;
  }
  if (x >> 63 == 0) {
    zeros += 1;
  }
  return zeros;
}
