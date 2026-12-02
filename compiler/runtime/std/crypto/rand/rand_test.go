// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package rand

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

// The package's SHA-256 matches the standard library's, at every
// length up to three blocks, which covers both one- and two-block
// tails.
func TestSum256(t *testing.T) {
	data := make([]byte, 192)
	for i := range data {
		data[i] = byte(i*7 + 3)
	}
	for n := 0; n <= len(data); n++ {
		got := sum256(data[:n])
		want := sha256.Sum256(data[:n])
		if got != want {
			t.Fatalf("sum256 of %d bytes: %x, want %x", n, got, want)
		}
	}
}

// Read fills the buffer, and successive reads differ.
func TestRead(t *testing.T) {
	first := make([]byte, 100)
	n, err := Read(first)
	if n != len(first) || err != nil {
		t.Fatalf("Read returned %d, %v", n, err)
	}
	second := make([]byte, 100)
	Read(second)
	if bytes.Equal(first, second) {
		t.Fatal("two reads returned the same bytes")
	}
	if bytes.Equal(first[:32], first[32:64]) {
		t.Fatal("two blocks of one read are the same")
	}
	n, err = Read(nil)
	if n != 0 || err != nil {
		t.Fatalf("Read(nil) returned %d, %v", n, err)
	}
}
