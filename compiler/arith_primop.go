// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"fmt"
	"go/constant"
	"go/token"

	"github.com/s48/transform/cps"
	"github.com/s48/transform/simplify"
)

//----------------------------------------------------------------

func init() {
	// These use opcode 0x33, the plain RV64I/RV64M ops, except that
	// an operation that wraps and has an int32 result uses 0x3B, the
	// word-sized "W" form, which truncates its result to 32 bits and
	// sign-extends it, as an int32 must be (see isInt32Result).
	//
	// 'wraps' is true for the operations whose results can be out of
	// range for a narrow type, and so must be re-extended.  The
	// bitwise operations keep extended inputs extended, and unsigned
	// quotients and remainders are no larger than their inputs.
	// Each operation that wraps has a W form: ADDW, SUBW, MULW and
	// DIVW.
	//
	// '/' and '%' have signed forms, DIV and REM, used when the
	// type is signed.  A signed quotient can be out of range: for an
	// int8, -128 / -1 is 128, which wraps to -128 as Go requires.
	// (For 64 bits DIV already gives the minimum value.)  MUL's low
	// 64 bits are the same regardless of signedness.
	//
	// '/' and '%' check for a zero divisor.  Those with a power of two for
	// a divisor use shifts instead (see signedPowerDivisor).
	addPrimop(&binopPrimopT{"+", funct37T{0, 0, true}, nil})
	addPrimop(&binopPrimopT{"-", funct37T{0, 0x20, true}, nil})
	addPrimop(&binopPrimopT{"^", funct37T{4, 0, false}, nil})
	addPrimop(&binopPrimopT{"|", funct37T{6, 0, false}, nil})
	addPrimop(&binopPrimopT{"&", funct37T{7, 0, false}, nil})
	addPrimop(&binopPrimopT{"*", funct37T{0, 0x01, true}, nil})
	addPrimop(&binopPrimopT{"/", funct37T{5, 0x01, false},
		&funct37T{4, 0x01, true}}) // DIVU, DIV
	addPrimop(&binopPrimopT{"%", funct37T{7, 0x01, false},
		&funct37T{6, 0x01, false}}) // REMU, REM
}

type binopPrimopT struct {
	name     string
	unsigned funct37T
	signed   *funct37T // nil if the same instruction does both
}

// The values to use when the operation's type is signed.
type funct37T struct {
	funct3 uint32
	funct7 uint32
	wraps  bool
}

// The funct3, funct7, and wraps for an operation whose result is
// call's output.
func signedOrNot(
	call *cps.CallNodeT,
	unsigned *funct37T,
	signed *funct37T,
) *funct37T {
	if signed != nil && isSignedType(call.Outputs[0].Type.(nativeTypeT)) {
		return signed
	}
	return unsigned
}

func (primop *binopPrimopT) Name() string { return primop.name }

// Division and remainder trap if the divisor is zero (see generate).
func (primop *binopPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	if primop.signed != nil && !isNonzeroDivisor(call.Inputs[1]) {
		return cps.MayTrap
	}
	return 0
}

// Whether 'node' is a nonzero literal, or a variable loaded with one.
func isNonzeroDivisor(node cps.NodeT) bool {
	literal, isLiteral := node.(*cps.LiteralNodeT)
	if isLiteral {
		return constant.Sign(literal.Constant()) != 0
	}
	return isNonzeroConstant(node)
}

func (primop *binopPrimopT) Simplify(call *cps.CallNodeT) {
	simplify.SimplifyArithBinop(call)
}
func (primop *binopPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if len(call.Inputs) != 2 {
		panicf("%s of values with several parts is not supported", primop.name)
	}
	_, isImmediate := primop.immediate(call)
	_, isPower := primop.signedPowerDivisor(call)
	if isImmediate || isPower {
		return uses(intIn, nil), uses(intOut)
	} else {
		return uses(intIn, intIn), uses(intOut)
	}
}

// 64-bit +, - and * are linear arithmetic; narrower results wrap.
func (primop *binopPrimopT) Expression(
	call *cps.CallNodeT,
) (cps.ExpressionT, int64) {
	if call.Outputs[0].Type.(nativeTypeT).sizeBytes() != 8 {
		return cps.NoExpression, 0
	}
	switch primop.name {
	case "+":
		return cps.AddExpression, 0
	case "-":
		return cps.SubtractExpression, 0
	case "*":
		return cps.TimesExpression, 0
	}
	return cps.NoExpression, 0
}

// The immediate operand for 'call', and whether there is one: whether
// its second input is a literal that fits in the immediate field of the
// operation's I-type form, ADDI, XORI, ORI or ANDI.  There is no SUBI;
// the simplifier rewrites x - a as x + -a, and puts a literal second.
// The result of + is extended from its type's width, so only the low
// bits of its literal matter.
func (primop *binopPrimopT) immediate(call *cps.CallNodeT) (int, bool) {
	switch primop.name {
	case "+":
		return wrappedImmediateValue(call.Inputs[1])
	case "^", "|", "&":
		return immediateValue(call.Inputs[1])
	}
	return 0, false
}

// Returns n, and whether there is one, such that 'call' is a signed '/' or
// '%' by the literal 2^n, with 1 <= n.  These use shifts, as a division
// takes many cycles even when its divisor is simple.  The unsigned ones
// have already been made into other operations by the simplifier.
func (primop *binopPrimopT) signedPowerDivisor(call *cps.CallNodeT) (int, bool) {
	literal, isLiteral := call.Inputs[1].(*cps.LiteralNodeT)
	if primop.signed == nil || !isLiteral ||
		!isSignedType(call.Outputs[0].Type.(nativeTypeT)) {

		return 0, false
	}
	n, isPower := simplify.PowerOfTwo(literal.Constant())
	return n, isPower && 1 <= n
}

// The quotient or remainder of a signed x divided by 2^n, which Go rounds
// towards zero.  An arithmetic shift rounds down instead, which differs if
// x is negative, so 2^n - 1 is first added to a negative x.  That is the
// top n bits of a word of copies of x's sign bit.  It is still in rTemp
// when the remainder needs it: (x+bias) % 2^n is the low n bits of x+bias,
// and x's remainder is that less the bias.  A narrow x is sign-extended, so
// this is done with all 64 bits, and the result fits in x's type.
func (primop *binopPrimopT) generatePowerDivision(
	insts *riscvInstsT,
	call *cps.CallNodeT,
	n int,
) {
	x := call.Inputs[0]
	out := call.Outputs[0]
	if n == 1 {
		insts.iFormat(63, x, 5, rTemp, 0x13) // srli t0, x, 63: just the sign bit
	} else {
		insts.iFormat(0x400|63, x, 5, rTemp, 0x13) // srai t0, x, 63
		insts.iFormat(64-n, rTemp, 5, rTemp, 0x13) // srli t0, t0, 64-n
	}
	insts.rFormat(0, rTemp, x, 0, out, 0x33) // add out, x, t0
	if primop.name == "/" {
		insts.iFormat(0x400|n, out, 5, out, 0x13) // srai out, out, n
		return
	}
	if n <= 11 {
		insts.iFormat(1<<n-1, out, 7, out, 0x13) // andi out, out, 2^n - 1
	} else {
		insts.iFormat(64-n, out, 1, out, 0x13) // slli out, out, 64-n
		insts.iFormat(64-n, out, 5, out, 0x13) // srli out, out, 64-n
	}
	insts.rFormat(0x20, rTemp, out, 0, out, 0x33) // sub out, out, t0
}

// Go panics on division by zero; we trap with an ebreak.  Only a
// program testing this check should ever divide by zero, so it also
// catches compiler bugs.  A divisor that is a nonzero constant needs no
// check.  As it happens, the operations that need to check for zero
// are also those with a separate configuration for signed values.  An
// operation with an immediate operand uses the I-type form (opcode
// 0x13), which has the same funct3 as the register form.  An int32
// result that wraps uses the W forms, opcodes 0x3B and 0x1B (ADDIW),
// which need no re-extension.
func (primop *binopPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	n, isPower := primop.signedPowerDivisor(call)
	if isPower {
		primop.generatePowerDivision(insts, call, n)
		return
	}
	if primop.signed != nil && !isNonzeroConstant(call.Inputs[1]) {
		insts.branch(1, call.Inputs[1], r0, 8) // bne: skip the ebreak if not zero
		insts.iFormat(1, r0, 0, r0, 0x73)      // ebreak
	}
	funct37 := signedOrNot(call, &primop.unsigned, primop.signed)
	isWord := funct37.wraps && isInt32Result(call)
	opcode, immediateOpcode := uint32(0x33), uint32(0x13)
	if isWord {
		opcode, immediateOpcode = 0x3B, 0x1B
	}
	immediate, isImmediate := primop.immediate(call)
	if isImmediate {
		insts.iFormat(immediate, call.Inputs[0], funct37.funct3, call.Outputs[0],
			immediateOpcode)
	} else {
		insts.rFormat(funct37.funct7, call.Inputs[1], call.Inputs[0], funct37.funct3,
			call.Outputs[0], opcode)
	}
	if funct37.wraps && !isWord {
		insts.extendResult(call)
	}
}

// Whether the output of 'call' is an int32, which a W-form instruction
// leaves sign-extended.
func isInt32Result(call *cps.CallNodeT) bool {
	typ := call.Outputs[0].Type.(nativeTypeT)
	return typ.sizeBytes() == 4 && isSignedType(typ)
}

// True if 'node' is a variable loaded with a nonzero literal.
func isNonzeroConstant(node cps.NodeT) bool {
	reference, isReference := node.(*cps.ReferenceNodeT)
	if !isReference {
		return false
	}
	binder := reference.Variable.Binder
	if binder == nil || binder.Primop.Name() != "loadReg" {
		return false
	}
	return valueAsInt(binder.Inputs[0]) != 0
}

func init() {
	addPrimop(&monopPrimopT{"negate", token.SUB})
	addPrimop(&monopPrimopT{"bitwiseNot", token.XOR})
}

type monopPrimopT struct {
	name  string
	token token.Token
}

func (primop *monopPrimopT) Name() string { return primop.name }

func (primop *monopPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}

func (primop *monopPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	switch primop.token {
	case token.SUB:
		if isInt32Result(call) {
			// subw out, zero, x (negw)
			insts.rFormat(0x20, call.Inputs[0], r0, 0, call.Outputs[0], 0x3B)
		} else {
			// sub out, zero, x
			insts.rFormat(0x20, call.Inputs[0], r0, 0, call.Outputs[0], 0x33)
			insts.extendResult(call)
		}
	case token.XOR:
		// xori out, x, -1
		// The complement of a sign-extended value is sign-extended.
		insts.iFormat(-1, call.Inputs[0], 4, call.Outputs[0], 0x13)
		if !isSignedType(call.Outputs[0].Type.(nativeTypeT)) {
			insts.extendResult(call)
		}
	default:
		panicf("unknown unary operator %s", primop.token)
	}
}

//----------------------------------------------------------------

func init() {
	// Register-register shifts (opcode 0x33): SLL, and for '>>' the
	// logical shift SRL for unsigned values and the arithmetic shift
	// SRA for signed ones.  The output has the type of the value
	// shifted.  An arithmetic shift of a sign-extended value stays
	// sign-extended.  The instructions use only the low 6 bits of the
	// count, so a count of 64 or more is checked for (see generate).
	addPrimop(&shiftPrimopT{"<<", funct37T{0x1, 0x00, true}, nil}) // SLL
	// SRL, SRA
	addPrimop(&shiftPrimopT{">>", funct37T{0x5, 0x00, false},
		&funct37T{0x5, 0x20, false}})
}

type shiftPrimopT struct {
	name     string
	unsigned funct37T  // see binopPrimopT
	signed   *funct37T // see binopPrimopT
}

func (primop *shiftPrimopT) Name() string { return primop.name }

// A count that may be negative traps (see generate).
func (primop *shiftPrimopT) SideEffects(call *cps.CallNodeT) cps.EffectsT {
	count := call.Inputs[1]
	_, isImmediate := immediateShiftCount(count)
	if !isImmediate && isSignedType(nodeType(count)) && *AddRuntimeChecks {
		return cps.MayTrap
	}
	return 0
}

// A 64-bit << by a literal is linear arithmetic.  A count that isn't a
// literal may be negative, which traps.
func (primop *shiftPrimopT) Expression(
	call *cps.CallNodeT,
) (cps.ExpressionT, int64) {
	if primop.name != "<<" ||
		call.Outputs[0].Type.(nativeTypeT).sizeBytes() != 8 ||
		!cps.IsLiteralNode(call.Inputs[1]) {

		return cps.NoExpression, 0
	}
	return cps.ShiftLeftExpression, 0
}
func (primop *shiftPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	_, isImmediate := immediateShiftCount(call.Inputs[1])
	if isImmediate {
		return uses(intIn, nil), uses(intOut)
	}
	return uses(intIn, intIn), uses(intOut)
}

// A shift by 64 or more gives 0, except that a signed right shift gives
// -1 for a negative value, the same as shifting it by 63.  Go panics on
// a negative count; we trap with an ebreak, as for division by zero,
// if AddRuntimeChecks is set.
func (primop *shiftPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	funct37 := signedOrNot(call, &primop.unsigned, primop.signed)
	value := call.Inputs[0]
	count := call.Inputs[1]
	out := call.Outputs[0]
	immediate, isImmediate := immediateShiftCount(count)
	if !isImmediate && isSignedType(nodeType(count)) && *AddRuntimeChecks {
		insts.branch(5, count, r0, 8)     // bge: skip the ebreak if count >= 0
		insts.iFormat(1, r0, 0, r0, 0x73) // ebreak
	}
	isWord := false
	switch {
	case isImmediate && funct37.wraps && immediate < 32 && isInt32Result(call):
		// SLLIW, which leaves an int32 extended.  Its count is only
		// five bits.
		insts.iFormat(immediate, value, funct37.funct3, out, 0x1B)
		isWord = true
	case isImmediate:
		// SLLI, SRLI, SRAI: the count is the immediate's low six bits
		// and funct7 is above it.
		insts.iFormat(int(funct37.funct7<<5)|immediate, value, funct37.funct3,
			out, 0x13)
	case funct37 == primop.signed:
		insts.iFormat(64, count, 3, rTemp, 0x13)       // sltiu t0, count, 64
		insts.iFormat(-1, rTemp, 0, rTemp, 0x13)       // addi t0, t0, -1
		insts.rFormat(0, count, rTemp, 6, rTemp, 0x33) // or t0, t0, count
		insts.rFormat(funct37.funct7, rTemp, value, funct37.funct3, out, 0x33)
	default:
		insts.iFormat(64, count, 3, rTemp, 0x13) // sltiu t0, count, 64
		insts.rFormat(funct37.funct7, count, value, funct37.funct3, out, 0x33)
		insts.rFormat(0x20, rTemp, r0, 0, rTemp, 0x33) // sub t0, zero, t0
		insts.rFormat(0, rTemp, out, 7, out, 0x33)     // and out, out, t0
	}
	if funct37.wraps && !isWord {
		insts.extendResult(call)
	}
}

// The value of 'count', and whether it is a literal from 0 to 63, which
// can be the count of SLLI, SRLI or SRAI.
func immediateShiftCount(count cps.NodeT) (int, bool) {
	value, isImmediate := immediateValue(count)
	return value, isImmediate && 0 <= value && value < 64
}

//----------------------------------------------------------------

func init() {
	addPrimop(&convertIntPrimopT{"int8", 1, true})
	addPrimop(&convertIntPrimopT{"uint8", 1, false})
	addPrimop(&convertIntPrimopT{"int16", 2, true})
	addPrimop(&convertIntPrimopT{"uint16", 2, false})
	addPrimop(&convertIntPrimopT{"int32", 4, true})
	addPrimop(&convertIntPrimopT{"uint32", 4, false})
	addPrimop(&convertIntPrimopT{"int64", 8, true})
	addPrimop(&convertIntPrimopT{"uint64", 8, false})
	addPrimop(&convertIntPrimopT{"int", 8, true})
	addPrimop(&convertIntPrimopT{"uint", 8, false})
}

// Many conversions generate only a move (see generate below).  Removing
// those calls earlier would save the move, but the call's output
// variable has a different type from its input, and that type can
// matter: constant folding depends on it, and so might the code
// generated by a primop that varies with its inputs' types.
//
// An alternative, for another day, is a register use that tells the
// allocator to carry the input's live range through to the output,
// so that the two share a register and no move is needed.
type convertIntPrimopT struct {
	name     string
	numBytes int
	signed   bool
}

func (primop *convertIntPrimopT) Name() string { return primop.name }

// For simplify.ConversionPrimopT.
func (primop *convertIntPrimopT) ConvertsTo(
	call *cps.CallNodeT,
) simplify.PatternTypeT {
	return call.Outputs[0].Type.(simplify.PatternTypeT)
}
func (primop *convertIntPrimopT) RegisterUsage(
	call *cps.CallNodeT,
) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}

// A register holding a value narrower than 64 bits has it sign- or
// zero-extended to 64 bits, according to its type's signedness.  The
// arithmetic primops that can carry out of the low bytes (z + 1 for an
// int8 z, say) re-extend their results; see extendResult.
//
// A conversion is a move if the value is the same in the new type: the
// new type is 64 bits, or it is wider and either the old type is
// unsigned or the new one is signed.  Otherwise, the low bytes are
// extended according to the new type (int8(-1) -> uint16 is 0xFFFF).
func (primop *convertIntPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	var argType nativeTypeT
	rawArg := call.Inputs[0]
	switch arg := rawArg.(type) {
	case *cps.ReferenceNodeT:
		argType = arg.Variable.Type.(nativeTypeT)
	case *cps.LiteralNodeT:
		argType = arg.Type.(nativeTypeT)
	default:
		panic(fmt.Sprintf("convertIntPrimopT got an odd argument %T", arg))
	}
	in := call.Inputs[0]
	out := call.Outputs[0]
	argSigned := isSignedType(argType)
	if primop.numBytes == 8 ||
		(argType.sizeBytes() < primop.numBytes && (!argSigned || primop.signed)) {
		if regNumber(in) != regNumber(out) {
			insts.move(in, out)
		}
	} else {
		insts.extend(in, out, primop.numBytes, primop.signed)
	}
}

func isSignedType(typ nativeTypeT) bool {
	switch typ.kind() {
	case int8Type, int16Type, int32Type, int64Type:
		return true
	}
	return false
}

// Sign- or zero-extend the low 'numBytes' of 'source' into 'dest'.
func (insts *riscvInstsT) extend(source any, dest any, numBytes int, signed bool) {
	if signed && numBytes == 4 {
		insts.iFormat(0, source, 0, dest, 0x1B) // addiw dest, source, 0 (sext.w)
		return
	}
	if !signed && numBytes == 1 {
		insts.iFormat(0xFF, source, 7, dest, 0x13) // andi dest, source, 0xFF
		return
	}
	shift := 64 - 8*numBytes
	insts.iFormat(shift, source, 1, dest, 0x13) // slli
	if signed {
		insts.iFormat(0x400|shift, dest, 5, dest, 0x13) // srai
	} else {
		insts.iFormat(shift, dest, 5, dest, 0x13) // srli
	}
}

// Re-extend the result of an operation whose output may have carried
// out of its type's size.  Nothing is needed for 64-bit values.
func (insts *riscvInstsT) extendResult(call *cps.CallNodeT) {
	out := call.Outputs[0]
	typ := out.Type.(nativeTypeT)
	if typ.sizeBytes() < 8 {
		insts.extend(out, out, typ.sizeBytes(), isSignedType(typ))
	}
}
