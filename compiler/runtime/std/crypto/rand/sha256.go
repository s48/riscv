// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package rand

// SHA-256 (FIPS 180-4), for the generator.  The TLS code has its own,
// which this package can't import, so this is a small one of its own,
// checked against the standard library's in rand_test.go.

var sha256K = [64]uint32{
	0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5,
	0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
	0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3,
	0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
	0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc,
	0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
	0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7,
	0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
	0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13,
	0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
	0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3,
	0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
	0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5,
	0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
	0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208,
	0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
}

// sum256 returns the SHA-256 hash of data.
func sum256(data []byte) [32]byte {
	h := [8]uint32{
		0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
		0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
	}
	whole := len(data) / 64 * 64
	for at := 0; at < whole; at += 64 {
		sha256Block(&h, data[at:at+64])
	}
	// The rest of the data, the 0x80 byte, zeros, and the length in
	// bits, big-endian, which take one block or two.
	var tail [128]byte
	rest := copy(tail[:], data[whole:])
	tail[rest] = 0x80
	tailLength := 64
	if 56 <= rest {
		tailLength = 128
	}
	bits := uint64(len(data)) * 8
	for i := 0; i < 8; i++ {
		tail[tailLength-1-i] = byte(bits >> (8 * i))
	}
	for at := 0; at < tailLength; at += 64 {
		sha256Block(&h, tail[at:at+64])
	}
	var sum [32]byte
	for i := 0; i < 8; i++ {
		sum[4*i] = byte(h[i] >> 24)
		sum[4*i+1] = byte(h[i] >> 16)
		sum[4*i+2] = byte(h[i] >> 8)
		sum[4*i+3] = byte(h[i])
	}
	return sum
}

func rotateRight(x uint32, n uint32) uint32 {
	return x>>n | x<<(32-n)
}

// Adds one 64-byte block to the hash 'h'.
func sha256Block(h *[8]uint32, block []byte) {
	var w [64]uint32
	for i := 0; i < 16; i++ {
		w[i] = uint32(block[4*i])<<24 | uint32(block[4*i+1])<<16 |
			uint32(block[4*i+2])<<8 | uint32(block[4*i+3])
	}
	for i := 16; i < 64; i++ {
		s0 := rotateRight(w[i-15], 7) ^ rotateRight(w[i-15], 18) ^ w[i-15]>>3
		s1 := rotateRight(w[i-2], 17) ^ rotateRight(w[i-2], 19) ^ w[i-2]>>10
		w[i] = w[i-16] + s0 + w[i-7] + s1
	}
	a, b, c, d := h[0], h[1], h[2], h[3]
	e, f, g, hh := h[4], h[5], h[6], h[7]
	for i := 0; i < 64; i++ {
		s1 := rotateRight(e, 6) ^ rotateRight(e, 11) ^ rotateRight(e, 25)
		ch := e&f ^ ^e&g
		t1 := hh + s1 + ch + sha256K[i] + w[i]
		s0 := rotateRight(a, 2) ^ rotateRight(a, 13) ^ rotateRight(a, 22)
		maj := a&b ^ a&c ^ b&c
		t2 := s0 + maj
		hh, g, f, e = g, f, e, d+t1
		d, c, b, a = c, b, a, t1+t2
	}
	h[0] += a
	h[1] += b
	h[2] += c
	h[3] += d
	h[4] += e
	h[5] += f
	h[6] += g
	h[7] += hh
}
