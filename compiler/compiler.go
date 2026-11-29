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

func CompileModule(
	sourceDir string,
	entryPointName string,
	objectFileName string,
) (*emulator.CpuT, []int, int) {
	debug := parseDebugPhases()
	frontEnd := front.MakeFrontEnd([]string{"github.com/s48/riscv/compiler/primitives"}, nil)
	frontEnd.LoadPackage(sourceDir)
	frontEnd.ParseAndTypeCheck()
	entryPackage := frontEnd.Packages[0]

	cps.Lambdas = util.NewSet[*cps.CallNodeT]()
	cps.NextVariableId = 0
	resetTypeCache()

	frontEnd.ProcessDecls()

	var entryVar *cps.VariableT
	for vart, decl := range frontEnd.Funcs {
		def := frontEnd.TypesInfo.Defs[decl.Name]
		// Methods can have the same name as the entry point.
		if decl.Recv == nil && def.Pkg() == entryPackage.TypesPackage && def.Name() == entryPointName {
			entryVar = vart
			break
		}
	}
	if entryVar == nil {
		panicf("entry point '%s' not found", entryPointName)
	}

	roots := []*cps.VariableT{entryVar}
	initVar := frontEnd.MakeInitProc()
	if initVar != nil {
		roots = append(roots, initVar)
	}
	funcVars, funcVals := frontEnd.ConvertFuncs(roots, debug.Contains("convert"))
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
		if debug.Contains("simplify") {
			fmt.Printf("%s simplified ================", funcVars[i].Name)
			cps.PpCps(val)
		}
	}

	funcVars, funcVals = inlinePackageProcs(funcVars, funcVals)
	entryPoint := funcVals[0]
	packageProcs = map[*cps.VariableT]*cps.CallNodeT{}
	for i, vart := range funcVars {
		packageProcs[vart] = funcVals[i]
	}

	// Returns from entryPoint become terminate-with-value syscalls.
	syscall := cps.LookupPrimop("syscall")
	for _, ref := range entryPoint.Outputs[0].Refs {
		call := ref.Parent()
		call.Primop = syscall
		value := cps.DetachInput(call.Inputs[1])
		cps.Push(&call.Inputs, nil)
		cps.AttachInput(call, 2, value)
		// 93 is terminate with value.
		cps.AttachInput(call, 1, cps.MakeLiteral(big.NewInt(93), theUint64Type))
	}

	// Each package procedure is compiled separately.  The entry point
	// comes first.  Its code starts at memoryStart.
	generator := makeCodeGenerator()
	codeBlocks := []*cps.CodeBlockT[instT]{}
	blockOffsets := []int{}                 // block offsets are relative to their procedure
	procOffsets := map[*cps.CallNodeT]int{} // in instructions
	instCount := 0
	// Methods have the method-value entry point just before their code.
	entryBlocks := map[int]bool{} // the first blocks of methods
	for i, val := range funcVals {
		vart := funcVars[i]
		cps.ConvertPackageProc(val, vart, closureTypesT{})
		procs := cps.ConvertClosures(val, closureTypesT{})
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
				entryBlocks[len(codeBlocks)] = true
				instCount += methodEntrySize
			}
			procOffsets[proc] = instCount
			generator.setProc(proc, proc == entryPoint)
			for _, block := range cps.Assemble(proc, generator) {
				cps.Push(&codeBlocks, block)
				cps.Push(&blockOffsets, instCount+block.Offset())
			}
			instCount = blockOffsets[len(blockOffsets)-1]
			last := codeBlocks[len(codeBlocks)-1]
			for _, insts := range last.Instructions {
				instCount += len(insts)
			}
		}
	}

	// The heap prelude, if needed, goes first, so everything else moves up.
	prelude := []uint32{}
	if generator.usesHeap {
		prelude = heapPrelude()
		for i := range blockOffsets {
			blockOffsets[i] += len(prelude)
		}
		for proc := range procOffsets {
			procOffsets[proc] += len(prelude)
		}
		instCount += len(prelude)
	}

	// The library routines that are called go at the end.
	routines := []libraryRoutineT{}
	routineCode := [][]uint32{}
	routineOffsets := map[string]int{} // in instructions
	for _, routine := range libraryRoutines {
		if generator.routines[routine.name] {
			routineOffsets[routine.name] = instCount
			insts := &riscvInstsT{}
			routine.generate(insts)
			cps.Push(&routines, routine)
			cps.Push(&routineCode, insts.instructions)
			instCount += len(insts.instructions)
		}
	}

	// The data section, which is writable, goes after the code, on a
	// page of its own, as it is a separate segment.  It holds the
	// aggregate templates, then the string literals, and then the
	// package variables, each doubleword aligned.  Identical templates
	// and strings are put in only once.  A string literal is its record,
	// whose data pointer points to the bytes that follow it.  The
	// package variables start with their static values, or zero.
	// Addresses in the data are absolute.
	memoryStart := uint64(emulator.MemoryStart)
	codeEnd := instCount * 4
	dataStart := (codeEnd + 0xFFF) &^ 0xFFF
	dataEnd := dataStart
	dataOffsets := map[string]int{} // in bytes
	dataBlocks := [][]byte{}
	for _, data := range generator.data {
		_, found := dataOffsets[string(data)]
		if !found {
			dataOffsets[string(data)] = dataEnd
			cps.Push(&dataBlocks, data)
			dataEnd += (len(data) + 7) &^ 7
		}
	}
	packageVars := frontEnd.PackageVars()
	stringOffsets := map[string]int{} // in bytes, of the records
	stringData := []string{}          // in the order laid out
	stringRecord := func(value string) []byte {
		record := make([]byte, 16)
		if value != "" {
			address := memoryStart + uint64(stringOffsets[value]+16)
			binary.LittleEndian.PutUint64(record, address)
		}
		binary.LittleEndian.PutUint64(record[8:], uint64(len(value)))
		return record
	}
	addString := func(value string) {
		_, found := stringOffsets[value]
		if !found {
			stringOffsets[value] = dataEnd
			cps.Push(&stringData, value)
			dataEnd += 16 + (len(value)+7)&^7
		}
	}
	for _, value := range generator.strings {
		addString(value)
	}
	for _, packageVar := range packageVars {
		if packageVar.Value != nil && packageVar.Value.Constant().Kind() == constant.String {
			addString(constant.StringVal(packageVar.Value.Constant()))
		}
	}
	varOffsets := map[*cps.VariableT]int{} // in bytes
	varData := map[*cps.VariableT][]byte{}
	for _, packageVar := range packageVars {
		vart := packageVar.Var
		nativeType := convertType(vart.Type)
		bytes := make([]byte, nativeType.sizeBytes())
		if nativeType == theStringType && packageVar.Value != nil {
			bytes = stringRecord(constant.StringVal(packageVar.Value.Constant()))
		} else if packageVar.Value != nil && !putInTemplate(bytes, 0, nativeType, packageVar.Value) {
			panicf("can't put the value of package variable %s in the data", vart.Name)
		}
		varOffsets[vart] = dataEnd
		varData[vart] = bytes
		dataEnd += (len(bytes) + 7) &^ 7
	}
	if dataEnd == dataStart {
		dataStart = codeEnd
		dataEnd = codeEnd
	}

	code := make([]byte, dataEnd)
	lineData := make([]emulator.LineRecord, codeEnd/4)
	labels := map[uint64]string{}
	if 0 < len(prelude) {
		labels[0] = "prelude"
	}
	for i, block := range codeBlocks {
		labels[uint64(blockOffsets[i])*4] = block.String()
	}
	for name, offset := range routineOffsets {
		labels[uint64(offset)*4] = name
	}
	for i, data := range dataBlocks {
		labels[uint64(dataOffsets[string(data)])] = fmt.Sprintf("data%d", i)
	}
	for i, value := range stringData {
		labels[uint64(stringOffsets[value])] = fmt.Sprintf("string%d", i)
	}
	for _, packageVar := range packageVars {
		labels[uint64(varOffsets[packageVar.Var])] = packageVar.Var.Name
	}

	if 0 < len(prelude) && *printListing {
		fmt.Printf("prelude:\n")
	}
	for i, bits := range prelude {
		binary.LittleEndian.PutUint32(code[i*4:], bits)
		if *printListing {
			fmt.Printf("  %s\n", emulator.Disassemble(uint64(i*4), bits, labels))
		}
	}

	for k, block := range codeBlocks {
		if entryBlocks[k] {
			i := (blockOffsets[k] - methodEntrySize) * 4
			if *printListing {
				fmt.Printf("%s method entry:\n", block)
			}
			for _, bits := range methodEntry() {
				binary.LittleEndian.PutUint32(code[i:], bits)
				if *printListing {
					fmt.Printf("  %s\n", emulator.Disassemble(uint64(i), bits, labels))
				}
				i += 4
			}
		}
		if *printListing {
			fmt.Printf("%s:\n", block)
		}
		i := blockOffsets[k] * 4
		addiBits := uint32(0)
		for _, insts := range block.Instructions {
			for j, inst := range insts {
				if inst.callTo != nil {
					// Fill in the offset to the called procedure.
					jal := &riscvInstsT{}
					jal.jFormat(procOffsets[inst.callTo]*4-i, rReturn, 0x6f)
					inst.bits = jal.instructions[0]
				}
				if inst.routine != "" {
					jal := &riscvInstsT{}
					jal.jFormat(routineOffsets[inst.routine]*4-i, rReturn, 0x6f)
					inst.bits = jal.instructions[0]
				}
				if inst.data != nil {
					// Fill in the auipc and the addi after it, which load
					// the data's address.
					inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits,
						dataOffsets[string(inst.data)]-i)
				} else if inst.codeOf != nil {
					// Likewise for an address in a procedure's code.
					inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits,
						procOffsets[inst.codeOf]*4+inst.codeOffset-i)
				} else if inst.variable != nil {
					// And for a package variable's address.
					inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits,
						varOffsets[inst.variable]-i)
				} else if inst.isString {
					// And for a string literal's record.
					inst.bits, addiBits = dataAddress(inst.bits, insts[j+1].bits,
						stringOffsets[inst.stringValue]-i)
				} else if addiBits != 0 {
					inst.bits, addiBits = addiBits, 0
				}
				binary.LittleEndian.PutUint32(code[i:], inst.bits)
				if inst.pos != 0 {
					position := frontEnd.FileSet.Position(inst.pos)
					lineData[i/4].Line = position.Line
					lineData[i/4].Filename = position.Filename
				}
				if *printListing {
					fmt.Printf("  %-20s %d\n",
						emulator.Disassemble(uint64(i), inst.bits, labels),
						inst.pos)
				}
				i += 4
			}
		}
	}

	for k, routine := range routines {
		if *printListing {
			fmt.Printf("%s:\n", routine.name)
		}
		i := routineOffsets[routine.name] * 4
		for _, bits := range routineCode[k] {
			binary.LittleEndian.PutUint32(code[i:], bits)
			if *printListing {
				fmt.Printf("  %s\n", emulator.Disassemble(uint64(i), bits, labels))
			}
			i += 4
		}
	}

	listData := func(offset int, data []byte) {
		copy(code[offset:], data)
		if *printListing {
			fmt.Printf("%s:\n", labels[uint64(offset)])
			for at := 0; at < len(data); at += 8 {
				padded := make([]byte, 8)
				copy(padded, data[at:])
				fmt.Printf("  %08x: .dword 0x%016x\n",
					offset+at, binary.LittleEndian.Uint64(padded))
			}
		}
	}
	for _, data := range dataBlocks {
		listData(dataOffsets[string(data)], data)
	}
	for _, value := range stringData {
		listData(stringOffsets[value], append(stringRecord(value), value...))
	}
	for _, packageVar := range packageVars {
		listData(varOffsets[packageVar.Var], varData[packageVar.Var])
	}

	if objectFileName != "" {
		emulator.WriteElfProgramData(code[:codeEnd], memoryStart,
			code[dataStart:], memoryStart+uint64(dataStart),
			memoryStart, lineData, objectFileName)
	}

	cpu := emulator.NewCpu()
	cpu.Pc = memoryStart
	cpu.CopyToMemory(memoryStart, code)

	// The inputs are passed in a1-a7, after the closure in a0.  The
	// entry point's outputs are its continuation, its closure, and its
	// inputs.
	inputs := make([]int, len(entryPoint.Outputs)-2)
	for i := range inputs {
		inputs[i] = 11 + i
	}
	return cpu, inputs, instCount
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
