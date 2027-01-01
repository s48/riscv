// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/token"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/backend"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
)

// A compiled module, as link needs it, and as the modules compiled after
// it need to know of its package's procedures and variables.  It holds
// only plain data, nothing of the compiler's internal state, such as CPS
// nodes or the front end's types, so that what compiling the module made
// can be discarded, and so that it could be saved.  The procedures'
// templates are plain data, apart from their native types.
//
// A module compiled later finds a procedure or variable of this one that
// it refers to by the import path and the name that it gets from its
// own types.Object (see compiledModulesT).
type moduleObjectT struct {
	packagePath string
	// The package's height in the import graph, which orders the
	// packages' initialization (see addInitArray).
	importHeight int

	// The module's code, with the source lines of its instructions, and
	// the instructions that link fills in or relocates.  Offsets in the
	// code are in instructions.
	code   []uint32
	lines  []lineRunT
	fixups []fixupT
	labels []objectLabelT
	// Where the conditionals' branches are in the code, the checksums of
	// the procedures' blocks, the procedures' entry points, and the
	// forwarders and the methods that they go to, for the profile map (see
	// profile.go).
	branchPlaces     []branchPlaceT
	procChecksums    []procChecksumT
	procEntries      []procEntryT
	forwarderTargets []forwarderTargetT

	procs []objectProcT // the procedures, or the library routines
	vars  []objectVarT  // the package variables, in source order
	// The indices in 'procs' and 'vars' of the package's procedures and
	// variables, by their names in the package (see PackageBindingT).  The
	// procedures that the front end makes, which have no types.Object,
	// and the library routines are not named here, as other packages
	// cannot refer to them.
	procNames map[string]int
	varNames  map[string]int

	// The templates, string literals, and heap objects' descriptors that
	// the code refers to, in the order first used.
	templates   [][]byte
	strings     []string
	descriptors [][]byte

	// The forwarders for method expressions of exported methods that the
	// module refers to, which are generated once for the whole program
	// (see linkForwarders).
	sharedForwarders []forwarderT

	// The offset of the initialization procedure, or -1 if there is none.
	initProc int
	// The symbol of the entry point, if the module has one, and the
	// number of its inputs.
	entrySymbol string
	entryInputs int
}

// A procedure or library routine, whose code starts at 'offset', and,
// for a procedure, where its parameters' values go (see
// backend.FindEscapes) and which of them point to data that is only read
// (see cps.FindReadOnly).
type objectProcT struct {
	symbol         string
	offset         int
	global         bool
	paramLeaks     []backend.ParamLeaksT
	readOnlyParams []bool
	// The procedure's template, if later packages may inline it (see
	// inlineSmallProcs), or nil.
	template []cps.NodeTemplateT
	// If later packages may specialize the procedure instead, its template
	// for that, the inputs that are worth building in, and how long its
	// loops take (see specializableT).  Otherwise the template is nil.
	specialTemplate []cps.NodeTemplateT
	specialInputs   []inputPlaceT
	loopTime        int
}

// A package variable: its symbol, its name, for the listing, whether
// its symbol is global, its size and starting value, and, if it is one of the
// garbage collector's roots, the descriptor of its type.  A variable
// that starts with a string has the address of a string literal's
// bytes, which link adds to the data and fills in, and its length.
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

// The source line of 'count' instructions in a row, the next ones in
// the code after those of the previous run.
type lineRunT struct {
	line  emulator.LineRecord
	count int
}

// A label in the listing, before the instruction at 'offset'.
type objectLabelT struct {
	offset int
	name   string
}

// What link does to the instruction at 'at', and, for an auipc, to the
// addi after it.  The code generator makes the fixups, with the
// instructions (see instT).
type fixupKindT int

const (
	// A jal to the procedure 'target' bytes from the start of this
	// module's code.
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
	// of the heap object descriptor 'data', or of the bytes of the string
	// literal 'stringValue'.
	templateAddress
	descriptorAddress
	stringAddress
)

type fixupT struct {
	at          int // the instruction's offset in the code
	kind        fixupKindT
	target      int    // callProc, codeAddress, symbolAddress; in bytes
	symbol      string // callSymbol, symbolAddress
	data        []byte // templateAddress, descriptorAddress
	stringValue string // stringAddress
}

// The modules compiled before the one being compiled, which include those
// of the packages that it imports, by import path.
type compiledModulesT map[string]*moduleObjectT

// What is known of the procedure 'name' of the package 'packagePath', if
// that package was compiled before the module being compiled, or nil if
// nothing is.
func (modules compiledModulesT) proc(packagePath string, name string) *objectProcT {
	module := modules[packagePath]
	if module == nil {
		return nil
	}
	i, found := module.procNames[name]
	if !found {
		return nil
	}
	return &module.procs[i]
}

// What is known of the package variable 'name' of the package
// 'packagePath', if that package was compiled before the module being
// compiled, or nil if nothing is.
func (modules compiledModulesT) variable(
	packagePath string,
	name string,
) *objectVarT {
	module := modules[packagePath]
	if module == nil {
		return nil
	}
	i, found := module.varNames[name]
	if !found {
		return nil
	}
	return &module.vars[i]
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

		sharedForwarders: module.sharedForwarders,
		procChecksums:    module.procChecksums,
		procEntries:      module.procEntries,
	}
	object.code = make([]uint32, module.instCount)
	for k, block := range module.codeBlocks {
		at := module.blockOffsets[k]
		if module.entryBlocks.Contains(k) {
			object.addWords(at-methodEntrySize, block.String()+" method entry",
				methodEntry())
		}
		object.labels = append(object.labels, objectLabelT{at, block.String()})
		for _, insts := range block.Instructions {
			for _, inst := range insts {
				if inst.isBranch {
					object.branchPlaces = append(object.branchPlaces,
						branchPlaceT{id: block.Start.Id, branch: at,
							takenNext: inst.takenNext})
				}
				object.addInst(module, at, inst)
				at++
			}
		}
	}
	object.procNames = map[string]int{}
	for i, proc := range module.procs {
		leaks, _ := proc.Var.Flags[backend.ParamLeaksFlag].([]backend.ParamLeaksT)
		readOnly, _ := proc.Var.Flags[cps.ReadOnlyParamsFlag].([]bool)
		specializable := module.specializable[proc.Var]
		if specializable == nil {
			specializable = &specializableT{}
		}
		object.procs = append(object.procs, objectProcT{
			symbol:         procSymbol(module.packagePath, proc.Var, proc.Val),
			offset:         module.procOffsets[proc.Val],
			global:         true,
			paramLeaks:     leaks,
			readOnlyParams: readOnly,
			template:       module.templates[proc.Var],

			specialTemplate: specializable.template,
			specialInputs:   specializable.inputs,
			loopTime:        specializable.loopTime,
		})
		if packageObject(proc.Var) != nil {
			object.procNames[front.PackageBinding(proc.Var).Name] = i
		}
	}
	object.varNames = map[string]int{}
	for _, packageVar := range module.packageVars {
		object.varNames[front.PackageBinding(packageVar.Var).Name] = len(object.vars)
		object.vars = append(object.vars, makeObjectVar(packageVar))
	}
	if module.initProc != nil {
		object.initProc = module.procOffsets[module.initProc]
	}
	if module.entryPoint != nil {
		object.entrySymbol = procSymbol(module.packagePath, module.procs[0].Var,
			module.entryPoint)
		// The entry point's outputs are its continuation, its closure,
		// and its inputs.
		object.entryInputs = len(module.entryPoint.Outputs) - 2
	}
	object.addForwarders(module.localForwarders, false)
	return object
}

// Puts 'words', instructions that need nothing filled in and have no
// source line, at 'at' in the code, labeled 'name'.
func (object *moduleObjectT) addWords(at int, name string, words []uint32) {
	object.labels = append(object.labels, objectLabelT{at, name})
	copy(object.code[at:], words)
	object.addLine(emulator.LineRecord{}, len(words))
}

// Adds the line of the next 'count' instructions, which are added in
// order.
func (object *moduleObjectT) addLine(line emulator.LineRecord, count int) {
	last := len(object.lines) - 1
	if 0 <= last && object.lines[last].line == line {
		object.lines[last].count += count
	} else {
		object.lines = append(object.lines, lineRunT{line, count})
	}
}

// Puts 'inst', of 'module', at 'at' in the code, with its source line
// and its fixup, if it has one.
func (object *moduleObjectT) addInst(module *moduleT, at int, inst instT) {
	object.code[at] = inst.bits
	line := emulator.LineRecord{}
	if inst.pos != token.NoPos {
		position := module.fileSet.Position(inst.pos)
		line = emulator.LineRecord{Filename: position.Filename, Line: position.Line}
	}
	object.addLine(line, 1)
	if inst.fixup == nil {
		return
	}
	fixup := *inst.fixup
	fixup.at = at
	if inst.proc != nil {
		// The target is now an offset from the start of the module's code.
		fixup.target += module.procOffsets[inst.proc] * 4
	}
	object.fixups = append(object.fixups, fixup)
}
