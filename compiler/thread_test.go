// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"testing"

	"github.com/s48/riscv/compiler/runtime"
)

// The runtime package's copies of the thread object's offsets, and of
// the header sizes, must match the compiler's.
func TestThreadLayout(t *testing.T) {
	fields := []struct {
		name     string
		compiler int
		runtime  int
	}{
		{"heap base", ThreadHeapBase, runtime.ThreadHeapBase},
		{"heap pointer", ThreadHeapPointer, runtime.ThreadHeapPointer},
		{"heap limit", ThreadHeapLimit, runtime.ThreadHeapLimit},
		{"zero object", threadZeroObject, runtime.ThreadZeroObject},
		{"bitmap", ThreadBitmap, runtime.ThreadBitmap},
		{"bitmap base", ThreadBitmapBase, runtime.ThreadBitmapBase},
		{"other base", ThreadOtherBase, runtime.ThreadOtherBase},
		{"other limit", ThreadOtherLimit, runtime.ThreadOtherLimit},
		{"roots start", ThreadRootsStart, runtime.ThreadRootsStart},
		{"roots end", ThreadRootsEnd, runtime.ThreadRootsEnd},
		{"object header size", ObjectHeaderSize, runtime.ObjectHeaderSize},
		{"array header size", ArrayHeaderSize, runtime.ArrayHeaderSize},
	}
	for _, field := range fields {
		if field.compiler != field.runtime {
			t.Errorf("the %s is %d in the compiler and %d in the runtime",
				field.name, field.compiler, field.runtime)
		}
	}
}
