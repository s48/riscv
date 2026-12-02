// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package main

import (
	"debug/elf"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/s48/riscv/compiler"
	"github.com/s48/riscv/emulator"
)

// An allocation profile of the device's run: the bytes allocated, by
// the function that asked for them and by kind, over the whole run and
// in the event that allocated the most.  An event ends at each call to
// the collector.
//
// All heap allocation is done by the runtime library's routines (see
// allocatingRoutines), so the profile hooks their entry points.  Each
// routine's allocation is the growth of the heap pointer from its entry
// to the next hooked entry, which is charged to the routine's caller,
// found from the return address.

// The routines that allocate, and the kind of allocation each makes.
// allocateObject's are divided further by their descriptors (see
// objectKind).
var allocatingRoutines = map[string]string{
	"allocateObject": "object",
	"allocateArray":  "made array",
	"appendElements": "append",
	"appendSpread":   "append",
	"sliceToArray":   "[N]T(s)",
	"concatStrings":  "string +",
}

// The bytes allocated by each function and kind.
type allocationsT map[[2]string]uint64

type profilerT struct {
	symbols []elf.Symbol // functions, in order of address
	// The routine call whose allocation is not yet known: its function,
	// kind, and the heap pointer at its entry.
	pending       bool
	pendingKey    [2]string
	pendingHeap   uint64
	total         allocationsT
	event         allocationsT
	largestEvent  allocationsT
	largestTotal  uint64
	events        int
	largestNumber int
}

// Hooks the allocating routines and the collector in 'cpu', whose
// program is in the executable 'file'.
func newProfiler(cpu *emulator.CpuT, file string) (*profilerT, error) {
	executable, err := elf.Open(file)
	if err != nil {
		return nil, err
	}
	defer executable.Close()
	all, err := executable.Symbols()
	if err != nil {
		return nil, err
	}
	profiler := &profilerT{total: allocationsT{}, event: allocationsT{}}
	cpu.Hooks = map[uint64]func(*emulator.CpuT){}
	const prefix = "github.com/s48/riscv/compiler/runtime."
	for _, symbol := range all {
		if elf.ST_TYPE(symbol.Info) != elf.STT_FUNC {
			continue
		}
		profiler.symbols = append(profiler.symbols, symbol)
		name, isRuntime := strings.CutPrefix(symbol.Name, prefix)
		if !isRuntime {
			continue
		}
		kind, allocates := allocatingRoutines[name]
		if allocates {
			cpu.Hooks[symbol.Value] = func(cpu *emulator.CpuT) { profiler.enterRoutine(cpu, name, kind) }
		} else if name == "Collect" {
			cpu.Hooks[symbol.Value] = profiler.enterCollector
		}
	}
	sort.Slice(profiler.symbols, func(i, j int) bool { return profiler.symbols[i].Value < profiler.symbols[j].Value })
	return profiler, nil
}

func heapPointer(cpu *emulator.CpuT) uint64 {
	return cpu.ReadDoubleWord(cpu.Registers[compiler.ThreadRegister] + compiler.ThreadHeapPointer)
}

// Charges the pending routine call with what it allocated, the growth
// of the heap pointer since.
func (profiler *profilerT) settle(cpu *emulator.CpuT) {
	if profiler.pending {
		bytes := heapPointer(cpu) - profiler.pendingHeap
		profiler.total[profiler.pendingKey] += bytes
		profiler.event[profiler.pendingKey] += bytes
		profiler.pending = false
	}
}

func (profiler *profilerT) enterRoutine(cpu *emulator.CpuT, routine string, kind string) {
	profiler.settle(cpu)
	if routine == "allocateObject" {
		kind = objectKind(cpu, cpu.Registers[emulator.Arg1])
	}
	caller := cpu.Registers[1] // ra
	profiler.pending = true
	profiler.pendingKey = [2]string{profiler.function(caller), kind}
	profiler.pendingHeap = heapPointer(cpu)
}

// Ends an event.
func (profiler *profilerT) enterCollector(cpu *emulator.CpuT) {
	profiler.settle(cpu)
	profiler.endEvent()
}

func (profiler *profilerT) endEvent() {
	profiler.events++
	total := sum(profiler.event)
	if profiler.largestTotal < total {
		profiler.largestTotal = total
		profiler.largestEvent = profiler.event
		profiler.largestNumber = profiler.events
	}
	profiler.event = allocationsT{}
}

// The kind of an object that allocateObject makes, from its descriptor:
// slice and string records are told apart from other objects, which
// include aggregate locals, copies, new and closures.
func objectKind(cpu *emulator.CpuT, descriptor uint64) string {
	elemSize := cpu.ReadDoubleWord(descriptor)
	count := cpu.ReadDoubleWord(descriptor + 8)
	pointers := cpu.ReadDoubleWord(descriptor + 16)
	if count == 1 && pointers == 1 && cpu.ReadDoubleWord(descriptor+24) == 0 {
		switch elemSize {
		case 24:
			return "slice record"
		case 16:
			return "string record"
		}
	}
	return "other object"
}

// The name of the function containing 'address', without its package's
// module path.
func (profiler *profilerT) function(address uint64) string {
	i := sort.Search(len(profiler.symbols), func(i int) bool { return address < profiler.symbols[i].Value })
	if i == 0 {
		return fmt.Sprintf("%X", address)
	}
	name := profiler.symbols[i-1].Name
	for _, prefix := range []string{"github.com/s48/tls/", "github.com/s48/riscv/compiler/"} {
		name = strings.TrimPrefix(name, prefix)
	}
	return name
}

func sum(allocations allocationsT) uint64 {
	total := uint64(0)
	for _, bytes := range allocations {
		total += bytes
	}
	return total
}

// Prints the profile: by kind and by function, for the whole run and
// for the event that allocated the most.
func (profiler *profilerT) report(cpu *emulator.CpuT, role string) {
	profiler.settle(cpu)
	if 0 < len(profiler.event) {
		profiler.endEvent()
	}
	fmt.Printf("\nAllocation profile, device as %s: %d events\n", role, profiler.events)
	printAllocations("whole run", profiler.total)
	printAllocations(fmt.Sprintf("largest event, number %d", profiler.largestNumber), profiler.largestEvent)
}

func printAllocations(title string, allocations allocationsT) {
	total := sum(allocations)
	fmt.Printf("\n  %s: %d bytes\n", title, total)
	byKind := map[string]uint64{}
	byFunction := map[string]uint64{}
	for key, bytes := range allocations {
		byFunction[key[0]] += bytes
		byKind[key[1]] += bytes
	}
	fmt.Printf("    by kind:\n")
	printLargest(byKind, total, len(byKind))
	fmt.Printf("    by function (the largest 15):\n")
	printLargest(byFunction, total, 15)
	fmt.Printf("    by function and kind (the largest 15):\n")
	byBoth := map[string]uint64{}
	for key, bytes := range allocations {
		byBoth[key[0]+" ("+key[1]+")"] = bytes
	}
	printLargest(byBoth, total, 15)
}

func printLargest(amounts map[string]uint64, total uint64, count int) {
	names := []string{}
	for name := range amounts {
		names = append(names, name)
	}
	slices.SortFunc(names, func(x, y string) int {
		if amounts[x] != amounts[y] {
			if amounts[y] < amounts[x] {
				return -1
			}
			return 1
		}
		return strings.Compare(x, y)
	})
	for _, name := range names[:min(count, len(names))] {
		fmt.Printf("      %9d  %5.1f%%  %s\n", amounts[name], 100*float64(amounts[name])/float64(max(total, 1)), name)
	}
}
