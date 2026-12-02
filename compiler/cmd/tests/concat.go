// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

import (
	"errors"
	"strconv"
)

// String concatenation, and the compiler's strconv.Itoa.

// Prints 1 if a and b are the same string, and 0 if not.
func printSame(a string, b string) {
	if a == b {
		print(1)
	} else {
		print(0)
	}
}

// n = 3 -> 3, 1, 9, 1, 0, 1, 1, 1, 16, 98, 1, 1
func stringConcat(n int) int {
	s := "abc"
	t := s[:n-1] + "d"
	print(len(t))
	printSame(t, "abd")
	u := t + t + s
	print(len(u))
	printSame(u, "abdabdabc")
	empty := s[:0] + ""
	print(len(empty))
	printSame(empty+s, s)
	printSame(s+empty, s)
	v := "x"
	for i := 0; i < n; i++ {
		v += s[i : i+1]
	}
	printSame(v, "xabc")
	err := errors.New("bad input")
	message := "tls13: " + err.Error()
	print(len(message))
	print(int(message[7]))
	b := []byte{'h', 'i'}
	printSame(string(b)+"!", "hi!")
	t = "changed"
	printSame(u, "abdabdabc")
	return 0
}

// n = 3 -> 1, 1, 1, 1, 1, 1, 20, 1
func itoa(n int) int {
	printSame(strconv.Itoa(0), "0")
	printSame(strconv.Itoa(n), "3")
	printSame(strconv.Itoa(-n*1000), "-3000")
	printSame(strconv.Itoa(1234567890), "1234567890")
	min := -1 << 63
	printSame(strconv.Itoa(min), "-9223372036854775808")
	printSame(strconv.Itoa(1<<63-1), "9223372036854775807")
	print(len(strconv.Itoa(min)))
	printSame("peer sent alert "+strconv.Itoa(n*10+2), "peer sent alert 32")
	return 0
}
