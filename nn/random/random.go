// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Pseudo-random test data, the same as that made by c/random.h.
package random

// A 32-bit xorshift generator.  State must not be zero.
type RandomT struct {
	State uint32
}

func (r *RandomT) Next() uint32 {
	x := r.State
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	r.State = x
	return x
}

func (r *RandomT) Int8() int8 {
	return int8(r.Next() >> 24)
}

// Returns a value from -2048 to 2047.
func (r *RandomT) Bias() int32 {
	return int32(r.Next()>>20) - 2048
}

// Returns a fixed-point multiplier from 0.5 to 1, with the point at bit
// 31: a value from 2^30 to 2^31-1.
func (r *RandomT) Multiplier() int32 {
	return int32(1<<30 | r.Next()>>2)
}
