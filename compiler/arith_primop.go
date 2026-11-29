// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"fmt"
	"go/constant"
	"go/token"

	"github.com/s48/transform/cps"
)

//----------------------------------------------------------------

func init() {
	// These are all 64-bit values, so every one of these uses opcode
	// 0x33 (the plain RV64I/RV64M ops), not 0x3B (the word-sized "W"
	// ops, which truncate to 32 bits and sign-extend back out --
	// wrong for a 64-bit int).
	//
	// 'wraps' is true for the operations whose results can be out of
	// range for a narrow type, and so must be re-extended.  The
	// bitwise operations keep extended inputs extended, and unsigned
	// quotients and remainders are no larger than their inputs.
	//
	// '/' and '%' have signed forms, DIV and REM, used when the
	// type is signed.  A signed quotient can be out of range: for an
	// int8, -128 / -1 is 128, which wraps to -128 as Go requires.
	// (For 64 bits DIV already gives the minimum value.)  MUL's low
	// 64 bits are the same regardless of signedness.
	//
	// '/' and '%' check for a zero divisor.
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
func signedOrNot(call *cps.CallNodeT, unsigned *funct37T, signed *funct37T) *funct37T {
	if signed != nil && isSignedType(call.Outputs[0].Type.(nativeTypeT)) {
		return signed
	}
	return unsigned
}

func (primop *binopPrimopT) Name() string                 { return primop.name }
func (primop *binopPrimopT) SideEffects() bool            { return false }
func (primop *binopPrimopT) Simplify(call *cps.CallNodeT) { cps.SimplifyArithBinop(call) }
func (primop *binopPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	if nodeType(call.Inputs[0]).kind() == stringType {
		panicf("string concatenation is not supported")
	}
	return uses(intIn, intIn), uses(intOut)
}

// Go panics on division by zero; we trap with an ebreak.  Only a
// program testing this check should ever divide by zero, so it also
// catches compiler bugs.  A divisor that is a nonzero constant needs no
// check.  As it happens, the operations that need to check for zero
// are also those with a separate configuration for signed values.
func (primop *binopPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	if primop.signed != nil && !isNonzeroConstant(call.Inputs[1]) {
		insts.branch(1, call.Inputs[1], r0, 8) // bne: skip the ebreak if not zero
		insts.iFormat(1, r0, 0, r0, 0x73)      // ebreak
	}
	funct37 := signedOrNot(call, &primop.unsigned, primop.signed)
	insts.rFormat(funct37.funct7, call.Inputs[1], call.Inputs[0], funct37.funct3, call.Outputs[0], 0x33) // primop.op)
	if funct37.wraps {
		insts.extendResult(call)
	}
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

func (primop *monopPrimopT) Name() string      { return primop.name }
func (primop *monopPrimopT) SideEffects() bool { return false }
func (primop *monopPrimopT) Simplify(call *cps.CallNodeT) {
	x := call.Inputs[0]
	if !cps.IsLiteralNode(x) {
		cps.DefaultSimplify(call)
		return
	}
	xLit := x.(*cps.LiteralNodeT)
	// For XOR, a nonzero precision gives the unsigned complement
	// (x ^ (1<<prec - 1)), so signed types use 0, which gives -x-1.
	typ := xLit.Type.(nativeTypeT)
	prec := uint(0)
	if !isSignedType(typ) {
		prec = uint(typ.sizeBytes() * 8)
	}
	xLit.Value = constant.UnaryOp(primop.token, xLit.Constant(), prec)
	cps.WrapIntLiteral(xLit)
	call.Primop = cps.LookupPrimop("let")
	cps.MarkChanged(call)
}

func (primop *monopPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn), uses(intOut)
}

func (primop *monopPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	switch primop.token {
	case token.SUB:
		// sub out, zero, x
		insts.rFormat(0x20, call.Inputs[0], r0, 0, call.Outputs[0], 0x33)
		insts.extendResult(call)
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
	// sign-extended.  The shift amount is masked to the low 6 bits
	// (RV64's shamt width), so there's no need to do that here.
	addPrimop(&shiftPrimopT{"<<", token.SHL, funct37T{0x1, 0x00, true}, nil})                          // SLL
	addPrimop(&shiftPrimopT{">>", token.SHR, funct37T{0x5, 0x00, false}, &funct37T{0x5, 0x20, false}}) // SRL, SRA
}

type shiftPrimopT struct {
	name       string
	constantOp token.Token
	unsigned   funct37T  // see binopPrimopT
	signed     *funct37T // see binopPrimopT
}

func (primop *shiftPrimopT) Name() string      { return primop.name }
func (primop *shiftPrimopT) SideEffects() bool { return false }
func (primop *shiftPrimopT) Simplify(call *cps.CallNodeT) {
	n := call.Inputs[0]
	shift := call.Inputs[1]
	if cps.IsLiteralNode(n) && cps.IsLiteralNode(shift) {
		nLit := n.(*cps.LiteralNodeT)
		shiftValue := uint(valueAsInt(shift))
		nLit.Value = constant.Shift(nLit.Constant(), primop.constantOp, shiftValue)
		cps.WrapIntLiteral(nLit)
		cps.DetachInput(shift)
		cps.RemoveNullInputs(call, 1)
		call.Primop = cps.LookupPrimop("let")
		cps.MarkChanged(call)
		return
	}
	cps.DefaultSimplify(call)
}
func (primop *shiftPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
	return uses(intIn, intIn), uses(intOut)
}

func (primop *shiftPrimopT) generate(insts *riscvInstsT, call *cps.CallNodeT) {
	funct37 := signedOrNot(call, &primop.unsigned, primop.signed)
	insts.rFormat(funct37.funct7, call.Inputs[1], call.Inputs[0], funct37.funct3, call.Outputs[0], 0x33)
	if funct37.wraps {
		insts.extendResult(call)
	}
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

func (primop *convertIntPrimopT) Name() string      { return primop.name }
func (primop *convertIntPrimopT) SideEffects() bool { return false }

// A literal input is converted here: it gets the output's type and is
// wrapped to that type's range.
func (primop *convertIntPrimopT) Simplify(call *cps.CallNodeT) {
	x := call.Inputs[0]
	if !cps.IsLiteralNode(x) {
		cps.DefaultSimplify(call)
		return
	}
	xLit := x.(*cps.LiteralNodeT)
	xLit.Type = call.Outputs[0].Type
	cps.WrapIntLiteral(xLit)
	call.Primop = cps.LookupPrimop("let")
	cps.MarkChanged(call)
}
func (primop *convertIntPrimopT) RegisterUsage(call *cps.CallNodeT) (regUsesT, regUsesT) {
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
