// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package emulator

import (
	"debug/dwarf"
	"debug/elf"
	"path/filepath"
	"testing"
)

// An object's line information reads back, through debug/elf, which
// applies the object's relocations to its debug sections, as the same
// lines at the same offsets in .text.
func TestObjectLineInfo(t *testing.T) {
	lines := []LineRecord{
		{"a.go", 3}, {"a.go", 3}, {"a.go", 4},
		{}, // a gap
		{"b.go", 10}, {"b.go", 12},
	}
	object := &ObjectT{Text: make([]byte, len(lines)*4)}
	AddObjectLineInfo(object, lines)
	path := filepath.Join(t.TempDir(), "lines.o")
	err := WriteElfObject(object, path)
	if err != nil {
		t.Fatalf("WriteElfObject: %s", err)
	}
	file, err := elf.Open(path)
	if err != nil {
		t.Fatalf("elf.Open: %s", err)
	}
	defer file.Close()
	for _, name := range []string{".rela.debug_info", ".rela.debug_line"} {
		if file.Section(name) == nil {
			t.Errorf("no %s section", name)
		}
	}
	data, err := file.DWARF()
	if err != nil {
		t.Fatalf("DWARF: %s", err)
	}
	reader := data.Reader()
	unit, err := reader.Next()
	if err != nil || unit == nil {
		t.Fatalf("no compile unit: %v", err)
	}
	lineReader, err := data.LineReader(unit)
	if err != nil || lineReader == nil {
		t.Fatalf("no line table: %v", err)
	}
	type rowT struct {
		address uint64
		file    string
		line    int
	}
	want := []rowT{{0, "a.go", 3}, {8, "a.go", 4}, {16, "b.go", 10},
		{20, "b.go", 12}}
	got := []rowT{}
	for {
		var entry dwarf.LineEntry
		err := lineReader.Next(&entry)
		if err != nil {
			break
		}
		if !entry.EndSequence {
			got = append(got,
				rowT{entry.Address, filepath.Base(entry.File.Name), entry.Line})
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got rows %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d is %v, want %v", i, got[i], want[i])
		}
	}
}
