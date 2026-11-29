// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

type strPairT struct {
	a string
	b string
}

func strLen(s string) int {
	return len(s)
}

// Literals, len, indexing, slicing, conversions, and comparisons that
// 'if's test.
func stringBasics(n int) int {
	s := "hello"
	print(len(s))
	print(int(s[1]))
	print(int(s[n-1]))
	t := s[1 : n-1]
	print(len(t))
	print(int(t[2]))
	u := s[n:]
	print(len(u))
	var z string
	print(len(z))
	print(strLen("abc") + strLen(t))
	b := []byte(s)
	b[0] = 'j'
	print(int(s[0]))
	r := string(b)
	print(int(r[0]))
	b[1] = 'a'
	print(int(r[1]))
	print(len(r))
	e := string(b[:0])
	print(len(e))
	if r == "jello" {
		print(1)
	}
	if r != s {
		print(2)
	}
	if s < r {
		print(3)
	}
	if t <= "ell" {
		print(4)
	}
	x := s[:2]
	if s > x {
		print(5)
	}
	if s >= s[:n] {
		print(6)
	}
	if x == "hex" {
		print(-1)
	} else {
		print(7)
	}
	p := strPairT{"x", s}
	print(len(p.a) + len(p.b))
	a := [2]string{"ab", t}
	print(len(a[0]) + len(a[1]))
	switch r {
	case "hello":
		print(-1)
	case "jello":
		print(8)
	}
	return 0
}
