// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/token"
	"go/types"
	"slices"
	"testing"
)

func testField(name string, typ types.Type) *types.Var {
	return types.NewField(token.NoPos, nil, name, typ, false)
}

func testStruct(fields ...*types.Var) *types.Struct {
	return types.NewStruct(fields, nil)
}

// A named type whose underlying type is set later, for recursive types.
func testNamed(name string) *types.Named {
	return types.NewNamed(types.NewTypeName(token.NoPos, nil, name, nil), nil, nil)
}

var (
	testInt8  = types.Typ[types.Int8]
	testInt16 = types.Typ[types.Int16]
	testInt32 = types.Typ[types.Int32]
	testInt   = types.Typ[types.Int]
	testBool  = types.Typ[types.Bool]
)

func checkLayout(
	t *testing.T,
	native nativeTypeT,
	offsets []int,
	size int,
	align int,
) {
	t.Helper()
	record, isStruct := native.(*nativeStructT)
	if !isStruct {
		t.Fatalf("%s is not a struct", native)
	}
	found := []int{}
	for i := range record.numFields() {
		found = append(found, record.field(i).offset)
	}
	if !slices.Equal(found, offsets) {
		t.Errorf("%s has offsets %v, not %v", record, found, offsets)
	}
	if record.sizeBytes() != size {
		t.Errorf("%s has size %d, not %d", record, record.sizeBytes(), size)
	}
	if alignment(record) != align {
		t.Errorf("%s has alignment %d, not %d", record, alignment(record), align)
	}
}

func TestStructLayout(t *testing.T) {
	inner := testStruct(testField("a", testInt32), testField("b", testInt8))
	tests := []struct {
		name    string
		goType  types.Type
		offsets []int
		size    int
		align   int
	}{
		{"padded",
			testStruct(
				testField("x", testInt8),
				testField("y", types.Typ[types.Int64]),
				testField("z", types.NewArray(testInt16, 2))),
			[]int{0, 8, 16}, 24, 8},
		{"narrow",
			testStruct(testField("a", testInt8), testField("b", testInt16),
				testField("c", testInt8)),
			[]int{0, 2, 4}, 6, 2},
		{"nested",
			testStruct(testField("a", testInt8), testField("b", inner)),
			[]int{0, 4}, 12, 4},
		{"slice and pointer",
			testStruct(
				testField("a", testBool),
				// its three parts, in place
				testField("b", types.NewSlice(testInt8)),
				testField("c", types.NewPointer(testInt16)),
				testField("d", testBool)),
			[]int{0, 8, 32, 40}, 48, 8},
		{"string",
			testStruct(
				testField("a", testInt8),
				testField("s", types.Typ[types.String]), // its two parts, in place
				testField("b", testInt8)),
			[]int{0, 8, 24}, 32, 8},
		{"empty", testStruct(), []int{}, 0, 1},
		{"empty last field",
			testStruct(testField("x", types.Typ[types.Int64]),
				testField("z", testStruct())),
			[]int{0, 8}, 16, 8},
		{"only an empty field", testStruct(testField("z", testStruct())),
			[]int{0}, 0, 1},
		{"empty field with alignment",
			testStruct(testField("a", testInt8),
				testField("z", types.NewArray(types.Typ[types.Int64], 0))),
			[]int{0, 8}, 16, 8},
		{"empty field not last",
			testStruct(testField("z", testStruct()), testField("b", testInt)),
			[]int{0, 0}, 8, 8},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resetTypeCache()
			checkLayout(t, convertType(test.goType), test.offsets, test.size,
				test.align)
		})
	}
}

// node{next *node; v int}
func TestRecursiveStruct(t *testing.T) {
	resetTypeCache()
	node := testNamed("node")
	node.SetUnderlying(testStruct(
		testField("next", types.NewPointer(node)),
		testField("v", testInt)))
	native := convertType(node)
	checkLayout(t, native, []int{0, 8}, 16, 8)
	next := native.(*nativeStructT).field(0).typ.(*nativePointerT)
	if next.contents != native {
		t.Errorf("next points to %s, not to the node type", next.contents)
	}
}

// a{p *b; c int8} and b{x a; y int16}, converting either one first.
func TestMutuallyRecursiveStructs(t *testing.T) {
	for _, bFirst := range []bool{false, true} {
		resetTypeCache()
		a := testNamed("a")
		b := testNamed("b")
		a.SetUnderlying(testStruct(testField("p", types.NewPointer(b)),
			testField("c", testInt8)))
		b.SetUnderlying(testStruct(testField("x", a), testField("y", testInt16)))
		var nativeA, nativeB nativeTypeT
		if bFirst {
			nativeB = convertType(b)
			nativeA = convertType(a)
		} else {
			nativeA = convertType(a)
			nativeB = convertType(b)
		}
		checkLayout(t, nativeA, []int{0, 8}, 16, 8)
		checkLayout(t, nativeB, []int{0, 16}, 24, 8)
		if nativeB.(*nativeStructT).field(0).typ != nativeA {
			t.Errorf("b's field x is not a")
		}
	}
}

func TestNamedTypes(t *testing.T) {
	resetTypeCache()
	myInt := testNamed("myInt")
	myInt.SetUnderlying(testInt8)
	if convertType(myInt) != theInt8Type {
		t.Errorf("myInt is %s, not int8", convertType(myInt))
	}
	alias := types.NewAlias(types.NewTypeName(token.NoPos, nil, "intAlias", nil),
		testInt)
	if convertType(alias) != theInt64Type {
		t.Errorf("intAlias is %s, not int64", convertType(alias))
	}
	point := testNamed("point")
	point.SetUnderlying(testStruct(testField("x", testInt8),
		testField("y", testInt32)))
	points := convertType(types.NewArray(point, 3))
	if points.sizeBytes() != 24 {
		t.Errorf("[3]point has size %d, not 24", points.sizeBytes())
	}
	if convertType(point) != convertType(point) {
		t.Errorf("point is converted to different types")
	}
}

// Identical types, even if written separately, are converted to the same
// native type.
func TestTypeIdentity(t *testing.T) {
	resetTypeCache()
	makePair := func() types.Type {
		return testStruct(testField("a", testInt8), testField("b", testInt))
	}
	if convertType(makePair()) != convertType(makePair()) {
		t.Errorf("identical anonymous structs are converted to different types")
	}
	if convertType(types.NewPointer(makePair())) != convertType(types.NewPointer(
		makePair())) {

		t.Errorf("identical pointer types are converted to different types")
	}
	other := testStruct(testField("a", testInt8), testField("c", testInt))
	if convertType(makePair()) == convertType(other) {
		t.Errorf("structs with different field names are converted to the same type")
	}
}
