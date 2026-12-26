// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Pseudo-random test data, the same as that made by ../random.

#ifndef RANDOM_H_
#define RANDOM_H_

#include <stdint.h>

// A 32-bit xorshift generator.  The state must not be zero.
static inline uint32_t random_next(uint32_t* state) {
  uint32_t x = *state;
  x ^= x << 13;
  x ^= x >> 17;
  x ^= x << 5;
  *state = x;
  return x;
}

static inline int8_t random_int8(uint32_t* state) {
  return (int8_t)(random_next(state) >> 24);
}

// Returns a value from -2048 to 2047.
static inline int32_t random_bias(uint32_t* state) {
  return (int32_t)(random_next(state) >> 20) - 2048;
}

// A fixed-point multiplier from 0.5 to 1, with the point at bit 31: a
// value from 2^30 to 2^31-1.
static inline int32_t random_multiplier(uint32_t* state) {
  return (int32_t)(1 << 30 | random_next(state) >> 2);
}

#endif  // RANDOM_H_
