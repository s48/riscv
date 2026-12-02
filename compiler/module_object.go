// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/token"
	"go/types"

	"github.com/s48/riscv/emulator"
)

// A compiled module, as link needs it, and as the modules compiled after
// it need to know of its package's procedures and variables.  It holds
// only plain data, nothing of the compiler's internal state, such as CPS
// nodes or the front end's types, so that what compiling the module made
// can be discarded, and so that it could be saved.
//
// Another package's procedures and variables are referred to by their
// symbols, which are made from their types.Objects (see objectSymbol),
// so a module compiled later finds the procedure or variable that it
// refers to here by the symbol that it makes from its own
// types.Object.
type moduleObjectT struct {
	packagePath string
	// The package's height in the import graph, which orders the
	// packages' initialization (see addInitArray).
	importHeight int

	// The module's code, its procedures' and then its library routines',
	// if it has them, with the source line of each instruction, and the
	// instructions that link fills in or relocates.  Offsets in the code
	// are in instructions.
	code   []uint32
	lines  []emulator.LineRecord
	fixups []fixupT
	labels []objectLabelT

	procs []objectProcT // the procedures, and then the library routines
	vars  []objectVarT  // the package variables, in source order

	// The templates, string literals, and heap objects' descriptors that
	// the code refers to, in the order first used.
	templates   [][]byte
	strings     []string
	descriptors [][]byte

	// The offset of the initialization procedure, or -1 if there is none.
	initProc int
	// The symbol of the entry point, if the module has one, and the
	// number of its inputs.
	entrySymbol string
	entryInputs int
}

// A procedure or library routine, whose code starts at 'offset'.
type objectProcT struct {
	symbol string
	offset int
	global bool
}

// A package variable: its symbol, its name, for the listing, whether
// it is exported, its size and starting value, and, if it is one of the
// garbage collector's roots, the descriptor of its type.  A variable
// that starts with a string is the string's record, whose data pointer
// link fills in.
type objectVarT struct {
	symbol string
	name   string
	global bool
	size   int // in bytes
	// The starting value, nil if it is all zero, or, if 'isString', the
	// bytes of the string that the variable starts with.
	value      []byte
	isString   bool
	descriptor []byte
}

// A label in the listing, before the instruction at 'offset'.
type objectLabelT struct {
	offset int
	name   string
}

// What link does to the instruction at 'at', and, for an auipc, to the
// addi after it.
type fixupKindT int

const (
	// A jal to the procedure at 'target' in this module's code.
	callProc fixupKindT = iota
	// An auipc and a jalr that call 'symbol', in another module.
	callSymbol
	// An auipc and an addi that load the address 'target' bytes from the
	// start of this module's code.
	codeAddress
	// An auipc and an addi that load the address 'target' bytes from
	// 'symbol', a package variable or a procedure, which may be in this
	// module or another.
	symbolAddress
	// An auipc and an addi that load the address of the template 'data',
	// of the heap object descriptor 'data', or of the record of the string
	// literal 'stringValue'.
	templateAddress
	descriptorAddress
	stringAddress
)

type fixupT struct {
	at          int // the instruction's offset in the code
	kind        fixupKindT
	target      int    // callProc, codeAddress, symbolAddress
	symbol      string // callSymbol, symbolAddress
	data        []byte // templateAddress, descriptorAddress
	stringValue string // stringAddress
}

// The module's compiled code and data, for link.
func (module *moduleT) makeObject() *moduleObjectT {
	object := &moduleObjectT{
		packagePath:  module.packagePath,
		importHeight: module.importHeight,
		templates:    module.generator.templates,
		strings:      module.generator.strings,
		descriptors:  module.generator.descriptors,
		initProc:     -1,
	}
	size := module.instCount
	if module.routines != nil {
		size += len(module.routines.instructions)
	}
	object.code = make([]uint32, size)
	object.lines = make([]emulator.LineRecord, size)
	for k, block := range module.codeBlocks {
		at := module.blockOffsets[k]
		if module.entryBlocks.Contains(k) {
			object.addWords(at-methodEntrySize, block.String()+" method entry", methodEntry())
		}
		object.labels = append(object.labels, objectLabelT{at, block.String()})
		for _, insts := range block.Instructions {
			for _, inst := range insts {
				object.addInst(module, at, inst)
				at++
			}
		}
	}
	for i, val := range module.funcVals {
		vart := module.funcVars[i]
		object.procs = append(object.procs, objectProcT{
			symbol: procSymbol(module.packagePath, vart, val),
			offset: module.procOffsets[val],
			global: val == module.entryPoint || token.IsExported(vart.Name),
		})
	}
	if module.routines != nil {
		object.addRoutines(module)
	}
	for _, packageVar := range module.frontEnd.PackageVars() {
		object.vars = append(object.vars, makeObjectVar(packageVar))
	}
	if module.initProc != nil {
		object.initProc = module.procOffsets[module.initProc]
	}
	if module.entryPoint != nil {
		object.entrySymbol = procSymbol(module.packagePath, module.funcVars[0], module.entryPoint)
		// The entry point's outputs are its continuation, its closure,
		// and its inputs.
		object.entryInputs = len(module.entryPoint.Outputs) - 2
	}
	return object
}

// Puts 'words', instructions that need nothing filled in, at 'at' in the
// code, labeled 'name'.
func (object *moduleObjectT) addWords(at int, name string, words []uint32) {
	object.labels = append(object.labels, objectLabelT{at, name})
	copy(object.code[at:], words)
}

// Puts 'inst', of 'module', at 'at' in the code, with its source line,
// and notes what link has to do to it, if anything.
func (object *moduleObjectT) addInst(module *moduleT, at int, inst instT) {
	object.code[at] = inst.bits
	if inst.pos != token.NoPos {
		position := module.frontEnd.FileSet.Position(inst.pos)
		object.lines[at] = emulator.LineRecord{Filename: position.Filename, Line: position.Line}
	}
	fixup := fixupT{at: at}
	if inst.callTo != nil && inst.callTo.proc != nil {
		fixup.kind = callProc
		fixup.target = module.procOffsets[inst.callTo.proc]
	} else if inst.callTo != nil {
		fixup.kind = callSymbol
		fixup.symbol = inst.callTo.symbol
	} else if inst.template != nil {
		fixup.kind = templateAddress
		fixup.data = inst.template
	} else if inst.variable != nil {
		fixup.kind = symbolAddress
		fixup.symbol = objectSymbol(inst.variable.Flags["object"].(types.Object))
	} else if inst.isString {
		fixup.kind = stringAddress
		fixup.stringValue = inst.stringValue
	} else if inst.descriptor != nil {
		fixup.kind = descriptorAddress
		fixup.data = inst.descriptor
	} else if inst.codeOf != nil && inst.codeOf.proc == nil {
		fixup.kind = symbolAddress
		fixup.symbol = inst.codeOf.symbol
		fixup.target = inst.codeOffset
	} else if inst.codeOf != nil {
		fixup.kind = codeAddress
		fixup.target = module.procOffsets[inst.codeOf.proc]*4 + inst.codeOffset
	} else {
		return
	}
	object.fixups = append(object.fixups, fixup)
}

// Puts the library routines' code, which the runtime library has, after
// the code of the runtime package's procedures.
func (object *moduleObjectT) addRoutines(module *moduleT) {
	bits := module.routines.bits()
	for i, routine := range libraryRoutines {
		// Each routine's code ends where the next routine's starts,
		// except for the last routine's, which ends at the end of the
		// code.
		end := len(bits)
		if i+1 < len(libraryRoutines) {
			end = module.routineOffsets[libraryRoutines[i+1].name]
		}
		start := module.routineOffsets[routine.name]
		symbol := routineSymbol(routine.name)
		object.addWords(module.instCount+start, symbol, bits[start:end])
		object.procs = append(object.procs, objectProcT{
			symbol: symbol,
			offset: module.instCount + start,
			global: true,
		})
	}
}
