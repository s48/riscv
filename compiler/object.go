// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"debug/elf"
	"encoding/binary"
	"flag"
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// Puts the module's code, from its code blocks and method entry points,
// in the object's .text, with DWARF line information for it, listing it
// if asked.
func (module *moduleT) writeText() {
	module.object.Text = make([]byte, module.instCount*4)
	module.lines = make([]emulator.LineRecord, module.instCount)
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
	emulator.AddObjectLineInfo(module.object, module.lines)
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
		if inst.callTo != nil && inst.callTo.proc != nil {
			// Fill in the offset to the called procedure.
			jal := &riscvInstsT{}
			jal.jFormat(module.procOffsets[inst.callTo.proc]*4-at, rReturn, 0x6f)
			inst.bits = jal.instructions[0]
		} else if inst.callTo != nil {
			// The auipc and jalr of a call to another object.
			cps.Push(&module.object.TextRelocs, &emulator.RelocT{
				Offset: uint64(at),
				Type:   elf.R_RISCV_CALL_PLT,
				Symbol: module.external(inst.callTo.symbol),
			})
		}
		symbol, target, isAddress := module.addressTarget(inst)
		if isAddress && symbol != "" {
			module.relocateAddress(at, symbol, target)
		} else if isAddress {
			// Fill in the auipc and the addi after it.
			inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits, target-at)
		} else if addiBits != 0 {
			inst.bits, addiBits = addiBits, 0
		}
		binary.LittleEndian.PutUint32(module.object.Text[at:], inst.bits)
		if inst.pos != 0 {
			position := module.frontEnd.FileSet.Position(inst.pos)
			module.lines[at/4] = emulator.LineRecord{Filename: position.Filename, Line: position.Line}
		}
		if *printListing {
			fmt.Printf("  %-20s %d\n",
				emulator.Disassemble(uint64(at), inst.bits, module.labels),
				inst.pos)
		}
		at += 4
	}
	return at
}

// If 'inst' is an auipc that loads an address, returns the address as a
// symbol and a byte offset from it: .data, for a template, a package
// variable, or a string literal's record, or the symbol of a variable or
// procedure in another object.  An address in this module's .text, a
// place in a procedure's code, has no symbol, and the offset is from the
// start of .text.
func (module *moduleT) addressTarget(inst instT) (string, int, bool) {
	if inst.data != nil {
		return ".data", module.dataOffsets[string(inst.data)], true
	} else if inst.variable != nil {
		offset, found := module.varOffsets[inst.variable]
		if !found {
			return module.external(objectSymbol(inst.variable.Flags["object"].(types.Object))), 0, true
		}
		return ".data", offset, true
	} else if inst.isString {
		return ".data", module.stringOffsets[inst.stringValue], true
	} else if inst.codeOf != nil && inst.codeOf.proc == nil {
		return module.external(inst.codeOf.symbol), inst.codeOffset, true
	} else if inst.codeOf != nil {
		return "", module.procOffsets[inst.codeOf.proc]*4 + inst.codeOffset, true
	}
	return "", 0, false
}

// Notes that 'symbol' is in another object, so that the object has it as
// an undefined symbol, and returns it.
func (module *moduleT) external(symbol string) string {
	module.externals[symbol] = true
	return symbol
}

// Adds the relocations for the auipc at 'at' in .text, and the addi
// after it, which load the address 'target' bytes from 'symbol'.
func (module *moduleT) relocateAddress(at int, symbol string, target int) {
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
		Symbol: symbol,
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

// Adds symbols for the package procedures and variables, and undefined
// ones for those in other objects that are referred to.
func (module *moduleT) addSymbols() {
	object := module.object
	for i, val := range module.funcVals {
		vart := module.funcVars[i]
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name:    module.procSymbol(vart, val),
			Section: emulator.TextSection,
			Value:   uint64(module.procOffsets[val] * 4),
			Global:  val == module.entryPoint || token.IsExported(vart.Name),
			Type:    elf.STT_FUNC,
		})
	}
	for _, name := range slices.Sorted(maps.Keys(module.externals)) {
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name:    name,
			Section: emulator.UndefinedSection,
			Global:  true,
		})
	}
	for _, packageVar := range module.packageVars {
		vart := packageVar.Var
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name:    objectSymbol(vart.Flags["object"].(types.Object)),
			Section: emulator.DataSection,
			Value:   uint64(module.varOffsets[vart]),
			Size:    uint64(len(module.varData[vart])),
			Global:  token.IsExported(vart.Name),
			Type:    elf.STT_OBJECT,
		})
	}
}

// Adds the package's entry in the .init_array section, a pointer to its
// initialization procedure, if it has one.  The runtime calls the entries
// in order before the entry point.  The linker sorts the sections by the
// priority in their names, which is the package's import height, so a
// package is initialized after the packages that it imports.
func (module *moduleT) addInitArray() {
	if module.initProc == nil {
		return
	}
	cps.Push(&module.object.Sections, &emulator.ObjectSectionT{
		Name:  fmt.Sprintf(".init_array.%05d", module.importHeight),
		Type:  elf.SHT_INIT_ARRAY,
		Flags: elf.SHF_ALLOC | elf.SHF_WRITE,
		Align: 8,
		Data:  make([]byte, 8),
		Relocs: []*emulator.RelocT{{
			Type:   elf.R_RISCV_64,
			Symbol: ".text",
			Addend: int64(module.procOffsets[module.initProc] * 4),
		}},
	})
}

// The symbol of a package procedure or variable, which is named by its
// package's import path, as package names are not unique, and its name,
// or, for a method, its type's name and its name.  Every object that
// defines or refers to it must name it the same way, so this comes from
// its types.Object, not from the name the front end gives its lambda.
func objectSymbol(obj types.Object) string {
	name := obj.Name()
	function, isFunction := obj.(*types.Func)
	if isFunction && function.Signature().Recv() != nil {
		recvType := function.Signature().Recv().Type()
		pointer, isPointer := recvType.(*types.Pointer)
		if isPointer {
			recvType = pointer.Elem()
		}
		name = recvType.(*types.Named).Obj().Name() + "." + name
	}
	return pathToPrefix(obj.Pkg().Path()) + "." + name
}

// The symbol of the package procedure 'val', bound to 'vart'.  Those that
// the front end makes, such as the forwarders for method expressions,
// have no types.Object, and are local to the module.
func (module *moduleT) procSymbol(vart *cps.VariableT, val *cps.CallNodeT) string {
	obj, hasObject := vart.Flags["object"].(types.Object)
	if hasObject {
		return objectSymbol(obj)
	}
	return pathToPrefix(module.packagePath) + "." + val.Name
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

// Writes the packages' objects and the runtime, whose _start calls
// 'entry', links them with GNU ld, and returns a CPU with the executable
// loaded.  The objects and the executable are in a temporary directory,
// or in the -objdir directory, and the executable is copied to
// 'executableName' if that is not empty.
func link(objects []*emulator.ObjectT, entry string, executableName string) *emulator.CpuT {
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
	runtimeFile := filepath.Join(dir, "runtime.o")
	scriptFile := filepath.Join(dir, "link.ld")
	executable := filepath.Join(dir, "program")
	files := []string{runtimeFile}
	for _, err := range []error{
		emulator.WriteElfObject(runtimeObject(entry), runtimeFile),
		os.WriteFile(scriptFile, []byte(linkerScript), 0644),
	} {
		if err != nil {
			panicf("writing for the linker: %s", err)
		}
	}
	for i, object := range objects {
		file := filepath.Join(dir, fmt.Sprintf("package%d.o", i))
		err := emulator.WriteElfObject(object, file)
		if err != nil {
			panicf("writing for the linker: %s", err)
		}
		files = append(files, file)
	}
	args := append([]string{"-T", scriptFile, "-o", executable}, files...)
	output, err := exec.Command(*linker, args...).CombinedOutput()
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
// page after it, as it is a separate segment.  The packages' .init_array
// entries follow the data, sorted by their priorities.  The thread
// object, and the heap after it, are in the emulator's block at
// MemoryStart+0x50000.
const linkerScript = `
ENTRY(_start)
SECTIONS
{
	. = 0x80000000;
	.text : { *(.text) }
	. = ALIGN(0x1000);
	.data : { *(.data) }
	.init_array : ALIGN(8) {
		__init_array_start = .;
		KEEP(*(SORT_BY_INIT_PRIORITY(.init_array.*)))
		KEEP(*(.init_array))
		__init_array_end = .;
	}
	__thread = 0x80050000;
}
`

// The runtime: _start initializes the thread object and the heap, which
// is the rest of the thread object's 64KB block, calls the packages'
// initialization procedures, in .init_array, calls the entry point, the
// symbol 'entry', and exits with the value that it returns, in a0.  The
// entry point's arguments, in a1-a7, are saved on the stack while the
// initialization procedures run, which are ordinary procedures, so s1
// and s2, which hold the place in .init_array, are preserved by them.
// Each is passed zero as its closure.  The library routines follow
// _start.
func runtimeObject(entry string) *emulator.ObjectT {
	insts := &riscvInstsT{}
	object := &emulator.ObjectT{
		Symbols: []*emulator.ObjectSymbolT{
			{Name: "_start", Section: emulator.TextSection, Global: true, Type: elf.STT_FUNC},
			{Name: entry, Section: emulator.UndefinedSection, Global: true},
		},
	}
	// Load the address of the symbol 'name', which the linker defines.
	loadAddress := func(name string, dest any) {
		at := len(insts.instructions) * 4
		label := ".L" + name
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name: label, Section: emulator.TextSection, Value: uint64(at), Type: elf.STT_NOTYPE})
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name: name, Section: emulator.UndefinedSection, Global: true})
		cps.Push(&object.TextRelocs, &emulator.RelocT{
			Offset: uint64(at), Type: elf.R_RISCV_PCREL_HI20, Symbol: name})
		cps.Push(&object.TextRelocs, &emulator.RelocT{
			Offset: uint64(at + 4), Type: elf.R_RISCV_PCREL_LO12_I, Symbol: label})
		insts.auipc(0, dest)
		insts.addImm(dest, dest, 0)
	}
	loadAddress("__thread", rThread)
	insts.addImm(rThread, rTemp, threadSize) // the heap starts after the thread object
	insts.store(rTemp, rThread, threadHeapPointer)
	insts.lui(0x10, rTemp)                           // 64KB
	insts.rFormat(0, rThread, rTemp, 0, rTemp, 0x33) // add
	insts.store(rTemp, rThread, threadHeapLimit)

	// The entry point's arguments, in a frame that keeps the stack
	// aligned.
	argCount := numArgRegs - 1
	frameSize := (argCount*8 + 15) &^ 15
	insts.addImm(rStack, rStack, -frameSize)
	for i := range argCount {
		insts.store(reg(11+i), rStack, i*8)
	}
	next, end := reg(9), reg(18) // s1, s2
	loadAddress("__init_array_start", next)
	loadAddress("__init_array_end", end)
	loop := len(insts.instructions)
	const loopSize = 6
	insts.branch(0, next, end, loopSize*4) // beq: done
	insts.load(next, 0, rTemp)
	insts.addImm(r0, reg(10), 0)              // a0 = 0, the closure
	insts.iFormat(0, rTemp, 0, rReturn, 0x67) // jalr ra, 0(t0)
	insts.addImm(next, next, 8)
	insts.jFormat((loop-len(insts.instructions))*4, r0, 0x6f) // j loop
	if len(insts.instructions)-loop != loopSize {
		panic("the runtime's initialization loop is the wrong size")
	}
	for i := range argCount {
		insts.load(rStack, i*8, reg(11+i))
	}
	insts.addImm(rStack, rStack, frameSize)

	cps.Push(&object.TextRelocs, &emulator.RelocT{
		Offset: uint64(len(insts.instructions) * 4), Type: elf.R_RISCV_JAL, Symbol: entry})
	insts.jFormat(0, rReturn, 0x6f)       // jal ra, entry
	insts.iFormat(93, r0, 0, rArg7, 0x13) // li a7, 93: exit with the value in a0
	insts.iFormat(0, r0, 0, r0, 0x73)     // ecall
	for _, routine := range libraryRoutines {
		cps.Push(&object.Symbols, &emulator.ObjectSymbolT{
			Name:    routineSymbol(routine.name),
			Section: emulator.TextSection,
			Value:   uint64(len(insts.instructions) * 4),
			Global:  true,
			Type:    elf.STT_FUNC,
		})
		routine.generate(insts)
	}
	object.Text = make([]byte, len(insts.instructions)*4)
	for i, bits := range insts.instructions {
		binary.LittleEndian.PutUint32(object.Text[i*4:], bits)
	}
	return object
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
