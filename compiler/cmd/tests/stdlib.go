// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"bytes"
	"encoding/binary"
	"slices"
)

// The compiler's versions of standard packages, which it uses in place
// of the standard ones.  Natively this uses the standard ones.

func printBool(b bool) {
	if b {
		print(1)
	} else {
		print(0)
	}
}

// n = 3 -> 1, 0, 0, 1, 1, 8, 16909060, 84281096, 1800, 3, 205, 18, 136, 17,
// 30600, 171, 3, 939, 22136, 8, 254, 1, 1
func stdPackages(n int) int {
	a := []byte{1, 2, 3}
	b := []byte{1, 2, 3}
	printBool(bytes.Equal(a, b))
	b[2] = byte(n + 1)
	printBool(bytes.Equal(a, b))
	printBool(bytes.Equal(a[:2], b))
	var empty []byte
	printBool(bytes.Equal(empty, []byte{}))

	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, 0x0102030405060708)
	print(int(buf[0]))
	print(int(buf[7]))
	print(int(binary.BigEndian.Uint64(buf) >> 32))
	print(int(binary.BigEndian.Uint32(buf[4:])))
	print(int(binary.BigEndian.Uint16(buf[6:])))
	binary.BigEndian.PutUint32(buf, uint32(n)<<24|0xABCD)
	binary.BigEndian.PutUint16(buf[4:], 0x1234)
	print(int(buf[0]))
	print(int(buf[3]))
	print(int(buf[4]))

	binary.LittleEndian.PutUint64(buf, 0x1122334455667788)
	print(int(buf[0]))
	print(int(buf[7]))
	print(int(binary.LittleEndian.Uint64(buf) & 0xFFFF))
	binary.LittleEndian.PutUint32(buf, uint32(n)<<8|0xAB)
	print(int(buf[0]))
	print(int(buf[1]))
	print(int(binary.LittleEndian.Uint32(buf)))
	binary.LittleEndian.PutUint16(buf[6:], 0x5678)
	print(int(binary.LittleEndian.Uint16(buf[6:])))

	bufs := [][]byte{a, b, nil, []byte("xy")}
	all := slices.Concat(bufs...)
	print(len(all))
	print(sumBytes(all))
	all[0] = 9
	print(int(a[0]))
	none := slices.Concat([][]byte{nil, {}}...)
	printBool(none == nil)
	return 0
}

// The buffer is too short.
// n = 3 -> 3, then a trap
func stdBinaryShort(n int) int {
	buf := make([]byte, 8)
	print(n)
	print(int(binary.BigEndian.Uint64(buf[n:])))
	return 0
}
