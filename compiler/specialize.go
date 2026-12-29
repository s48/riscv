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
	"go/token"
	"slices"
	"strings"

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
// building in, the size of its loops (see loopSize), and how to make a copy
// of it.  'template' is for the packages compiled later, and is nil if the
// procedure is another package's or if later packages can't specialize it.
type specializableT struct {
	inputs   []inputPlaceT
	loopSize int
	copyProc func() *cps.CallNodeT
	template []cps.NodeTemplateT
}

// A copy of a procedure: the variable it is bound to, the values built in
// to it, as valuesKey has them, and which of the original's parameters it
// doesn't have, as it doesn't use them.
type specialCopyT struct {
	vart    *cps.VariableT
	key     string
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
		inputs := loopInputs(val)
		if len(inputs) == 0 {
			continue
		}
		specializable := &specializableT{
			inputs:   inputs,
			loopSize: loopSize(val),
			copyProc: func() *cps.CallNodeT { return cps.CopyNodeTree(val).(*cps.CallNodeT) },
		}
		if isImported && canTemplate(proc) {
			specializable.template = cps.MakeTemplate(val, module.fileSet)
		}
		module.specializable[proc.Var] = specializable
	}
}

// The inputs of 'proc' that are used in one of its loops, or that a value
// used in one is computed from.
func loopInputs(proc *cps.CallNodeT) []inputPlaceT {
	inLoop := callsInLoops(proc)
	if len(inLoop) == 0 {
		return nil
	}
	inputs := []inputPlaceT{}
	for i, param := range proc.Outputs[1:] {
		typ, isAtomic := param.Type.(*atomicTypeT)
		if isAtomic {
			if reachesLoop(param, inLoop) {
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
			if !slices.Contains(inputs, input) && reachesLoop(read.Outputs[0], inLoop) {
				inputs = append(inputs, input)
			}
		})
	}
	return inputs
}

// The calls in the loops of 'proc' and of the procedures in it.
func callsInLoops(proc *cps.CallNodeT) util.SetT[*cps.CallNodeT] {
	inLoop := util.NewSet[*cps.CallNodeT]()
	for _, lambda := range cps.AllLambdas(proc) {
		if lambda.CallType != cps.ProcLambda {
			continue
		}
		blocks, _ := cps.FindLoopBlocks(lambda, cps.MakeLoopBlock)
		for _, block := range blocks {
			block.Start.Block = nil
			if block.LoopDepth == 0 {
				continue
			}
			for call := block.Start; ; call = call.Next[0] {
				inLoop.Add(call)
				if call == block.End {
					break
				}
			}
		}
	}
	return inLoop
}

// The size of the loops in 'proc', as the number of calls in them.  A call
// in nested loops is counted once, as only whether specializing makes the
// loops smaller matters, and not by how much.
func loopSize(proc *cps.CallNodeT) int {
	return len(callsInLoops(proc))
}

// Whether 'vart', or something computed from it, is used by one of the
// calls 'inLoop', other than as the length for a bounds check.  What is
// read through a pointer, or returned by a procedure, is not computed from
// it, as knowing the one doesn't give the other.
func reachesLoop(vart *cps.VariableT, inLoop util.SetT[*cps.CallNodeT]) bool {
	return reachesLoopUnseen(vart, inLoop, util.NewSet[*cps.VariableT]())
}

// As reachesLoop, except that it is false if 'vart' is in 'seen', which has
// the variables already looked at, so that a value that is computed from
// another in many ways is looked at once.
func reachesLoopUnseen(
	vart *cps.VariableT,
	inLoop util.SetT[*cps.CallNodeT],
	seen util.SetT[*cps.VariableT],
) bool {
	if seen.Contains(vart) {
		return false
	}
	seen.Add(vart)
	for _, ref := range vart.Refs {
		call := ref.Parent()
		if isCheckedLength(ref) {
			continue
		}
		if inLoop.Contains(call) {
			return true
		}
		if len(call.Next) == 1 && call.SideEffects()&^cps.MayTrap == 0 {
			for _, output := range call.Outputs {
				if reachesLoopUnseen(output, inLoop, seen) {
					return true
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
	copies := map[*cps.VariableT][]*specialCopyT{}
	for next := 0; next < len(module.procs); {
		callees, calls := module.specializableCalls(module.procs[next:])
		next = len(module.procs)
		for _, callee := range callees {
			made := module.specializeCallee(callee, calls[callee], copies)
			module.procs = append(module.procs, made...)
		}
	}
	module.simplifyChanged()
}

// The specializable procedures that 'procs' call, in the order that the
// calls are found, and the calls to each.
func (module *moduleT) specializableCalls(
	procs []cps.PackageProcT,
) ([]*cps.VariableT, map[*cps.VariableT][]*cps.CallNodeT) {
	callees := []*cps.VariableT{}
	calls := map[*cps.VariableT][]*cps.CallNodeT{}
	for _, proc := range procs {
		cps.WalkCalls(proc.Val, func(call *cps.CallNodeT) {
			if !call.IsProcCall() {
				return
			}
			callee := call.InputVariable(call.CalledArg())
			if callee == nil || module.specializable[callee] == nil {
				return
			}
			if calls[callee] == nil {
				callees = append(callees, callee)
			}
			calls[callee] = append(calls[callee], call)
		})
	}
	return callees, calls
}

// Changes those of 'calls', calls to 'callee', that pass known values to
// call copies of it, if the values make its loops smaller.  'copies' has
// the copies made so far, by the variables of the procedures they are
// copies of.  Returns the copies made here.
func (module *moduleT) specializeCallee(
	callee *cps.VariableT,
	calls []*cps.CallNodeT,
	copies map[*cps.VariableT][]*specialCopyT,
) []cps.PackageProcT {
	inputs := module.specializable[callee].inputs
	made := []cps.PackageProcT{}

	// The calls that have no copy yet, by the values they pass.
	groups := map[string][]*cps.CallNodeT{}
	values := map[string][]*cps.LiteralNodeT{}
	keys := []string{}
	for _, call := range calls {
		known := module.knownInputs(call, inputs)
		key := valuesKey(known)
		if !slices.ContainsFunc(known, isKnown) {
			continue
		}
		i := slices.IndexFunc(copies[callee], func(special *specialCopyT) bool { return special.key == key })
		if 0 <= i {
			copies[callee][i].redirect(call)
			continue
		}
		if groups[key] == nil {
			keys = append(keys, key)
			values[key] = known
		}
		groups[key] = append(groups[key], call)
	}

	room := maxSpecialCopies - len(copies[callee])
	if room < len(keys) {
		if room == 0 {
			return made
		}
		shared := values[keys[0]]
		all := []*cps.CallNodeT{}
		for _, key := range keys {
			shared = sharedValues(shared, values[key])
			all = append(all, groups[key]...)
		}
		if !slices.ContainsFunc(shared, isKnown) {
			if module.debug.Contains("specialize") {
				fmt.Printf("%s: %d sets of values, which agree on nothing\n",
					front.PackageBinding(callee).Name, len(keys))
			}
			return made
		}
		key := valuesKey(shared)
		keys = []string{key}
		values[key] = shared
		groups[key] = all
	}
	for _, key := range keys {
		special, proc := module.makeSpecialCopy(callee, values[key])
		if special == nil {
			continue
		}
		copies[callee] = append(copies[callee], special)
		made = append(made, proc)
		for _, call := range groups[key] {
			special.redirect(call)
		}
	}
	return made
}

func isKnown(value *cps.LiteralNodeT) bool {
	return value != nil
}

// A string that is the same for the same values, each of which is nil if
// it isn't known.
func valuesKey(values []*cps.LiteralNodeT) string {
	strs := make([]string, len(values))
	for i, value := range values {
		if value == nil {
			strs[i] = "?"
		} else {
			strs[i] = value.String()
		}
	}
	return strings.Join(strs, " ")
}

// Those of the values 'x' that are the same in 'y', with nil for the
// others.
func sharedValues(x []*cps.LiteralNodeT, y []*cps.LiteralNodeT) []*cps.LiteralNodeT {
	shared := make([]*cps.LiteralNodeT, len(x))
	for i := range x {
		if x[i] != nil && y[i] != nil && x[i].String() == y[i].String() {
			shared[i] = x[i]
		}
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

// Makes a copy of 'callee' with 'values' built in, which are the values of
// its specializable inputs, or nil for those that aren't.  The parameters
// that the copy doesn't use, which include those whose values are built in,
// are removed, except for a method's receiver, whose place in the call is
// fixed.  Returns nil for the copy if its loops are no smaller than the
// callee's.
func (module *moduleT) makeSpecialCopy(
	callee *cps.VariableT,
	values []*cps.LiteralNodeT,
) (*specialCopyT, cps.PackageProcT) {
	specializable := module.specializable[callee]
	proc := specializable.copyProc()
	params := proc.Outputs[1:]

	binding := front.PackageBinding(callee)
	description := describeValues(params, specializable.inputs, values)

	for i, input := range specializable.inputs {
		if values[i] == nil {
			continue
		}
		param := params[input.param]
		if !input.isRead {
			cps.Substitute(param, values[i], false)
			continue
		}
		visitKnownReads(param, 0, func(read *cps.CallNodeT, offset int) {
			if offset == input.offset && readType(read) == input.typ {
				replaceRead(read, cps.CopyLiteralNode(values[i]))
			}
		})
	}
	front.SimplifyTopLevel(proc)

	size := loopSize(proc)
	isKept := size < specializable.loopSize
	if module.debug.Contains("specialize") {
		fmt.Printf("%s:%s, loops %d -> %d, kept %t\n",
			binding.Name, description, specializable.loopSize, size, isKept)
	}
	if !isKept {
		cps.Erase(proc)
		return nil, cps.PackageProcT{}
	}

	kept := []*cps.VariableT{proc.Outputs[0]}
	dropped := util.NewSet[int]()
	for i, param := range params {
		if len(param.Refs) == 0 && !(i == 0 && front.IsMethod(callee)) {
			cps.EraseVariable(param)
			dropped.Add(i)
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
	vart := cps.MakeVariable(name, callee.Type)
	vart.Flags[cps.PackageFlag] = &front.PackageBindingT{
		Path: module.packagePath,
		Name: name,
		Kind: binding.Kind,
	}
	return &specialCopyT{vart: vart, key: valuesKey(values), dropped: dropped},
		cps.PackageProcT{Var: vart, Val: proc}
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

// Erases those of the package's procedures that nothing refers to any
// more, as all of the calls to them now call copies.  Those in 'keep' and
// the exported ones are kept.
func (module *moduleT) eraseUnreferenced(keep []*cps.VariableT) {
	for {
		kept := []cps.PackageProcT{}
		for _, proc := range module.procs {
			if len(proc.Var.Refs) == 0 && !slices.Contains(keep, proc.Var) && !token.IsExported(proc.Var.Name) {
				cps.Erase(proc.Val)
			} else {
				kept = append(kept, proc)
			}
		}
		if len(kept) == len(module.procs) {
			return
		}
		module.procs = kept
	}
}
