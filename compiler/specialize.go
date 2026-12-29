// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Specializing procedures to values that their callers know.
//
// A procedure such as a convolution is too large to inline, but it is
// often called with values that are known when compiling: literals, and
// pointers to constant package variables (see constant_vars.go) that hold
// its parameters.  A call like that is changed to call a copy of the
// procedure that has the values built in, so that a multiplication by a
// stride of one, for example, goes away.
//
// The callee decides which of its inputs are worth building in: those
// that are used in a loop, as it is only there that the savings are
// likely to be worth the code of another copy.  These are found when
// the callee's package is compiled, and are kept, with a template of the
// procedure, for the packages compiled later.
//
// Knowing a value that is used in a loop often doesn't help, though: a
// loop that goes up to a known length does as much each time around as one
// that goes up to a variable.  So a copy is kept only if its loops are
// smaller than the original's.
//
// The copies belong to the package that has the calls, as no other
// package knows of its values.  Calls with the same values share a copy.
// What matters is the values, not where they are, so calls that pass
// different variables with the same contents share one too.
//
// This is done after inlining, so that the calls and the values passed
// in them are the final ones, and before the loops are optimized, as that
// goes better when more is known.

package compiler

import (
	"fmt"
	"slices"

	"github.com/s48/transform/cps"
	"github.com/s48/transform/front"
	"github.com/s48/transform/util"
)

// The most copies of a procedure that a package can have.  If its calls
// need more, then one copy has just the values that they agree on.
const maxSpecialCopies = 4

// A value that a procedure gets from its caller: that of the parameter
// with index 'param', not counting the continuation, or, if 'isRead', what
// the procedure reads at 'offset' in the data that the parameter points
// to.  'typ' is the value's type, an integer or a boolean.
type inputPlaceT struct {
	param  int
	isRead bool
	offset int
	typ    *atomicTypeT
}

// What is needed to specialize a procedure: the inputs that are worth
// building in, the size of its loops (see findLoops), and how to make a
// copy of it.  'template' is for the packages compiled later, and is nil if
// the procedure is another package's or if later packages can't specialize
// it.
type specializableT struct {
	inputs   []inputPlaceT
	loopSize int
	copyProc func() *cps.CallNodeT
	template []cps.NodeTemplateT

	// The calls to it that specializeCallee is to look at, and the copies
	// that this package has.
	calls  []*cps.CallNodeT
	copies []*specialCopyT
}

// A copy of a procedure, for calls that pass 'values', which are those of
// the procedure's specializable inputs, with nil for any that aren't known
// or that the calls don't agree on.
type specialCopyT struct {
	values []*cps.LiteralNodeT
	// The calls that are to be changed to call it.
	calls []*cps.CallNodeT
	// The variable that it is bound to, or nil if it hasn't been made.
	vart *cps.VariableT
	// Which of the original's parameters it doesn't have, as it doesn't use
	// them.
	dropped util.SetT[int]
}

// Finds which of the package's procedures can be specialized, and, if
// 'isImported', which is whether later packages might call them, makes
// their templates.  Those in module.templates are left out: they are
// inlined wherever they are called, so there are no calls to specialize.
// The templates are made before any calls are changed to call copies, as
// the copies aren't known to other packages.
func (module *moduleT) findSpecializable(isImported bool) {
	for _, proc := range module.procs {
		if module.templates[proc.Var] != nil || !front.IsPackageProc(proc.Var) {
			continue
		}
		val := proc.Val
		loopSize := findLoops(val)
		inputs := loopInputs(val)
		if len(inputs) == 0 {
			continue
		}
		specializable := &specializableT{
			inputs:   inputs,
			loopSize: loopSize,
			copyProc: func() *cps.CallNodeT { return cps.CopyNodeTree(val).(*cps.CallNodeT) },
		}
		if isImported && canTemplate(proc) {
			specializable.template = cps.MakeTemplate(val, module.fileSet)
		}
		module.specializable[proc.Var] = specializable
	}
}

// The inputs of 'proc' that are used in one of its loops, which findLoops
// has found, or that a value used in one is computed from.
func loopInputs(proc *cps.CallNodeT) []inputPlaceT {
	inputs := []inputPlaceT{}
	for i, param := range proc.Outputs[1:] {
		typ, isAtomic := param.Type.(*atomicTypeT)
		if isAtomic {
			if reachesLoop(param) {
				inputs = append(inputs, inputPlaceT{param: i, typ: typ})
			}
			continue
		}
		visitKnownReads(param, 0, func(read *cps.CallNodeT, offset int) {
			typ := readType(read)
			if typ == nil {
				return
			}
			input := inputPlaceT{param: i, isRead: true, offset: offset, typ: typ}
			if !slices.Contains(inputs, input) && reachesLoop(read.Outputs[0]) {
				inputs = append(inputs, input)
			}
		})
	}
	return inputs
}

// Finds the loops in 'proc' and in the procedures in it, for isInLoop, and
// returns their size, which is the number of calls in them.  A call in
// nested loops is counted once, as only whether specializing makes the
// loops smaller matters, and not by how much.
func findLoops(proc *cps.CallNodeT) int {
	for _, lambda := range cps.AllLambdas(proc) {
		if lambda.CallType == cps.ProcLambda {
			cps.FindLoopBlocks(lambda, cps.MakeLoopBlock)
		}
	}
	size := 0
	cps.WalkCalls(proc, func(call *cps.CallNodeT) {
		if isInLoop(call) {
			size += 1
		}
	})
	return size
}

// Whether 'call' is in a loop in its procedure, whose loops findLoops has
// found.
func isInLoop(call *cps.CallNodeT) bool {
	return 0 < call.Block.(*cps.LoopBlockT).LoopDepth
}

// Whether 'vart', or something computed from it, is used by a call in a
// loop (see isInLoop), other than as the length for a bounds check.  What
// is read through a pointer, or returned by a procedure, is not computed
// from it, as knowing the one doesn't give the other.
func reachesLoop(vart *cps.VariableT) bool {
	computed := []*cps.VariableT{vart}
	for i := 0; i < len(computed); i++ {
		for _, ref := range computed[i].Refs {
			call := ref.Parent()
			if isCheckedLength(ref) {
				continue
			}
			if isInLoop(call) {
				return true
			}
			if len(call.Next) == 1 && call.SideEffects()&^cps.MayTrap == 0 {
				for _, output := range call.Outputs {
					if !slices.Contains(computed, output) {
						computed = append(computed, output)
					}
				}
			}
		}
	}
	return false
}

// Whether 'ref' is the length that an index is checked against.  That is no
// reason to build the length in, as a branch compares two registers: a
// literal length would be loaded for each check, where one that is passed
// in may stay in a register.
func isCheckedLength(ref *cps.ReferenceNodeT) bool {
	call := ref.Parent()
	return call.Primop.Name() == "dataIndex" && len(call.Inputs) == 3 && ref.Index() == 1
}

// Changes the calls in the package's procedures that pass values known
// now to call copies of their callees that have the values built in, if
// the callee can be specialized.  The copies are added to the end of
// module.procs.  The calls in them are then looked at too, as they may now
// be passing known values.  This ends because there is a limit on the
// copies of each callee.
func (module *moduleT) specializeCalls() {
	for next := 0; next < len(module.procs); {
		callees := module.findSpecializableCalls(module.procs[next:])
		next = len(module.procs)
		for _, callee := range callees {
			module.specializeCallee(callee)
		}
	}
	module.simplifyChanged()
}

// Finds the calls in 'procs' to procedures that can be specialized, and
// adds them to the procedures' specializableTs.  Returns the procedures
// that are called, in the order that the calls are found.
func (module *moduleT) findSpecializableCalls(procs []cps.PackageProcT) []*cps.VariableT {
	callees := []*cps.VariableT{}
	for _, proc := range procs {
		cps.WalkCalls(proc.Val, func(call *cps.CallNodeT) {
			if !call.IsProcCall() {
				return
			}
			callee := call.InputVariable(call.CalledArg())
			specializable := module.specializable[callee]
			if specializable == nil {
				return
			}
			if len(specializable.calls) == 0 {
				callees = append(callees, callee)
			}
			specializable.calls = append(specializable.calls, call)
		})
	}
	return callees
}

// Changes those of the calls to 'callee' found by findSpecializableCalls
// that pass known values to call copies of it, making the copies if there
// aren't any with those values.
func (module *moduleT) specializeCallee(callee *cps.VariableT) {
	specializable := module.specializable[callee]
	copies := specializable.copies
	made := len(copies)
	for _, call := range specializable.calls {
		values := module.knownInputs(call, specializable.inputs)
		if !slices.ContainsFunc(values, isKnown) {
			continue
		}
		i := slices.IndexFunc(copies, func(special *specialCopyT) bool {
			return slices.EqualFunc(special.values, values, isSameValue)
		})
		if i < 0 {
			i = len(copies)
			copies = append(copies, &specialCopyT{values: values})
		}
		copies[i].calls = append(copies[i].calls, call)
	}
	specializable.calls = nil

	if maxSpecialCopies < len(copies) {
		needed := copies[made:]
		copies = copies[:made]
		if made < maxSpecialCopies {
			shared := shareCopy(needed)
			if slices.ContainsFunc(shared.values, isKnown) {
				copies = append(copies, shared)
			} else if module.debug.Contains("specialize") {
				fmt.Printf("%s: %d sets of values, which agree on nothing\n",
					front.PackageBinding(callee).Name, len(needed))
			}
		}
	}

	kept := []*specialCopyT{}
	for _, special := range copies {
		if special.vart == nil && !module.makeSpecialCopy(callee, special) {
			continue
		}
		for _, call := range special.calls {
			special.redirect(call)
		}
		special.calls = nil
		kept = append(kept, special)
	}
	specializable.copies = kept
}

func isKnown(value *cps.LiteralNodeT) bool {
	return value != nil
}

// Whether 'x' and 'y' are the same value, or are both nil.
func isSameValue(x *cps.LiteralNodeT, y *cps.LiteralNodeT) bool {
	if x == nil || y == nil {
		return x == y
	}
	return x.String() == y.String()
}

// One copy, which hasn't been made, for the calls of all of 'copies', with
// the values that they agree on.
func shareCopy(copies []*specialCopyT) *specialCopyT {
	shared := &specialCopyT{values: slices.Clone(copies[0].values)}
	for _, special := range copies {
		for i, value := range special.values {
			if !isSameValue(shared.values[i], value) {
				shared.values[i] = nil
			}
		}
		shared.calls = append(shared.calls, special.calls...)
	}
	return shared
}

// What 'call' passes for each of its callee's 'inputs', with nil for those
// that aren't known.
func (module *moduleT) knownInputs(call *cps.CallNodeT, inputs []inputPlaceT) []*cps.LiteralNodeT {
	known := make([]*cps.LiteralNodeT, len(inputs))
	for i, input := range inputs {
		arg := call.Inputs[call.ArgumentStart()+input.param]
		if !input.isRead {
			if cps.IsLiteralNode(arg) {
				known[i] = cps.MakeLiteral(arg.(*cps.LiteralNodeT).Constant(), input.typ)
			}
			continue
		}
		value, offset := module.constantData(arg)
		if value != nil {
			known[i] = constantAt(input.typ, value, offset+input.offset)
		}
	}
	return known
}

// If 'pointer' points to a known place in a constant package variable,
// returns the variable's value and the offset of the place in it.
// Otherwise the value returned is nil.
func (module *moduleT) constantData(pointer cps.NodeT) ([]byte, int) {
	offset := 0
	for cps.IsReferenceNode(pointer) {
		binder := pointer.(*cps.ReferenceNodeT).Variable.Binder
		if binder == nil {
			break
		}
		if binder.Primop.Name() == "packageAddress" {
			return module.constantVars[binder.InputVariable(0)], offset
		}
		pointerOffset, isKnown := literalPointerOffset(binder)
		if !isKnown {
			break
		}
		offset += pointerOffset
		pointer = binder.Inputs[0]
	}
	return nil, 0
}

// Makes 'special', a copy of 'callee' with its values built in, and adds it
// to module.procs.  The parameters that the copy doesn't use, which include
// those whose values are built in, are removed, except for a method's
// receiver, whose place in the call is fixed.  Returns false, with nothing
// made, if the copy's loops are no smaller than the callee's.
func (module *moduleT) makeSpecialCopy(callee *cps.VariableT, special *specialCopyT) bool {
	specializable := module.specializable[callee]
	proc := specializable.copyProc()
	params := proc.Outputs[1:]

	binding := front.PackageBinding(callee)
	description := describeValues(params, specializable.inputs, special.values)

	for i, input := range specializable.inputs {
		value := special.values[i]
		if value == nil {
			continue
		}
		param := params[input.param]
		if !input.isRead {
			cps.Substitute(param, value, false)
			continue
		}
		visitKnownReads(param, 0, func(read *cps.CallNodeT, offset int) {
			if offset == input.offset && readType(read) == input.typ {
				replaceRead(read, cps.CopyLiteralNode(value))
			}
		})
	}
	front.SimplifyTopLevel(proc)

	size := findLoops(proc)
	isKept := size < specializable.loopSize
	if module.debug.Contains("specialize") {
		fmt.Printf("%s:%s, loops %d -> %d, kept %t\n",
			binding.Name, description, specializable.loopSize, size, isKept)
	}
	if !isKept {
		cps.Erase(proc)
		return false
	}

	kept := []*cps.VariableT{proc.Outputs[0]}
	special.dropped = util.NewSet[int]()
	for i, param := range params {
		if len(param.Refs) == 0 && !(i == 0 && front.IsMethod(callee)) {
			cps.EraseVariable(param)
			special.dropped.Add(i)
		} else {
			kept = append(kept, param)
		}
	}
	proc.Outputs = kept

	// The name has parentheses so that it isn't one from the source.  It is
	// also the copy's symbol (see procSymbol).
	module.specialCount += 1
	name := fmt.Sprintf("%s(%d)", binding.Name, module.specialCount)
	proc.Name = name
	special.vart = cps.MakeVariable(name, callee.Type)
	special.vart.Flags[cps.PackageFlag] = &front.PackageBindingT{
		Path: module.packagePath,
		Name: name,
		Kind: binding.Kind,
	}
	module.procs = append(module.procs, cps.PackageProcT{Var: special.vart, Val: proc})
	return true
}

// The values built in to a copy, for -show, such as ' stride=1 shape[8]=5',
// where 8 is an offset in bytes.
func describeValues(params []*cps.VariableT, inputs []inputPlaceT, values []*cps.LiteralNodeT) string {
	result := ""
	for i, input := range inputs {
		if values[i] == nil {
			continue
		}
		place := params[input.param].Name
		if input.isRead {
			place += fmt.Sprintf("[%d]", input.offset)
		}
		result += fmt.Sprintf(" %s=%s", place, values[i])
	}
	return result
}

// Changes 'call', a call to the procedure that 'special' is a copy of, to
// call the copy, without the arguments that it doesn't have.
func (special *specialCopyT) redirect(call *cps.CallNodeT) {
	cps.ReplaceInput(call.Inputs[call.CalledArg()], cps.MakeReferenceNode(special.vart))
	start := call.ArgumentStart()
	for i := len(call.Inputs) - 1; start <= i; i-- {
		if special.dropped.Contains(i - start) {
			dropInput(call, i)
		}
	}
}
