// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"flag"
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
	"github.com/s48/transform/util"
)

var printListing = flag.Bool("listing", false, "Print listing.")

// The state of compiling a module, which CompileModule's phases share.
// What link needs of it is then put in a moduleObjectT, and the rest is
// discarded.  The modules of a program are put in one relocatable
// object, with their code in .text and their data in .data, which the
// linker puts in an executable with the runtime (see object.go).  Instruction offsets are in instructions, and the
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
	// The package's initialization procedure, if it needs one, and its
	// height in the import graph, which orders the packages' initialization
	// (see addInitArray).
	initProc     *cps.CallNodeT
	importHeight int

	generator    *codeGeneratorT
	codeBlocks   []*cps.CodeBlockT[instT]
	blockOffsets []int                  // in instructions
	procOffsets  map[*cps.CallNodeT]int // in instructions
	entryBlocks  util.SetT[int]         // the first blocks of methods
	instCount    int

	// The library routines' code, which follows the procedures', and
	// each one's offset in it, in instructions.  Only the runtime
	// library has them.
	routines       *riscvInstsT
	routineOffsets map[string]int
}

func makeModule() *moduleT {
	return &moduleT{
		debug:       parseDebugPhases(),
		generator:   makeCodeGenerator(),
		procOffsets: map[*cps.CallNodeT]int{},
		entryBlocks: util.NewSet[int](),
	}
}

// Compiles the package in 'sourceDir', whose entry point is the function
// 'entryPointName', and each package that it imports, links them with
// the runtime, and returns a CPU with the program loaded, the registers
// for the entry point's inputs, and the number of instructions in the
// main package's code.  The linked program is written to
// 'executableName' if that is not empty.
//
// The packages are compiled separately, each after the packages that it
// imports, so that what is known of those is there when it is compiled.
// The imported packages are compiled with all of their procedures.  The
// runtime package is in the runtime library, which every program links.
func CompileModule(
	sourceDir string,
	entryPointName string,
	executableName string,
) (*emulator.CpuT, []int, int) {
	// Loading the packages, without parsing them, gives the order.  The
	// front end puts each package before those that it imports, so the
	// main package comes first.
	frontEnd := makeFrontEnd()
	frontEnd.LoadPackage(sourceDir)
	mainPackage := frontEnd.CompiledPackage()
	var main *moduleObjectT
	modules := []*moduleObjectT{}
	for _, pkg := range slices.Backward(frontEnd.Packages) {
		if pkg == mainPackage {
			main = compilePackage(sourceDir, entryPointName)
			modules = append(modules, main)
		} else if pkg.PackagePath != runtimePackage {
			modules = append(modules, compilePackage(pkg.BuildPackage.Dir, ""))
		}
	}
	// In order of import path, so that packages of the same import
	// height are initialized in that order, as Go does.
	slices.SortFunc(modules, func(x, y *moduleObjectT) int { return strings.Compare(x.packagePath, y.packagePath) })
	cpu := link(modules, main.entrySymbol, executableName)

	// The inputs are passed in a1-a7, after the closure in a0.
	inputs := make([]int, main.entryInputs)
	for i := range inputs {
		inputs[i] = emulator.Arg1 + i
	}
	// The main package has no library routines, so its code is only its
	// procedures'.
	return cpu, inputs, len(main.code)
}

// The runtime library, which every program is linked with: the runtime
// package and the library routines, in one object, which BuildRuntime
// writes.  It is compiled once, not with each program, and has to be
// built again when the runtime package or the library routines change.
var runtimeLibrary = flag.String("runtime", filepath.Join(runtimeSourceDir(), "runtime.o"),
	"The runtime library, which BuildRuntime (the driver's -buildruntime) writes.")

// The runtime package's directory, runtime, next to this file.
func runtimeSourceDir() string {
	_, file, _, ok := goruntime.Caller(0)
	if !ok {
		panic("can't find the compiler's source directory")
	}
	return filepath.Join(filepath.Dir(file), "runtime")
}

// The standard packages that the compiler has its own versions of,
// written in the subset, in the runtime module's std directory.  They
// are used in place of the standard ones, keeping their import paths
// (see AddSubstituteDirectory in the front end), so that code such as
// the TLS code can use them unchanged and still be built by the Go
// toolchain.
var substitutePackages = []string{"bytes", "crypto/rand", "encoding/binary", "errors", "slices", "strconv"}

// Compiles the runtime package, adds the library routines to its object,
// and writes it to the -runtime file.
func BuildRuntime() {
	module := makeModule()
	module.convert(runtimeSourceDir(), "")
	if module.packagePath != runtimePackage {
		panicf("the package in %s is %s, not %s", runtimeSourceDir(), module.packagePath, runtimePackage)
	}
	module.generateProcs()
	module.routines = &riscvInstsT{}
	module.routineOffsets = map[string]int{}
	for _, routine := range libraryRoutines {
		module.routineOffsets[routine.name] = len(module.routines.instructions)
		routine.generate(module.routines)
	}
	err := emulator.WriteElfObject(buildObject([]*moduleObjectT{module.makeObject()}), *runtimeLibrary)
	if err != nil {
		panicf("writing the runtime library: %s", err)
	}
}

// Compiles the package in 'sourceDir' to code, which link puts in the
// program's object.  If 'entryPointName' is not empty the package is a
// program's main one, whose procedures are those that the function
// 'entryPointName' needs.  Otherwise they are all of the package's
// functions, which other packages may call.
func compilePackage(sourceDir string, entryPointName string) *moduleObjectT {
	module := makeModule()
	module.convert(sourceDir, entryPointName)
	module.generateProcs()
	return module.makeObject()
}

// A front end that loads the substitute packages in place of the
// standard ones.
func makeFrontEnd() *front.FrontEndT {
	frontEnd := front.MakeFrontEnd([]string{primitivesPackage}, nil)
	for _, importPath := range substitutePackages {
		frontEnd.AddSubstituteDirectory(importPath, filepath.Join(runtimeSourceDir(), "std", importPath))
	}
	return frontEnd
}

// Loads, type checks, and converts the module's procedures, and
// simplifies them.
func (module *moduleT) convert(sourceDir string, entryPointName string) {
	frontEnd := makeFrontEnd()
	module.frontEnd = frontEnd
	frontEnd.LoadPackage(sourceDir)
	frontEnd.ParseAndTypeCheck()
	module.packagePath = frontEnd.Packages[0].PackagePath

	cps.Lambdas = util.NewSet[*cps.CallNodeT]()
	cps.NextVariableId = 0
	resetTypeCache()

	frontEnd.ProcessDecls()
	var entryVar *cps.VariableT
	var roots []*cps.VariableT
	if entryPointName == "" {
		roots = frontEnd.CompiledFuncs()
	} else {
		entryVar = module.findEntryPoint(entryPointName)
		roots = []*cps.VariableT{entryVar}
	}
	// The runtime calls the initialization procedure, through .init_array.
	initVar := frontEnd.MakeInitProc()
	if initVar != nil {
		roots = append(roots, initVar)
	}
	funcVars, funcVals := frontEnd.ConvertFuncs(roots, module.debug.Contains("convert"))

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

	module.funcVars, module.funcVals = inlinePackageProcs(funcVars, funcVals, entryVar, initVar)
	if entryVar != nil {
		module.entryPoint = module.funcVals[0]
	}
	for i, vart := range module.funcVars {
		if vart == initVar {
			module.initProc = module.funcVals[i]
		}
	}
	module.importHeight = frontEnd.ImportHeight()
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
				module.entryBlocks.Add(len(module.codeBlocks))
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
// The procedures in 'keep', which are the entry point, if there is one,
// and the initialization procedure, are always kept, as they are called
// from the runtime, and the tests' entry points are not exported.
// Returns the procedures that are kept.
func inlinePackageProcs(
	funcVars []*cps.VariableT,
	funcVals []*cps.CallNodeT,
	keep ...*cps.VariableT,
) ([]*cps.VariableT, []*cps.CallNodeT) {
	vars := []*cps.VariableT{}
	vals := []*cps.CallNodeT{}
	inlined := false
	for i, vart := range funcVars {
		val := funcVals[i]
		if !slices.Contains(keep, vart) && !token.IsExported(vart.Name) {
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
