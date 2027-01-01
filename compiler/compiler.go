// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"flag"
	"fmt"
	"go/token"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/backend"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
	"github.com/s48/transform/loop"
	"github.com/s48/transform/regs"
	"github.com/s48/transform/simplify"
	"github.com/s48/transform/util"
)

var printListing = flag.Bool("listing", false, "Print listing.")

// Whether to check indexes, slice bounds, and shift counts at run time.
// Without the checks, the program is assumed to be correct.
var AddRuntimeChecks = flag.Bool("runtimechecks", true,
	"Check indexes, slice bounds, and for negative shift counts.")

// Whether to unroll loops.  This makes code faster but larger, so whether it
// is worth doing depends on the program.  Loops that are done at most once
// are always replaced by their bodies, which doesn't make the code larger.
var UnrollLoops = flag.Bool("unroll", false,
	"Unroll loops, which makes the code larger.")

// Whether to use vector instructions for loops.  The processor must have
// 256-bit vector registers.
var VectorizeLoops = flag.Bool("vectorize", false,
	"Use vector instructions for loops, where possible.")

// The state of compiling a module, which CompileModule's phases share.
// What link needs of it is then put in a moduleObjectT, and the rest is
// discarded.  The modules of a program are put in one relocatable
// object, with their code in .text and their data in .data, which the
// linker puts in an executable with the runtime (see object.go).
// Instruction offsets are in instructions, and the other offsets in
// bytes, from the start of their sections.
type moduleT struct {
	debug       util.SetT[string]
	packagePath string
	compiled    compiledModulesT // the modules compiled before this one

	// What is needed from the front end once the declarations are
	// processed: the source positions and the package variables, in
	// source order.
	fileSet     *token.FileSet
	packageVars []front.PackageVarT
	// The variables for other packages' procedures and variables, by
	// their package paths and names (see packageVariable).  This is used
	// when printing templates for inlining.
	importedVars map[packageNameT]*cps.VariableT

	// The package procedures, with the entry point, if there is one,
	// first.
	procs      []cps.PackageProcT
	entryPoint *cps.CallNodeT // nil for a package that is not the main one
	// Each package procedure's code and the procedures nested in it, once
	// they are closure converted (see convertClosures), by the package
	// procedure's code.
	closureProcs map[*cps.CallNodeT][]*cps.CallNodeT
	// The templates of the procedures that later packages may inline
	// (see inlineSmallProcs).
	templates map[*cps.VariableT][]cps.NodeTemplateT
	// The procedures that can be specialized, both this package's and those
	// of the packages compiled earlier, and the number of copies made of them
	// (see specialize.go).
	specializable map[*cps.VariableT]*specializableT
	specialCount  int
	// The package variables whose values never change, and their values,
	// as they are in the data section (see constant_vars.go).
	constantVars map[*cps.VariableT][]byte
	// The package's initialization procedure, if it needs one, and its
	// height in the import graph, which orders the packages' initialization
	// (see addInitArray).
	initProc     *cps.CallNodeT
	importHeight int
	// The forwarders for method expressions that the module refers to:
	// those for exported methods, which are generated once for the
	// whole program (see linkForwarders), and the others, which are
	// generated in this module (see takeForwarders).
	sharedForwarders []forwarderT
	localForwarders  []forwarderT

	generator    *codeGeneratorT
	codeBlocks   []*backend.CodeBlockT[instT]
	blockOffsets []int                  // in instructions
	procOffsets  map[*cps.CallNodeT]int // in instructions
	entryBlocks  util.SetT[int]         // the first blocks of methods
	instCount    int
	// The checksums of the procedures' blocks and the procedures' entry
	// points, for the profile map (see profile.go).
	procChecksums []procChecksumT
	procEntries   []procEntryT
}

func makeModule(compiled compiledModulesT) *moduleT {
	return &moduleT{
		compiled:     compiled,
		debug:        parseDebugPhases(),
		importedVars: map[packageNameT]*cps.VariableT{},
		generator:    makeCodeGenerator(),
		closureProcs: map[*cps.CallNodeT][]*cps.CallNodeT{},
		procOffsets:  map[*cps.CallNodeT]int{},
		entryBlocks:  util.NewSet[int](),
		templates:    map[*cps.VariableT][]cps.NodeTemplateT{},
		constantVars: map[*cps.VariableT][]byte{},

		specializable: map[*cps.VariableT]*specializableT{},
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
// The imported packages, which may include the runtime package, are
// compiled with all of their procedures.  Every program also has the
// library routines (see routinesObject).
func CompileModule(
	sourceDir string,
	entryPointName string,
	executableName string,
) (*emulator.CpuT, []int, int) {
	// Loading the packages, without parsing them, gives the order.  The
	// front end puts each package before those that it imports, so the
	// main package comes first.
	programProfile = nil
	if *ProfileFile != "" {
		programProfile = readProgramProfile(*ProfileFile)
	}
	frontEnd := makeFrontEnd()
	frontEnd.LoadPackage(sourceDir)
	mainPackage := frontEnd.CompiledPackage()
	modules := []*moduleObjectT{}
	compiled := compiledModulesT{}
	for _, pkg := range slices.Backward(frontEnd.Packages) {
		entry := ""
		if pkg == mainPackage {
			entry = entryPointName
		}
		module := compilePackage(pkg.BuildPackage.Dir, entry, compiled)
		modules = append(modules, module)
		compiled[module.packagePath] = module
	}
	main := modules[len(modules)-1] // the main package, compiled last
	// In order of import path, so that packages of the same import
	// height are initialized in that order, as Go does.
	slices.SortFunc(modules, func(x, y *moduleObjectT) int {
		return strings.Compare(x.packagePath, y.packagePath)
	})
	forwarders := linkForwarders(modules)
	if forwarders != nil {
		modules = append(modules, forwarders)
	}
	modules = append(modules, routinesObject())
	cpu := link(modules, main.entrySymbol, executableName)

	// The inputs are passed in a1-a7, after the closure in a0.
	inputs := make([]int, main.entryInputs)
	for i := range inputs {
		inputs[i] = emulator.Arg1 + i
	}
	return cpu, inputs, len(main.code)
}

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
var substitutePackages = []string{"bytes", "crypto/rand", "encoding/binary",
	"errors", "slices", "strconv"}

// Compiles the package in 'sourceDir' to code, which link puts in the
// program's object.  If 'entryPointName' is not empty the package is a
// program's main one, whose procedures are those that the function
// 'entryPointName' needs.  Otherwise they are all of the package's
// functions, which other packages may call.  'compiled' has the modules
// compiled before this one, which include those of the packages that it
// imports.
func compilePackage(
	sourceDir string,
	entryPointName string,
	compiled compiledModulesT,
) *moduleObjectT {
	module := makeModule(compiled)
	simplify.ResetPatternUses()
	module.convert(sourceDir, entryPointName)
	module.generateProcs()
	object := module.makeObject()
	writePatternUses(module.packagePath, entryPointName)
	return object
}

// A front end that loads the substitute packages in place of the
// standard ones.
func makeFrontEnd() *front.FrontEndT {
	frontEnd := front.MakeFrontEnd([]string{primitivesPackage}, nil, valueParts)
	for _, importPath := range substitutePackages {
		frontEnd.AddSubstituteDirectory(importPath,
			filepath.Join(runtimeSourceDir(), "std", importPath))
	}
	return frontEnd
}

// Loads, type checks, and converts the module's procedures, simplifies
// them, closure converts them, and finds which of the objects that they
// make can be in their frames.  Closure conversion comes first so that
// the closures it makes can be in the frame.
func (module *moduleT) convert(sourceDir string, entryPointName string) {
	frontEnd := makeFrontEnd()
	frontEnd.LoadPackage(sourceDir)
	frontEnd.ParseAndTypeCheck()
	module.packagePath = frontEnd.Packages[0].PackagePath

	cps.NextVariableId = 0
	resetTypeCache()

	frontEnd.ProcessDecls()
	module.fileSet = frontEnd.FileSet
	module.packageVars = frontEnd.PackageVars
	module.bindImports(frontEnd.Bindings)
	if entryPointName != "" {
		frontEnd.SetEntryPoint(entryPointName)
	}
	var forwarders []*cps.VariableT
	module.procs, forwarders = frontEnd.ConvertFuncs(module.debug.Contains(
		"convert"))
	entryVar := frontEnd.EntryPoint()
	// The runtime calls the initialization procedure, through .init_array.
	initVar := frontEnd.InitProc()

	for _, proc := range module.procs {
		for _, lambda := range cps.AllLambdas(proc.Val) {
			convertTypes(lambda)
		}
	}

	for _, proc := range module.procs {
		front.SimplifyTopLevel(proc.Val)
		if module.debug.Contains("simplify") {
			fmt.Printf("%s simplified ================", proc.Var.Name)
			cps.PpCps(proc.Val)
		}
	}

	// Before inlining, so that a procedure's size doesn't include reads of
	// constants, and again after it, for the reads through parameters
	// that inlining makes known.
	module.findConstantVars()
	module.foldConstantReads()

	// The methods that the forwarders call are kept, as the forwarders'
	// code calls them by their symbols.
	keep := []*cps.VariableT{entryVar, initVar}
	for _, forwarder := range forwarders {
		if 0 < len(forwarder.Refs) {
			keep = append(keep,
				forwarder.Flags[front.ForwarderFlag].(*front.ForwarderT).Method)
		}
	}
	module.inlinePackageProcs(keep)
	module.foldConstantReads()
	module.findSpecializable(entryPointName == "")
	module.specializeCalls()
	for _, proc := range module.procs {
		for loop.UnrollLoop(proc.Val, *UnrollLoops) {
			front.SimplifyTopLevel(proc.Val)
		}
		if loop.RotateLoops(proc.Val) {
			front.SimplifyTopLevel(proc.Val)
		}
		if loop.HoistLoopInvariants(proc.Val) {
			front.SimplifyTopLevel(proc.Val)
		}
		if loop.ReduceInductionVariables(proc.Val) {
			front.SimplifyTopLevel(proc.Val)
			// The reduced values' starting values and the replaced tests'
			// limits are computed just outside their loops, which may be
			// in other loops.
			if loop.HoistLoopInvariants(proc.Val) {
				front.SimplifyTopLevel(proc.Val)
			}
		}
		if *VectorizeLoops &&
			loop.VectorizeLoops(proc.Val, theInt64Type, theUint64Type) {

			front.SimplifyTopLevel(proc.Val)
			// The tests for whether the vectorized loops can be used are done
			// just outside them.
			if loop.HoistLoopInvariants(proc.Val) {
				front.SimplifyTopLevel(proc.Val)
			}
		}
		if *UnrollLoops && loop.UnrollLoopsByFactor(proc.Val) {
			front.SimplifyTopLevel(proc.Val)
			// The limits for the unrolled loops are also computed just
			// outside them.
			if loop.HoistLoopInvariants(proc.Val) {
				front.SimplifyTopLevel(proc.Val)
			}
		}
	}
	module.takeForwarders(forwarders)
	for _, proc := range module.procs {
		convertPackageProc(proc.Val, proc.Var)
		module.closureProcs[proc.Val] = convertClosures(proc.Val)
	}
	backend.FindEscapes(module.procs, module.debug.Contains("escape"))
	if entryVar != nil {
		module.entryPoint = module.procs[0].Val
	}
	module.importHeight = frontEnd.ImportHeight()
	packageProcs = map[*cps.VariableT]*cps.CallNodeT{}
	for _, proc := range module.procs {
		packageProcs[proc.Var] = proc.Val
		if proc.Var == initVar {
			module.initProc = proc.Val
		}
	}
}

// Each package procedure, which convert has closure converted, is
// compiled separately: allocated registers and assembled.  The entry
// point comes first.  Methods have the method-value entry point just
// before their code.
func (module *moduleT) generateProcs() {
	debug := module.debug
	generator := module.generator
	for _, packageProc := range module.procs {
		vart := packageProc.Var
		val := packageProc.Val
		procs := module.closureProcs[val]
		foldPointerOffsets(val)
		outgoing := map[*cps.CallNodeT]int{} // the sizes of their outgoing areas
		for _, proc := range procs {
			outgoing[proc] = passOnStack(proc)
			checkVectorLengths(proc)
		}
		cps.CheckNode(val)
		if debug.Contains("preregister") {
			fmt.Printf("%s before register allocation ================", vart.Name)
			cps.PpCps(val)
		}
		backend.MakeVarsForLiterals(procs)
		counts := module.profileProcs(procs)
		generator.allocation = regs.AllocateRegisters(procs, counts, intRegisters,
			vectorRegisters)
		if debug.Contains("register") {
			fmt.Printf("%s after register allocation ================", vart.Name)
			cps.PpCps(val)
		}
		for _, proc := range procs {
			if proc == val && front.IsMethod(vart) {
				module.entryBlocks.Add(len(module.codeBlocks))
				module.instCount += methodEntrySize
			}
			module.procOffsets[proc] = module.instCount
			module.procEntries = append(module.procEntries,
				procEntryT{proc.Id, module.instCount})
			if proc == val && front.IsMethod(vart) {
				module.procEntries = append(module.procEntries,
					procEntryT{proc.Id, module.instCount - methodEntrySize})
			}
			generator.setProc(proc, outgoing[proc])
			for _, block := range backend.Assemble(proc, counts, generator) {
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
		return &codeTargetT{symbol: packageSymbol(vart)}
	}
	return nil
}

// Whether 'vart' is a procedure of another package, one that is a package
// procedure but is not compiled here.
func isExternalProc(vart *cps.VariableT) bool {
	return front.IsPackageProc(vart) && packageProcs[vart] == nil
}

// Each package procedure is compiled separately, except that an
// unexported one, which can only be referred to from this package, is
// erased if it is not referred to and inlined if it is called once, and
// small ones are inlined where they are called.  (The simplifier has
// already inlined other packages' procedures that have templates; see
// procCallPrimopT.Simplify.)  The procedures
// in 'keep' are always kept: the entry point, if there is one, and the
// initialization procedure, which are called from the runtime, and the
// tests' entry points are not exported, and the methods that the
// forwarders for method expressions call.  The procedures that have
// code inlined into them are simplified once all of the inlining is
// done.  Those that are erased are removed from module.procs.
func (module *moduleT) inlinePackageProcs(keep []*cps.VariableT) {
	kept := []cps.PackageProcT{}
	for _, proc := range module.procs {
		vart := proc.Var
		val := proc.Val
		if !slices.Contains(keep, vart) && !token.IsExported(vart.Name) {
			if len(vart.Refs) == 0 {
				cps.Erase(val)
				continue
			}
			if len(vart.Refs) == 1 {
				ref := vart.Refs[0]
				call := ref.Parent()
				if call.IsProcCall() && ref.Index() == call.CalledArg() &&
					cps.TopProc(call) != val {

					inlineCall(call, val)
					continue
				}
			}
		}
		kept = append(kept, proc)
	}
	module.procs = module.inlineSmallProcs(kept, keep)
	module.simplifyChanged()
}

// Inlines 'proc' as the procedure that 'call' calls.
func inlineCall(call *cps.CallNodeT, proc *cps.CallNodeT) {
	// 'proc' may not have been simplified, so neither can the call be.
	cps.MarkChanged(call)
	cps.InlineProcedureCall(call, proc)
}

// Inlines a copy of the procedure 'vart', made by 'copyProc', at each
// call to it.
func inlineCalls(vart *cps.VariableT, copyProc func() *cps.CallNodeT) {
	for _, ref := range slices.Clone(vart.Refs) {
		call := ref.Parent()
		if call.IsProcCall() && ref.Index() == call.CalledArg() {
			inlineCall(call, copyProc())
		}
	}
}

// Inlines copies of the procedures that are small and not recursive
// wherever they are called (see cps.IsSmallProc).  Each is done after
// those it calls, and is simplified first if anything was inlined into
// it, in case it is no longer small.  An unexported one that is then no
// longer referred to is erased, unless it is in 'keep', and the others
// get templates, so that later packages can inline them too.  Returns
// the procedures that are kept.
func (module *moduleT) inlineSmallProcs(
	procs []cps.PackageProcT,
	keep []*cps.VariableT,
) []cps.PackageProcT {
	small := []cps.PackageProcT{}
	for _, proc := range procs {
		if cps.IsSmallProc(proc.Val) {
			small = append(small, proc)
		}
	}
	erased := util.NewSet[*cps.VariableT]()
	for _, proc := range cps.InlineOrder(small) {
		vart := proc.Var
		val := proc.Val
		if !val.IsSimplified() {
			front.SimplifyTopLevel(val)
			if !cps.IsSmallProc(val) {
				continue
			}
		}
		inlineCalls(vart,
			func() *cps.CallNodeT { return cps.CopyNodeTree(val).(*cps.CallNodeT) })
		if len(vart.Refs) == 0 && !slices.Contains(keep, vart) &&
			!token.IsExported(vart.Name) {

			cps.Erase(val)
			erased.Add(vart)
		} else if canTemplate(proc) {
			module.templates[vart] = cps.MakeTemplate(val, module.fileSet)
		}
	}
	kept := []cps.PackageProcT{}
	for _, proc := range procs {
		if !erased.Contains(proc.Var) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// Saves the variables in 'bindings' that belong to other packages in
// importedVars, and puts what is known of the procedures among them that
// were compiled earlier on their variables: how to copy the small ones,
// for inlining (see procCallPrimopT.Simplify), where their parameters'
// values go, for the escape analysis (see backend.FindEscapes), and which
// of them point to data that is only read (see cps.FindReadOnly).  Those
// that can be specialized are put in 'specializable'.  The 'init'
// functions are left out, as the source can't refer to them.
func (module *moduleT) bindImports(bindings front.BindingsT) {
	for _, vart := range bindings {
		binding := front.PackageBinding(vart)
		if binding.Path == module.packagePath || binding.Name == "init" {
			continue
		}
		module.importedVars[packageNameT{binding.Path, binding.Name}] = vart
		proc := module.compiled.proc(binding.Path, binding.Name)
		if proc == nil {
			continue
		}
		vart.Flags[backend.ParamLeaksFlag] = proc.paramLeaks
		vart.Flags[cps.ReadOnlyParamsFlag] = proc.readOnlyParams
		if proc.template != nil {
			binding.CopyProc = func() *cps.CallNodeT {
				return cps.PrintTemplate(proc.template, module.packageVariable,
					module.fileSet)
			}
		}
		if proc.specialTemplate != nil {
			module.specializable[vart] = &specializableT{
				inputs:   proc.specialInputs,
				loopTime: proc.loopTime,
				copyProc: func() *cps.CallNodeT {
					return cps.PrintTemplate(proc.specialTemplate,
						module.packageVariable, module.fileSet)
				},
			}
		}
	}
}

// The import path of a package and the name of one of its procedures or
// variables, as front.PackageBindingT has them.
type packageNameT struct {
	path string
	name string
}

// The variable in this module for the procedure or variable 'name' of
// the package 'packagePath', which another package's template refers to,
// or nil if there is none.  It is never one of this package's own, as the
// template's package was compiled earlier.
func (module *moduleT) packageVariable(
	packagePath string,
	name string,
) *cps.VariableT {
	return module.importedVars[packageNameT{packagePath, name}]
}

// Whether 'proc' can have a template.  Other packages find it, and the
// package variables that it refers to, by their names, which only those
// declared in the source have.  The front end makes the others, such as
// forwarders.
func canTemplate(proc cps.PackageProcT) bool {
	if packageObject(proc.Var) == nil {
		return false
	}
	okay := true
	cps.WalkCalls(proc.Val, func(call *cps.CallNodeT) {
		for _, input := range call.Inputs {
			if cps.IsReferenceNode(input) {
				binding := front.PackageBinding(input.(*cps.ReferenceNodeT).Variable)
				if binding != nil && binding.Object == nil {
					okay = false
				}
			}
		}
	})
	return okay
}

// Simplifies those of the package's procedures that have been changed since
// they were last simplified.
func (module *moduleT) simplifyChanged() {
	for _, proc := range module.procs {
		if !proc.Val.IsSimplified() {
			front.SimplifyTopLevel(proc.Val)
		}
	}
}

//----------------------------------------------------------------

var showPhases util.ListFlagT
var phaseNames = []string{"convert", "simplify", "constants", "specialize", "escape",
	"preregister", "profile", "register"}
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
			panicf("No such phase: '%s' (phases are '%s')", name,
				strings.Join(phaseNames, "', '"))
		}
		phases.Add(phase)
	}
	return phases
}

//----------------------------------------------------------------

func panicf(format string, args ...any) {
	panic(fmt.Sprintf(format, args...))
}
