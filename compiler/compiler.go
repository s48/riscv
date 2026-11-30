// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"encoding/binary"
	"flag"
	"fmt"
	"go/constant"
	"go/token"
	"math/big"
	"strings"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
	"github.com/s48/transform/util"
)

var printListing = flag.Bool("listing", false, "Print listing.")

// The state of compiling a module, which CompileModule's phases share.
// Instruction offsets are in instructions, and data offsets in bytes,
// both from the start of the code.
type moduleT struct {
	frontEnd *front.FrontEndT
	debug    util.SetT[string]

	// The package procedures, with the entry point first.
	funcVars   []*cps.VariableT
	funcVals   []*cps.CallNodeT
	entryPoint *cps.CallNodeT

	generator    *codeGeneratorT
	codeBlocks   []*cps.CodeBlockT[instT]
	blockOffsets []int                  // in instructions
	procOffsets  map[*cps.CallNodeT]int // in instructions
	entryBlocks  map[int]bool           // the first blocks of methods
	instCount    int
	prelude      []uint32

	// The library routines that are called, their code, and their
	// offsets in instructions.
	routines       []libraryRoutineT
	routineCode    [][]uint32
	routineOffsets map[string]int

	// The data section.
	memoryStart   uint64
	codeEnd       int // in bytes, as are the rest
	dataStart     int
	dataEnd       int
	dataBlocks    [][]byte // templates
	dataOffsets   map[string]int
	stringData    []string // string literals, in the order laid out
	stringOffsets map[string]int
	packageVars   []front.PackageVarT
	varOffsets    map[*cps.VariableT]int
	varData       map[*cps.VariableT][]byte

	// The output.
	code     []byte
	lineData []emulator.LineRecord
	labels   map[uint64]string
}

func CompileModule(
	sourceDir string,
	entryPointName string,
	objectFileName string,
) (*emulator.CpuT, []int, int) {
	module := &moduleT{
		debug:          parseDebugPhases(),
		generator:      makeCodeGenerator(),
		procOffsets:    map[*cps.CallNodeT]int{},
		entryBlocks:    map[int]bool{},
		routineOffsets: map[string]int{},
		memoryStart:    uint64(emulator.MemoryStart),
		dataOffsets:    map[string]int{},
		stringOffsets:  map[string]int{},
		varOffsets:     map[*cps.VariableT]int{},
		varData:        map[*cps.VariableT][]byte{},
		labels:         map[uint64]string{},
	}
	module.convert(sourceDir, entryPointName)
	module.generateProcs()
	module.addPrelude()
	module.addRoutines()
	module.layOutData()
	module.makeLabels()
	module.writeCode()

	if objectFileName != "" {
		emulator.WriteElfProgramData(module.code[:module.codeEnd], module.memoryStart,
			module.code[module.dataStart:], module.memoryStart+uint64(module.dataStart),
			module.memoryStart, module.lineData, objectFileName)
	}

	cpu := emulator.NewCpu()
	cpu.Pc = module.memoryStart
	cpu.CopyToMemory(module.memoryStart, module.code)

	// The inputs are passed in a1-a7, after the closure in a0.  The
	// entry point's outputs are its continuation, its closure, and its
	// inputs.
	inputs := make([]int, len(module.entryPoint.Outputs)-2)
	for i := range inputs {
		inputs[i] = 11 + i
	}
	return cpu, inputs, module.instCount
}

// Loads, type checks, and converts the module's procedures, and
// simplifies them.
func (module *moduleT) convert(sourceDir string, entryPointName string) {
	frontEnd := front.MakeFrontEnd([]string{"github.com/s48/riscv/compiler/primitives"}, nil)
	module.frontEnd = frontEnd
	frontEnd.LoadPackage(sourceDir)
	frontEnd.ParseAndTypeCheck()

	cps.Lambdas = util.NewSet[*cps.CallNodeT]()
	cps.NextVariableId = 0
	resetTypeCache()

	frontEnd.ProcessDecls()
	entryVar := module.findEntryPoint(entryPointName)

	roots := []*cps.VariableT{entryVar}
	initVar := frontEnd.MakeInitProc()
	if initVar != nil {
		roots = append(roots, initVar)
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

	module.funcVars, module.funcVals = inlinePackageProcs(funcVars, funcVals)
	module.entryPoint = module.funcVals[0]
	packageProcs = map[*cps.VariableT]*cps.CallNodeT{}
	for i, vart := range module.funcVars {
		packageProcs[vart] = module.funcVals[i]
	}
	module.exitFromEntryPoint()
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

// Returns from the entry point become terminate-with-value syscalls.
func (module *moduleT) exitFromEntryPoint() {
	syscall := cps.LookupPrimop("syscall")
	for _, ref := range module.entryPoint.Outputs[0].Refs {
		call := ref.Parent()
		call.Primop = syscall
		value := cps.DetachInput(call.Inputs[1])
		cps.Push(&call.Inputs, nil)
		cps.AttachInput(call, 2, value)
		// 93 is terminate with value.
		cps.AttachInput(call, 1, cps.MakeLiteral(big.NewInt(93), theUint64Type))
	}
}

// Each package procedure is compiled separately: converted to the
// calling convention, closure converted, allocated registers, and
// assembled.  The entry point comes first.  Its code starts at
// memoryStart.  Methods have the method-value entry point just before
// their code.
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
			generator.setProc(proc, outgoing[proc], proc == module.entryPoint)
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

// The heap prelude, if needed, goes first, so everything else moves up.
func (module *moduleT) addPrelude() {
	if !module.generator.usesHeap {
		return
	}
	module.prelude = heapPrelude()
	size := len(module.prelude)
	for i := range module.blockOffsets {
		module.blockOffsets[i] += size
	}
	for proc := range module.procOffsets {
		module.procOffsets[proc] += size
	}
	module.instCount += size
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

// The data section, which is writable, goes after the code, on a page of
// its own, as it is a separate segment.  It holds the aggregate
// templates, then the string literals, and then the package variables,
// each doubleword aligned.  Identical templates and strings are put in
// only once.  A string literal is its record, whose data pointer points
// to the bytes that follow it.  The package variables start with their
// static values, or zero.  Addresses in the data are absolute.
func (module *moduleT) layOutData() {
	module.codeEnd = module.instCount * 4
	module.dataStart = (module.codeEnd + 0xFFF) &^ 0xFFF
	module.dataEnd = module.dataStart
	for _, data := range module.generator.data {
		_, found := module.dataOffsets[string(data)]
		if !found {
			module.dataOffsets[string(data)] = module.dataEnd
			cps.Push(&module.dataBlocks, data)
			module.dataEnd += (len(data) + 7) &^ 7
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
			bytes = module.stringRecord(constant.StringVal(packageVar.Value.Constant()))
		} else if packageVar.Value != nil && !putInTemplate(bytes, 0, nativeType, packageVar.Value) {
			panicf("can't put the value of package variable %s in the data", vart.Name)
		}
		module.varOffsets[vart] = module.dataEnd
		module.varData[vart] = bytes
		module.dataEnd += (len(bytes) + 7) &^ 7
	}
	if module.dataEnd == module.dataStart {
		module.dataStart = module.codeEnd
		module.dataEnd = module.codeEnd
	}
}

// Adds the string literal 'value', with its record and bytes, if it is
// not already in the data.
func (module *moduleT) addString(value string) {
	_, found := module.stringOffsets[value]
	if !found {
		module.stringOffsets[value] = module.dataEnd
		cps.Push(&module.stringData, value)
		module.dataEnd += 16 + (len(value)+7)&^7
	}
}

// The record of the string literal 'value', whose bytes follow the
// literal's record in the data.
func (module *moduleT) stringRecord(value string) []byte {
	record := make([]byte, 16)
	if value != "" {
		address := module.memoryStart + uint64(module.stringOffsets[value]+16)
		binary.LittleEndian.PutUint64(record, address)
	}
	binary.LittleEndian.PutUint64(record[8:], uint64(len(value)))
	return record
}

// The labels for the listing, by byte offset.
func (module *moduleT) makeLabels() {
	labels := module.labels
	if 0 < len(module.prelude) {
		labels[0] = "prelude"
	}
	for i, block := range module.codeBlocks {
		labels[uint64(module.blockOffsets[i])*4] = block.String()
	}
	for name, offset := range module.routineOffsets {
		labels[uint64(offset)*4] = name
	}
	for i, data := range module.dataBlocks {
		labels[uint64(module.dataOffsets[string(data)])] = fmt.Sprintf("data%d", i)
	}
	for i, value := range module.stringData {
		labels[uint64(module.stringOffsets[value])] = fmt.Sprintf("string%d", i)
	}
	for _, packageVar := range module.packageVars {
		labels[uint64(module.varOffsets[packageVar.Var])] = packageVar.Var.Name
	}
}

// Puts the code and data in module.code, listing them if asked.
func (module *moduleT) writeCode() {
	module.code = make([]byte, module.dataEnd)
	module.lineData = make([]emulator.LineRecord, module.codeEnd/4)

	if 0 < len(module.prelude) {
		module.writeWords("prelude", 0, module.prelude)
	}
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

	for _, data := range module.dataBlocks {
		module.writeData(module.dataOffsets[string(data)], data)
	}
	for _, value := range module.stringData {
		module.writeData(module.stringOffsets[value], append(module.stringRecord(value), value...))
	}
	for _, packageVar := range module.packageVars {
		module.writeData(module.varOffsets[packageVar.Var], module.varData[packageVar.Var])
	}
}

// Writes instructions that need no filling in, such as the prelude's,
// at byte offset 'at'.
func (module *moduleT) writeWords(name string, at int, words []uint32) {
	if *printListing {
		fmt.Printf("%s:\n", name)
	}
	for _, bits := range words {
		binary.LittleEndian.PutUint32(module.code[at:], bits)
		if *printListing {
			fmt.Printf("  %s\n", emulator.Disassemble(uint64(at), bits, module.labels))
		}
		at += 4
	}
}

// Writes the instructions for one call at byte offset 'at', filling in
// the offsets of jumps and of the addresses they load, and returns the
// offset after them.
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
		target, isAddress := module.addressTarget(inst)
		if isAddress {
			// Fill in the auipc and the addi after it, which load the
			// address.
			inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits, target-at)
		} else if addiBits != 0 {
			inst.bits, addiBits = addiBits, 0
		}
		binary.LittleEndian.PutUint32(module.code[at:], inst.bits)
		if inst.pos != 0 {
			position := module.frontEnd.FileSet.Position(inst.pos)
			module.lineData[at/4].Line = position.Line
			module.lineData[at/4].Filename = position.Filename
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

// If 'inst' is an auipc that loads an address, returns the address's
// byte offset: that of a template, of a place in a procedure's code, of
// a package variable, or of a string literal's record.
func (module *moduleT) addressTarget(inst instT) (int, bool) {
	if inst.data != nil {
		return module.dataOffsets[string(inst.data)], true
	} else if inst.codeOf != nil {
		return module.procOffsets[inst.codeOf]*4 + inst.codeOffset, true
	} else if inst.variable != nil {
		return module.varOffsets[inst.variable], true
	} else if inst.isString {
		return module.stringOffsets[inst.stringValue], true
	}
	return 0, false
}

// Copies 'data' into the data section at byte offset 'at', listing it
// if asked.
func (module *moduleT) writeData(at int, data []byte) {
	copy(module.code[at:], data)
	if *printListing {
		fmt.Printf("%s:\n", module.labels[uint64(at)])
		for offset := 0; offset < len(data); offset += 8 {
			padded := make([]byte, 8)
			copy(padded, data[offset:])
			fmt.Printf("  %08x: .dword 0x%016x\n",
				at+offset, binary.LittleEndian.Uint64(padded))
		}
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

// Initializes the thread object, at MemoryStart+0x50000, and the heap,
// which is the rest of that 64KB block.  This uses only rThread and
// rTemp, so the entry point's arguments in a0-a7 are untouched.  The
// prelude is at the start of the code, so auipc gives MemoryStart plus
// the offset.  (lui would sign-extend 0x80050000.)
func heapPrelude() []uint32 {
	insts := &riscvInstsT{}
	insts.auipc(0x50, rThread)
	insts.addImm(rThread, rTemp, threadSize) // heap starts after the thread object
	insts.store(rTemp, rThread, threadHeapPointer)
	insts.lui(0x10, rTemp)                           // 64KB
	insts.rFormat(0, rThread, rTemp, 0, rTemp, 0x33) // add
	insts.store(rTemp, rThread, threadHeapLimit)
	return insts.instructions
}

// The package's procedures that are compiled, by variable, so that
// calls to them and their code addresses can be found.  Package
// procedures are not bound by 'let' or 'letrec'.
var packageProcs map[*cps.VariableT]*cps.CallNodeT

// The procedure that 'call' calls, or whose code it refers to, if it is
// known: one bound by 'let' or 'letrec', or a package procedure.
func knownProc(call *cps.CallNodeT) *cps.CallNodeT {
	proc := cps.CalledLambda(call)
	if proc != nil {
		return proc
	}
	ref, isRef := call.Inputs[0].(*cps.ReferenceNodeT)
	if !isRef {
		return nil
	}
	return packageProcs[ref.Variable]
}

// Each package procedure is compiled separately, except that an
// unexported one, which can only be referred to from this package, is
// erased if it is not referred to and inlined if it is called once.
// The entry point, the first procedure, is always kept, exported or
// not, as the tests' entry points are not.  Returns the procedures that
// are kept.
func inlinePackageProcs(
	funcVars []*cps.VariableT,
	funcVals []*cps.CallNodeT,
) ([]*cps.VariableT, []*cps.CallNodeT) {
	vars := []*cps.VariableT{}
	vals := []*cps.CallNodeT{}
	inlined := false
	for i, vart := range funcVars {
		val := funcVals[i]
		if 0 < i && !token.IsExported(vart.Name) {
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
