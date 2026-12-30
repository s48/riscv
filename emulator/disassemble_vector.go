// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Disassembler for the vector instructions that vector.go knows how to
// execute.  The arithmetic ones come from the same tables that it uses, so
// that an instruction can't be added to one and not the other.
//
// As with the other instructions, the output matches objdump.  An
// instruction that isn't implemented comes back as a .word directive, so
// this can't be used to read code that the emulator can't run.

package emulator

import (
	"fmt"
	"math/bits"
)

func vdName(inst uint32) string  { return fmt.Sprintf("v%d", vdField(inst)) }
func vs1Name(inst uint32) string { return fmt.Sprintf("v%d", vs1Field(inst)) }
func vs2Name(inst uint32) string { return fmt.Sprintf("v%d", vs2Field(inst)) }

// Adds the mask to the operands if the instruction has one.
func formatMasked(inst uint32, name string, operands ...string) string {
	if isMasked(inst) {
		operands = append(operands, "v0.t")
	}
	return format(name, operands...)
}

func disassembleVector(inst uint32) string {
	if (inst>>12)&7 == formVset {
		return disassembleVectorSet(inst)
	}
	op, form := findVectorOp(inst)
	if op == nil {
		return unknown(inst)
	}
	return op.disassemble(op, form, inst)
}

//----------------------------------------------------------------
// Setting vl and vtype

// The formats are described at executeVectorSet.
func disassembleVectorSet(inst uint32) string {
	if inst>>30 == 3 {
		length := decimal(int64(rs1Field(inst)))
		return format("vsetivli", rdName(inst), length, vtypeName((inst>>20)&0x3FF))
	}
	if inst>>31 == 0 {
		return format("vsetvli", rdName(inst), rs1Name(inst), vtypeName((inst>>20)&0x7FF))
	}
	if inst>>25 == 0x40 {
		return format("vsetvl", rdName(inst), rs1Name(inst), rs2Name(inst))
	}
	return unknown(inst)
}

// The fields of a vtype, which are described at setType, or its number if
// one of them has a value that isn't used.
func vtypeName(vtype uint32) string {
	group := []string{"m1", "m2", "m4", "m8", "", "mf8", "mf4", "mf2"}[vtype&7]
	logWidth := (vtype >> 3) & 7
	if vtype>>8 != 0 || 3 < logWidth || group == "" {
		return decimal(int64(vtype))
	}
	tail := []string{"tu", "ta"}[(vtype>>6)&1]
	mask := []string{"mu", "ma"}[(vtype>>7)&1]
	return fmt.Sprintf("e%d,%s,%s,%s", 8<<logWidth, group, tail, mask)
}

//----------------------------------------------------------------
// Loads and stores

// The format is described at executeVectorMemory.
func disassembleVectorMemory(inst uint32, isStore bool) string {
	widths := map[uint32]int{0: 8, 5: 16, 6: 32, 7: 64} // in bits
	width := widths[(inst>>12)&7]
	if width == 0 {
		return unknown(inst) // floating point
	}
	prefix := "vl"
	if isStore {
		prefix = "vs"
	}
	address := fmt.Sprintf("(%s)", rs1Name(inst))
	mode := (inst >> 26) & 7
	count := int(inst>>29) + 1

	if mode == 0 && rs2Field(inst) == 8 { // whole registers
		if isMasked(inst) || bits.OnesCount(uint(count)) != 1 || (isStore && width != 8) {
			return unknown(inst)
		}
		name := fmt.Sprintf("%s%dr", prefix, count)
		if width != 8 {
			name += fmt.Sprintf("e%d", width)
		}
		return format(name+".v", vdName(inst), address)
	}
	if count != 1 {
		return unknown(inst) // segments
	}
	switch {
	case mode == 0 && rs2Field(inst) == 0:
		return formatMasked(inst, fmt.Sprintf("%se%d.v", prefix, width), vdName(inst), address)
	case mode == 0 && rs2Field(inst) == 11 && width == 8 && !isMasked(inst):
		return format(prefix+"m.v", vdName(inst), address)
	case mode == 2:
		return formatMasked(
			inst,
			fmt.Sprintf("%sse%d.v", prefix, width),
			vdName(inst),
			address,
			rs2Name(inst))
	}
	return unknown(inst)
}

//----------------------------------------------------------------
// Arithmetic
//
// These are the values of the 'disassemble' field in vectorOpT.  The form is
// that of the second input.

func secondInputName(form string, inst uint32) string {
	switch form {
	case "v":
		return vs1Name(inst)
	case "x":
		return rs1Name(inst)
	default:
		return decimal(signExtend(uint64(rs1Field(inst)), 5))
	}
}

func disassembleElements(op *vectorOpT, form string, inst uint32) string {
	// Adding zero is how to widen without doing anything else.
	if op.name == "vwadd" && form == "x" && rs1Field(inst) == zero {
		return formatMasked(inst, "vwcvt.x.x.v", vdName(inst), vs2Name(inst))
	}
	return formatMasked(
		inst,
		op.name+".v"+form,
		vdName(inst),
		vs2Name(inst),
		secondInputName(form, inst))
}

// The first input is wide, which is shown by a "w".
func disassembleWidenSecond(op *vectorOpT, form string, inst uint32) string {
	return formatMasked(
		inst,
		op.name+".w"+form,
		vdName(inst),
		vs2Name(inst),
		secondInputName(form, inst))
}

// The inputs are the other way around, as they are the two that are
// multiplied.
func disassembleMultiplyAdd(op *vectorOpT, form string, inst uint32) string {
	return formatMasked(
		inst,
		op.name+".v"+form,
		vdName(inst),
		secondInputName(form, inst),
		vs2Name(inst))
}

// The "s" is because only the first element of the second input is used.
func disassembleReduction(op *vectorOpT, form string, inst uint32) string {
	return formatMasked(inst, op.name+".vs", vdName(inst), vs2Name(inst), vs1Name(inst))
}

// The mask in a vmerge is an input, and doesn't have the usual ".t".
func disassembleMerge(op *vectorOpT, form string, inst uint32) string {
	second := secondInputName(form, inst)
	if isMasked(inst) {
		return format("vmerge.v"+form+"m", vdName(inst), vs2Name(inst), second, "v0")
	}
	if vs2Field(inst) != 0 {
		return unknown(inst)
	}
	return format("vmv.v."+form, vdName(inst), second)
}

func disassembleMoveRegisters(op *vectorOpT, form string, inst uint32) string {
	count := vs1Field(inst) + 1
	if isMasked(inst) || 8 < count || bits.OnesCount(uint(count)) != 1 {
		return unknown(inst)
	}
	return format(fmt.Sprintf("vmv%dr.v", count), vdName(inst), vs2Name(inst))
}

func disassembleMoveScalar(op *vectorOpT, form string, inst uint32) string {
	if form == "x" && !isMasked(inst) && vs2Field(inst) == 0 {
		return format("vmv.s.x", vdName(inst), rs1Name(inst))
	}
	if form == "v" && !isMasked(inst) && vs1Field(inst) == 0 {
		return format("vmv.x.s", rdName(inst), vs2Name(inst))
	}
	return unknown(inst)
}

func disassembleExtend(op *vectorOpT, form string, inst uint32) string {
	kind := vs1Field(inst)
	if kind < 2 || 7 < kind {
		return unknown(inst)
	}
	name := []string{"vzext", "vsext"}[kind&1]
	fraction := 1 << (4 - kind/2)
	return formatMasked(inst, fmt.Sprintf("%s.vf%d", name, fraction), vdName(inst), vs2Name(inst))
}

func disassembleIndex(op *vectorOpT, form string, inst uint32) string {
	if vs1Field(inst) != 0x11 || vs2Field(inst) != 0 {
		return unknown(inst)
	}
	return formatMasked(inst, "vid.v", vdName(inst))
}

func disassembleCompress(op *vectorOpT, form string, inst uint32) string {
	if isMasked(inst) {
		return unknown(inst)
	}
	return format("vcompress.vm", vdName(inst), vs2Name(inst), vs1Name(inst))
}
