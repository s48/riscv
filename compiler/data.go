// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"debug/elf"
	"encoding/binary"
	"fmt"
	"go/constant"
	"slices"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
)

// A module's data section, which holds the aggregate templates, then the
// string literals, and then the package variables, each doubleword
// aligned.  Identical templates and strings are put in only once.  A
// string literal is its bytes.  The package variables start with their
// static values, or zero.  Addresses in the data are relocated by the
// linker, and the relocations are added to the object when the data is
// written.  Offsets are in bytes from the start of the section.
type dataSectionT struct {
	size            int
	templates       [][]byte
	templateOffsets map[string]int
	strings         []string // string literals, in the order laid out
	stringOffsets   map[string]int
	packageVars     []objectVarT
	varOffsets      map[string]int    // by symbol
	labels          map[uint64]string // for the listing, by offset
}

// Lays out a data section with 'templates', the string literals
// 'strings', and 'packageVars'.
func makeDataSection(
	templates [][]byte,
	strings []string,
	packageVars []objectVarT,
) *dataSectionT {
	data := &dataSectionT{
		templateOffsets: map[string]int{},
		stringOffsets:   map[string]int{},
		packageVars:     packageVars,
		varOffsets:      map[string]int{},
		labels:          map[uint64]string{},
	}
	for _, template := range templates {
		_, found := data.templateOffsets[string(template)]
		if !found {
			data.labels[uint64(data.size)] = fmt.Sprintf("data%d",
				len(data.templates))
			data.templateOffsets[string(template)] = data.size
			cps.Push(&data.templates, template)
			data.size += (len(template) + 7) &^ 7
		}
	}
	for _, value := range strings {
		data.addString(value)
	}
	for _, packageVar := range packageVars {
		if packageVar.isString && len(packageVar.value) != 0 {
			data.addString(string(packageVar.value))
		}
	}
	for _, packageVar := range packageVars {
		data.labels[uint64(data.size)] = packageVar.name
		data.varOffsets[packageVar.symbol] = data.size
		data.size += (packageVar.size + 7) &^ 7
	}
	return data
}

// The package variable 'packageVar' as link needs it.  A variable that
// starts with a string has the address of the string literal's bytes,
// which are added to the data with the others, and its length.  One
// that starts with a composite literal of constants has their bytes.
func makeObjectVar(packageVar front.PackageVarT) objectVarT {
	vart := packageVar.Var
	nativeType := convertType(vart.Type)
	result := objectVarT{
		symbol: packageSymbol(vart),
		name:   vart.Name,
		global: true,
		size:   nativeType.sizeBytes(),
	}
	if packageVar.Value != nil && packageVar.Value.Kind() == constant.String {
		result.isString = true
		result.value = []byte(constant.StringVal(packageVar.Value))
	} else if packageVar.Value != nil {
		value := make([]byte, result.size)
		if !putConstantInTemplate(value, 0, nativeType, packageVar.Value) {
			panicf("can't put the value of package variable %s in the data",
				vart.Name)
		}
		if slices.ContainsFunc(value, func(b byte) bool { return b != 0 }) {
			result.value = value
		}
	} else if packageVar.Elements != nil {
		// A composite literal of integer constants.
		value := make([]byte, result.size)
		for _, element := range packageVar.Elements {
			offset, fieldType := pathOffset(nativeType, element.Path)
			if !putConstantInTemplate(value, offset, fieldType, element.Value) {
				panicf("can't put the value of package variable %s in the data",
					vart.Name)
			}
		}
		if slices.ContainsFunc(value, func(b byte) bool { return b != 0 }) {
			result.value = value
		}
	}
	// A variable that can hold heap addresses is one of the garbage
	// collector's roots.
	if 0 < len(pointerOffsets(nativeType)) {
		result.descriptor = objectDescriptor(nativeType)
	}
	return result
}

// Adds the string literal 'value', with its record and bytes, if it is
// not already in the data.
func (data *dataSectionT) addString(value string) {
	_, found := data.stringOffsets[value]
	if !found {
		data.labels[uint64(data.size)] = fmt.Sprintf("string%d", len(data.strings))
		data.stringOffsets[value] = data.size
		cps.Push(&data.strings, value)
		data.size += (len(value) + 7) &^ 7
	}
}

// The offsets of a template and a string literal's bytes.
func (data *dataSectionT) templateOffset(template []byte) int {
	return data.templateOffsets[string(template)]
}

func (data *dataSectionT) stringOffset(value string) int {
	return data.stringOffsets[value]
}

// The offset of the package variable whose symbol is 'symbol', if it is
// in this section, and not in another object.
func (data *dataSectionT) varOffset(symbol string) (int, bool) {
	offset, found := data.varOffsets[symbol]
	return offset, found
}

// Puts the section's contents in the .data of 'object', and adds their
// relocations to it, listing them if asked.
func (data *dataSectionT) write(object *emulator.ObjectT) {
	bytes := make([]byte, data.size)
	put := func(at int, contents []byte) {
		copy(bytes[at:], contents)
		if *printListing {
			fmt.Printf("%s:\n", data.labels[uint64(at)])
			for offset := 0; offset < len(contents); offset += 8 {
				padded := make([]byte, 8)
				copy(padded, contents[offset:])
				fmt.Printf("  data+%04x: .dword 0x%016x\n",
					at+offset, binary.LittleEndian.Uint64(padded))
			}
		}
	}
	for _, template := range data.templates {
		put(data.templateOffsets[string(template)], template)
	}
	for _, value := range data.strings {
		put(data.stringOffsets[value], []byte(value))
	}
	for _, packageVar := range data.packageVars {
		at := data.varOffsets[packageVar.symbol]
		if packageVar.isString {
			// The data pointer, which is null for "", and the length.
			if len(packageVar.value) != 0 {
				object.AddDataReloc(&emulator.RelocT{
					Offset: uint64(at),
					Type:   elf.R_RISCV_64,
					Symbol: ".data",
					Addend: int64(data.stringOffsets[string(packageVar.value)]),
				})
			}
			parts := make([]byte, packageVar.size)
			binary.LittleEndian.PutUint64(parts[sliceLength:],
				uint64(len(packageVar.value)))
			put(at, parts)
		} else if packageVar.value != nil {
			put(at, packageVar.value)
		} else {
			put(at, make([]byte, packageVar.size))
		}
	}
	object.Data = bytes
}

// Adds the symbols for the package variables to 'object'.
func (data *dataSectionT) addSymbols(object *emulator.ObjectT) {
	for _, packageVar := range data.packageVars {
		object.AddSymbol(&emulator.ObjectSymbolT{
			Name:    packageVar.symbol,
			Section: emulator.DataSection,
			Value:   uint64(data.varOffsets[packageVar.symbol]),
			Size:    uint64(packageVar.size),
			Global:  packageVar.global,
			Type:    elf.STT_OBJECT,
		})
	}
}
