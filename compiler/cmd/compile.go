// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package main

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/s48/riscv/compiler"
	"github.com/s48/riscv/compiler/runtime"
	"github.com/s48/riscv/compiler/runtime/primitives"
	"github.com/s48/riscv/emulator"
)

type testT struct {
	name         string
	inputs       []uint64
	outputs      []uint64
	instructions int // expected instruction count, or 0 to not check it
}

// Tests of unrolling loops, which are compiled with compiler.UnrollLoops set.
var unrollTests = []*testT{
	// unroll_factor.go
	{"factorLoops", []uint64{3},
		[]uint64{745, 510, 69, 6486286574594944422,
			uint64(-8607922256047366194 & 0xFFFFFFFFFFFFFFFF), 2737949888699107049,
			uint64(-6468018695603485239 & 0xFFFFFFFFFFFFFFFF),
			uint64(-5396929241862612365 & 0xFFFFFFFFFFFFFFFF),
			uint64(-2247630818512981405 & 0xFFFFFFFFFFFFFFFF)}, 889},
	{"factorExits", []uint64{3},
		[]uint64{uint64(-3019467518913453132 & 0xFFFFFFFFFFFFFFFF), 40, 41, 42, 43,
			44, 45, 46, uint64(-1 & 0xFFFFFFFFFFFFFFFF), 43, 420, 44}, 486},
	{"factorNot", []uint64{3}, []uint64{1547468745952154275, 1,
		1, 7675903290902621504, 5614002483089614293}, 430},
	{"factorDown", []uint64{3},
		[]uint64{uint64(-4423621922671684890 & 0xFFFFFFFFFFFFFFFF)}, 386},
	{"factorTests", []uint64{3}, []uint64{195, 2838056212856689372, 96,
		uint64(-3257832511935978366 & 0xFFFFFFFFFFFFFFFF)}, 444},
	{"factorFound", []uint64{3}, []uint64{uint64(-6 & 0xFFFFFFFFFFFFFFFF), 36}, 27},
	{"factorCounts", []uint64{3},
		[]uint64{8664953890481370376, 2673130688887710120, 2380048488382480280,
			1286819575591535, uint64(-4976705740277397147 & 0xFFFFFFFFFFFFFFFF),
			uint64(-5619746377622253230 & 0xFFFFFFFFFFFFFFFF), 101}, 277},
	{"factorTwo", []uint64{3},
		[]uint64{uint64(-7139288617282960595 & 0xFFFFFFFFFFFFFFFF),
			uint64(-974774942386700772 & 0xFFFFFFFFFFFFFFFF), 1, 8857493649877138578,
			2, uint64(-9148201289782951544 & 0xFFFFFFFFFFFFFFFF)}, 452},
	// unroll_groups.go
	{"groupCounts", []uint64{3},
		[]uint64{3144681697925056682, 6761277898518071705,
			uint64(-1553046611183983922 & 0xFFFFFFFFFFFFFFFF),
			uint64(-3409867373980504913 & 0xFFFFFFFFFFFFFFFF),
			uint64(-4453634672480091637 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"groupExits", []uint64{3},
		[]uint64{uint64(-4884764501949010444 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"groupEdges", []uint64{3}, []uint64{8853886346823677278, 3999409952960251198,
		9115087265670687176, 6132466277979062245}, 0},
	{"groupNot", []uint64{3},
		[]uint64{uint64(-5337736184570230180 & 0xFFFFFFFFFFFFFFFF),
			uint64(-5564763521385352657 & 0xFFFFFFFFFFFFFFFF), 3259208065547967423},
		0},
	{"groupLiterals", []uint64{3},
		[]uint64{uint64(-2257315455977364928 & 0xFFFFFFFFFFFFFFFF),
			uint64(-8495526966949922285 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"groupLarge", []uint64{3}, []uint64{135897195426826872}, 52},
	// unroll.go
	{"unrollCounters", []uint64{3}, []uint64{3, 30, 1, 1203, 3, 9630,
		uint64(-1 & 0xFFFFFFFFFFFFFFFF), 5, 6, 49, 210}, 55},
	{"unrollExits", []uint64{3}, []uint64{27, 41, 180, 46, 4, 45, 2,
		uint64(-1 & 0xFFFFFFFFFFFFFFFF), 13, 11}, 294},
	{"unrollBreaks", []uint64{3},
		[]uint64{3, 18, uint64(-15 & 0xFFFFFFFFFFFFFFFF), 318, 324, 28, 2}, 374},
	{"unrollLifts", []uint64{3},
		[]uint64{2, 9, 9, 14, 15, 20, 21, 26, 27, 32, 33}, 145},
	{"unrollFilter", []uint64{3}, []uint64{195}, 78},
	{"unrollNot", []uint64{3}, []uint64{123, 145, 24}, 118},
	{"unrollClosures", []uint64{3}, []uint64{0, 3, 6, 9}, 0},
	{"unrollLimit", []uint64{3}, []uint64{17223817895549304641}, 176},
	{"unrollOverLimit", []uint64{3}, []uint64{411405605223388024}, 41},
	{"unrollClosureLimit", []uint64{3}, []uint64{37, 33, 37, 41}, 447},
	{"unrollOverClosureLimit", []uint64{3}, []uint64{37, 41, 37, 41}, 95},
}

var tests = []*testT{
	// proc.go
	{"fib", []uint64{19}, []uint64{6765}, 0},
	{"branch", []uint64{1, 5}, []uint64{3}, 0},
	{"nested", []uint64{5, 4}, []uint64{610, 611}, 0},
	{"calls", []uint64{3, 4}, []uint64{25}, 0},
	{"roundedProducts", []uint64{3}, []uint64{3, 1073741824, 2147483647}, 50},
	{"recursive", []uint64{5}, []uint64{120, 720}, 0},
	{"manyCalls", []uint64{7, 3}, []uint64{2, 1, 73, 140, 597, 720}, 0},
	{"pressure", []uint64{5, 4}, []uint64{199, 204}, 0},
	{"args40", []uint64{5}, []uint64{21320, 25420}, 0},
	{"manyArgs", []uint64{5}, []uint64{385, 285, 68, 13, 58, 70, 212, 305, 18, 29},
		0},
	{"cells", []uint64{5, 4}, []uint64{24}, 0},
	{"array", []uint64{1}, []uint64{20}, 0},
	{"arrayNarrow", []uint64{1},
		[]uint64{uint64(-56 & 0xFFFFFFFFFFFFFFFF),
			200, uint64(-1 & 0xFFFFFFFFFFFFFFFF), 65535,
			uint64(-100000 & 0xFFFFFFFFFFFFFFFF), 4000000000}, 0},
	{"arrayNested", []uint64{2},
		[]uint64{21, 12, uint64(-21 & 0xFFFFFFFFFFFFFFFF), 1}, 0},
	{"arrayCopy", []uint64{1}, []uint64{11, 22, 0, 12, 7, 63}, 0},
	{"arrayCopyBig", []uint64{5}, []uint64{50, 5, 3, 0, 0, 0}, 0},
	{"arrayPointer", []uint64{1}, []uint64{20, 7, 30, 7, 5}, 0},
	{"arrayAddress", []uint64{1}, []uint64{5, 9, 4, 5, 6}, 0},
	{"arrayRange", []uint64{2}, []uint64{3, 60, 60, 90, 21}, 0},
	{"arrayPointerIndex", []uint64{1}, []uint64{7, 7, 3, 3, 4, 5, 2, 2, 9}, 0},
	{"arrayBig", []uint64{299}, []uint64{2990, 299, 0}, 0},
	{"arrayArgs", []uint64{1},
		[]uint64{15, 15, 5, 99, 7, 0, 99, 0, 53, 8, 301, 301, 255}, 0},
	{"pointerArgs", []uint64{1}, []uint64{7, 10, 9, 9, 4, 5, 5, 6, 7, 7}, 0},
	{"pointerResults", []uint64{1}, []uint64{101, 100, 100, 11, 2, 13, 13}, 0},
	{"logOr", []uint64{3, 5}, []uint64{0, 1, 1, 1}, 0},
	{"logAnd", []uint64{3, 5}, []uint64{0, 0, 0, 1}, 0},
	{"not", []uint64{3, 5}, []uint64{0, 1, 0, 1, 1}, 0},
	{"eq", []uint64{3, 5}, []uint64{0, 1, 0}, 0},
	{"neq", []uint64{3, 5}, []uint64{1, 0, 1}, 0},
	{"lt", []uint64{3, 5}, []uint64{1, 0, 0}, 0},
	{"leq", []uint64{3, 5}, []uint64{1, 1, 0}, 0},
	{"gt", []uint64{3, 5}, []uint64{0, 0, 1}, 0},
	{"geq", []uint64{3, 5}, []uint64{0, 1, 1}, 0},

	// arith.go
	{"add", []uint64{3, 4}, []uint64{7}, 0},
	{"add8", []uint64{100}, []uint64{uint64(-56 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"add8u", []uint64{200}, []uint64{144}, 0},
	{"sub", []uint64{10, 3}, []uint64{7}, 0},
	{"bitXor", []uint64{12, 10}, []uint64{6}, 0},
	{"bitOr", []uint64{12, 10}, []uint64{14}, 0},
	{"bitAnd", []uint64{12, 10}, []uint64{8}, 0},
	{"mul", []uint64{6, 7}, []uint64{42}, 0},
	{"div", []uint64{17, 5}, []uint64{3}, 0},
	{"rem", []uint64{17, 5}, []uint64{2}, 0},
	{"shl", []uint64{3, 4}, []uint64{48}, 0},
	{"shr", []uint64{100, 2}, []uint64{25}, 0},
	{"bigVariableShifts", []uint64{uint64(-5 & 0xFFFFFFFFFFFFFFFF), 64},
		[]uint64{0, uint64(-1 & 0xFFFFFFFFFFFFFFFF), 0, 0,
			uint64(-40 & 0xFFFFFFFFFFFFFFFF), uint64(-1 & 0xFFFFFFFFFFFFFFFF),
			uint64(-1 & 0xFFFFFFFFFFFFFFFF), 0}, 0},
	{"negate", []uint64{3}, []uint64{uint64(-3 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"bitNot", []uint64{12}, []uint64{uint64(-13 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"unaryNarrow", []uint64{5}, []uint64{uint64(-5 & 0xFFFFFFFFFFFFFFFF),
		251, uint64(-6 & 0xFFFFFFFFFFFFFFFF), 250}, 0},
	{"unaryNarrowConst", nil, []uint64{uint64(-5 & 0xFFFFFFFFFFFFFFFF), 251,
		uint64(-6 & 0xFFFFFFFFFFFFFFFF), 250}, 16},
	{"narrowWrap", []uint64{100}, []uint64{1, 44, 36, 5}, 0},
	{"signedDiv", []uint64{uint64(-17 & 0xFFFFFFFFFFFFFFFF), 5},
		[]uint64{18446744073709551613, 18446744073709551614, 18446744073709551611,
			3, 3, 18446744073709551614}, 0},
	{"narrowSigned", []uint64{uint64(-128 & 0xFFFFFFFFFFFFFFFF)},
		[]uint64{18446744073709551488, 0, 18446744073709551613, 18446744073709551615,
			18446744073709551612, 18446744073709550016, 18446744073526694474,
			18446744073709551614}, 0},
	{"narrowOverflow8", []uint64{1},
		[]uint64{18446744073709551488, 127, 1, 18446744073709551614,
			18446744073709551488, 18446744073709551488, 0, 0, 255, 1, 254, 255, 254},
		0},
	{"narrowOverflow16", []uint64{1},
		[]uint64{18446744073709518848, 32767, 1, 18446744073709551614,
			18446744073709518848, 18446744073709518848, 0, 0, 65535, 1, 65534, 65535,
			65534}, 0},
	{"narrowOverflow32", []uint64{1},
		[]uint64{18446744071562067968, 2147483647, 1, 18446744073709551614,
			18446744071562067968, 18446744071562067968, 0, 0, 4294967295, 1,
			4294967294, 4294967295, 4294967294}, 0},
	{"unsignedDiv", []uint64{0xFFFFFFFFFFFFFFF0},
		[]uint64{1152921504606846975, 0, 1152921504606846975, 120, 34, 2}, 0},
	{"signedPowers", []uint64{1},
		[]uint64{0, 0, 0, 0, uint64(-3 & 0xFFFFFFFFFFFFFFFF),
			uint64(-1 & 0xFFFFFFFFFFFFFFFF), 0, uint64(-5 & 0xFFFFFFFFFFFFFFFF),
			uint64(-2 & 0xFFFFFFFFFFFFFFFF),
			uint64(-1073741824 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"unsignedCompare", []uint64{1 << 63, 1}, []uint64{0, 1, 0, 1, 1, 0}, 0},
	{"bigConsts", nil,
		[]uint64{2047, 18446744073709549568, 2048, 18446744073709549567, 2147481600,
			2147483647, 18446744071562067968, 2147483648, 4294967295,
			1311768467463790320, 9223372036854775807, 9223372036854775808,
			18446744073709551615, 9223372036854777856}, 0},
	{"convInt8", []uint64{200},
		[]uint64{18446744073709551560, 16777215, 200, 18446744073709551560, 65480,
			18446744073709551560, 16777215, 18446744073709551560, 16777215}, 0},
	{"convUint8", []uint64{200},
		[]uint64{144, 18446744073709551504, 144, 144, 144, 144, 144, 144}, 0},
	{"convInt16", []uint64{40000}, []uint64{18446744073709526080, 16777215, 64, 64,
		40000, 18446744073709526080, 16777116, 18446744073709526080, 16777215}, 0},
	{"convUint16", []uint64{40000}, []uint64{14464, 18446744073709551488, 128, 14464,
		14464, 14464, 18446744073709526080, 40000, 40000}, 0},
	{"convInt32", []uint64{3000000200},
		[]uint64{18446744072414584520, 16777215, 18446744073709551560, 200, 24264,
			24264, 11718750, 18446744072414584520, 16777215}, 0},
	{"convUint32", []uint64{3000000200},
		[]uint64{1705033104, 18446744073709551504, 144, 18446744073709534608, 48528,
			1705033104, 18446744072414584520, 11718750, 11718750}, 0},
	{"convInt64", []uint64{0x7FFFFFFFFFFFFF80, 0x7FFFFFFFFFFFFF80},
		[]uint64{18446744073709551488, 128, 18446744073709551488, 65408,
			18446744073709551488, 16777215, 8388607, 18446744073709551488,
			128, 18446744073709551488, 65408, 18446744073709551488, 16777215,
			8388607}, 0},
	{"byteRune", []uint64{5}, []uint64{0, 44, uint64(-5 & 0xFFFFFFFFFFFFFFFF), 6},
		0},

	// Constant-folding tests: each of these takes no inputs and
	// computes its result entirely from literals.  If the compiler
	// actually folds the operation at compile time, the only
	// arithmetic instruction needed is the one to load the
	// already-computed answer ("li"); if folding stops working, an
	// extra instruction appears to load the operands and compute the
	// result at run time instead.  "instructions" pins down the exact
	// count (checked against CompileModule's own instruction count, not
	// just by eyeballing a listing), so a regression that silently stops
	// folding -- but still prints the right answer -- fails the test
	// anyway.  The entry point is an ordinary procedure, so it ends with
	// 'li a0' and 'ret', and printing, like any call, moves the
	// continuation out of ra and back, as ra is not allocated.
	{"addConst", nil, []uint64{5}, 7},
	{"subConst", nil, []uint64{7}, 7},
	{"bitXorConst", nil, []uint64{6}, 7},
	{"bitOrConst", nil, []uint64{14}, 7},
	{"bitAndConst", nil, []uint64{8}, 7},
	{"mulConst", nil, []uint64{42}, 7},
	{"divConst", nil, []uint64{3}, 7},
	{"shlConst", nil, []uint64{16}, 7},
	{"shrConst", nil, []uint64{8}, 7},
	{"remConst", nil, []uint64{2}, 7},
	{"signedDivConst", nil, []uint64{18446744073709551613, 18446744073709551614,
		18446744073709551611}, 13},
	{"negateConst", nil, []uint64{uint64(-5 & 0xFFFFFFFFFFFFFFFF)}, 7},
	{"bitNotConst", nil, []uint64{uint64(-13 & 0xFFFFFFFFFFFFFFFF)}, 7},

	// rules.go: the arithmetic rewrite rules.
	{"reassociateAdd", []uint64{5}, []uint64{12}, 7},
	{"reassociateShared", []uint64{5}, []uint64{25}, 8},
	{"reassociateUses", []uint64{5}, []uint64{12, 13}, 10},
	{"reassociateKept", []uint64{5}, []uint64{8, 12}, 11},
	{"reassociateSub", []uint64{5}, []uint64{4, 12, 2, 18, 30, 0, 7,
		3, uint64(-5 & 0xFFFFFFFFFFFFFFFF), uint64(-2 & 0xFFFFFFFFFFFFFFFF)}, 40},
	{"reassociateBitwise", []uint64{5}, []uint64{4, 15, 0}, 13},
	{"literalsSecond", []uint64{5}, []uint64{8, 15, 4, 13, 3}, 20},
	{"reassociateMinusOne", []uint64{5}, []uint64{uint64(-15 & 0xFFFFFFFFFFFFFFFF),
		uint64(-7 & 0xFFFFFFFFFFFFFFFF)}, 11},
	{"reassociateNarrow", []uint64{5}, []uint64{49}, 10},
	{"subtractNarrow", []uint64{5}, []uint64{255, 65535, 4294967295}, 26},
	{"bigLiteralShifts", []uint64{5},
		[]uint64{0, uint64(-1 & 0xFFFFFFFFFFFFFFFF), 0, 0}, 17},
	{"mergeShifts", []uint64{1}, []uint64{128, 0, uint64(-8 & 0xFFFFFFFFFFFFFFFF),
		uint64(-1 & 0xFFFFFFFFFFFFFFFF), 0, 0}, 24},
	{"unsignedPowers", []uint64{1<<63 + 1005},
		[]uint64{1<<60 + 125, 5, 1<<54 + 1, 1, 1005, 29, 13}, 31},
	{"identities", []uint64{5}, []uint64{5, 0, 5, 0, 0, 5, 0, 5, 5, 5, 5, 5, 5}, 43},
	{"moreIdentities", []uint64{5, 7},
		[]uint64{uint64(-5 & 0xFFFFFFFFFFFFFFFF), uint64(-6 & 0xFFFFFFFFFFFFFFFF),
			5, uint64(-1 & 0xFFFFFFFFFFFFFFFF), 5, 5, 2,
			uint64(-2 & 0xFFFFFFFFFFFFFFFF), uint64(-2 & 0xFFFFFFFFFFFFFFFF), 0,
			0, uint64(-1 & 0xFFFFFFFFFFFFFFFF), uint64(-1 & 0xFFFFFFFFFFFFFFFF),
			uint64(-1 & 0xFFFFFFFFFFFFFFFF), uint64(-1 & 0xFFFFFFFFFFFFFFFF),
			uint64(-1 & 0xFFFFFFFFFFFFFFFF), uint64(-1 & 0xFFFFFFFFFFFFFFFF),
			uint64(-5 & 0xFFFFFFFFFFFFFFFF), 6, uint64(-5 & 0xFFFFFFFFFFFFFFFF),
			uint64(-5 & 0xFFFFFFFFFFFFFFFF), uint64(-6 & 0xFFFFFFFFFFFFFFFF), 5,
			uint64(-1 & 0xFFFFFFFFFFFFFFFF), 0, 0}, 85},
	{"conversions", []uint64{300}, []uint64{44, 300, 300, 44}, 21},

	// context.go: conditionals decided by the conditionals they are inside of.
	{"repeatedTests", []uint64{3, 5}, []uint64{1, 6, 8, 11}, 30},
	{"repeatedBool", []uint64{3, 5}, []uint64{1, 4}, 16},
	{"repeatedOr", []uint64{3, 5}, []uint64{0}, 10},
	{"knownLiteral", []uint64{3}, []uint64{2, 3, 6}, 18},
	{"knownLiteralUnsigned", []uint64{1 << 63}, []uint64{2}, 13},
	{"repeatedNil", []uint64{0, 0, 0}, []uint64{2}, 11},
	{"repeatedErrorNil", []uint64{5}, []uint64{2}, 29},
	{"identicalArms", []uint64{9, 20}, []uint64{171, 29}, 19},
	{"differentArms", []uint64{9, 20}, []uint64{182, 29, 180, 180, 29,
		uint64(-151 & 0xFFFFFFFFFFFFFFFF), 4294967285, 180, 9, 20}, 0},

	// regression.go: bugs that have been fixed.
	{"negVar", []uint64{3}, []uint64{7}, 0},
	{"negConst", []uint64{100}, []uint64{44}, 0},
	{"printNarrow", []uint64{200}, []uint64{uint64(-56 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"narrowEq", []uint64{200}, []uint64{1, 0}, 0},
	{"narrowLt", []uint64{200}, []uint64{1, 1}, 0},
	{"narrowDiv", []uint64{200}, []uint64{72, 4}, 0},
	{"narrowShr", []uint64{200}, []uint64{72}, 0},
	{"bigLiteral", []uint64{1}, []uint64{30001, 19088743}, 0},
	{"printBig", []uint64{3000000000}, []uint64{3000000000}, 0},
	{"foldWrap", nil, []uint64{1, 1, 1, 1}, 0},
	{"literalDividend", []uint64{2}, []uint64{3, 1}, 0},
	{"convConst", nil, []uint64{44}, 7},
	{"arrayLiteral", []uint64{1}, []uint64{20}, 0},
	{"arrayLiteralNarrow", []uint64{1},
		[]uint64{uint64(-126 & 0xFFFFFFFFFFFFFFFF), 65535}, 0},
	{"arrayLiteralBig", []uint64{1}, []uint64{3 + 258*3}, 0},
	// allocation calls the allocateObject routine
	{"arrayLiteralNested", []uint64{1},
		[]uint64{uint64(-2 & 0xFFFFFFFFFFFFFFFF)}, 49},
	{"arrayLiteralFolded", []uint64{5}, []uint64{15}, 0},
	{"arrayLiteralCopies", []uint64{5}, []uint64{10, 8, 6, 4}, 0},
	{"emptyLastJump", []uint64{12}, []uint64{12}, 0},
	{"arrayCopyAliased", []uint64{5}, []uint64{1}, 0},
	{"arrayCopySelf", []uint64{5}, []uint64{5}, 0},
	{"arrayFromProc", []uint64{5}, []uint64{17}, 0},
	{"arrayFromProcKept", []uint64{5}, []uint64{4}, 0},
	{"arrayFromProcNested", []uint64{6}, []uint64{11}, 0},
	{"arrayFromProcNestedKept", []uint64{5}, []uint64{4}, 0},
	{"sliceOfArray", []uint64{5}, []uint64{52}, 0},
	{"sliceReslice", []uint64{3}, []uint64{15, 5}, 0},
	{"sliceLiteralRange", []uint64{5}, []uint64{9, 4}, 0},
	{"sliceMake", []uint64{4}, []uint64{0, 3}, 0},
	{"sliceCopies", []uint64{5}, []uint64{9, 5, 18}, 0},
	{"sliceArgs", []uint64{5}, []uint64{210}, 0},
	{"arrayNarrowConstStore", []uint64{5},
		[]uint64{uint64(-3 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"structValues", []uint64{5}, []uint64{7}, 0},
	{"aggregateEquality", []uint64{5},
		[]uint64{1, 2, 1, 0, 1, 0, 0, 1, 1, 2, 11}, 0},
	{"emptyArms", []uint64{3}, []uint64{3, 4, 1}, 0},
	{"structFields", []uint64{5}, []uint64{114, 28, 5, 56, 111}, 0},
	{"structLiterals", []uint64{5}, []uint64{12, 6, 9, 9, 9, 4, 18}, 0},
	{"keyedLiterals", []uint64{5}, []uint64{12, 18, 15, 15}, 0},
	{"methodCalls", []uint64{5}, []uint64{30, 27, 106, 22, 8}, 0},
	{"methodOrder", []uint64{5}, []uint64{5, 6, 11, 7, 8, 15}, 0},
	{"closureRead", []uint64{5}, []uint64{33}, 0},
	{"closureAssign", []uint64{5}, []uint64{15}, 0},
	{"closureAggregate", []uint64{5}, []uint64{120, 7}, 0},
	{"closureNested", []uint64{5}, []uint64{41, 58}, 0},
	{"closureDeep", []uint64{5}, []uint64{91}, 0},
	{"procValues", []uint64{5}, []uint64{625, 11, 25, 95, 15}, 0},
	{"closureValues", []uint64{5}, []uint64{9, 10, 10, 10, 25}, 0},
	{"closureValueFree", []uint64{5}, []uint64{55, 30}, 0},
	{"closureValueCalled", []uint64{5}, []uint64{36, 24}, 0},
	{"methodValues", []uint64{5}, []uint64{16, 7, 33, 31, 14}, 0},
	{"methodValuesStored", []uint64{5}, []uint64{18, 200, 12, 107, 116}, 0},
	{"methodExprCalls", []uint64{5}, []uint64{7, 15, 14, 20}, 0},
	{"localRecursion", []uint64{5}, []uint64{120, 32, 75}, 0},
	{"boolValues", []uint64{5}, []uint64{1, 2, 5, 3, 7, 2, 41, 38}, 0},
	{"namedTypes", []uint64{5}, []uint64{6, 8, 10}, 0},
	{"zeroSizeObjects", []uint64{5}, []uint64{12}, 0},
	{"literalAddress", []uint64{5}, []uint64{5, 8, 13, 1, 15, 7, 10}, 0},
	{"nilValues", []uint64{5}, []uint64{30, 0, 1, 5, 2, 3, 2, 0, 4, 5, 6, 6, 7}, 0},
	{"exportedProcs", []uint64{5}, []uint64{10, 18, 15, 15}, 0},
	{"gotoLabels", []uint64{5}, []uint64{10, 5}, 0},
	{"deadLabel", []uint64{4}, []uint64{4}, 0},
	{"deadLabels", []uint64{4}, []uint64{4}, 0},
	{"namedResults", []uint64{5}, []uint64{3, 2, 11, 0, 1, 15, 22, 5,
		uint64(-1 & 0xFFFFFFFFFFFFFFFF), 15, 25}, 0},
	{"boolDefault", []uint64{5}, []uint64{1, 2}, 0},
	{"copyNarrow", []uint64{5}, []uint64{28, 396, 24, 3, 6, 235}, 0},
	{"methodInCondition", []uint64{5}, []uint64{1, 2, 3}, 0},
	{"longBranches", []uint64{5},
		[]uint64{8031671586867412405, 0, 6085568255178243377, 12174711871120577682,
			7414512084063924273, 6, 11664140551058845484}, 0},
	{"heapObjects", []uint64{5}, []uint64{26, 234, 1, 114, 23}, 0},
	{"primitiveOps", []uint64{5}, []uint64{24, 16, 1, 8, 52, 0, 5}, 0},
	{"primitiveBlocks", []uint64{5}, []uint64{266, 0, 68, 52, 5, 0}, 0},
	{"primitiveCSRs", []uint64{3}, []uint64{0, 0, 3, 3, 0}, 0},
	// vector.go
	{"vectorAdd", []uint64{40}, []uint64{0, 0, 0}, 0},
	{"vectorSum", []uint64{40}, []uint64{0, 0}, 0},
	{"vectorSameRegister", []uint64{3},
		[]uint64{uint64(-9112588865410608080 & 0xFFFFFFFFFFFFFFFF)}, 88},
	{"vectorVariables", []uint64{12},
		[]uint64{uint64(-535235916192361031 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"vectorLengths", []uint64{20},
		[]uint64{uint64(-4930610119365875828 & 0xFFFFFFFFFFFFFFFF)}, 486},
	{"vectorMultiply", []uint64{12},
		[]uint64{3804104343423887786}, 0},
	{"vectorInt8", []uint64{40},
		[]uint64{7334908702035538539}, 0},
	{"copyBuiltin", []uint64{3}, []uint64{3, 6, 3, 6, 4, 1, 1, 2, 3, 4, 3, 3, 4,
		5, 4, 5, 3, 102, 116, 0, 0, 0, 2, 0, 10, 20, 2, 7, 2, 1}, 0},
	{"appendBuiltin", []uint64{3}, []uint64{3, 6, 7, 9, 121, 300, 44850, 1, 6, 6,
		2, 6, 12, 3, 6, 7, 3, 7, 3, 2, 4, 4}, 0},
	{"sliceToArray", []uint64{3}, []uint64{10, 1, 9, 18, 50, 20, 0}, 0},
	{"stdPackages", []uint64{3}, []uint64{1, 0, 0, 1, 1, 8, 16909060, 84281096, 1800,
		3, 205, 18, 136, 17, 30600, 171, 3, 939, 22136, 8, 254, 1, 1}, 0},
	{"minMaxBuiltin", []uint64{3},
		[]uint64{uint64(-7 & 0xFFFFFFFFFFFFFFFF), 3, uint64(-7 & 0xFFFFFFFFFFFFFFFF),
			7, 3, 8, 3, 8, uint64(-5 & 0xFFFFFFFFFFFFFFFF), 3, 3, 200, 10, 20, 30,
			30, 30}, 0},
	{"errorValues", []uint64{3},
		[]uint64{1, 1, 8, 110, 1, 0, 4, 1, 16, 100, 2, 1}, 0},
	{"loopEndings", []uint64{3}, []uint64{1, 3, 10}, 0},
	{"labeledBranches", []uint64{5}, []uint64{51, 68, 508, 4, 12}, 0},
	{"loopVariables", []uint64{3}, []uint64{12, 10, 20, 12, 3, 30711, 3, 10307, 123,
		12, 916, 11011, 12, 506132, 1233, 12, 33, 4, 41526, 313}, 0},
	{"stringConcat", []uint64{3}, []uint64{3, 1, 9, 1, 0, 1, 1, 1, 16, 98, 1, 1}, 0},
	{"itoa", []uint64{3}, []uint64{1, 1, 1, 1, 1, 1, 20, 1}, 0},
	{"randomBytes", []uint64{3},
		[]uint64{56347, 25840, 1, 221, 161, 215, 50, 20, 1, 1}, 0},
	{"collectBasics", []uint64{10},
		[]uint64{45, 1, 25, 5, 0, 11, 7, 1, 45, 100, 11, 7}, 0},
	{"collectLoop", []uint64{10},
		[]uint64{0, 0, 0, 44, 10, 1665, 106, 74, 57, 7}, 0},
	{"collectStress", []uint64{300},
		[]uint64{0, 0, 0, 2364, 300, 150995, 110, 78, 57, 7}, 0},

	// strings.go
	{"stringBasics", []uint64{5}, []uint64{5, 101, 111, 3, 108, 0, 0, 6, 104, 106,
		101, 5, 0, 1, 2, 3, 4, 5, 6, 7, 6, 5, 8}, 0},

	// slice_values.go
	{"sliceValues", []uint64{3}, []uint64{0, 0, 1, 0, 0, 0, 3, 2, 10, 14, 3, 3, 3,
		3, 1, 3, 0, 3, 0, 13, 21, 2, 8, 1}, 0},

	// string_values.go
	{"stringValues", []uint64{3}, []uint64{0, 1, 2, 0, 2, 2, 0, 0, 0, 0, 0, 3, 2,
		98, 3, 3, 3, 1, 30, 21, 2, 3, 4}, 0},

	// frame_objects.go
	{"frameObjects", []uint64{3}, []uint64{33, 33, 6, 6, 48, 342, 343}, 0},
	{"frameStores", []uint64{3}, []uint64{4, 3, 4, 2, 6}, 0},

	// load_offset.go
	{"offsetFields", []uint64{3},
		[]uint64{uint64(-3 & 0xFFFFFFFFFFFFFFFF),
			uint64(-32765 & 0xFFFFFFFFFFFFFFFF), 7, 70, 9, 13,
			uint64(-126 & 0xFFFFFFFFFFFFFFFF), 3, 5, 99, 99, 4, 111}, 113},
	{"offsetLimits", []uint64{3},
		[]uint64{1, 2, 3, 4, 5, 6, 7, 3, 5, 8, 9, 4, 7, 6}, 249},

	// licm.go
	{"hoistedReads", []uint64{10, 0}, []uint64{120, 75, 10, 0, 90}, 0},

	// constants.go
	{"constReads", nil,
		[]uint64{11, 0, uint64(-3 & 0xFFFFFFFFFFFFFFFF),
			4, uint64(-2 & 0xFFFFFFFFFFFFFFFF), uint64(-70000 & 0xFFFFFFFFFFFFFFFF),
			9, 0, 1}, 32},
	{"constTableUses", []uint64{3}, []uint64{2400, 100, 21, 10, 20, 40}, 0},
	{"constChanged", []uint64{5},
		[]uint64{5, 5, 6, 5, 5, 5, 1, 5, 5, 6, 5, 7, 5}, 0},

	// specialize.go
	{"specialShared", []uint64{3}, []uint64{2686, 2686, 2686, 3240}, 0},
	{"specialMany", []uint64{3}, []uint64{9773, 16987, 22257, 26555, 31825}, 0},
	{"specialNoneShared", []uint64{3}, []uint64{94, 284, 1756, 7263, 26555}, 0},
	{"specialRecursive", []uint64{3}, []uint64{185, 15}, 0},
	{"specialMethod", []uint64{3},
		[]uint64{uint64(-1048472 & 0xFFFFFFFFFFFFFFFF),
			uint64(-458558 & 0xFFFFFFFFFFFFFFFF),
			uint64(-458558 & 0xFFFFFFFFFFFFFFFF), 488,
			uint64(-1048472 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"specialValue", []uint64{3}, []uint64{2686, 9773}, 0},
	{"specialNested", []uint64{3},
		[]uint64{19149760, uint64(-12 & 0xFFFFFFFFFFFFFFFF),
			uint64(-122 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"specialSize", []uint64{5}, []uint64{11, 16}, 67},
	{"specialUseless", []uint64{3}, []uint64{3, 44}, 92},
}

// Tests in vartests/vars.go of package variables, which are in their own
// package.
var varTests = []*testT{
	{"addressOfPackageVar", nil, []uint64{0}, 0},
	{"initOrder", nil, []uint64{123}, 0},
	{"blankVar", nil, []uint64{1}, 0},
	{"stringVars", nil, []uint64{3, 103, 2, 1, 2}, 0},
	{"packageVars", []uint64{5}, []uint64{0, 7, uint64(-3 & 0xFFFFFFFFFFFFFFFF),
		1, 22, 32, 80, 8, 11, 14, 25, 1, 2, 40, 10, 0, 100}, 0},
	{"rootVars", []uint64{5}, []uint64{11, 7, 4, 11, 3, 10, 5, 20, 10, 500}, 0},
	{"staticLiterals", []uint64{5},
		[]uint64{3, 4294967295, 707, 65530,
			uint64(-1099511627776 & 0xFFFFFFFFFFFFFFFF), 9, 265,
			uint64(-70000 & 0xFFFFFFFFFFFFFFFF), 62, 0, 247, 7, 6, 5, 9}, 0},
}

// Tests in multitests of programs of more than one package, which are
// compiled separately and linked.
var multiTests = []*testT{
	{"crossCalls", []uint64{5}, []uint64{10, 10, 21, 22, 9, 6, 9, 6, 385}, 0},
	{"importedInit", nil, []uint64{8, 9, 123}, 0},
	{"crossForwarders", []uint64{5}, []uint64{5, 5, 6, 7, 290}, 0},
	{"crossConstants", []uint64{3}, []uint64{7, 2, 6}, 0},
	{"crossSpecialized", []uint64{3},
		[]uint64{23553, uint64(-46 & 0xFFFFFFFFFFFFFFFF),
			uint64(-264 & 0xFFFFFFFFFFFFFFFF), 2749}, 0},
}

// The benchmarks in ../../nn of kernels for neural networks.  Each one
// takes the number of times to run its kernel (see ../../nn/benchmarks.go).
// The second input of keywordSpottingLayers is the number of layers.
var nnTests = []*testT{
	{"fullyConnected", []uint64{1},
		[]uint64{uint64(-41216 & 0xFFFFFFFFFFFFFFFF), 9, 127}, 0},
	{"anomalyDetection", []uint64{1},
		[]uint64{1270735, uint64(-25 & 0xFFFFFFFFFFFFFFFF),
			uint64(-76 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"convolution", []uint64{1}, []uint64{5101314, 2, 21}, 0},
	{"pointwiseConvolution", []uint64{1},
		[]uint64{uint64(-46842415 & 0xFFFFFFFFFFFFFFFF),
			uint64(-128 & 0xFFFFFFFFFFFFFFFF), 53}, 0},
	{"depthwiseConvolution", []uint64{1},
		[]uint64{uint64(-381331783 & 0xFFFFFFFFFFFFFFFF),
			uint64(-94 & 0xFFFFFFFFFFFFFFFF), uint64(-98 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"averagePool", []uint64{1}, []uint64{uint64(-1394 & 0xFFFFFFFFFFFFFFFF),
		uint64(-10 & 0xFFFFFFFFFFFFFFFF), 1}, 0},
	{"softmax", []uint64{1}, []uint64{uint64(-1975547 & 0xFFFFFFFFFFFFFFFF),
		uint64(-120 & 0xFFFFFFFFFFFFFFFF), uint64(-123 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"keywordSpotting", []uint64{1}, []uint64{uint64(-7434 & 0xFFFFFFFFFFFFFFFF),
		uint64(-128 & 0xFFFFFFFFFFFFFFFF), uint64(-128 & 0xFFFFFFFFFFFFFFFF)}, 0},
	{"keywordSpottingLayers", []uint64{1, 11},
		[]uint64{uint64(-2398 & 0xFFFFFFFFFFFFFFFF),
			uint64(-55 & 0xFFFFFFFFFFFFFFFF), 49}, 0},
}

// Tests in tests/induction.go of the strength reduction of induction
// variables, which are run with compiler.AddRuntimeChecks set to false,
// as the index primops are linear arithmetic only without the checks.
var uncheckedTests = []*testT{
	{"inductionSlice", []uint64{10}, []uint64{55, 385}, 0},
	{"inductionOffsets", []uint64{10, 3}, []uint64{385, 49, 45}, 0},
	{"inductionSteps", []uint64{10}, []uint64{25, 30, 55, 15, 880}, 0},
	{"inductionAfter", []uint64{10}, []uint64{6, 7, 3}, 0},
	{"inductionNested", []uint64{4}, []uint64{30, 64, 84}, 0},
	{"inductionInt32", []uint64{10}, []uint64{55, 2147483647}, 0},
	{"inductionNotAdds", []uint64{10, 3}, []uint64{360, 16, 112, 1650}, 0},
	{"inductionTests", []uint64{10, uint64(-3 & 0xFFFFFFFFFFFFFFFF)},
		[]uint64{55, 55, 55, 25, 220, 0, 0, 145}, 0},
	{"inductionHoisted", []uint64{10, 3}, []uint64{55, 25, 220, 21}, 0},
	{"inductionBottom", []uint64{10, 0}, []uint64{55, 55, 55, 25, 1, 55}, 0},
	{"inductionVariable", []uint64{10, 3, 0},
		[]uint64{2340, 21445, 1624, 11405, 1719, 1770, 270, 43640, 10683, 6, 1485,
			10240, 7168, 5120, 0, 1, 0, 25460, 6144, 0, 630, 4165, 17752, 1805,
			uint64(-319 & 0xFFFFFFFFFFFFFFFF), 276,
			uint64(-286 & 0xFFFFFFFFFFFFFFFF), 12680, 3387,
			uint64(-6 & 0xFFFFFFFFFFFFFFFF)}, 0},
}

// Tests for the known bugs in bug.go.  These are run only when asked
// for by name with -test.  When a bug is fixed, its test moves to
// regression.go and its entry to the table above.
var bugTests = []*testT{}

// Tests of vectorizing loops, which are compiled with
// compiler.VectorizeLoops set and compiler.AddRuntimeChecks not set, as
// loops that have checks in them can't be vectorized.  The instruction counts
// are to notice if different loops are vectorized.
var vectorizeTests = []*testT{
	{"vectorizeAdd", []uint64{40}, []uint64{696089676487012676}, 222},
	{"vectorizeOverlap", []uint64{10},
		[]uint64{uint64(-7654717683956322174 & 0xFFFFFFFFFFFFFFFF)}, 172},
	{"vectorizeKnown", []uint64{40}, []uint64{
		uint64(-8253642581744774399 & 0xFFFFFFFFFFFFFFFF),
		uint64(-149817991976681049 & 0xFFFFFFFFFFFFFFFF),
	}, 252},
	{"vectorizeCounts", []uint64{30},
		[]uint64{5656127416508266492, 1715472239670536555}, 528},
	{"vectorizeUniform", []uint64{40}, []uint64{2782454402139536630}, 612},
	{"vectorizeNot", []uint64{20}, []uint64{
		uint64(-7600217463863741658 & 0xFFFFFFFFFFFFFFFF),
		301742784,
		1655662680,
	}, 534},
	{"vectorizeNotStop", []uint64{20}, []uint64{409181780034748213}, 123},
	{"vectorizeSums", []uint64{40},
		[]uint64{7447074239539544948, uint64(-448549595 & 0xFFFFFFFFFFFFFFFF)}, 866},
	{"vectorizeNotSums", []uint64{30},
		[]uint64{uint64(-628103555099099813 & 0xFFFFFFFFFFFFFFFF)}, 338},
	{"vectorizeInt8s", []uint64{40},
		[]uint64{6135734296265944814, uint64(-334 & 0xFFFFFFFFFFFFFFFF)}, 460},
	{"vectorizeNotInt8s", []uint64{20},
		[]uint64{uint64(-6176663244038866109 & 0xFFFFFFFFFFFFFFFF)}, 331},
}

// Tests in trap.go of the run-time checks, each of which must end by
// trapping (an ebreak).  The outputs are those printed before the trap.
// Any other test that traps fails.
var trapTests = []*testT{
	{"divZero", []uint64{7, 0}, []uint64{3}, 0},
	{"remZero", []uint64{7, 0}, []uint64{1}, 0},
	{"shiftNegative", []uint64{3, uint64(-1 & 0xFFFFFFFFFFFFFFFF)}, []uint64{3}, 0},
	{"indexTooBig", []uint64{4}, []uint64{1}, 0},
	{"indexNegative", []uint64{uint64(-1 & 0xFFFFFFFFFFFFFFFF)}, []uint64{1}, 0},
	{"indexInlined", []uint64{3}, []uint64{3}, 0},
	{"heapOverflow", []uint64{1}, []uint64{1}, 0},
	{"sliceIndexTooBig", []uint64{3}, []uint64{1}, 0},
	{"sliceHighTooBig", []uint64{3}, []uint64{2}, 0},
	{"sliceLowAfterHigh", []uint64{2}, []uint64{1}, 0},
	{"makeNegative", []uint64{uint64(-1 & 0xFFFFFFFFFFFFFFFF)}, []uint64{0}, 0},
	{"primitiveTrap", []uint64{3}, []uint64{3}, 0},
	{"sliceToArrayShort", []uint64{3}, []uint64{3}, 0},
	{"stdBinaryShort", []uint64{3}, []uint64{3}, 0},
	{"panicTrap", []uint64{3}, []uint64{uint64(-3 & 0xFFFFFFFFFFFFFFFF), 3}, 0},
}

// The trap tests of the checks that are left out when
// compiler.AddRuntimeChecks is not set, which the full run then skips.
var checkedTraps = []string{
	"shiftNegative",
	"indexTooBig",
	"indexNegative",
	"indexInlined",
	"sliceIndexTooBig",
	"sliceHighTooBig",
	"sliceLowAfterHigh",
	"stdBinaryShort",
}

// Tests of programs that must fail to compile, most of them in error.go.  Each test
// passes if compiling it panics with a message containing 'message'.
type errorTestT struct {
	dir     string // the main package's directory
	name    string
	message string
}

var errorTests = []*errorTestT{
	{"tests", "divZeroConst", "error.go:12:10: division by zero"},
	{"multitests/errormethod", "errorMethod",
		"errormethod.go:13:20: the method *example.com/multi/errormethod.myErrorT.Error is not supported, as only the errors package may make errors"},
	{"tests", "remZeroConst", "error.go:18:10: division by zero"},
	{"tests", "stringCompareValue", "a string comparison whose value is used"},
	{"tests", "stringStructCompare", "which contain strings, is not supported"},
	{"tests", "vectorAcrossCall", "spilling a vector is not supported yet"},
	{"tests", "vectorAsArgument", "passing a vector to or from a procedure"},
	{"tests", "vectorTooLong", "a vector can't have 9 lanes"},
	{"tests", "variadicCall", "a call to a variadic function is not supported at"},
}

var gdbServer = flag.Bool("gdb", false, "Run GDB server.")
var testCase = flag.String("test", "", "Test to run.")
var inputsFlag = flag.String("inputs", "",
	"With -test, the test's inputs, separated by commas, in place of its own.")
var writeObjectFile = flag.Bool("objectfile", false,
	"Write the linked executable, as <test>.elf (-objdir keeps the objects).")
var writeProfile = flag.String("writeprofile", "",
	"With -test, write the run's profile to this file, for -profile.")
var writeHeapDump = flag.Bool("dumpheap", false,
	"Write the run's heap dump, as <test>.heap (see heap_dump.go).")
var checkDumpFile = flag.String("checkdump", "",
	"Check the heap in this heap dump, natively, and exit.")
var printPatterns = flag.Bool("patterns", false,
	"Print the pattern rules, each preceded by its index, and exit.")

func main() {
	flag.Parse()
	if *printPatterns {
		compiler.PrintPatternRules()
		return
	}
	if *checkDumpFile != "" {
		fmt.Printf("%s\n", checkDump(*checkDumpFile))
		return
	}
	if *testCase != "" {
		var theTest *testT
		for _, test := range slices.Concat(tests, unrollTests, trapTests, varTests,
			multiTests, nnTests, uncheckedTests, vectorizeTests, bugTests) {

			if test.name == *testCase {
				theTest = test
				break
			}
		}
		var theErrorTest *errorTestT
		for _, test := range errorTests {
			if test.name == *testCase {
				theErrorTest = test
				break
			}
		}
		if theTest != nil {
			fmt.Printf("%s\n", runTest(theTest, true))
		} else if theErrorTest != nil {
			fmt.Printf("%s\n", runErrorTest(theErrorTest))
		} else {
			fmt.Printf("Test '%s' not found.\n", *testCase)
		}
	} else {
		successes := ""
		failures := []string{}
		record := func(name string, result string) {
			if result == "success" {
				successes += " " + name
			} else {
				failures = append(failures, fmt.Sprintf("%s: %s", name, result))
			}
		}
		for _, test := range slices.Concat(tests, unrollTests, trapTests, varTests,
			multiTests, nnTests) {

			if !*compiler.AddRuntimeChecks &&
				slices.Contains(checkedTraps, test.name) {

				continue
			}
			record(test.name, runTest(test, false))
		}
		for _, test := range slices.Concat(uncheckedTests, vectorizeTests) {
			record(test.name, runTest(test, false))
		}
		for _, test := range errorTests {
			record(test.name, runErrorTest(test))
		}
		fmt.Printf("\n")
		if successes != "" {
			fmt.Printf("Passed:%s\n", successes)
		}
		for _, failure := range failures {
			fmt.Printf("%s\n", failure)
		}
	}
}

// Returns the values in 'inputs', which are separated by commas.
func parseInputs(inputs string) []uint64 {
	fields := strings.Split(inputs, ",")
	values := make([]uint64, len(fields))
	for i, field := range fields {
		value, err := strconv.ParseInt(strings.TrimSpace(field), 0, 64)
		if err != nil {
			panic(fmt.Sprintf("-inputs: %s", err))
		}
		values[i] = uint64(value)
	}
	return values
}

// Compiling must panic with the test's message.
func runErrorTest(test *errorTestT) (result string) {
	defer func() {
		err := recover()
		if err == nil {
			return
		}
		message := fmt.Sprint(err)
		if strings.Contains(message, test.message) {
			result = "success"
		} else {
			result = fmt.Sprintf("compile error '%s' instead of '%s'.", message,
				test.message)
		}
	}()
	fmt.Printf("\nRunning test '%s'\n", test.name)
	compiler.CompileModule(test.dir, test.name, "")
	return "compiled without error."
}

func runTest(test *testT, panic bool) (result string) {
	if !panic {
		defer func() {
			if err := recover(); err != nil {
				result = fmt.Sprintf("test '%s' panicked: %v", test.name, err)
			}
		}()
	}
	objectFile := ""
	if *writeObjectFile {
		objectFile = test.name + ".elf"
	}
	fmt.Printf("\nRunning test '%s'\n", test.name)
	dir := "tests"
	if slices.Contains(varTests, test) {
		dir = "vartests"
	} else if slices.Contains(multiTests, test) {
		dir = "multitests"
	} else if slices.Contains(nnTests, test) {
		dir = "../../nn"
	}
	isVectorize := slices.Contains(vectorizeTests, test)
	if isVectorize || slices.Contains(uncheckedTests, test) {
		checks := *compiler.AddRuntimeChecks
		*compiler.AddRuntimeChecks = false
		defer func() { *compiler.AddRuntimeChecks = checks }()
	}
	// The instruction counts are for code compiled as each table's comment
	// says, or by default without unrolling and with checks.  They are also
	// for code compiled without a profile.
	hasCount := 0 < test.instructions && !*compiler.UnrollLoops &&
		(*compiler.AddRuntimeChecks || isVectorize)
	if isVectorize {
		vectorize := *compiler.VectorizeLoops
		*compiler.VectorizeLoops = true
		defer func() { *compiler.VectorizeLoops = vectorize }()
	}
	if slices.Contains(unrollTests, test) {
		hasCount = 0 < test.instructions && *compiler.AddRuntimeChecks
		unroll := *compiler.UnrollLoops
		*compiler.UnrollLoops = true
		defer func() { *compiler.UnrollLoops = unroll }()
	}
	cpu, inputs, instCount := compiler.CompileModule(dir, test.name, objectFile)
	testInputs := test.inputs
	if panic && *inputsFlag != "" {
		testInputs = parseInputs(*inputsFlag)
	}
	for i, input := range testInputs {
		if inputs[i] != 0 {
			cpu.Registers[inputs[i]] = input
		}
	}
	if hasCount && *compiler.ProfileFile == "" &&
		instCount != test.instructions {
		return fmt.Sprintf("compiled to %d instructions instead of %d.", instCount,
			test.instructions)
	}
	profiling := *writeProfile != "" && *testCase != ""
	if profiling {
		cpu.StartProfiling()
	}
	if *gdbServer {
		emulator.GdbServer(cpu)
	} else {
		cpu.Run()
	}
	if profiling {
		err := cpu.WriteProfile(*writeProfile)
		if err != nil {
			return fmt.Sprintf("writing the profile: %s", err)
		}
	}
	//	if cpu.ExitStatus != test.exitStatus {
	//		return fmt.Sprintf("exit status %d instead of %d.", cpu.ExitStatus, test.exitStatus)
	//	}
	if panic {
		fmt.Printf("%d instructions executed\n", cpu.Retired)
	}
	if !slices.Equal(cpu.Output, test.outputs) {
		return fmt.Sprintf("Output is %v instead of %v.", cpu.Output, test.outputs)
	}
	_, err := checkHeap(cpu.ReadDoubleWord, cpu.Registers[compiler.ThreadRegister])
	if err != nil {
		return fmt.Sprintf("bad heap: %s", err)
	}
	dump := makeHeapDump(cpu)
	if *writeHeapDump {
		err = os.WriteFile(test.name+".heap", dump.encode(), 0644)
		if err != nil {
			return fmt.Sprintf("writing the heap dump: %s", err)
		}
	}
	err = checkNatively(dump, cpu)
	if err != nil {
		return fmt.Sprintf("bad heap dump: %s", err)
	}
	shouldTrap := slices.Contains(trapTests, test)
	if cpu.Trapped() && !shouldTrap {
		return fmt.Sprintf("trapped at %X.", cpu.Pc)
	} else if shouldTrap && !cpu.Trapped() {
		return "did not trap."
	}
	return "success"
}

// Checks the heap in 'dump', of the run in 'cpu', natively, as the
// collector sees it: the dump goes through a file's encoding, and the
// simulated primitives read it.  The runtime package, run natively on
// it, must also agree with the emulator on the heap's size.  Then the
// collector is run on it natively (see collectNatively).
func checkNatively(dump *heapDumpT, cpu *emulator.CpuT) error {
	dump, err := decodeHeapDump(dump.encode())
	if err != nil {
		return err
	}
	dump.simulate()
	_, err = checkHeap(primitives.Load, dump.thread)
	if err != nil {
		return err
	}
	thread := cpu.Registers[compiler.ThreadRegister]
	used := cpu.ReadDoubleWord(thread+compiler.ThreadHeapPointer) -
		cpu.ReadDoubleWord(thread+compiler.ThreadHeapBase)
	if runtime.HeapUsed() != used {
		return fmt.Errorf("the native runtime finds %d bytes of heap instead of %d",
			runtime.HeapUsed(), used)
	}
	return collectNatively(dump)
}

// Runs the collector natively on 'dump', which the simulated primitives
// are using, twice, so that the spaces are swapped and swapped back.
// After each collection the heap is checked, and compared with a copy
// of the heap from before it (see compareHeaps).
func collectNatively(dump *heapDumpT) error {
	for i := range 2 {
		before, err := checkHeap(dump.copy().read, dump.thread)
		if err != nil || before == nil {
			return err
		}
		runtime.Collect()
		after, err := checkHeap(primitives.Load, dump.thread)
		if err != nil {
			return fmt.Errorf("after collection %d: %w", i+1, err)
		}
		err = compareHeaps(before, after)
		if err != nil {
			return fmt.Errorf("collection %d: %w", i+1, err)
		}
	}
	return nil
}

// Checks the heap in the heap dump in 'file', natively, and collects it
// (see collectNatively).
func checkDump(file string) string {
	bytes, err := os.ReadFile(file)
	if err != nil {
		return err.Error()
	}
	dump, err := decodeHeapDump(bytes)
	if err != nil {
		return err.Error()
	}
	dump.simulate()
	_, err = checkHeap(primitives.Load, dump.thread)
	if err != nil {
		return fmt.Sprintf("bad heap: %s", err)
	}
	used := runtime.HeapUsed()
	err = collectNatively(dump)
	if err != nil {
		return fmt.Sprintf("bad collection: %s", err)
	}
	return fmt.Sprintf("good heap, %d bytes in use, %d after collecting", used,
		runtime.HeapUsed())
}
