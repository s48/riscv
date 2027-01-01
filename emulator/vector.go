// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The vector (V) extension, for integers only.
//
// Instructions work on the first 'vl' elements of registers.  How wide an
// element is, and how many registers are used together as a group, are in
// the 'vtype' register, which the vset instructions set along with 'vl'.
// A group can also be a half, a quarter or an eighth of a register.  Some
// instructions have operands that are wider or narrower than vtype says,
// and their groups are larger or smaller in proportion, so that they have
// the same number of elements.
//
// The specification leaves some things up to the implementation.  Here
// they are done in the way that is the most likely to show that a program
// depends on something that it shouldn't:
//   - Uses of registers that the specification reserves, such as a group of
//     four that starts with v2, panic.  So do elements in memory that are
//     not at a multiple of their size.
//   - If vtype says that the program doesn't care about the elements after
//     the first vl (they are 'tail agnostic'), or about those that a mask
//     leaves out ('mask agnostic'), then they are set to all ones.  Hardware
//     may leave them as they were, which KeepAgnostic in CpuT does.
//
// Instructions that aren't implemented panic.  There is no way to stop
// in the middle of an instruction, so vstart is always zero.

package emulator

import (
	"encoding/binary"
	"fmt"
	"iter"
	"math/bits"
	"strings"
)

// The size of a vector register, 256 bits, which is what the SpacemiT K1
// has.
const vectorBytes = 32

type vectorStateT struct {
	// All 32 registers, one after the other.  The elements of a group are
	// then one after the other as well, whichever registers they are in.
	registers [32 * vectorBytes]byte
	// The number of elements to do.
	vl int
	// False if vtype isn't valid, as at the start and after a vset
	// instruction with a type that isn't supported.  Only the instructions
	// that don't use vtype can be done.
	valid bool
	// The fields of vtype.
	vtype uint64
	width int // the size of an element, in bytes
	// The size of a group, in eighths of a register, as groups can be as
	// small as that.
	groupInEighths int
	tailAgnostic   bool
	maskAgnostic   bool
	// For the fixed-point instructions: how to round, and whether a result
	// was too large.
	roundingMode uint64
	saturated    uint64
	// The number of registers in the largest group that the current
	// instruction uses.  A group that is smaller than a register counts as
	// one register.
	largestGroup int
}

// Adds a vector instruction to the counts (see CpuT).
func (cpu *CpuT) countVector(work int) {
	cpu.VectorRetired += 1
	cpu.VectorWork += uint64(work)
}

func (cpu *CpuT) vectorPanic(format string, args ...any) {
	panic(fmt.Sprintf("Vector instruction %08X at %X: %s",
		cpu.readWord(cpu.Pc), cpu.Pc, fmt.Sprintf(format, args...)))
}

//----------------------------------------------------------------
// Instruction fields

func vdField(inst uint32) int  { return int(inst>>7) & 0x1F }
func vs1Field(inst uint32) int { return int(inst>>15) & 0x1F }
func vs2Field(inst uint32) int { return int(inst>>20) & 0x1F }

// Whether the instruction does only the elements whose bits are set in v0.
func isMasked(inst uint32) bool { return (inst>>25)&1 == 0 }

//----------------------------------------------------------------
// Setting vl and vtype

// funct3:111 op:1010111, with the type and the length in one of
//
//	0 type:11 rs1:5         vsetvli
//	11 type:10 length:5     vsetivli
//	1000000 rs2:5 rs1:5     vsetvl
func (cpu *CpuT) executeVectorSet(inst uint32) {
	vector := &cpu.vector
	rd := (inst >> 7) & 0x1F
	rs1 := (inst >> 15) & 0x1F
	length := cpu.Registers[rs1]
	keepLength := false
	var vtype uint64
	if inst>>30 == 3 {
		vtype = uint64(inst>>20) & 0x3FF
		length = uint64(rs1)
	} else {
		if inst>>31 == 0 {
			vtype = uint64(inst>>20) & 0x7FF
		} else if inst>>25 == 0x40 {
			vtype = cpu.Registers[(inst>>20)&0x1F]
		} else {
			cpu.vectorPanic("unknown vset")
		}
		if rs1 == 0 {
			length = ^uint64(0)
			keepLength = rd == 0
		}
	}
	wasValid := vector.valid
	oldMax := vector.maxLength()
	vector.setType(vtype)
	if !vector.valid {
		vector.vl = 0
	} else if !keepLength {
		vector.vl = int(min(length, uint64(vector.maxLength())))
	} else if !wasValid || oldMax != vector.maxLength() {
		cpu.vectorPanic("keeps vl but changes the maximum length")
	}
	cpu.setRd(inst, uint64(vector.vl))
	cpu.countVector(1)
}

// The fields of vtype are
//
//	maskAgnostic:1 tailAgnostic:1 width:3 group:3
//
// The width is the log of the size in bytes, and the group is the log, as a
// signed number, of the number of registers.
func (vector *vectorStateT) setType(vtype uint64) {
	logWidth := int(vtype>>3) & 7
	logGroup := int(signExtend(vtype, 3))
	groupInEighths := 0
	if -3 <= logGroup {
		groupInEighths = 1 << (logGroup + 3)
	}
	width := 1 << logWidth
	// The widest elements are eight bytes.  If a group is a fraction of a
	// register then its elements can be at most the same fraction of eight
	// bytes: four bytes in half a register, two in a quarter, and one in an
	// eighth.  That is the group's size in eighths of a register.
	if vtype>>8 != 0 || 8 < width || groupInEighths < width {
		*vector = vectorStateT{
			registers:    vector.registers,
			vtype:        1 << 63,
			roundingMode: vector.roundingMode,
			saturated:    vector.saturated,
		}
		return
	}
	vector.valid = true
	vector.vtype = vtype
	vector.width = width
	vector.groupInEighths = groupInEighths
	vector.tailAgnostic = (vtype>>6)&1 == 1
	vector.maskAgnostic = (vtype>>7)&1 == 1
}

// The number of elements in a group, or zero if vtype isn't valid.
func (vector *vectorStateT) maxLength() int {
	if !vector.valid {
		return 0
	}
	return vector.groupInEighths * vectorBytes / 8 / vector.width
}

const (
	vstartCsr = 0x008
	vxsatCsr  = 0x009
	vxrmCsr   = 0x00A
	vcsrCsr   = 0x00F // vxrm and vxsat together
	vlCsr     = 0xC20
	vtypeCsr  = 0xC21
	vlenbCsr  = 0xC22
)

func init() {
	addCsr(vstartCsr, "vstart", 0)
	addCsr(vxsatCsr, "vxsat", 0)
	addCsr(vxrmCsr, "vxrm", 0)
	addCsr(vcsrCsr, "vcsr", 0)
	addCsr(vlCsr, "vl", 0)
	addCsr(vtypeCsr, "vtype", 0)
	addCsr(vlenbCsr, "vlenb", 0)
}

func isVectorCsr(number uint64) bool {
	switch number {
	case vstartCsr, vxsatCsr, vxrmCsr, vcsrCsr, vlCsr, vtypeCsr, vlenbCsr:
		return true
	}
	return false
}

func (cpu *CpuT) readVectorCsr(number uint64) uint64 {
	vector := &cpu.vector
	switch number {
	case vxsatCsr:
		return vector.saturated
	case vxrmCsr:
		return vector.roundingMode
	case vcsrCsr:
		return vector.roundingMode<<1 | vector.saturated
	case vlCsr:
		return uint64(vector.vl)
	case vtypeCsr:
		return vector.vtype
	case vlenbCsr:
		return vectorBytes
	}
	return 0 // vstart
}

func (cpu *CpuT) writeVectorCsr(number uint64, value uint64) {
	vector := &cpu.vector
	switch number {
	case vxsatCsr:
		vector.saturated = value & 1
	case vxrmCsr:
		vector.roundingMode = value & 3
	case vcsrCsr:
		vector.saturated = value & 1
		vector.roundingMode = (value >> 1) & 3
	default:
		// vstart can only be zero, and the others are read-only.
		cpu.vectorPanic("writes %d to %s", value, csrs[number].name)
	}
}

//----------------------------------------------------------------
// Groups of registers

// An operand that is in vector registers.
type vectorGroupT struct {
	// The number of the group's first register.  A group always starts at
	// the beginning of a register, and a group of 2, 4 or 8 registers starts
	// with one whose number is a multiple of that.
	register int
	// The size of an element, in bytes: 1, 2, 4 or 8, or zero for a mask,
	// whose elements are single bits.
	width int
	// The size of the group, in eighths of a register: 1, 2 or 4 for a
	// fraction of a register, and 8, 16, 32 or 64 for 1, 2, 4 or 8 registers.
	sizeInEighths int
}

// The number of registers that the group is in.
func (group *vectorGroupT) registerCount() int {
	return max(1, group.sizeInEighths/8)
}

// The register after the last one in the group.
func (group *vectorGroupT) end() int {
	return group.register + group.registerCount()
}

func (group *vectorGroupT) overlaps(other *vectorGroupT) bool {
	return group.register < other.end() && other.register < group.end()
}

// The group that starts at 'register' and has as many elements as vtype
// says, but with elements of 'width' bytes.
func (cpu *CpuT) vectorGroup(register int, width int) *vectorGroupT {
	vector := &cpu.vector
	if !vector.valid {
		cpu.vectorPanic("vtype is not valid")
	}
	switch width {
	case 1, 2, 4, 8:
	default:
		cpu.vectorPanic("an operand has %d-byte elements", width)
	}
	sizeInEighths := vector.groupInEighths * width / vector.width
	if sizeInEighths < 1 || 64 < sizeInEighths {
		cpu.vectorPanic("an operand is %d/8 of a register", sizeInEighths)
	}
	return cpu.checkGroup(&vectorGroupT{register, width, sizeInEighths})
}

// Like vectorGroup, but only the first element is used, so the group is a
// single register.
func (cpu *CpuT) vectorScalar(register int, width int) *vectorGroupT {
	if !cpu.vector.valid {
		cpu.vectorPanic("vtype is not valid")
	}
	if 8 < width {
		cpu.vectorPanic("an operand has %d-byte elements", width)
	}
	return cpu.checkGroup(&vectorGroupT{register, width, 8})
}

// A register that is used as a mask, with one bit for each element.
func (cpu *CpuT) vectorMask(register int) *vectorGroupT {
	if !cpu.vector.valid {
		cpu.vectorPanic("vtype is not valid")
	}
	return cpu.checkGroup(&vectorGroupT{register, 0, 8})
}

func (cpu *CpuT) checkGroup(group *vectorGroupT) *vectorGroupT {
	count := group.registerCount()
	if group.register%count != 0 {
		cpu.vectorPanic("a group of %d registers starts at v%d", count,
			group.register)
	}
	cpu.vector.largestGroup = max(cpu.vector.largestGroup, count)
	return group
}

// Panics if the instruction may not have 'dest' as its output and 'sources'
// as its inputs.  Overlapping groups are allowed only if the elements can be
// done in order, with none of the inputs overwritten before it is used.
func (cpu *CpuT) checkOverlaps(
	inst uint32,
	dest *vectorGroupT,
	sources ...*vectorGroupT,
) {
	cpu.checkMaskOverlap(inst, dest)
	for _, source := range sources {
		if !dest.overlaps(source) || dest.width == source.width {
			// Groups with the same width are the same size, and so are the
			// same group if they overlap.
			continue
		}
		if dest.width < source.width {
			// The output has to be at the start of the input.
			if dest.register == source.register {
				continue
			}
		} else if 8 <= source.sizeInEighths && dest.end() == source.end() {
			// The input has to be at the end of the output.
			continue
		}
		cpu.vectorPanic("the output, v%d, overlaps an input, v%d", dest.register,
			source.register)
	}
	cpu.checkSources(inst, sources...)
}

// The same, but for instructions where the output may not overlap any of the
// inputs, as the elements come from other places in the inputs.
func (cpu *CpuT) checkDisjoint(
	inst uint32,
	dest *vectorGroupT,
	sources ...*vectorGroupT,
) {
	if isMasked(inst) && dest.register == 0 {
		cpu.vectorPanic("the output overlaps the mask")
	}
	for _, source := range sources {
		if dest.overlaps(source) {
			cpu.vectorPanic("the output, v%d, overlaps an input, v%d", dest.register,
				source.register)
		}
	}
	cpu.checkSources(inst, sources...)
}

// Panics if the output overlaps the mask that the instruction uses, which is
// allowed only if the output is a mask.
func (cpu *CpuT) checkMaskOverlap(inst uint32, dest *vectorGroupT) {
	if isMasked(inst) && dest.register == 0 && dest.width != 0 {
		cpu.vectorPanic("the output overlaps the mask")
	}
}

// Panics if a register is used as inputs of different widths, including as
// the mask.
func (cpu *CpuT) checkSources(inst uint32, sources ...*vectorGroupT) {
	if isMasked(inst) {
		sources = append(sources, &vectorGroupT{0, 0, 8})
	}
	for i, source := range sources {
		for _, other := range sources[:i] {
			if source.width != other.width && source.overlaps(other) {
				cpu.vectorPanic("v%d is read with two element widths",
					source.register)
			}
		}
	}
}

// The bytes of the group's elements from 'from' up to 'to'.
func (vector *vectorStateT) elementBytes(
	group *vectorGroupT,
	from int,
	to int,
) []byte {
	start := group.register * vectorBytes
	return vector.registers[start+from*group.width : start+to*group.width]
}

// The value of an element, extended to 64 bits.
func (vector *vectorStateT) element(group *vectorGroupT, i int, signed bool) int64 {
	data := vector.elementBytes(group, i, i+1)
	var value uint64
	switch group.width {
	case 1:
		value = uint64(data[0])
	case 2:
		value = uint64(binary.LittleEndian.Uint16(data))
	case 4:
		value = uint64(binary.LittleEndian.Uint32(data))
	case 8:
		value = binary.LittleEndian.Uint64(data)
	}
	return extendElement(value, group.width, signed)
}

// Extends the low 'width' bytes of 'value' to 64 bits.
func extendElement(value uint64, width int, signed bool) int64 {
	unused := 64 - width*8
	if signed {
		return int64(value<<unused) >> unused
	}
	return int64(value << unused >> unused)
}

// Sets an element to the low bits of 'value'.
func (vector *vectorStateT) setElement(group *vectorGroupT, i int, value int64) {
	data := vector.elementBytes(group, i, i+1)
	switch group.width {
	case 1:
		data[0] = uint8(value)
	case 2:
		binary.LittleEndian.PutUint16(data, uint16(value))
	case 4:
		binary.LittleEndian.PutUint32(data, uint32(value))
	case 8:
		binary.LittleEndian.PutUint64(data, uint64(value))
	}
}

func (vector *vectorStateT) maskBit(register int, i int) bool {
	return (vector.registers[register*vectorBytes+i/8]>>(i%8))&1 == 1
}

func (vector *vectorStateT) setMaskBit(register int, i int, value bool) {
	data := &vector.registers[register*vectorBytes+i/8]
	if value {
		*data |= 1 << (i % 8)
	} else {
		*data &^= 1 << (i % 8)
	}
}

// Whether the instruction does element 'i' of its output.  If it doesn't,
// because the mask leaves the element out, then the element is set to all ones
// if vtype says that the program doesn't care about it, and is otherwise left
// as it was.
func (cpu *CpuT) isActive(inst uint32, dest *vectorGroupT, i int) bool {
	vector := &cpu.vector
	active := !isMasked(inst) || vector.maskBit(0, i)
	if !active && vector.maskAgnostic && !cpu.KeepAgnostic {
		if dest.width == 0 {
			vector.setMaskBit(dest.register, i, true)
		} else {
			vector.setElement(dest, i, -1)
		}
	}
	return active
}

// The instruction has not set the elements of dest from 'from' on.  This
// sets them to all ones if they are agnostic, which those in a mask always
// are.
func (cpu *CpuT) finishTail(dest *vectorGroupT, from int) {
	vector := &cpu.vector
	if cpu.KeepAgnostic {
		return
	}
	if dest.width == 0 {
		for i := from; i < vectorBytes*8; i++ {
			vector.setMaskBit(dest.register, i, true)
		}
	} else if vector.tailAgnostic {
		tail := vector.elementBytes(dest, from,
			dest.registerCount()*vectorBytes/dest.width)
		for i := range tail {
			tail[i] = 0xFF
		}
	}
}

//----------------------------------------------------------------
// Loads and stores

// count-1:3 0 mode:2 vm:1 rs2:5 rs1:5 width:3 vd:5 op:7
//
// The mode is 0 for elements that are next to each other, in which case the
// rs2 field has the kind of load or store, and 2 for those whose addresses
// are rs2 apart.
func (cpu *CpuT) executeVectorMemory(inst uint32, isStore bool) {
	vector := &cpu.vector
	vector.largestGroup = 1
	widths := map[uint32]int{0: 1, 5: 2, 6: 4, 7: 8}
	width := widths[(inst>>12)&7]
	if width == 0 {
		cpu.vectorPanic("floating-point loads and stores are not implemented")
	}
	address := cpu.Registers[(inst>>15)&0x1F]
	rs2 := (inst >> 20) & 0x1F
	mode := (inst >> 26) & 7
	count := int(inst>>29) + 1

	if mode == 0 && rs2 == 8 { // whole registers
		if isMasked(inst) || bits.OnesCount(uint(count)) != 1 ||
			(isStore && width != 1) {

			cpu.vectorPanic("not a load or store of whole registers")
		}
		group := cpu.checkGroup(&vectorGroupT{vdField(inst), width, count * 8})
		cpu.moveElements(group, address, count*vectorBytes/width, isStore)
		cpu.countVector(count)
		return
	}
	if count != 1 {
		cpu.vectorPanic("segment loads and stores are not implemented")
	}

	if mode == 0 && rs2 == 11 { // a mask, as bytes
		if isMasked(inst) || width != 1 {
			cpu.vectorPanic("not a load or store of a mask")
		}
		mask := cpu.vectorMask(vdField(inst))
		if vector.vl != 0 {
			bytes := &vectorGroupT{mask.register, 1, 8}
			length := (vector.vl + 7) / 8
			cpu.moveElements(bytes, address, length, isStore)
			if !isStore {
				cpu.finishTail(mask, length*8)
			}
		}
		cpu.countVector(1)
		return
	}

	group := cpu.vectorGroup(vdField(inst), width)
	if isStore {
		cpu.checkSources(inst, group)
	} else {
		cpu.checkMaskOverlap(inst, group)
	}
	work := vector.largestGroup
	stride := uint64(width)
	if mode == 2 {
		stride = cpu.Registers[rs2]
		// These are done one at a time by the SpacemiT K1.
		work = max(1, vector.vl)
	} else if mode != 0 || rs2 != 0 {
		cpu.vectorPanic("this kind of load or store is not implemented")
	}
	cpu.countVector(work)
	if vector.vl == 0 {
		return
	}
	if mode == 0 && !isMasked(inst) {
		cpu.moveElements(group, address, vector.vl, isStore)
	} else {
		for i := range vector.vl {
			if isStore {
				if isMasked(inst) && !vector.maskBit(0, i) {
					continue
				}
			} else if !cpu.isActive(inst, group, i) {
				continue
			}
			cpu.moveElement(group, i, address+uint64(i)*stride, isStore)
		}
	}
	if !isStore {
		cpu.finishTail(group, vector.vl)
	}
}

// Loads or stores the group's first 'count' elements, which are next to
// each other in memory.
func (cpu *CpuT) moveElements(
	group *vectorGroupT,
	address uint64,
	count int,
	isStore bool,
) {
	cpu.moveBytes(cpu.vector.elementBytes(group, 0, count), group.width, address,
		isStore)
}

func (cpu *CpuT) moveElement(
	group *vectorGroupT,
	i int,
	address uint64,
	isStore bool,
) {
	cpu.moveBytes(cpu.vector.elementBytes(group, i, i+1), group.width, address,
		isStore)
}

func (cpu *CpuT) moveBytes(data []byte, width int, address uint64, isStore bool) {
	if address%uint64(width) != 0 {
		cpu.vectorPanic("the address %X is not a multiple of %d", address, width)
	}
	if isStore {
		cpu.CopyToMemory(address, data)
	} else {
		cpu.copyFromMemory(address, data)
	}
}

//----------------------------------------------------------------
// Arithmetic

// funct6:6 vm:1 vs2:5 rs1:5 funct3:3 vd:5 op:1010111
//
// The first input is always the group vs2.  The second one is
//
//	OPIVV, OPMVV	the group rs1
//	OPIVX, OPMVX	the integer register rs1
//	OPIVI		the number in the rs1 field, which is signed for some
//			operations and unsigned for others
//
// The same funct6 is a different operation for OPI and OPM.
const (
	formOPIVV = 0
	formOPMVV = 2
	formOPIVI = 3
	formOPIVX = 4
	formOPMVX = 6
	formVset  = 7
)

// Which of an operation's inputs have signed elements.  This is 'signed' for
// the operations where it doesn't make a difference.
type signsT int

const (
	signed signsT = iota
	unsigned
	signedFirst  // and the second is unsigned
	signedSecond // and the first is unsigned
)

func (signs signsT) first() bool  { return signs == signed || signs == signedFirst }
func (signs signsT) second() bool { return signs == signed || signs == signedSecond }

type vectorOpT struct {
	name string
	// Those of the forms that the operation has: "v" for a vector as the
	// second input, "x" for an integer register, "i" for a signed number, and
	// "u" for an unsigned one.
	forms string
	signs signsT
	// Computes an element of the output from those of the inputs, x and y,
	// and the element's old value, each extended to 64 bits.  The result's
	// low bits, as many as there are in an element of the output, are stored
	// and the rest are ignored.  If the output is a mask then that is one
	// bit, which for a comparison is one if it is true.  The vector state is
	// for the width in vtype and for fixed point.
	compute computeT
	// Does the instruction.
	execute func(cpu *CpuT, op *vectorOpT, inst uint32)
	// Returns the assembly source, given which of the forms the instruction
	// has.
	disassemble func(op *vectorOpT, form string, inst uint32) string
}

// The operations, by their funct6.
var opiOps = map[uint32]*vectorOpT{
	0x00: {"vadd", "vxi", signed, addElements, executeElements, disassembleElements},
	0x02: {"vsub", "vx", signed, subtractElements, executeElements,
		disassembleElements},
	0x03: {"vrsub", "xi", signed, reverseSubtractElements, executeElements,
		disassembleElements},
	0x04: {"vminu", "vx", unsigned, minUnsignedElements, executeElements,
		disassembleElements},
	0x05: {"vmin", "vx", signed, minElements, executeElements, disassembleElements},
	0x06: {"vmaxu", "vx", unsigned, maxUnsignedElements, executeElements,
		disassembleElements},
	0x07: {"vmax", "vx", signed, maxElements, executeElements, disassembleElements},
	0x09: {"vand", "vxi", signed, andElements, executeElements, disassembleElements},
	0x0A: {"vor", "vxi", signed, orElements, executeElements, disassembleElements},
	0x0B: {"vxor", "vxi", signed, xorElements, executeElements, disassembleElements},
	0x0C: {"vrgather", "vxu", signed, nil, executeGather, disassembleElements},
	0x0E: {"vslideup", "xu", signed, nil, executeSlideUp, disassembleElements},
	0x0F: {"vslidedown", "xu", signed, nil, executeSlideDown, disassembleElements},
	// vmv.v if it isn't masked
	0x17: {"vmerge", "vxi", signed, nil, executeMerge, disassembleMerge},
	0x18: {"vmseq", "vxi", signed, equalElements, executeCompare,
		disassembleElements},
	0x19: {"vmsne", "vxi", signed, notEqualElements, executeCompare,
		disassembleElements},
	0x1A: {"vmsltu", "vx", unsigned, lessUnsignedElements, executeCompare,
		disassembleElements},
	0x1B: {"vmslt", "vx", signed, lessElements, executeCompare, disassembleElements},
	0x1C: {"vmsleu", "vxi", unsigned, lessOrEqualUnsignedElements, executeCompare,
		disassembleElements},
	0x1D: {"vmsle", "vxi", signed, lessOrEqualElements, executeCompare,
		disassembleElements},
	0x1E: {"vmsgtu", "xi", unsigned, greaterUnsignedElements, executeCompare,
		disassembleElements},
	0x1F: {"vmsgt", "xi", signed, greaterElements, executeCompare,
		disassembleElements},
	0x20: {"vsaddu", "vxi", unsigned, addSaturatedUnsignedElements, executeElements,
		disassembleElements},
	0x21: {"vsadd", "vxi", signed, addSaturatedElements, executeElements,
		disassembleElements},
	0x22: {"vssubu", "vx", unsigned, subtractSaturatedUnsignedElements,
		executeElements, disassembleElements},
	0x23: {"vssub", "vx", signed, subtractSaturatedElements, executeElements,
		disassembleElements},
	0x25: {"vsll", "vxu", signed, shiftLeftElements, executeElements,
		disassembleElements},
	0x27: {"vsmul", "vx", signed, multiplyFractionElements, executeElements,
		disassembleElements},
	0x28: {"vsrl", "vxu", unsigned, shiftRightUnsignedElements, executeElements,
		disassembleElements},
	0x29: {"vsra", "vxu", signed, shiftRightElements, executeElements,
		disassembleElements},
	0x2A: {"vssrl", "vxu", unsigned, shiftRightRoundedUnsignedElements,
		executeElements, disassembleElements},
	0x2B: {"vssra", "vxu", signed, shiftRightRoundedElements, executeElements,
		disassembleElements},
	0x2C: {"vnsrl", "vxu", unsigned, narrowUnsignedElements, executeNarrow,
		disassembleWideFirst},
	0x2D: {"vnsra", "vxu", signed, narrowElements, executeNarrow,
		disassembleWideFirst},
	0x2E: {"vnclipu", "vxu", unsigned, clipUnsignedElements, executeNarrow,
		disassembleWideFirst},
	0x2F: {"vnclip", "vxu", signed, clipElements, executeNarrow,
		disassembleWideFirst},
	0x30: {"vwredsumu", "v", unsigned, addElements, executeWidenReduction,
		disassembleReduction},
	0x31: {"vwredsum", "v", signed, addElements, executeWidenReduction,
		disassembleReduction},
}

// Those whose funct6 is that of an operation above, which doesn't have these
// forms.
var otherOpiOps = map[uint32]*vectorOpT{
	0x0E: {"vrgatherei16", "v", signed, nil, executeGather16, disassembleElements},
	0x27: {"vmvr", "u", signed, nil, executeMoveRegisters, disassembleMoveRegisters},
}

var opmOps = map[uint32]*vectorOpT{
	0x00: {"vredsum", "v", signed, addElements, executeReduction,
		disassembleReduction},
	0x01: {"vredand", "v", signed, andElements, executeReduction,
		disassembleReduction},
	0x02: {"vredor", "v", signed, orElements, executeReduction,
		disassembleReduction},
	0x03: {"vredxor", "v", signed, xorElements, executeReduction,
		disassembleReduction},
	0x04: {"vredminu", "v", unsigned, minUnsignedElements, executeReduction,
		disassembleReduction},
	0x05: {"vredmin", "v", signed, minElements, executeReduction,
		disassembleReduction},
	0x06: {"vredmaxu", "v", unsigned, maxUnsignedElements, executeReduction,
		disassembleReduction},
	0x07: {"vredmax", "v", signed, maxElements, executeReduction,
		disassembleReduction},
	0x0E: {"vslide1up", "x", signed, nil, executeSlideUpOne, disassembleElements},
	0x0F: {"vslide1down", "x", signed, nil, executeSlideDownOne,
		disassembleElements},
	// and vcpop and vfirst
	0x10: {"vmv", "vx", signed, nil, executeMoveScalar, disassembleMoveScalar},
	0x12: {"vext", "v", signed, nil, executeExtend, disassembleExtend},
	// and others, mostly on masks
	0x14: {"vid", "v", signed, nil, executeMaskUnary, disassembleMaskUnary},
	0x17: {"vcompress", "v", signed, nil, executeCompress, disassembleCompress},
	0x18: {"vmandn", "v", signed, andNotElements, executeMaskLogic,
		disassembleMaskLogic},
	0x19: {"vmand", "v", signed, andElements, executeMaskLogic,
		disassembleMaskLogic},
	0x1A: {"vmor", "v", signed, orElements, executeMaskLogic, disassembleMaskLogic},
	0x1B: {"vmxor", "v", signed, xorElements, executeMaskLogic,
		disassembleMaskLogic},
	0x1C: {"vmorn", "v", signed, orNotElements, executeMaskLogic,
		disassembleMaskLogic},
	0x1D: {"vmnand", "v", signed, nandElements, executeMaskLogic,
		disassembleMaskLogic},
	0x1E: {"vmnor", "v", signed, norElements, executeMaskLogic,
		disassembleMaskLogic},
	0x1F: {"vmxnor", "v", signed, xnorElements, executeMaskLogic,
		disassembleMaskLogic},
	0x24: {"vmulhu", "vx", unsigned, multiplyHighElements(unsigned), executeElements,
		disassembleElements},
	0x25: {"vmul", "vx", signed, multiplyElements, executeElements,
		disassembleElements},
	0x26: {"vmulhsu", "vx", signedFirst, multiplyHighElements(signedFirst),
		executeElements, disassembleElements},
	0x27: {"vmulh", "vx", signed, multiplyHighElements(signed), executeElements,
		disassembleElements},
	0x29: {"vmadd", "vx", signed, multiplyOldAddElements, executeElements,
		disassembleMultiplyAdd},
	0x2B: {"vnmsub", "vx", signed, multiplyOldSubtractElements, executeElements,
		disassembleMultiplyAdd},
	0x2D: {"vmacc", "vx", signed, multiplyAddElements, executeElements,
		disassembleMultiplyAdd},
	0x2F: {"vnmsac", "vx", signed, multiplySubtractElements, executeElements,
		disassembleMultiplyAdd},
	0x30: {"vwaddu", "vx", unsigned, addElements, executeWiden, disassembleElements},
	0x31: {"vwadd", "vx", signed, addElements, executeWiden, disassembleElements},
	0x32: {"vwsubu", "vx", unsigned, subtractElements, executeWiden,
		disassembleElements},
	0x33: {"vwsub", "vx", signed, subtractElements, executeWiden,
		disassembleElements},
	0x34: {"vwaddu", "vx", unsigned, addElements, executeWidenSecond,
		disassembleWideFirst},
	0x35: {"vwadd", "vx", signed, addElements, executeWidenSecond,
		disassembleWideFirst},
	0x36: {"vwsubu", "vx", unsigned, subtractElements, executeWidenSecond,
		disassembleWideFirst},
	0x37: {"vwsub", "vx", signed, subtractElements, executeWidenSecond,
		disassembleWideFirst},
	0x38: {"vwmulu", "vx", unsigned, multiplyElements, executeWiden,
		disassembleElements},
	0x3A: {"vwmulsu", "vx", signedFirst, multiplyElements, executeWiden,
		disassembleElements},
	0x3B: {"vwmul", "vx", signed, multiplyElements, executeWiden,
		disassembleElements},
	0x3C: {"vwmaccu", "vx", unsigned, multiplyAddElements, executeWidenMultiplyAdd,
		disassembleMultiplyAdd},
	0x3D: {"vwmacc", "vx", signed, multiplyAddElements, executeWidenMultiplyAdd,
		disassembleMultiplyAdd},
	0x3E: {"vwmaccus", "x", signedFirst, multiplyAddElements,
		executeWidenMultiplyAdd, disassembleMultiplyAdd},
	0x3F: {"vwmaccsu", "vx", signedSecond, multiplyAddElements,
		executeWidenMultiplyAdd, disassembleMultiplyAdd},
}

func (cpu *CpuT) executeVector(inst uint32) {
	if (inst>>12)&7 == formVset {
		cpu.executeVectorSet(inst)
		return
	}
	op, _ := findVectorOp(inst)
	if op == nil {
		cpu.vectorPanic("not implemented")
	}
	cpu.vector.largestGroup = 1
	op.execute(cpu, op, inst)
	cpu.countVector(cpu.vector.largestGroup)
}

// Returns an arithmetic instruction's operation, or nil if it isn't
// implemented, and which of the operation's forms it has.
func findVectorOp(inst uint32) (*vectorOpT, string) {
	funct6 := inst >> 26
	switch (inst >> 12) & 7 {
	case formOPIVV:
		return findOpiOp(funct6, "v"), "v"
	case formOPIVX:
		return findOpiOp(funct6, "x"), "x"
	case formOPIVI:
		op := findOpiOp(funct6, "i")
		if op != nil {
			return op, "i"
		}
		return findOpiOp(funct6, "u"), "u"
	case formOPMVV:
		return withForm(opmOps[funct6], "v"), "v"
	case formOPMVX:
		return withForm(opmOps[funct6], "x"), "x"
	}
	return nil, ""
}

func findOpiOp(funct6 uint32, form string) *vectorOpT {
	op := withForm(opiOps[funct6], form)
	if op == nil {
		op = withForm(otherOpiOps[funct6], form)
	}
	return op
}

// Returns the operation if it has the form, and nil if not.
func withForm(op *vectorOpT, form string) *vectorOpT {
	if op == nil || !strings.Contains(op.forms, form) {
		return nil
	}
	return op
}

// An instruction's second input, which is a group or, if that is nil, the
// same value for every element.
type secondInputT struct {
	group *vectorGroupT
	value int64
}

func (cpu *CpuT) secondInput(op *vectorOpT, inst uint32) *secondInputT {
	field := (inst >> 15) & 0x1F
	width := cpu.vector.width
	switch (inst >> 12) & 7 {
	case formOPIVV, formOPMVV:
		return &secondInputT{group: cpu.vectorGroup(int(field), width)}
	default:
		return &secondInputT{value: extendElement(cpu.secondScalar(op, inst), width,
			op.signs.second())}
	}
}

// The value of a second input that isn't a group, as 64 bits.
func (cpu *CpuT) secondScalar(op *vectorOpT, inst uint32) uint64 {
	field := (inst >> 15) & 0x1F
	if (inst>>12)&7 != formOPIVI {
		return cpu.Registers[field]
	}
	if strings.Contains(op.forms, "u") {
		return uint64(field)
	}
	return uint64(signExtend(uint64(field), 5))
}

func (vector *vectorStateT) secondElement(
	op *vectorOpT,
	input *secondInputT,
	i int,
) int64 {
	if input.group == nil {
		return input.value
	}
	return vector.element(input.group, i, op.signs.second())
}

// The output and both inputs have elements of the width in vtype.
func executeElements(cpu *CpuT, op *vectorOpT, inst uint32) {
	width := cpu.vector.width
	cpu.computeElements(op, inst, width, width)
}

// The output's elements are twice as wide as the inputs'.
func executeWiden(cpu *CpuT, op *vectorOpT, inst uint32) {
	width := cpu.vector.width
	cpu.computeElements(op, inst, width*2, width)
}

// The elements of the output and the first input are twice as wide as the
// second input's.
func executeWidenSecond(cpu *CpuT, op *vectorOpT, inst uint32) {
	width := cpu.vector.width
	cpu.computeElements(op, inst, width*2, width*2)
}

// Like executeWiden, but the output's old elements are also an input.
func executeWidenMultiplyAdd(cpu *CpuT, op *vectorOpT, inst uint32) {
	width := cpu.vector.width
	old := cpu.vectorGroup(vdField(inst), width*2)
	first := cpu.vectorGroup(vs2Field(inst), width)
	cpu.checkSources(inst, old, first)
	second := cpu.secondInput(op, inst)
	if second.group != nil {
		cpu.checkSources(inst, old, second.group)
	}
	cpu.computeElements(op, inst, width*2, width)
}

// The first input's elements are twice as wide as those of the output and the
// second input.
func executeNarrow(cpu *CpuT, op *vectorOpT, inst uint32) {
	width := cpu.vector.width
	cpu.computeElements(op, inst, width, width*2)
}

// Computes each element of an output with elements of 'destWidth' bytes from
// a first input with elements of 'firstWidth' bytes, and a second one with
// those of the width in vtype.
func (cpu *CpuT) computeElements(
	op *vectorOpT,
	inst uint32,
	destWidth int,
	firstWidth int,
) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), destWidth)
	first := cpu.vectorGroup(vs2Field(inst), firstWidth)
	second := cpu.checkInputs(op, inst, dest, first)
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			x := vector.element(first, i, op.signs.first())
			y := vector.secondElement(op, second, i)
			old := vector.element(dest, i, true)
			vector.setElement(dest, i, op.compute(vector, x, y, old))
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// Returns the second input, after checking what the instruction's operands
// overlap.
func (cpu *CpuT) checkInputs(
	op *vectorOpT,
	inst uint32,
	dest *vectorGroupT,
	first *vectorGroupT,
) *secondInputT {
	second := cpu.secondInput(op, inst)
	if second.group == nil {
		cpu.checkOverlaps(inst, dest, first)
	} else {
		cpu.checkOverlaps(inst, dest, first, second.group)
	}
	return second
}

// The output is a mask.
func executeCompare(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorMask(vdField(inst))
	first := cpu.vectorGroup(vs2Field(inst), vector.width)
	second := cpu.checkInputs(op, inst, dest, first)
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			x := vector.element(first, i, op.signs.first())
			y := vector.secondElement(op, second, i)
			vector.setMaskBit(dest.register, i, op.compute(vector, x, y, 0) != 0)
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// The result has the same width as the elements that are combined.
func executeReduction(cpu *CpuT, op *vectorOpT, inst uint32) {
	cpu.reduceElements(op, inst, cpu.vector.width)
}

// The result is twice as wide as the elements that are combined.
func executeWidenReduction(cpu *CpuT, op *vectorOpT, inst uint32) {
	cpu.reduceElements(op, inst, cpu.vector.width*2)
}

// Combines the first element of vs1 and all of those in vs2 into the first
// element of vd.  vs1 and vd are single registers with elements of
// 'resultWidth' bytes.  vd can be the same as any others.
func (cpu *CpuT) reduceElements(op *vectorOpT, inst uint32, resultWidth int) {
	vector := &cpu.vector
	dest := cpu.vectorScalar(vdField(inst), resultWidth)
	start := cpu.vectorScalar(vs1Field(inst), resultWidth)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	cpu.checkSources(inst, source, start)
	if vector.vl == 0 {
		return
	}
	isSigned := op.signs.first()
	result := vector.element(start, 0, isSigned)
	for i := range vector.vl {
		if !isMasked(inst) || vector.maskBit(0, i) {
			result = op.compute(vector, vector.element(source, i, isSigned),
				result, 0)
		}
	}
	vector.setElement(dest, 0, result)
	cpu.finishTail(dest, 1)
}

// vmv.v if the instruction isn't masked, which copies the second input to vd.
// Otherwise this is vmerge, where the mask says which input each element
// comes from.
func executeMerge(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	first := dest
	if isMasked(inst) {
		first = cpu.vectorGroup(vs2Field(inst), vector.width)
	} else if vs2Field(inst) != 0 {
		cpu.vectorPanic("vmv.v with a second input")
	}
	second := cpu.checkInputs(op, inst, dest, first)
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if !isMasked(inst) || vector.maskBit(0, i) {
			vector.setElement(dest, i, vector.secondElement(op, second, i))
		} else {
			vector.setElement(dest, i, vector.element(first, i, true))
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// vmv1r, vmv2r, vmv4r and vmv8r, which copy whole registers.
func executeMoveRegisters(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	count := vs1Field(inst) + 1
	if isMasked(inst) || 8 < count || bits.OnesCount(uint(count)) != 1 {
		cpu.vectorPanic("not a move of whole registers")
	}
	if !vector.valid {
		cpu.vectorPanic("vtype is not valid")
	}
	dest := cpu.checkGroup(&vectorGroupT{vdField(inst), 1, count * 8})
	source := cpu.checkGroup(&vectorGroupT{vs2Field(inst), 1, count * 8})
	copy(
		vector.elementBytes(dest, 0, count*vectorBytes),
		vector.elementBytes(source, 0, count*vectorBytes))
}

// vmv.s.x, which copies an integer register to the first element of vd, and
// those that set an integer register, where the rs1 field says which.
func executeMoveScalar(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	if (inst>>12)&7 == formOPMVX {
		if isMasked(inst) || vs2Field(inst) != 0 {
			cpu.vectorPanic("not vmv.s.x")
		}
		dest := cpu.vectorScalar(vdField(inst), vector.width)
		if vector.vl != 0 {
			vector.setElement(dest, 0, int64(cpu.Registers[vs1Field(inst)]))
			cpu.finishTail(dest, 1)
		}
		return
	}
	switch vs1Field(inst) {
	case 0x00: // vmv.x.s, which copies the first element of vs2
		if isMasked(inst) {
			cpu.vectorPanic("vmv.x.s with a mask")
		}
		source := cpu.vectorScalar(vs2Field(inst), vector.width)
		cpu.setRd(inst, uint64(vector.element(source, 0, true)))
	case 0x10: // vcpop, which counts the bits that are set in vs2
		count := 0
		for range cpu.setBits(inst) {
			count += 1
		}
		cpu.setRd(inst, uint64(count))
	case 0x11: // vfirst, which finds the first of them, or -1
		first := -1
		for i := range cpu.setBits(inst) {
			first = i
			break
		}
		cpu.setRd(inst, uint64(first))
	default:
		cpu.vectorPanic("not implemented")
	}
}

// The indexes of the bits that are set in the mask vs2, without those that the
// instruction's own mask leaves out.
func (cpu *CpuT) setBits(inst uint32) iter.Seq[int] {
	vector := &cpu.vector
	source := cpu.vectorMask(vs2Field(inst))
	return func(yield func(int) bool) {
		for i := range vector.vl {
			isIncluded := !isMasked(inst) || vector.maskBit(0, i)
			if isIncluded && vector.maskBit(source.register, i) && !yield(i) {
				return
			}
		}
	}
}

// vzext and vsext, whose input has elements of a half, a quarter or an eighth
// of the width.  The rs1 field says which.
func executeExtend(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	kind := vs1Field(inst)
	if kind < 2 || 7 < kind {
		cpu.vectorPanic("not vzext or vsext")
	}
	signed := kind&1 == 1
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width>>(4-kind/2))
	cpu.checkOverlaps(inst, dest, source)
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			vector.setElement(dest, i, vector.element(source, i, signed))
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// These have a single input, vs2, which is a mask, or none.  The rs1 field says
// which instruction it is.
func executeMaskUnary(cpu *CpuT, op *vectorOpT, inst uint32) {
	switch vs1Field(inst) {
	case 0x01: // vmsbf, which sets the bits before the first one in vs2
		cpu.maskUpToFirst(inst, true, false)
	case 0x02: // vmsof, which sets only the same bit as the first one
		cpu.maskUpToFirst(inst, false, true)
	case 0x03: // vmsif, which sets both of these
		cpu.maskUpToFirst(inst, true, true)
	case 0x10: // viota, which counts the bits in vs2 before each element
		cpu.countBitsBefore(inst)
	case 0x11: // vid, which sets each element to its index
		cpu.setToIndexes(inst)
	default:
		cpu.vectorPanic("not implemented")
	}
}

// Sets the bits of the output that are before the first one that is set in
// vs2 to 'before', the same one to 'at', and the rest to zero.  If there are
// none in vs2 then all of the output's are before it.  Any that the mask
// leaves out are not looked at.
func (cpu *CpuT) maskUpToFirst(inst uint32, before bool, at bool) {
	vector := &cpu.vector
	dest := cpu.vectorMask(vdField(inst))
	source := cpu.vectorMask(vs2Field(inst))
	cpu.checkDisjoint(inst, dest, source)
	if vector.vl == 0 {
		return
	}
	found := false
	for i := range vector.vl {
		if !cpu.isActive(inst, dest, i) {
			continue
		}
		isFirst := !found && vector.maskBit(source.register, i)
		found = found || isFirst
		vector.setMaskBit(dest.register, i, (isFirst && at) || (!found && before))
	}
	cpu.finishTail(dest, vector.vl)
}

func (cpu *CpuT) countBitsBefore(inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorMask(vs2Field(inst))
	cpu.checkDisjoint(inst, dest, source)
	if vector.vl == 0 {
		return
	}
	count := 0
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			vector.setElement(dest, i, int64(count))
			if vector.maskBit(source.register, i) {
				count += 1
			}
		}
	}
	cpu.finishTail(dest, vector.vl)
}

func (cpu *CpuT) setToIndexes(inst uint32) {
	vector := &cpu.vector
	if vs2Field(inst) != 0 {
		cpu.vectorPanic("vid with an input")
	}
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	cpu.checkOverlaps(inst, dest)
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			vector.setElement(dest, i, int64(i))
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// The output and both inputs are masks.
func executeMaskLogic(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	if isMasked(inst) {
		cpu.vectorPanic("mask logic with a mask")
	}
	dest := cpu.vectorMask(vdField(inst))
	first := cpu.vectorMask(vs2Field(inst))
	second := cpu.vectorMask(vs1Field(inst))
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		x := boolElement(vector.maskBit(first.register, i))
		y := boolElement(vector.maskBit(second.register, i))
		vector.setMaskBit(dest.register, i, op.compute(vector, x, y, 0)&1 == 1)
	}
	cpu.finishTail(dest, vector.vl)
}

//----------------------------------------------------------------
// Moving elements to other places in the group

// Element i goes to element i + offset, and those before the offset are left
// as they were.
func executeSlideUp(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	cpu.checkDisjoint(inst, dest, source)
	if vector.vl == 0 {
		return
	}
	// The minimum is because the offset can be too large for an int.
	offset := int(min(cpu.secondScalar(op, inst), uint64(vector.vl)))
	for i := offset; i < vector.vl; i++ {
		if cpu.isActive(inst, dest, i) {
			vector.setElement(dest, i, vector.element(source, i-offset, true))
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// Element i + offset goes to element i.  Elements that would come from after
// the end of the group are zero.
func executeSlideDown(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	cpu.checkOverlaps(inst, dest, source)
	offset := min(cpu.secondScalar(op, inst), uint64(vector.maxLength()))
	cpu.gatherElements(inst, dest, source, func(i int) uint64 {
		return uint64(i) + offset
	})
}

// Slides up by one and puts an integer register in the first element.
func executeSlideUpOne(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	cpu.checkDisjoint(inst, dest, source)
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			value := int64(cpu.secondScalar(op, inst))
			if i != 0 {
				value = vector.element(source, i-1, true)
			}
			vector.setElement(dest, i, value)
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// Slides down by one and puts an integer register in the last element, which
// is the one at vl - 1.
func executeSlideDownOne(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	cpu.checkOverlaps(inst, dest, source)
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			value := int64(cpu.secondScalar(op, inst))
			if i != vector.vl-1 {
				value = vector.element(source, i+1, true)
			}
			vector.setElement(dest, i, value)
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// vrgather, where the second input has the index in vs2 of each element of
// the output.
func executeGather(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	if (inst>>12)&7 == formOPIVV {
		cpu.gatherIndexed(inst, vector.width)
		return
	}
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	cpu.checkDisjoint(inst, dest, source)
	index := cpu.secondScalar(op, inst)
	cpu.gatherElements(inst, dest, source, func(i int) uint64 { return index })
}

// The same, but with 16-bit indexes, whatever the width of the elements.
func executeGather16(cpu *CpuT, op *vectorOpT, inst uint32) {
	cpu.gatherIndexed(inst, 2)
}

func (cpu *CpuT) gatherIndexed(inst uint32, indexWidth int) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	indexes := cpu.vectorGroup(vs1Field(inst), indexWidth)
	cpu.checkDisjoint(inst, dest, source, indexes)
	cpu.gatherElements(inst, dest, source, func(i int) uint64 {
		return uint64(vector.element(indexes, i, false))
	})
}

// Sets element i of 'dest' to element index(i) of 'source', or to zero if
// that is after the end of the group.
func (cpu *CpuT) gatherElements(
	inst uint32,
	dest *vectorGroupT,
	source *vectorGroupT,
	index func(i int) uint64,
) {
	vector := &cpu.vector
	if vector.vl == 0 {
		return
	}
	for i := range vector.vl {
		if cpu.isActive(inst, dest, i) {
			value := int64(0)
			from := index(i)
			if from < uint64(vector.maxLength()) {
				value = vector.element(source, int(from), true)
			}
			vector.setElement(dest, i, value)
		}
	}
	cpu.finishTail(dest, vector.vl)
}

// vcompress, which copies the elements of vs2 whose bits are set in the mask
// vs1 to the start of vd.
func executeCompress(cpu *CpuT, op *vectorOpT, inst uint32) {
	vector := &cpu.vector
	dest := cpu.vectorGroup(vdField(inst), vector.width)
	source := cpu.vectorGroup(vs2Field(inst), vector.width)
	mask := cpu.vectorMask(vs1Field(inst))
	if isMasked(inst) {
		cpu.vectorPanic("vcompress with a mask")
	}
	cpu.checkDisjoint(inst, dest, source, mask)
	if vector.vl == 0 {
		return
	}
	count := 0
	for i := range vector.vl {
		if vector.maskBit(mask.register, i) {
			vector.setElement(dest, count, vector.element(source, i, false))
			count += 1
		}
	}
	cpu.finishTail(dest, count)
}
