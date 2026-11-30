// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"debug/elf"
	"encoding/binary"
	"flag"
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
	"github.com/s48/transform/util"
)

var printListing = flag.Bool("listing", false, "Print listing.")

// The state of compiling a module, which CompileModule's phases share.
// The module becomes a relocatable object, with its code in .text and its
// data in .data, which the linker puts in an executable with the runtime
// (see object.go).  Instruction offsets are in instructions, and the
// other offsets in bytes, from the start of their sections.
type moduleT struct {
	frontEnd    *front.FrontEndT
	debug       util.SetT[string]
	packagePath string

	// The package procedures, with the entry point, if there is one,
	// first.
	funcVars   []*cps.VariableT
	funcVals   []*cps.CallNodeT
	entryPoint *cps.CallNodeT // nil for a package that is not the main one

	generator    *codeGeneratorT
	codeBlocks   []*cps.CodeBlockT[instT]
	blockOffsets []int                  // in instructions
	procOffsets  map[*cps.CallNodeT]int // in instructions
	entryBlocks  map[int]bool           // the first blocks of methods
	instCount    int

	// The library routines that are called, their code, and their
	// offsets in instructions.
	routines       []libraryRoutineT
	routineCode    [][]uint32
	routineOffsets map[string]int

	// The data section.
	dataSize      int
	dataBlocks    [][]byte // templates
	dataOffsets   map[string]int
	stringData    []string // string literals, in the order laid out
	stringOffsets map[string]int
	packageVars   []front.PackageVarT
	varOffsets    map[*cps.VariableT]int
	varData       map[*cps.VariableT][]byte

	// The output, and the symbols in other objects that it refers to.
	externals  map[string]bool
	object     *emulator.ObjectT
	labels     map[uint64]string // for the listing, by offset in .text
	dataLabels map[uint64]string // likewise in .data
}

// Compiles the package in 'sourceDir', whose entry point is the function
// 'entryPointName', and each package that it imports, links them with
// the runtime, and returns a CPU with the program loaded, the registers
// for the entry point's inputs, and the number of instructions in the
// main package's code.  The linked program is written to
// 'executableName' if that is not empty.
func CompileModule(
	sourceDir string,
	entryPointName string,
	executableName string,
) (*emulator.CpuT, []int, int) {
	main := compilePackage(sourceDir, entryPointName)
	objects := []*emulator.ObjectT{main.object}
	// The imported packages, which are compiled separately, each with
	// all of its procedures.
	for _, pkg := range main.frontEnd.Packages[1:] {
		imported := compilePackage(pkg.BuildPackage.Dir, "")
		objects = append(objects, imported.object)
	}
	entry := main.procSymbol(main.funcVars[0], main.entryPoint)
	cpu := link(objects, entry, executableName)

	// The inputs are passed in a1-a7, after the closure in a0.  The
	// entry point's outputs are its continuation, its closure, and its
	// inputs.
	inputs := make([]int, len(main.entryPoint.Outputs)-2)
	for i := range inputs {
		inputs[i] = emulator.Arg1 + i
	}
	return cpu, inputs, main.instCount
}

// Compiles the package in 'sourceDir' to an object.  If 'entryPointName'
// is not empty the package is a program's main one, whose procedures are
// those that the function 'entryPointName' needs.  Otherwise they are all
// of the package's functions, which other packages may call.
func compilePackage(sourceDir string, entryPointName string) *moduleT {
	module := &moduleT{
		debug:          parseDebugPhases(),
		generator:      makeCodeGenerator(),
		procOffsets:    map[*cps.CallNodeT]int{},
		entryBlocks:    map[int]bool{},
		routineOffsets: map[string]int{},
		dataOffsets:    map[string]int{},
		stringOffsets:  map[string]int{},
		varOffsets:     map[*cps.VariableT]int{},
		varData:        map[*cps.VariableT][]byte{},
		externals:      map[string]bool{},
		object:         &emulator.ObjectT{DataAligned: 8},
		labels:         map[uint64]string{},
		dataLabels:     map[uint64]string{},
	}
	module.convert(sourceDir, entryPointName)
	module.generateProcs()
	module.addRoutines()
	module.layOutData()
	module.makeLabels()
	module.writeText()
	module.writeData()
	module.addSymbols()
	return module
}

// Loads, type checks, and converts the module's procedures, and
// simplifies them.
func (module *moduleT) convert(sourceDir string, entryPointName string) {
	frontEnd := front.MakeFrontEnd([]string{"github.com/s48/riscv/compiler/primitives"}, nil)
	module.frontEnd = frontEnd
	frontEnd.LoadPackage(sourceDir)
	frontEnd.ParseAndTypeCheck()
	module.packagePath = frontEnd.Packages[0].PackagePath

	cps.Lambdas = util.NewSet[*cps.CallNodeT]()
	cps.NextVariableId = 0
	resetTypeCache()

	frontEnd.ProcessDecls()
	var entryVar, initVar *cps.VariableT
	var roots []*cps.VariableT
	if entryPointName == "" {
		roots = frontEnd.CompiledFuncs()
		// Nothing runs an imported package's initialization until
		// packages are initialized through .init_array.
		if frontEnd.MakeInitProc() != nil {
			panicf("initializing the imported package %s is not supported yet", module.packagePath)
		}
	} else {
		entryVar = module.findEntryPoint(entryPointName)
		roots = []*cps.VariableT{entryVar}
		initVar = frontEnd.MakeInitProc()
		if initVar != nil {
			roots = append(roots, initVar)
		}
	}
	funcVars, funcVals := frontEnd.ConvertFuncs(roots, module.debug.Contains("convert"))
	if initVar != nil {
		// The entry point calls the package initialization procedure
		// first.
		call := cps.MakeCall(cps.LookupPrimop("procCall"), nil, cps.MakeReferenceNode(initVar))
		cps.InsertCallParent(funcVals[0].Next[0], call)
	}

	for lambda := range cps.Lambdas {
		convertTypes(lambda)
	}

	for i, val := range funcVals {
		front.SimplifyTopLevel(val)
		if module.debug.Contains("simplify") {
			fmt.Printf("%s simplified ================", funcVars[i].Name)
			cps.PpCps(val)
		}
	}

	module.funcVars, module.funcVals = inlinePackageProcs(funcVars, funcVals, entryVar)
	if entryVar != nil {
		module.entryPoint = module.funcVals[0]
	}
	packageProcs = map[*cps.VariableT]*cps.CallNodeT{}
	for i, vart := range module.funcVars {
		packageProcs[vart] = module.funcVals[i]
	}
}

// The variable of the entry point, a function in the module's package.
func (module *moduleT) findEntryPoint(entryPointName string) *cps.VariableT {
	frontEnd := module.frontEnd
	entryPackage := frontEnd.Packages[0]
	for vart, decl := range frontEnd.Funcs {
		def := frontEnd.TypesInfo.Defs[decl.Name]
		// Methods can have the same name as the entry point.
		if decl.Recv == nil && def.Pkg() == entryPackage.TypesPackage && def.Name() == entryPointName {
			return vart
		}
	}
	panicf("entry point '%s' not found", entryPointName)
	return nil
}

// Each package procedure is compiled separately: converted to the
// calling convention, closure converted, allocated registers, and
// assembled.  The entry point comes first.  Methods have the
// method-value entry point just before their code.
func (module *moduleT) generateProcs() {
	debug := module.debug
	generator := module.generator
	for i, val := range module.funcVals {
		vart := module.funcVars[i]
		cps.ConvertPackageProc(val, vart, closureTypesT{})
		procs := cps.ConvertClosures(val, closureTypesT{})
		outgoing := map[*cps.CallNodeT]int{} // the sizes of their outgoing areas
		for _, proc := range procs {
			outgoing[proc] = passOnStack(proc)
		}
		cps.CheckNode(val)
		if debug.Contains("preregister") {
			fmt.Printf("%s before register allocation ================", vart.Name)
			cps.PpCps(val)
		}
		generator.allocation = cps.AllocateRegisters(procs, intRegisters)
		if debug.Contains("register") {
			fmt.Printf("%s after register allocation ================", vart.Name)
			cps.PpCps(val)
		}
		for _, proc := range procs {
			if proc == val && vart.HasFlag("method") {
				module.entryBlocks[len(module.codeBlocks)] = true
				module.instCount += methodEntrySize
			}
			module.procOffsets[proc] = module.instCount
			generator.setProc(proc, outgoing[proc])
			for _, block := range cps.Assemble(proc, generator) {
				cps.Push(&module.codeBlocks, block)
				cps.Push(&module.blockOffsets, module.instCount+block.Offset())
			}
			module.instCount = module.blockOffsets[len(module.blockOffsets)-1]
			last := module.codeBlocks[len(module.codeBlocks)-1]
			for _, insts := range last.Instructions {
				module.instCount += len(insts)
			}
		}
	}
}

// The library routines that are called go at the end of the code.
func (module *moduleT) addRoutines() {
	for _, routine := range libraryRoutines {
		if module.generator.routines[routine.name] {
			module.routineOffsets[routine.name] = module.instCount
			insts := &riscvInstsT{}
			routine.generate(insts)
			cps.Push(&module.routines, routine)
			cps.Push(&module.routineCode, insts.instructions)
			module.instCount += len(insts.instructions)
		}
	}
}

// The data section holds the aggregate templates, then the string
// literals, and then the package variables, each doubleword aligned.
// Identical templates and strings are put in only once.  A string
// literal is its record, whose data pointer points to the bytes that
// follow it.  The package variables start with their static values, or
// zero.  Addresses in the data are relocated by the linker.
func (module *moduleT) layOutData() {
	for _, data := range module.generator.data {
		_, found := module.dataOffsets[string(data)]
		if !found {
			module.dataOffsets[string(data)] = module.dataSize
			cps.Push(&module.dataBlocks, data)
			module.dataSize += (len(data) + 7) &^ 7
		}
	}
	module.packageVars = module.frontEnd.PackageVars()
	for _, value := range module.generator.strings {
		module.addString(value)
	}
	for _, packageVar := range module.packageVars {
		if packageVar.Value != nil && packageVar.Value.Constant().Kind() == constant.String {
			module.addString(constant.StringVal(packageVar.Value.Constant()))
		}
	}
	for _, packageVar := range module.packageVars {
		vart := packageVar.Var
		nativeType := convertType(vart.Type)
		bytes := make([]byte, nativeType.sizeBytes())
		if nativeType == theStringType && packageVar.Value != nil {
			value := constant.StringVal(packageVar.Value.Constant())
			bytes = module.stringRecord(value, module.dataSize)
		} else if packageVar.Value != nil && !putInTemplate(bytes, 0, nativeType, packageVar.Value) {
			panicf("can't put the value of package variable %s in the data", vart.Name)
		}
		module.varOffsets[vart] = module.dataSize
		module.varData[vart] = bytes
		module.dataSize += (len(bytes) + 7) &^ 7
	}
}

// Adds the string literal 'value', with its record and bytes, if it is
// not already in the data.
func (module *moduleT) addString(value string) {
	_, found := module.stringOffsets[value]
	if !found {
		module.stringOffsets[value] = module.dataSize
		cps.Push(&module.stringData, value)
		module.dataSize += 16 + (len(value)+7)&^7
	}
}

// A record for the string literal 'value' that goes at offset 'at' in the
// data.  Its data pointer, to the bytes that follow the literal's own
// record, is relocated.
func (module *moduleT) stringRecord(value string, at int) []byte {
	record := make([]byte, 16)
	if value != "" {
		cps.Push(&module.object.DataRelocs, &emulator.RelocT{
			Offset: uint64(at),
			Type:   elf.R_RISCV_64,
			Symbol: ".data",
			Addend: int64(module.stringOffsets[value] + 16),
		})
	}
	binary.LittleEndian.PutUint64(record[8:], uint64(len(value)))
	return record
}

// The labels for the listing.
func (module *moduleT) makeLabels() {
	labels := module.labels
	for i, block := range module.codeBlocks {
		labels[uint64(module.blockOffsets[i])*4] = block.String()
	}
	for name, offset := range module.routineOffsets {
		labels[uint64(offset)*4] = name
	}
	for i, data := range module.dataBlocks {
		module.dataLabels[uint64(module.dataOffsets[string(data)])] = fmt.Sprintf("data%d", i)
	}
	for i, value := range module.stringData {
		module.dataLabels[uint64(module.stringOffsets[value])] = fmt.Sprintf("string%d", i)
	}
	for _, packageVar := range module.packageVars {
		module.dataLabels[uint64(module.varOffsets[packageVar.Var])] = packageVar.Var.Name
	}
}

// The package's procedures that are compiled, by variable, so that
// calls to them and their code addresses can be found.  Package
// procedures are not bound by 'let' or 'letrec'.
var packageProcs map[*cps.VariableT]*cps.CallNodeT

// A procedure that a call calls, or whose code it refers to, which is
// known: either a lambda in this module or another package's procedure,
// which is in another object and is referred to by its symbol.
type codeTargetT struct {
	proc   *cps.CallNodeT
	symbol string
}

// The procedure that 'call' calls, or whose code it refers to, if it is
// known: one bound by 'let' or 'letrec', or a package procedure, here or
// in another package.
func knownProc(call *cps.CallNodeT) *codeTargetT {
	proc := cps.CalledLambda(call)
	if proc != nil {
		return &codeTargetT{proc: proc}
	}
	ref, isRef := call.Inputs[0].(*cps.ReferenceNodeT)
	if !isRef {
		return nil
	}
	vart := ref.Variable
	proc = packageProcs[vart]
	if proc != nil {
		return &codeTargetT{proc: proc}
	}
	if isExternalProc(vart) {
		return &codeTargetT{symbol: objectSymbol(vart.Flags["object"].(types.Object))}
	}
	return nil
}

// Whether 'vart' is a procedure of another package, one that is a package
// procedure but is not compiled here.
func isExternalProc(vart *cps.VariableT) bool {
	return vart.HasFlag("package") && !vart.HasFlag("packageVar") &&
		vart.Flags["primop"] == nil && packageProcs[vart] == nil
}

// Each package procedure is compiled separately, except that an
// unexported one, which can only be referred to from this package, is
// erased if it is not referred to and inlined if it is called once.
// The entry point, 'entryVar', if there is one, is always kept, exported
// or not, as the tests' entry points are not.  Returns the procedures that
// are kept.
func inlinePackageProcs(
	funcVars []*cps.VariableT,
	funcVals []*cps.CallNodeT,
	entryVar *cps.VariableT,
) ([]*cps.VariableT, []*cps.CallNodeT) {
	vars := []*cps.VariableT{}
	vals := []*cps.CallNodeT{}
	inlined := false
	for i, vart := range funcVars {
		val := funcVals[i]
		if vart != entryVar && !token.IsExported(vart.Name) {
			if len(vart.Refs) == 0 {
				cps.Erase(val)
				continue
			}
			if len(vart.Refs) == 1 {
				ref := vart.Refs[0]
				call := ref.Parent()
				if call.Primop.Name() == "procCall" && ref.Index() == 0 && topProc(call) != val {
					cps.InlineProcedure(call, val)
					inlined = true
					continue
				}
			}
		}
		vars = append(vars, vart)
		vals = append(vals, val)
	}
	// Inlining leaves a 'let' binding the procedure's variables.
	if inlined {
		for _, val := range vals {
			front.SimplifyTopLevel(val)
		}
	}
	return vars, vals
}

// The top-level procedure that 'node' is in.
func topProc(node cps.NodeT) cps.NodeT {
	for node.Parent() != nil {
		node = node.Parent()
	}
	return node
}

//----------------------------------------------------------------

var showPhases util.ListFlagT
var phaseNames = []string{"convert", "simplify", "preregister", "register"}
var phaseFlags = map[string]string{}

func init() {
	flag.Var(&showPhases, "show", "compiler phases to display")
	for _, phase := range phaseNames {
		phaseFlags[phase] = phase
	}
	// Some aliases.
	phaseFlags["converted"] = "convert"
	phaseFlags["simplified"] = "simplify"
	phaseFlags["registers"] = "register"
}

func parseDebugPhases() util.SetT[string] {
	phases := util.NewSet[string]()
	for _, name := range showPhases.Values() {
		phase, found := phaseFlags[name]
		if !found {
			panicf("No such phase: '%s' (phases are '%s')", name, strings.Join(phaseNames, "', '"))
		}
		phases.Add(phase)
	}
	return phases
}

//----------------------------------------------------------------

func panicf(format string, args ...any) {
	panic(fmt.Sprintf(format, args...))
}
