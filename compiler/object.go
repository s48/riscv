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
	"github.com/s48/transform/front"
)

// A module is compiled to a relocatable ELF object, which a standard
// linker, GNU ld, links with the start object and the runtime library
// to make an executable.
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

// An object being built: its contents, its data section, the source line
// of each instruction, the symbols in other objects that it refers to,
// and the labels for the listing.
type objectBuilderT struct {
	contents *emulator.ObjectT
	data     *dataSectionT
	// The offsets of the heap objects' descriptors in .rodata.
	rodataOffsets map[string]int
	lines         []emulator.LineRecord
	externals     map[string]bool
	labels        map[uint64]string // by offset in .text
}

func makeObjectBuilder() *objectBuilderT {
	return &objectBuilderT{
		contents:  &emulator.ObjectT{DataAligned: 8},
		externals: map[string]bool{},
		labels:    map[uint64]string{},
	}
}

// Makes the object's .text, of 'instCount' instructions.
func (object *objectBuilderT) makeText(instCount int) {
	object.contents.Text = make([]byte, instCount*4)
	object.lines = make([]emulator.LineRecord, instCount)
}

// Puts the instruction 'bits' at byte offset 'at' in .text, from
// 'position' in the source if that is valid, listing it, with 'comment',
// if asked.
func (object *objectBuilderT) putInst(at int, bits uint32, position token.Position, comment string) {
	binary.LittleEndian.PutUint32(object.contents.Text[at:], bits)
	if position.IsValid() {
		object.lines[at/4] = emulator.LineRecord{Filename: position.Filename, Line: position.Line}
	}
	if *printListing {
		inst := emulator.Disassemble(uint64(at), bits, object.labels)
		if comment == "" {
			fmt.Printf("  %s\n", inst)
		} else {
			fmt.Printf("  %-20s %s\n", inst, comment)
		}
	}
}

// Adds the DWARF line information for .text.
func (object *objectBuilderT) addLineInfo() {
	emulator.AddObjectLineInfo(object.contents, object.lines)
}

// Notes that 'symbol' is in another object, so that the object has it as
// an undefined symbol, and returns it.
func (object *objectBuilderT) external(symbol string) string {
	object.externals[symbol] = true
	return symbol
}

// Adds the relocation for the auipc and jalr at 'at' in .text, which call
// 'symbol' in another object.
func (object *objectBuilderT) relocateCall(at int, symbol string) {
	object.contents.AddTextReloc(&emulator.RelocT{
		Offset: uint64(at),
		Type:   elf.R_RISCV_CALL_PLT,
		Symbol: object.external(symbol),
	})
}

// Adds the relocations for the auipc at 'at' in .text, and the addi
// after it, which load the address 'target' bytes from 'symbol'.
func (object *objectBuilderT) relocateAddress(at int, symbol string, target int) {
	contents := object.contents
	label := fmt.Sprintf(".Lpcrel%d", len(contents.TextRelocs))
	contents.AddSymbol(&emulator.ObjectSymbolT{
		Name:    label,
		Section: emulator.TextSection,
		Value:   uint64(at),
		Type:    elf.STT_NOTYPE,
	})
	contents.AddTextReloc(&emulator.RelocT{
		Offset: uint64(at),
		Type:   elf.R_RISCV_PCREL_HI20,
		Symbol: symbol,
		Addend: int64(target),
	})
	contents.AddTextReloc(&emulator.RelocT{
		Offset: uint64(at + 4),
		Type:   elf.R_RISCV_PCREL_LO12_I,
		Symbol: label,
	})
}

// Builds the object of 'module' from its generated code, its data, and
// its package variables, and returns its contents.
func buildObject(module *moduleT) *emulator.ObjectT {
	object := makeObjectBuilder()
	packageVars := module.frontEnd.PackageVars()
	object.data = makeDataSection(module.generator.data, module.generator.strings, packageVars)
	roots := gcRoots(packageVars)
	descriptors := slices.Clone(module.generator.descriptors)
	for _, root := range roots {
		descriptors = append(descriptors, root.descriptor)
	}
	object.addRodata(descriptors)
	object.addGcRoots(roots)
	object.makeLabels(module)
	object.writeText(module)
	object.writeData()
	object.addModuleSymbols(module)
	object.addInitArray(module)
	return object.contents
}

// Puts the heap objects' descriptors in .rodata, each once.
func (object *objectBuilderT) addRodata(descriptors [][]byte) {
	object.rodataOffsets = map[string]int{}
	rodata := []byte{}
	for _, descriptor := range descriptors {
		_, found := object.rodataOffsets[string(descriptor)]
		if !found {
			object.rodataOffsets[string(descriptor)] = len(rodata)
			rodata = append(rodata, descriptor...)
		}
	}
	if len(rodata) == 0 {
		return
	}
	object.contents.AddSection(&emulator.ObjectSectionT{
		Name:  ".rodata",
		Flags: elf.SHF_ALLOC,
		Align: 8,
		Data:  rodata,
	})
}

// A package variable that can hold heap addresses, which makes it one
// of the garbage collector's roots, and its descriptor.
type gcRootT struct {
	vart       *cps.VariableT
	descriptor []byte
}

// The variables in 'packageVars' that are roots.
func gcRoots(packageVars []front.PackageVarT) []gcRootT {
	roots := []gcRootT{}
	for _, packageVar := range packageVars {
		typ := convertType(packageVar.Var.Type)
		if 0 < len(pointerOffsets(typ)) {
			roots = append(roots, gcRootT{vart: packageVar.Var, descriptor: objectDescriptor(typ)})
		}
	}
	return roots
}

// Puts the module's root table in .gcroots: for each root, the address
// of the variable, in .data, and the address of its descriptor, in
// .rodata, which the linker fills in.  The linker collects the modules'
// tables into one (see linkerScript).
func (object *objectBuilderT) addGcRoots(roots []gcRootT) {
	if len(roots) == 0 {
		return
	}
	relocs := []*emulator.RelocT{}
	for i, root := range roots {
		offset, _ := object.data.varOffset(root.vart)
		relocs = append(relocs,
			&emulator.RelocT{
				Offset: uint64(i * 16),
				Type:   elf.R_RISCV_64,
				Symbol: ".data",
				Addend: int64(offset),
			},
			&emulator.RelocT{
				Offset: uint64(i*16 + 8),
				Type:   elf.R_RISCV_64,
				Symbol: ".rodata",
				Addend: int64(object.rodataOffsets[string(root.descriptor)]),
			})
	}
	object.contents.AddSection(&emulator.ObjectSectionT{
		Name:   ".gcroots",
		Flags:  elf.SHF_ALLOC,
		Align:  8,
		Data:   make([]byte, len(roots)*16),
		Relocs: relocs,
	})
}

// The labels for the listing.
func (object *objectBuilderT) makeLabels(module *moduleT) {
	for i, block := range module.codeBlocks {
		object.labels[uint64(module.blockOffsets[i])*4] = block.String()
	}
}

// Puts the code of 'module', from its code blocks and method entry
// points, and then its library routines, if it has them, in .text, with
// DWARF line information for it, listing it if asked.
func (object *objectBuilderT) writeText(module *moduleT) {
	routineCount := 0
	if module.routines != nil {
		routineCount = len(module.routines.instructions)
	}
	object.makeText(module.instCount + routineCount)
	for k, block := range module.codeBlocks {
		if module.entryBlocks.Contains(k) {
			at := (module.blockOffsets[k] - methodEntrySize) * 4
			object.writeWords(block.String()+" method entry", at, methodEntry())
		}
		if *printListing {
			fmt.Printf("%s:\n", block)
		}
		at := module.blockOffsets[k] * 4
		for _, insts := range block.Instructions {
			at = object.writeInsts(module, insts, at)
		}
	}
	if module.routines != nil {
		object.writeRoutines(module)
	}
	object.addLineInfo()
}

// Writes instructions that need nothing filled in at byte offset 'at' in
// .text.
func (object *objectBuilderT) writeWords(name string, at int, words []uint32) {
	if *printListing {
		fmt.Printf("%s:\n", name)
	}
	for _, bits := range words {
		object.putInst(at, bits, token.Position{}, "")
		at += 4
	}
}

// Writes the instructions for one call at byte offset 'at' in .text,
// filling in the offsets of jumps and of the addresses in .text that they
// load, and adding relocations for those in .data.  Returns the offset
// after them.
func (object *objectBuilderT) writeInsts(module *moduleT, insts []instT, at int) int {
	addiBits := uint32(0) // for the addi after an auipc that has been filled in
	for j, inst := range insts {
		if inst.callTo != nil && inst.callTo.proc != nil {
			// Fill in the offset to the called procedure.
			jal := &riscvInstsT{}
			jal.jFormat(module.procOffsets[inst.callTo.proc]*4-at, rReturn, 0x6f)
			inst.bits = jal.instructions[0].bits
		} else if inst.callTo != nil {
			object.relocateCall(at, inst.callTo.symbol)
		}
		symbol, target, isAddress := object.addressTarget(module, inst)
		if isAddress && symbol != "" {
			object.relocateAddress(at, symbol, target)
		} else if isAddress {
			// Fill in the auipc and the addi after it.
			inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits, target-at)
		} else if addiBits != 0 {
			inst.bits, addiBits = addiBits, 0
		}
		position := token.Position{}
		if inst.pos != 0 {
			position = module.frontEnd.FileSet.Position(inst.pos)
		}
		object.putInst(at, inst.bits, position, fmt.Sprint(int(inst.pos)))
		at += 4
	}
	return at
}

// If 'inst' is an auipc that loads an address, returns the address as a
// symbol and a byte offset from it: .data, for a template, a package
// variable, or a string literal's record, or the symbol of a variable or
// procedure in another object.  An address in the .text of 'module', a
// place in a procedure's code, has no symbol, and the offset is from the
// start of .text.
func (object *objectBuilderT) addressTarget(module *moduleT, inst instT) (string, int, bool) {
	if inst.data != nil {
		return ".data", object.data.templateOffset(inst.data), true
	} else if inst.variable != nil {
		offset, found := object.data.varOffset(inst.variable)
		if !found {
			return object.external(objectSymbol(inst.variable.Flags["object"].(types.Object))), 0, true
		}
		return ".data", offset, true
	} else if inst.isString {
		return ".data", object.data.stringOffset(inst.stringValue), true
	} else if inst.descriptor != nil {
		return ".rodata", object.rodataOffsets[string(inst.descriptor)], true
	} else if inst.codeOf != nil && inst.codeOf.proc == nil {
		return object.external(inst.codeOf.symbol), inst.codeOffset, true
	} else if inst.codeOf != nil {
		return "", module.procOffsets[inst.codeOf.proc]*4 + inst.codeOffset, true
	}
	return "", 0, false
}

// Puts the templates, string literals, and package variables in .data,
// listing them if asked.
func (object *objectBuilderT) writeData() {
	object.data.write(object.contents)
}

// Adds symbols for the package procedures and variables of 'module', and
// undefined ones for those in other objects that are referred to.
func (object *objectBuilderT) addModuleSymbols(module *moduleT) {
	for i, val := range module.funcVals {
		vart := module.funcVars[i]
		object.contents.AddSymbol(&emulator.ObjectSymbolT{
			Name:    procSymbol(module.packagePath, vart, val),
			Section: emulator.TextSection,
			Value:   uint64(module.procOffsets[val] * 4),
			Global:  val == module.entryPoint || token.IsExported(vart.Name),
			Type:    elf.STT_FUNC,
		})
	}
	for _, routine := range libraryRoutines {
		if module.routines == nil {
			break
		}
		symbol := routineSymbol(routine.name)
		delete(object.externals, symbol) // a call from the runtime package
		object.contents.AddSymbol(&emulator.ObjectSymbolT{
			Name:    symbol,
			Section: emulator.TextSection,
			Value:   uint64(module.instCount+module.routineOffsets[routine.name]) * 4,
			Global:  true,
			Type:    elf.STT_FUNC,
		})
	}
	for _, name := range slices.Sorted(maps.Keys(object.externals)) {
		object.contents.AddSymbol(&emulator.ObjectSymbolT{
			Name:    name,
			Section: emulator.UndefinedSection,
			Global:  true,
		})
	}
	object.data.addSymbols(object.contents)
}

// Adds the entry of 'module' in the .init_array section, a pointer to its
// initialization procedure, if it has one.  The runtime calls the entries
// in order before the entry point.  The linker sorts the sections by the
// priority in their names, which is the package's import height, so a
// package is initialized after the packages that it imports.
func (object *objectBuilderT) addInitArray(module *moduleT) {
	if module.initProc == nil {
		return
	}
	object.contents.AddSection(&emulator.ObjectSectionT{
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
// have no types.Object, and are local to the package 'packagePath'.
func procSymbol(packagePath string, vart *cps.VariableT, val *cps.CallNodeT) string {
	obj, hasObject := vart.Flags["object"].(types.Object)
	if hasObject {
		return objectSymbol(obj)
	}
	return pathToPrefix(packagePath) + "." + val.Name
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

// Writes the packages' objects and the start object, whose _start calls
// 'entry', links them and the runtime library with GNU ld, and returns a
// CPU with the executable loaded.  The objects and the executable are in a temporary directory,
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
	_, err := os.Stat(*runtimeLibrary)
	if err != nil {
		panicf("the runtime library is missing (the driver's -buildruntime makes it): %s", err)
	}
	startFile := filepath.Join(dir, "start.o")
	scriptFile := filepath.Join(dir, "link.ld")
	executable := filepath.Join(dir, "program")
	files := []string{startFile, *runtimeLibrary}
	for _, err := range []error{
		emulator.WriteElfObject(startObject(entry), startFile),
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

// The code starts at the emulator's MemoryStart, followed by the
// read-only data: the heap objects' descriptors, and then the modules'
// root tables, collected into one between __gcroots_start and
// __gcroots_end.  The data is on the page after them, as it is a
// separate segment.  The packages' .init_array entries follow the data,
// sorted by their priorities.  The program has to fit below the
// emulator's ProgramLimit.  The thread object is at the emulator's
// ThreadAddress, the start of a block, and the heap's two spaces are in
// the blocks after it (see spaceSize).
var linkerScript = fmt.Sprintf(`
ENTRY(_start)
SECTIONS
{
	. = 0x80000000;
	.text : { *(.text) }
	.rodata : ALIGN(8) { *(.rodata) }
	.gcroots : ALIGN(8) {
		__gcroots_start = .;
		KEEP(*(.gcroots))
		__gcroots_end = .;
	}
	. = ALIGN(0x1000);
	.data : { *(.data) }
	.init_array : ALIGN(8) {
		__init_array_start = .;
		KEEP(*(SORT_BY_INIT_PRIORITY(.init_array.*)))
		KEEP(*(.init_array))
		__init_array_end = .;
	}
	__thread = %#x;
}
`, emulator.ThreadAddress)

// The thread object, with the object-start bitmap after it, is at the
// start of an emulator block, and the heap's two spaces, each
// -heapspace bytes, follow that block, space 0 and then space 1.  The
// program allocates from space 0 first.  The bitmap has a bit for each
// 8 bytes of both spaces, and its first bit is for the start of space 0.
const spacesOffset = emulator.BlockSize // from the thread object to space 0

var heapSpaceSize = flag.Int("heapspace", 0x10000,
	"The size of each of the heap's two spaces, in bytes: a multiple of 64 KB, up to 1 MB.")

// The size of each space, checked.
func spaceSize() int {
	size := *heapSpaceSize
	if size <= 0 || size%emulator.BlockSize != 0 || emulator.MaxHeapSpaceSize < size {
		panicf("-heapspace %d is not a multiple of %d up to %d", size, emulator.BlockSize, emulator.MaxHeapSpaceSize)
	}
	return size
}

// The start object, which has only _start.  _start initializes the
// thread object, including the heap's spaces, the bitmap, and the root
// table's bounds (see library.go), calls the packages' initialization
// procedures, in .init_array, calls the entry point, the symbol
// 'entry', and exits with the value that it returns, in a0.  The entry
// point's arguments, in a1-a7, are saved on the stack while the
// initialization procedures run, which are ordinary procedures, so s1
// and s2, which hold the place in .init_array, are preserved by them.
// Each is passed zero as its closure.
func startObject(entry string) *emulator.ObjectT {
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
		object.AddSymbol(&emulator.ObjectSymbolT{
			Name: label, Section: emulator.TextSection, Value: uint64(at), Type: elf.STT_NOTYPE})
		object.AddSymbol(&emulator.ObjectSymbolT{
			Name: name, Section: emulator.UndefinedSection, Global: true})
		object.AddTextReloc(&emulator.RelocT{
			Offset: uint64(at), Type: elf.R_RISCV_PCREL_HI20, Symbol: name})
		object.AddTextReloc(&emulator.RelocT{
			Offset: uint64(at + 4), Type: elf.R_RISCV_PCREL_LO12_I, Symbol: label})
		insts.auipc(0, dest)
		insts.addImm(dest, dest, 0)
	}
	spaceSize := spaceSize()
	if spacesOffset < ThreadSize+2*spaceSize/64 {
		panic("the thread object and the bitmap overlap the heap")
	}
	loadAddress("__thread", rThread)
	insts.addImm(rThread, rTemp, ThreadSize) // the bitmap follows the thread object
	insts.store(rTemp, rThread, ThreadBitmap)
	insts.lui(spacesOffset>>12, rTemp)
	insts.rFormat(0, rThread, rTemp, 0, rTemp, 0x33) // add: space 0
	insts.store(rTemp, rThread, ThreadHeapBase)
	insts.store(rTemp, rThread, ThreadHeapPointer)
	insts.store(rTemp, rThread, ThreadBitmapBase)
	size := reg(6) // t1
	insts.lui(uint32(spaceSize>>12), size)
	insts.rFormat(0, size, rTemp, 0, rTemp, 0x33) // add: space 1
	insts.store(rTemp, rThread, ThreadHeapLimit)
	insts.store(rTemp, rThread, ThreadOtherBase)
	insts.rFormat(0, size, rTemp, 0, rTemp, 0x33) // add: the end of space 1
	insts.store(rTemp, rThread, ThreadOtherLimit)
	loadAddress("__gcroots_start", rTemp)
	insts.store(rTemp, rThread, ThreadRootsStart)
	loadAddress("__gcroots_end", rTemp)
	insts.store(rTemp, rThread, ThreadRootsEnd)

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

	object.AddTextReloc(&emulator.RelocT{
		Offset: uint64(len(insts.instructions) * 4), Type: elf.R_RISCV_JAL, Symbol: entry})
	insts.jFormat(0, rReturn, 0x6f)       // jal ra, entry
	insts.iFormat(93, r0, 0, rArg7, 0x13) // li a7, 93: exit with the value in a0
	insts.iFormat(0, r0, 0, r0, 0x73)     // ecall
	object.Text = make([]byte, len(insts.instructions)*4)
	for i, bits := range insts.bits() {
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
