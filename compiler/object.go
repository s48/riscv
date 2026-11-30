// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"debug/elf"
	"encoding/binary"
	"flag"
	"fmt"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/cps"
)

// A module is compiled to a relocatable ELF object, which a standard
// linker, GNU ld, links with the runtime object to make an executable.
//
// Jumps and code addresses within the module's .text are filled in here,
// as the linker does not change them without relaxation, which nothing
// here asks for.  An address in .data, which the linker places, is
// loaded PC-relative by an auipc and an addi with R_RISCV_PCREL_HI20
// and R_RISCV_PCREL_LO12_I relocations; the second refers to a local
// label on the auipc.  An address stored in .data, such as a string's
// data pointer, has an R_RISCV_64 relocation.
//
// The package procedures and variables have symbols, named for their
// package, which are global if they are exported.  The entry point's is
// always global, as the runtime refers to it.

var linker = flag.String("ld", "riscv64-unknown-elf-ld", "GNU ld for RISC-V.")
var objectDir = flag.String("objdir", "", "Keep the objects and the linker script in this directory.")

// Puts the module's code, from its code blocks, method entry points, and
// library routines, in the object's .text, listing it if asked.
func (module *moduleT) writeText() {
	module.object.Text = make([]byte, module.instCount*4)
	for k, block := range module.codeBlocks {
		if module.entryBlocks[k] {
			at := (module.blockOffsets[k] - methodEntrySize) * 4
			module.writeWords(block.String()+" method entry", at, methodEntry())
		}
		if *printListing {
			fmt.Printf("%s:\n", block)
		}
		at := module.blockOffsets[k] * 4
		for _, insts := range block.Instructions {
			at = module.writeInsts(insts, at)
		}
	}
	for k, routine := range module.routines {
		module.writeWords(routine.name, module.routineOffsets[routine.name]*4, module.routineCode[k])
	}
}

// Writes instructions that need nothing filled in at byte offset 'at' in
// .text.
func (module *moduleT) writeWords(name string, at int, words []uint32) {
	if *printListing {
		fmt.Printf("%s:\n", name)
	}
	for _, bits := range words {
		binary.LittleEndian.PutUint32(module.object.Text[at:], bits)
		if *printListing {
			fmt.Printf("  %s\n", emulator.Disassemble(uint64(at), bits, module.labels))
		}
		at += 4
	}
}

// Writes the instructions for one call at byte offset 'at' in .text,
// filling in the offsets of jumps and of the addresses in .text that they
// load, and adding relocations for those in .data.  Returns the offset
// after them.
func (module *moduleT) writeInsts(insts []instT, at int) int {
	addiBits := uint32(0) // for the addi after an auipc that has been filled in
	for j, inst := range insts {
		if inst.callTo != nil {
			// Fill in the offset to the called procedure.
			jal := &riscvInstsT{}
			jal.jFormat(module.procOffsets[inst.callTo]*4-at, rReturn, 0x6f)
			inst.bits = jal.instructions[0]
		}
		if inst.routine != "" {
			jal := &riscvInstsT{}
			jal.jFormat(module.routineOffsets[inst.routine]*4-at, rReturn, 0x6f)
			inst.bits = jal.instructions[0]
		}
		target, inData, isAddress := module.addressTarget(inst)
		if isAddress && inData {
			module.relocateDataAddress(at, target)
		} else if isAddress {
			// Fill in the auipc and the addi after it.
			inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits, target-at)
		} else if addiBits != 0 {
			inst.bits, addiBits = addiBits, 0
		}
		binary.LittleEndian.PutUint32(module.object.Text[at:], inst.bits)
		if *printListing {
			fmt.Printf("  %-20s %d\n",
				emulator.Disassemble(uint64(at), inst.bits, module.labels),
				inst.pos)
		}
		at += 4
	}
	return at
}

// If 'inst' is an auipc that loads an address, returns the address's
// byte offset and whether it is in .data: that of a template, of a
// package variable, or of a string literal's record, or, in .text, of a
// place in a procedure's code.
func (module *moduleT) addressTarget(inst instT) (int, bool, bool) {
	if inst.data != nil {
		return module.dataOffsets[string(inst.data)], true, true
	} else if inst.variable != nil {
		return module.varOffsets[inst.variable], true, true
	} else if inst.isString {
		return module.stringOffsets[inst.stringValue], true, true
	} else if inst.codeOf != nil {
		return module.procOffsets[inst.codeOf]*4 + inst.codeOffset, false, true
	}
	return 0, false, false
}

// Adds the relocations for the auipc at 'at' in .text, and the addi
// after it, which load the address 'target' bytes into .data.
func (module *moduleT) relocateDataAddress(at int, target int) {
	object := module.object
	label := fmt.Sprintf(".Lpcrel%d", len(object.TextRelocs))
	cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
		Name:    label,
		Section: emulator.TextSection,
		Value:   uint64(at),
		Type:    elf.STT_NOTYPE,
	})
	cps.Push(&object.TextRelocs, &emulator.RelocT{
		Offset: uint64(at),
		Type:   elf.R_RISCV_PCREL_HI20,
		Symbol: ".data",
		Addend: int64(target),
	})
	cps.Push(&object.TextRelocs, &emulator.RelocT{
		Offset: uint64(at + 4),
		Type:   elf.R_RISCV_PCREL_LO12_I,
		Symbol: label,
	})
}

// Puts the templates, string literals, and package variables in the
// object's .data, listing them if asked.
func (module *moduleT) writeData() {
	module.object.Data = make([]byte, module.dataSize)
	for _, data := range module.dataBlocks {
		module.putData(module.dataOffsets[string(data)], data)
	}
	for _, value := range module.stringData {
		at := module.stringOffsets[value]
		module.putData(at, append(module.stringRecord(value, at), value...))
	}
	for _, packageVar := range module.packageVars {
		module.putData(module.varOffsets[packageVar.Var], module.varData[packageVar.Var])
	}
}

// Copies 'data' into .data at byte offset 'at', listing it if asked.
func (module *moduleT) putData(at int, data []byte) {
	copy(module.object.Data[at:], data)
	if *printListing {
		fmt.Printf("%s:\n", module.dataLabels[uint64(at)])
		for offset := 0; offset < len(data); offset += 8 {
			padded := make([]byte, 8)
			copy(padded, data[offset:])
			fmt.Printf("  data+%04x: .dword 0x%016x\n",
				at+offset, binary.LittleEndian.Uint64(padded))
		}
	}
}

// Adds symbols for the package procedures and variables, and local ones
// for the library routines, which make listings of the object easier to
// read.
func (module *moduleT) addSymbols() {
	object := module.object
	for i, val := range module.funcVals {
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name:    module.symbolName(val.Name),
			Section: emulator.TextSection,
			Value:   uint64(module.procOffsets[val] * 4),
			Global:  i == 0 || token.IsExported(module.funcVars[i].Name),
			Type:    elf.STT_FUNC,
		})
	}
	for _, packageVar := range module.packageVars {
		vart := packageVar.Var
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name:    module.symbolName(vart.Name),
			Section: emulator.DataSection,
			Value:   uint64(module.varOffsets[vart]),
			Size:    uint64(len(module.varData[vart])),
			Global:  token.IsExported(vart.Name),
			Type:    elf.STT_OBJECT,
		})
	}
	for name, offset := range module.routineOffsets {
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name:    name,
			Section: emulator.TextSection,
			Value:   uint64(offset * 4),
			Type:    elf.STT_FUNC,
		})
	}
}

// The symbol for 'name', which is a package procedure's name, such as
// 'f', 'T.m', or '(*T).m', or a package variable's.  The package is
// named by its import path, as package names are not unique.
func (module *moduleT) symbolName(name string) string {
	return pathToPrefix(module.packagePath) + "." + name
}

// The import path 'path' as the prefix of its package's symbols, escaped
// as Go's own linker does (cmd/internal/objabi.PathToPrefix).  A '.'
// after the last '/' is escaped, so that 'gopkg.in/yaml.v3.F' cannot be
// both F in gopkg.in/yaml.v3 and the method v3.F in gopkg.in/yaml, as are
// '%', '"', and control characters and spaces.
func pathToPrefix(path string) string {
	slash := strings.LastIndex(path, "/")
	var result strings.Builder
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c <= ' ' || (c == '.' && slash < i) || c == '%' || c == '"' || 0x7F <= c {
			fmt.Fprintf(&result, "%%%02x", c)
		} else {
			result.WriteByte(c)
		}
	}
	return result.String()
}

// Writes the module and the runtime as objects, links them with GNU ld,
// and returns a CPU with the executable loaded.  The objects and the
// executable are in a temporary directory, or in the -objdir directory,
// and the executable is copied to 'executableName' if that is not empty.
func (module *moduleT) link(executableName string) *emulator.CpuT {
	dir := *objectDir
	if dir != "" {
		err := os.MkdirAll(dir, 0755)
		if err != nil {
			panicf("making %s: %s", dir, err)
		}
	} else {
		temp, err := os.MkdirTemp("", "riscv-link-")
		if err != nil {
			panicf("making a directory for linking: %s", err)
		}
		defer os.RemoveAll(temp)
		dir = temp
	}
	moduleFile := filepath.Join(dir, "module.o")
	runtimeFile := filepath.Join(dir, "runtime.o")
	scriptFile := filepath.Join(dir, "link.ld")
	executable := filepath.Join(dir, "program")
	entry := module.symbolName(module.entryPoint.Name)
	for _, err := range []error{
		emulator.WriteElfObject(module.object, moduleFile),
		emulator.WriteElfObject(runtimeObject(entry), runtimeFile),
		os.WriteFile(scriptFile, []byte(linkerScript), 0644),
	} {
		if err != nil {
			panicf("writing for the linker: %s", err)
		}
	}
	command := exec.Command(*linker, "-T", scriptFile, "-o", executable, runtimeFile, moduleFile)
	output, err := command.CombinedOutput()
	if err != nil {
		panicf("linking failed: %s\n%s", err, output)
	}
	if executableName != "" {
		bytes, err := os.ReadFile(executable)
		if err == nil {
			err = os.WriteFile(executableName, bytes, 0755)
		}
		if err != nil {
			panicf("writing %s: %s", executableName, err)
		}
	}
	cpu, err := emulator.LoadElf(executable)
	if err != nil {
		panicf("loading the program: %s", err)
	}
	return cpu
}

// The code starts at the emulator's MemoryStart, and the data on the
// page after it, as it is a separate segment.  The thread object, and the
// heap after it, are in the emulator's block at MemoryStart+0x50000.
const linkerScript = `
ENTRY(_start)
SECTIONS
{
	. = 0x80000000;
	.text : { *(.text) }
	. = ALIGN(0x1000);
	.data : { *(.data) }
	__thread = 0x80050000;
}
`

// The runtime: _start initializes the thread object and the heap, which
// is the rest of the thread object's 64KB block, calls the entry point,
// the symbol 'entry', and exits with the value that it returns, in a0.
// Before the call it uses only rThread and rTemp, so the entry point's
// arguments in a1-a7 are untouched.
func runtimeObject(entry string) *emulator.ObjectT {
	insts := &riscvInstsT{}
	insts.auipc(0, rThread) // rThread = __thread
	insts.addImm(rThread, rThread, 0)
	insts.addImm(rThread, rTemp, threadSize) // the heap starts after the thread object
	insts.store(rTemp, rThread, threadHeapPointer)
	insts.lui(0x10, rTemp)                           // 64KB
	insts.rFormat(0, rThread, rTemp, 0, rTemp, 0x33) // add
	insts.store(rTemp, rThread, threadHeapLimit)
	callAt := len(insts.instructions) * 4
	insts.jFormat(0, rReturn, 0x6f)       // jal ra, entry
	insts.iFormat(93, r0, 0, rArg7, 0x13) // li a7, 93: exit with the value in a0
	insts.iFormat(0, r0, 0, r0, 0x73)     // ecall
	text := make([]byte, len(insts.instructions)*4)
	for i, bits := range insts.instructions {
		binary.LittleEndian.PutUint32(text[i*4:], bits)
	}
	return &emulator.ObjectT{
		Text: text,
		Symbols: []*emulator.ObjectSymbolT{
			{Name: "_start", Section: emulator.TextSection, Global: true, Type: elf.STT_FUNC},
			{Name: ".Lthread", Section: emulator.TextSection, Type: elf.STT_NOTYPE},
			{Name: "__thread", Section: emulator.UndefinedSection, Global: true},
			{Name: entry, Section: emulator.UndefinedSection, Global: true},
		},
		TextRelocs: []*emulator.RelocT{
			{Offset: 0, Type: elf.R_RISCV_PCREL_HI20, Symbol: "__thread"},
			{Offset: 4, Type: elf.R_RISCV_PCREL_LO12_I, Symbol: ".Lthread"},
			{Offset: uint64(callAt), Type: elf.R_RISCV_JAL, Symbol: entry},
		},
	}
}

// Returns 'auipc' and 'addi', which put an address in a register, with
// their immediates set so that the address is 'offset' bytes from the
// auipc.  The addi's immediate is sign-extended, so the auipc's is
// rounded to make up for it.
func dataAddress(auipc uint32, addi uint32, offset int) (uint32, uint32) {
	high := (offset + 0x800) >> 12
	low := offset - high<<12
	auipc = auipc&0xFFF | uint32(high)<<12
	addi = addi&0xFFFFF | uint32(low&0xFFF)<<20
	return auipc, addi
}
