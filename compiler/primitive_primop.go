// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"github.com/s48/transform/cps"
)

// The primops that Go code calls through the primitives package (see
// runtime/primitives/primitives.go).  The front end compiles a call to
// a function in a builtin package to the primop of the same name.

// The import path of the package that declares them.
const primitivesPackage = runtimePackage + "/primitives"

func init() {
	addPrimop(&loadPrimopT{})
	addPrimop(&storePrimopT{})
	addPrimop(&copyWordsPrimopT{})
	addPrimop(&zeroWordsPrimopT{})
	addPrimop(&threadPrimopT{})
	addPrimop(&csrPrimopT{"ReadCSR"})
	addPrimop(&sysReadWritePrimopT{"SysRead", 63})
	addPrimop(&sysReadWritePrimopT{"SysWrite", 64})
	addPrimop(&csrPrimopT{"SwapCSR"})
	addPrimop(&trapPrimopT{})
}

// Load(address) returns the 64-bit word at 'address'.
type loadPrimopT struct{}

func (primop *loadPrimopT) Name() string                 { return "Load" }
func (primop *loadPrimopT) SideEffects() bool            { return false }
func (primop *loadPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *loadPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}
func (primop *loadPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.load(call.Inputs[0], 0, call.Outputs[0])
}

// Store(address, value) puts 'value' in the 64-bit word at 'address'.
type storePrimopT struct{}

func (primop *storePrimopT) Name() string                 { return "Store" }
func (primop *storePrimopT) SideEffects() bool            { return true }
func (primop *storePrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *storePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), nil
}
func (primop *storePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.store(call.Inputs[1], call.Inputs[0], 0)
}

// CopyWords(to, from, count) copies 'count' 64-bit words with the
// copyDoublewords library routine, if 'count' is not zero.
type copyWordsPrimopT struct{}

func (primop *copyWordsPrimopT) Name() string                 { return "CopyWords" }
func (primop *copyWordsPrimopT) SideEffects() bool            { return true }
func (primop *copyWordsPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *copyWordsPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse), argSpec(2, cps.EarlyRegUse)), nil
}
func (primop *copyWordsPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return copyRoutineClobbers()
}
func (primop *copyWordsPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.branch(0, reg(12), r0, 4+routineCallSize*4) // beq: skip the call if the count is zero
	insts.callRoutine("copyDoublewords")
}

// ZeroWords(address, count) zeroes 'count' 64-bit words with the
// zeroDoublewords library routine, which allows a count of zero.
type zeroWordsPrimopT struct{}

func (primop *zeroWordsPrimopT) Name() string                 { return "ZeroWords" }
func (primop *zeroWordsPrimopT) SideEffects() bool            { return true }
func (primop *zeroWordsPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *zeroWordsPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), nil
}
func (primop *zeroWordsPrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return zeroRoutineClobbers()
}
func (primop *zeroWordsPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.callRoutine("zeroDoublewords")
}

// Thread() returns the address of the thread object.
type threadPrimopT struct{}

func (primop *threadPrimopT) Name() string                 { return "Thread" }
func (primop *threadPrimopT) SideEffects() bool            { return false }
func (primop *threadPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *threadPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, uses(intOut)
}
func (primop *threadPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.addImm(rThread, call.Outputs[0], 0)
}

// SysRead(fd, buffer) and SysWrite(fd, buffer) are the read (63) and
// write (64) system calls, with the file descriptor in a0, the
// buffer's data in a1 and its length in a2, and the result in a0.
type sysReadWritePrimopT struct {
	name   string
	number int
}

func (primop *sysReadWritePrimopT) Name() string                 { return primop.name }
func (primop *sysReadWritePrimopT) SideEffects() bool            { return true }
func (primop *sysReadWritePrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *sysReadWritePrimopT) InputKept(call *cps.CallNodeT, i int) bool {
	return false
}
func (primop *sysReadWritePrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	// The register allocator does not allow fixed and non-fixed inputs
	// in one call, so the slice is in a1 too.
	return uses(argSpec(0, cps.EarlyRegUse), argSpec(1, cps.EarlyRegUse)), uses(argSpec(0, cps.LateRegUse))
}
func (primop *sysReadWritePrimopT) ClobberedRegisters(call *cps.CallNodeT) []cps.RegisterT {
	return []cps.RegisterT{reg(10), reg(11), reg(12), rArg7}
}
func (primop *sysReadWritePrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	// The slice is in a1, which gets its data, so it is moved first.
	insts.addImm(reg(11), rTemp, 0)
	insts.loadRecordField(rTemp, sliceData, reg(11))
	insts.loadRecordField(rTemp, sliceLength, reg(12))
	insts.loadImmediate(primop.number, rArg7)
	insts.iFormat(0, r0, 0, r0, 0x73) // ecall
}

// ReadCSR(csr) is csrrs rd, csr, zero, which reads the CSR without
// writing it, and SwapCSR(csr, value) is csrrw rd, csr, rs1, which
// writes 'value' and returns the old value.  The CSR number is part of
// the instruction, so it must be a constant.  A SwapCSR value that is a
// constant zero is the zero register.
type csrPrimopT struct{ name string }

func (primop *csrPrimopT) Name() string                 { return primop.name }
func (primop *csrPrimopT) SideEffects() bool            { return true } // reads can have effects, as seed's do
func (primop *csrPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *csrPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	// The CSR number is not in a register, nor is a zero value.
	if primop.name == "ReadCSR" {
		return uses(nil), uses(intOut)
	}
	if isZeroLiteral(call.Inputs[1]) {
		return uses(nil, nil), uses(intOut)
	}
	return uses(nil, intIn), uses(intOut)
}
func (primop *csrPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	if !cps.IsLiteralNode(call.Inputs[0]) {
		panicf("%s: the CSR number is not a constant", primop.name)
	}
	csr := valueAsInt(call.Inputs[0])
	if csr < 0 || 0xFFF < csr {
		panicf("%s: there is no CSR number %d", primop.name, csr)
	}
	// The instruction's 12 bits are the CSR number, which iFormat takes
	// as a signed immediate.
	if 0x800 <= csr {
		csr -= 0x1000
	}
	if primop.name == "ReadCSR" {
		insts.iFormat(csr, r0, 2, call.Outputs[0], 0x73) // csrrs rd, csr, zero
		return
	}
	value := any(r0)
	if !isZeroLiteral(call.Inputs[1]) {
		value = call.Inputs[1]
	}
	insts.iFormat(csr, value, 1, call.Outputs[0], 0x73) // csrrw rd, csr, rs1
}

// Whether 'node' is the literal zero.
func isZeroLiteral(node cps.NodeT) bool {
	return cps.IsLiteralNode(node) && valueAsInt(node) == 0
}

// Trap() stops the program with an ebreak.
type trapPrimopT struct{}

func (primop *trapPrimopT) Name() string                 { return "Trap" }
func (primop *trapPrimopT) SideEffects() bool            { return true }
func (primop *trapPrimopT) Simplify(call *cps.CallNodeT) { cps.DefaultSimplify(call) }
func (primop *trapPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return nil, nil
}
func (primop *trapPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	insts.trap()
}
