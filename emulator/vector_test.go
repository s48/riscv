// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Most instruction results are tested by the programs from
// https://github.com/chipsalliance/riscv-vector-tests.  Those don't
// cover cases where the specification leaves a choice or reserves an
// encoding, so we test them here.

package emulator

import (
	"strings"
	"testing"
)

const (
	testData = MemoryStart + 0x1000

	// The encodings of vtype, without the agnostic bits.
	e8m1   = 0x00
	e16m2  = 0x09
	e32m1  = 0x10
	e32m4  = 0x12
	e64m1  = 0x18
	e8mf4  = 0x06
	e64mf2 = 0x1F // not valid

	tailBit = 0x40
	maskBit = 0x80
)

// funct6:6 vm:1 vs2:5 vs1:5 funct3:3 vd:5 op:7
func vectorInst(
	funct6 uint32,
	form uint32,
	vd uint32,
	vs2 uint32,
	vs1 uint32,
) uint32 {
	return funct6<<26 | 1<<25 | vs2<<20 | vs1<<15 | form<<12 | vd<<7 | 0x57
}

// The same instruction, but using the mask in v0.
func masked(inst uint32) uint32 { return inst &^ (1 << 25) }

// vsetvli a0, a1, vtype
func setVector(vtype uint32) uint32 {
	return vtype<<20 | Arg1<<15 | formVset<<12 | Arg0<<7 | 0x57
}

// Runs one instruction.
func runInst(cpu *CpuT, inst uint32) {
	cpu.Pc = MemoryStart
	cpu.writeWord(cpu.Pc, inst)
	cpu.runOneInstruction()
}

// A CPU with vl and vtype set, and with byte i of the vector registers, for
// i from 0 to 1023, set to the low bits of i.
func vectorCpu(vtype uint32, length int) *CpuT {
	cpu := NewCpu()
	cpu.Registers[Arg1] = uint64(length)
	runInst(cpu, setVector(vtype))
	for i := range cpu.vector.registers {
		cpu.vector.registers[i] = byte(i)
	}
	return cpu
}

// Checks that running the instruction panics with a message that includes
// 'message'.
func expectPanic(t *testing.T, name string, cpu *CpuT, inst uint32, message string) {
	t.Helper()
	defer func() {
		t.Helper()
		problem := recover()
		if problem == nil {
			t.Errorf("%s: did not panic", name)
			return
		}
		text, isString := problem.(string)
		if !isString || !strings.Contains(text, message) {
			t.Errorf("%s: panicked with %v, and not %q", name, problem, message)
		}
	}()
	runInst(cpu, inst)
}

func TestVectorLength(t *testing.T) {
	for _, test := range []struct {
		vtype  uint32
		length int
		vl     uint64
	}{
		{e8m1, 100, 32},
		{e8m1, 32, 32},
		{e8m1, 5, 5},
		{e8m1, 0, 0},
		{e32m1, 100, 8},
		{e32m4, 100, 32},
		{e8mf4, 100, 8},
	} {
		cpu := vectorCpu(test.vtype, test.length)
		if cpu.Registers[Arg0] != test.vl || uint64(cpu.vector.vl) != test.vl {
			t.Errorf("vtype %X, length %d: vl is %d and not %d",
				test.vtype, test.length, cpu.Registers[Arg0], test.vl)
		}
	}

	cpu := vectorCpu(e64mf2, 4)
	if cpu.vector.vl != 0 || cpu.vector.vtype != 1<<63 {
		t.Errorf("a type that isn't valid gives vl %d, vtype %X", cpu.vector.vl,
			cpu.vector.vtype)
	}
	expectPanic(t, "vadd without a type", cpu, vectorInst(0x00, formOPIVV, 1, 2, 3),
		"vtype is not valid")

	// vsetvli zero, zero, which keeps vl
	keep := func(vtype uint32) uint32 { return vtype<<20 | formVset<<12 | 0x57 }
	cpu = vectorCpu(e32m1, 5)
	runInst(cpu, keep(e8mf4))
	if cpu.vector.vl != 5 || cpu.vector.width != 1 {
		t.Errorf("keeping vl gives vl %d, width %d", cpu.vector.vl, cpu.vector.width)
	}
	expectPanic(t, "keeping vl", cpu, keep(e8m1), "changes the maximum length")
}

// Bytes 'from' up to 'to' of a register, all of which should be 'want', or
// what vectorCpu set them to if that is -1.
func checkBytes(
	t *testing.T,
	name string,
	cpu *CpuT,
	register int,
	from int,
	to int,
	want int,
) {
	t.Helper()
	for i := from; i < to; i++ {
		index := register*vectorBytes + i
		expect := byte(want)
		if want == -1 {
			expect = byte(index)
		}
		if cpu.vector.registers[index] != expect {
			t.Errorf("%s: byte %d of v%d is %02X and not %02X",
				name, i, register, cpu.vector.registers[index], expect)
			return
		}
	}
}

func TestVectorAgnostic(t *testing.T) {
	move := vectorInst(0x17, formOPIVI, 4, 0, 7) // vmv.v.i v4, 7
	add := vectorInst(0x00, formOPIVI, 4, 8, 0)  // vadd.vi v4, v8, 0

	cpu := vectorCpu(e8m1, 5)
	runInst(cpu, move)
	checkBytes(t, "undisturbed body", cpu, 4, 0, 5, 7)
	checkBytes(t, "undisturbed tail", cpu, 4, 5, 32, -1)

	cpu = vectorCpu(e8m1|tailBit, 5)
	runInst(cpu, move)
	checkBytes(t, "agnostic body", cpu, 4, 0, 5, 7)
	checkBytes(t, "agnostic tail", cpu, 4, 5, 32, 0xFF)
	checkBytes(t, "after the group", cpu, 5, 0, 32, -1)

	// The tail goes on to the end of the last register in the group, and to
	// the end of the register if the group is smaller than that.
	cpu = vectorCpu(e32m4|tailBit, 9)
	runInst(cpu, move)
	checkBytes(t, "end of a group's body", cpu, 5, 4, 32, 0xFF)
	checkBytes(t, "last register of a group", cpu, 7, 0, 32, 0xFF)
	checkBytes(t, "after a group", cpu, 8, 0, 32, -1)
	cpu = vectorCpu(e8mf4|tailBit, 8)
	runInst(cpu, move)
	checkBytes(t, "tail of a fraction", cpu, 4, 8, 32, 0xFF)

	// Nothing is changed if there are no elements to do.
	cpu = vectorCpu(e8m1|tailBit, 0)
	runInst(cpu, move)
	checkBytes(t, "no elements", cpu, 4, 0, 32, -1)

	// Only element 1 is done.
	for _, maskAgnostic := range []bool{false, true} {
		vtype := uint32(e8m1)
		want := -1
		if maskAgnostic {
			vtype |= maskBit
			want = 0xFF
		}
		cpu = vectorCpu(vtype, 5)
		cpu.vector.registers[0] = 2
		runInst(cpu, masked(add))
		checkBytes(t, "masked off", cpu, 4, 0, 1, want)
		checkBytes(t, "masked on", cpu, 4, 1, 2, 8*vectorBytes+1&0xFF)
		checkBytes(t, "masked off", cpu, 4, 2, 5, want)
		checkBytes(t, "after the mask", cpu, 4, 5, 32, -1)
	}

	// The tail of a mask is agnostic whatever vtype says.
	cpu = vectorCpu(e8m1, 5)
	runInst(cpu, vectorInst(0x19, formOPIVV, 4, 8, 8)) // vmsne.vv v4, v8, v8
	checkBytes(t, "mask", cpu, 4, 0, 1, 0xE0)
	checkBytes(t, "mask tail", cpu, 4, 1, 32, 0xFF)
}

func TestVectorOverlaps(t *testing.T) {
	const (
		extend  = 0x12 // vsext.vf2 with vs1 = 7
		half    = 7
		add     = 0x00
		compare = 0x19
		wideAdd = 0x31
		narrow  = 0x2C // vnsrl
		slideUp = 0x0E
		down    = 0x0F // vslidedown
		gather  = 0x0C
		wideMac = 0x3D // vwmacc
		unary   = 0x14 // vmsbf with vs1 = 1, and viota with 16
		logic   = 0x19 // vmand
	)
	for _, test := range []struct {
		name    string
		vtype   uint32
		inst    uint32
		message string // empty if the instruction is allowed
	}{
		{"same group", e32m4, vectorInst(add, formOPIVV, 4, 4, 4), ""},
		{"unaligned output", e32m4, vectorInst(add, formOPIVV, 2, 4, 8),
			"starts at v2"},
		{"unaligned input", e32m4, vectorInst(add, formOPIVV, 4, 9, 8),
			"starts at v9"},
		{"wide output too large", 0x13, vectorInst(wideAdd, formOPMVV, 0, 8, 16),
			"operand"},
		{"wide output too wide", e64m1, vectorInst(wideAdd, formOPMVV, 0, 8, 16),
			"operand"},
		{"input at the end of a wide output", e16m2,
			vectorInst(extend, formOPMVV, 4, 5, half), ""},
		{"input at the start of a wide output", e16m2,
			vectorInst(extend, formOPMVV, 4, 4, half), "overlaps an input"},
		{"fraction in a wide output", 0x0F,
			vectorInst(extend, formOPMVV, 4, 4, half), "overlaps an input"},
		{"fraction at the end of an output", 0x08,
			vectorInst(extend, formOPMVV, 4, 4, half), "overlaps an input"},
		{"mask at the start of an input", e32m4,
			vectorInst(compare, formOPIVV, 4, 4, 8), ""},
		{"mask inside an input", e32m4, vectorInst(compare, formOPIVV, 5, 4, 8),
			"overlaps an input"},
		{"output is the mask", e8m1, masked(vectorInst(add, formOPIVV, 0, 4, 8)),
			"overlaps the mask"},
		{"mask output is the mask", e8m1,
			masked(vectorInst(compare, formOPIVV, 0, 4, 8)), ""},
		{"input is the mask", e8m1, masked(vectorInst(add, formOPIVV, 4, 0, 8)),
			"two element widths"},
		{"output at the start of a wide input", e16m2,
			vectorInst(narrow, formOPIVX, 4, 4, 1), ""},
		{"output at the end of a wide input", e16m2,
			vectorInst(narrow, formOPIVX, 6, 4, 1), "overlaps an input"},
		{"wide input is the second input", e8m1,
			vectorInst(narrow, formOPIVV, 8, 4, 4), "two element widths"},
		{"slide up to the same group", e8m1, vectorInst(slideUp, formOPIVI, 4, 4, 1),
			"overlaps an input"},
		{"slide down to the same group", e8m1,
			vectorInst(down, formOPIVI, 4, 4, 1), ""},
		{"gather to the source", e8m1, vectorInst(gather, formOPIVV, 4, 4, 5),
			"overlaps an input"},
		{"gather to the indexes", e8m1, vectorInst(gather, formOPIVV, 5, 4, 5),
			"overlaps an input"},
		{"wide multiply-add at the end of the output", e16m2,
			vectorInst(wideMac, formOPMVV, 4, 6, 8), "two element widths"},
		{"wide multiply-add", e16m2, vectorInst(wideMac, formOPMVV, 4, 8, 8), ""},
		{"vmsbf to its input", e8m1, vectorInst(unary, formOPMVV, 4, 4, 1),
			"overlaps an input"},
		{"vmsbf to its mask", e8m1, masked(vectorInst(unary, formOPMVV, 0, 4, 1)),
			"overlaps the mask"},
		{"viota to its input", e8m1, vectorInst(unary, formOPMVV, 4, 4, 16),
			"overlaps an input"},
		{"mask logic to its inputs", e8m1,
			vectorInst(logic, formOPMVV, 4, 4, 4), ""},
		{"mask logic with a mask", e8m1,
			masked(vectorInst(logic, formOPMVV, 4, 5, 6)), "with a mask"},
		{"not implemented", e8m1, vectorInst(0x3F, formOPIVV, 1, 2, 3),
			"not implemented"},
		{"floating point", e8m1, vectorInst(add, 1, 1, 2, 3), "not implemented"},
	} {

		cpu := vectorCpu(test.vtype, 4)
		if test.message == "" {
			runInst(cpu, test.inst)
		} else {
			expectPanic(t, test.name, cpu, test.inst, test.message)
		}
	}
}

// With no elements to do, instructions leave vector registers alone but still
// set integer registers.
func TestVectorEmpty(t *testing.T) {
	const (
		scalar  = 0x10 // vcpop with vs1 = 16, and vfirst with 17
		slideUp = 0x0E
	)
	cpu := vectorCpu(e8m1|tailBit|maskBit, 0)
	runInst(cpu, vectorInst(scalar, formOPMVV, Arg0, 4, 16))
	if cpu.Registers[Arg0] != 0 {
		t.Errorf("vcpop of nothing is %d", cpu.Registers[Arg0])
	}
	runInst(cpu, vectorInst(scalar, formOPMVV, Arg0, 4, 17))
	if int64(cpu.Registers[Arg0]) != -1 {
		t.Errorf("vfirst of nothing is %d", int64(cpu.Registers[Arg0]))
	}
	runInst(cpu, vectorInst(slideUp, formOPIVI, 4, 8, 1))
	checkBytes(t, "empty vslideup", cpu, 4, 0, 32, -1)
}

// The elements before the offset are not agnostic, whatever vtype says.
func TestVectorSlideUp(t *testing.T) {
	const slideUp = 0x0E
	cpu := vectorCpu(e8m1|tailBit|maskBit, 16)
	for i := range 32 {
		cpu.vector.setMaskBit(0, i, false)
	}
	runInst(cpu, masked(vectorInst(slideUp, formOPIVI, 4, 8, 3)))
	checkBytes(t, "before the offset", cpu, 4, 0, 3, -1)
	checkBytes(t, "after the offset", cpu, 4, 3, 32, 0xFF)

	// An offset that is negative as a signed number.
	cpu = vectorCpu(e8m1, 16)
	cpu.Registers[Arg0] = ^uint64(0)
	runInst(cpu, vectorInst(slideUp, formOPIVX, 4, 8, Arg0))
	checkBytes(t, "a large offset", cpu, 4, 0, 32, -1)
	runInst(cpu, vectorInst(0x0F, formOPIVX, 4, 8, Arg0))
	checkBytes(t, "a large vslidedown", cpu, 4, 0, 16, 0)
}

func TestVectorMemory(t *testing.T) {
	// vm:1 rs1:a0 width:3 vd:v4
	load := func(mode uint32, rs2 uint32, width uint32) uint32 {
		return mode<<26 | 1<<25 | rs2<<20 | Arg0<<15 | width<<12 | 4<<7 | 0x07
	}
	const word = 6
	cpu := vectorCpu(e32m1|tailBit, 3)
	cpu.Registers[Arg0] = testData
	cpu.Registers[Arg2] = 12
	for i := range uint64(10) {
		cpu.writeWord(testData+4*i, uint32(i+1)*0x01010101)
	}
	runInst(cpu, load(2, Arg2, word)) // a stride of 12
	for i := range 3 {
		checkBytes(t, "strided load", cpu, 4, 4*i, 4*i+4, 3*i+1)
	}
	checkBytes(t, "strided load's tail", cpu, 4, 12, 32, 0xFF)

	// One for vsetvli, and three for the load's three elements.
	if cpu.VectorRetired != 2 || cpu.VectorWork != 4 {
		t.Errorf("%d vector instructions did %d work", cpu.VectorRetired,
			cpu.VectorWork)
	}

	cpu.Registers[Arg0] = testData + 2
	expectPanic(t, "unaligned load", cpu, load(0, 0, word), "not a multiple")
	expectPanic(t, "indexed load", cpu, load(1, 8, word), "not implemented")
}

// Whether the CPU can do the instruction without panicking.
func canRun(cpu *CpuT, inst uint32) (ran bool) {
	defer func() { ran = recover() == nil }()
	runInst(cpu, inst)
	return
}

// Every vector instruction that the emulator can do should have a name.
// cmd/disasmcheck can't tell when one is missing, as it takes an instruction
// that is never disassembled to be one that isn't implemented.
func TestVectorDisassembled(t *testing.T) {
	cpu := NewCpu()
	count := 0
	check := func(inst uint32) {
		// The narrower type is for the instructions that widen, and the wider
		// one is for those that extend from an eighth of the width.
		for _, vtype := range []uint32{e32m1, e64m1} {
			cpu.Registers[Arg1] = 2
			runInst(cpu, setVector(vtype))
			cpu.Registers[Arg0] = testData
			if !canRun(cpu, inst) {
				continue
			}
			count += 1
			text := Disassemble(0, inst, nil)
			if strings.HasPrefix(text, ".word") {
				t.Errorf("%08X can be run but is disassembled as %s", inst, text)
			}
			return
		}
	}

	// The top seven bits are the operation and whether there is a mask.  The
	// fields for the inputs are sometimes part of the operation.
	for top := range uint32(1 << 7) {
		for _, form := range []uint32{formOPIVV, formOPMVV, formOPIVI, formOPIVX,
			formOPMVX} {

			for vs1 := range uint32(32) {
				for _, vs2 := range []uint32{0, 16} {
					check(top<<25 | vs2<<20 | vs1<<15 | form<<12 | 8<<7 | 0x57)
				}
			}
		}
	}
	// The top twelve bits are the kind of load or store.
	for top := range uint32(1 << 12) {
		for width := range uint32(8) {
			check(top<<20 | Arg0<<15 | width<<12 | 8<<7 | 0x07)
			check(top<<20 | Arg0<<15 | width<<12 | 8<<7 | 0x27)
		}
	}
	if count == 0 {
		t.Errorf("no vector instructions could be run")
	}
	t.Logf("%d instructions were run", count)
}
