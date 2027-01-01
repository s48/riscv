// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
)

// A method expression used as a value, T.m, is a procedure that takes a
// closure, which it ignores, and then the method's receiver and
// arguments, and calls the method, which takes its receiver where the
// closure would be.  The front end makes only the forwarders' variables
// (see front.ForwarderT).  Their code is made here, from a forwarderT,
// as all of them do the same thing: move the receiver
// and arguments down one place, change the receiver to the method's
// receiver type, and jump to the method, which returns to the
// forwarder's caller.
//
// A forwarder for an exported method may be needed in any package, so
// each module lists the ones it refers to, and link makes each once, in
// a module of its own (see linkForwarders).  A forwarder for an
// unexported method can only be needed in the method's own package, and
// is made in its module.

// A forwarder's symbol, its method's, how it changes its receiver to the
// method's receiver, and how many words the method takes, its receiver
// included.
//
// The receiver is changed by following the path of embedded fields from
// it to the method's receiver.  The receiver is a pointer to a struct,
// or a struct, whose value is a pointer to its data, so an embedded
// struct is at an offset from it, and an embedded pointer is loaded from
// an offset.  The offsets of the embedded structs in a row are added
// together, so the receiver is loaded from each of 'loads' in turn, an
// offset from the previous value, and then 'offset' is added.
type forwarderT struct {
	symbol string
	method string
	loads  []int
	offset int
	words  int
}

// Whether 'vart' is a forwarder for a method expression of an exported
// method, which link makes once for the whole program.
func isSharedForwarder(vart *cps.VariableT) bool {
	selection := vart.Flags[front.ForwarderFlag].(*front.ForwarderT).Selection
	return token.IsExported(selection.Obj().Name())
}

// Keeps what is needed to make the code of those of 'forwarders', the
// forwarders' variables, that the module still refers to, after
// inlining.  The module refers to them by their symbols.
func (module *moduleT) takeForwarders(forwarders []*cps.VariableT) {
	for _, vart := range forwarders {
		if len(vart.Refs) == 0 {
			continue
		}
		selection := vart.Flags[front.ForwarderFlag].(*front.ForwarderT).Selection
		forwarder := makeForwarder(packageSymbol(vart), selection)
		if isSharedForwarder(vart) {
			module.sharedForwarders = append(module.sharedForwarders, forwarder)
		} else {
			module.localForwarders = append(module.localForwarders, forwarder)
		}
	}
}

// The forwarder 'symbol' for the method expression 'selection'.
func makeForwarder(symbol string, selection *types.Selection) forwarderT {
	method := selection.Obj().(*types.Func)
	forwarder := forwarderT{symbol: symbol, method: objectSymbol(method)}
	typ := selection.Recv()
	path := selection.Index()
	for _, index := range path[:len(path)-1] {
		goStruct := pointerBase(typ).Underlying().(*types.Struct)
		field := goStruct.Field(index)
		forwarder.offset += convertType(pointerBase(typ)).(*nativeStructT).field(index).offset
		_, isPointer := field.Type().Underlying().(*types.Pointer)
		if isPointer {
			forwarder.loads = append(forwarder.loads, forwarder.offset)
			forwarder.offset = 0
		}
		typ = field.Type()
	}
	// Taking the receiver's address, or following it, changes only its
	// type, as long as it is a struct.
	_, isStruct := pointerBase(method.Signature().Recv().Type()).Underlying().(*types.Struct)
	if !isStruct {
		panicf("method expression %s: methods of non-struct types are not supported",
			symbol)
	}
	signature := selection.Type().(*types.Signature)
	for i := range signature.Params().Len() {
		forwarder.words += len(valueParts(signature.Params().At(i).Type()))
	}
	return forwarder
}

// 'typ', or what it points to if it is a pointer.
func pointerBase(typ types.Type) types.Type {
	pointer, isPointer := typ.Underlying().(*types.Pointer)
	if isPointer {
		return pointer.Elem()
	}
	return typ
}

// The code of 'forwarder', which needs no frame.  The method's i'th word
// is the forwarder's i+1'th, after the closure.  Those after the first
// eight are in the caller's outgoing area (see passOnStack), which has
// room for all of the forwarder's, so the method's fit there too.  The
// method returns its results to the forwarder's caller, in the places
// where the caller expects the forwarder's.
func forwarderCode(forwarder forwarderT) *riscvInstsT {
	insts := &riscvInstsT{}
	for i := range forwarder.words {
		if i+1 < numArgRegs {
			insts.move(reg(10+i+1), reg(10+i))
		} else if i < numArgRegs {
			insts.load(rStack, stackArgOffset(i+1), reg(10+i))
		} else {
			insts.load(rStack, stackArgOffset(i+1), rTemp)
			insts.store(rTemp, rStack, stackArgOffset(i))
		}
	}
	for _, offset := range forwarder.loads {
		if 12 < signedLen(offset) {
			insts.addOffset(rArg0, offset, rArg0)
			offset = 0
		}
		insts.load(rArg0, offset, rArg0)
	}
	insts.addOffset(rArg0, forwarder.offset, rArg0)
	at := len(insts.instructions)
	insts.auipc(0, rTemp)
	insts.iFormat(0, rTemp, 0, reg(0), 0x67) // jalr zero, 0(t0)
	insts.instructions[at].fixup = &fixupT{kind: callSymbol,
		symbol: forwarder.method}
	return insts
}

// Adds the code of 'forwarders' at the end of the object's code, with
// their symbols, which are global if 'global' is true.
func (object *moduleObjectT) addForwarders(forwarders []forwarderT, global bool) {
	for _, forwarder := range forwarders {
		start := len(object.code)
		insts := forwarderCode(forwarder)
		object.labels = append(object.labels, objectLabelT{start, forwarder.symbol})
		for _, inst := range insts.instructions {
			if inst.fixup != nil {
				fixup := *inst.fixup
				fixup.at = len(object.code)
				object.fixups = append(object.fixups, fixup)
			}
			object.code = append(object.code, inst.bits)
		}
		object.addLine(emulator.LineRecord{}, len(insts.instructions))
		object.procs = append(object.procs, objectProcT{
			symbol: forwarder.symbol,
			offset: start,
			global: global,
		})
		object.forwarderTargets = append(object.forwarderTargets,
			forwarderTargetT{start, forwarder.method})
	}
}

// A module with the forwarders for exported methods that 'modules' refer
// to, each once, or nil if they refer to none.
func linkForwarders(modules []*moduleObjectT) *moduleObjectT {
	forwarders := map[string]forwarderT{}
	for _, module := range modules {
		for _, forwarder := range module.sharedForwarders {
			forwarders[forwarder.symbol] = forwarder
		}
	}
	if len(forwarders) == 0 {
		return nil
	}
	object := &moduleObjectT{packagePath: "method expression forwarders",
		initProc: -1}
	sorted := slices.SortedFunc(maps.Values(forwarders), func(x, y forwarderT) int {
		return strings.Compare(x.symbol, y.symbol)
	})
	object.addForwarders(sorted, true)
	return object
}
