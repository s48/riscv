// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import "testing"

func TestPathToPrefix(t *testing.T) {
	for _, test := range []struct{ path, prefix string }{
		{"tests", "tests"},
		{"example.com/probe/sub", "example.com/probe/sub"},
		{"gopkg.in/yaml.v3", "gopkg.in/yaml%2ev3"},
		{"a.b/c%d", "a.b/c%25d"},
		{"x/a b\"c", "x/a%20b%22c"},
	} {
		prefix := pathToPrefix(test.path)
		if prefix != test.prefix {
			t.Errorf("pathToPrefix(%q) = %q, want %q", test.path, prefix,
				test.prefix)
		}
	}
}
