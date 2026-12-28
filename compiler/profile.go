// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"bufio"
	"bytes"
	"debug/elf"
	"encoding/binary"
	"flag"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"

	"github.com/s48/riscv/emulator"
	"github.com/s48/transform/cps"
	"github.com/s48/transform/util"
)

// Using a profile of a run in the emulator: the number of times that each
// basic block was executed, which is found just before register
// allocation, and passed to it and to the assembler (see
// cps.SetBlockCounts).
//
// The emulator counts only the conditional branches, how many times each
// was executed and how many times it was taken, and the calls, how many
// times each address was called.  The blocks' counts follow from these
// and the procedures' control flow (see findCounts).
//
// The executable has a profile map, in the section
// emulator.ProfileMapSection, which the emulator copies into the profiles
// of its runs.  For each module the map has, for each procedure that is
// compiled separately, a checksum of the procedure's basic blocks as they
// are when the counts are attached and the addresses that a call enters
// it at, and, for each block that ends with a conditional, the address
// of the conditional's branch and which of the conditional's next calls
// the branch goes to when it is taken.
//
// A procedure is entered by a call to its code, or, for a method, to its
// method-value entry point just before its code, which goes on into it,
// or to a forwarder, which jumps to it (see forwarderCode).
//
// A profile can only be used by a build of the same sources, compiled
// with the same flags, as that compiles each module to the same calls,
// with the same ids, up to where the counts are attached.  A procedure
// whose checksum is not the one in the map gets no counts.
//
// The map starts with the address of the code, as eight bytes, which the
// linker fills in, followed by lines of text, which have the offsets
// from there:
//
//	module <package path>
//	proc <id of the procedure's lambda> <checksum, in hex>
//	entry <id of the procedure's lambda> <offset>
//	branch <id of the block's first call> <branch offset> <taken next>
//
// The proc, entry, and branch lines are for the module named on the
// module line before them.

// The profile to use, if any, as -profile gives it.  Its layout changes
// the code's size.
var ProfileFile = flag.String("profile", "",
	"Attach the block counts in this profile, from a run of a build of the same sources, before register allocation.")

// The checksum of the basic blocks of the procedure whose lambda has the
// id 'id', in its module.
type procChecksumT struct {
	id       int
	checksum uint64
}

// An address that a call enters the procedure whose lambda has the id
// 'id' at, as an offset in instructions from the start of its module's
// code.
type procEntryT struct {
	id     int
	offset int
}

// A forwarder, at 'offset' in instructions from the start of its
// module's code, and the symbol of the method that it jumps to.
type forwarderTargetT struct {
	offset int
	method string
}

// Where the branch of a conditional is in its module: the id of the
// first call of the block that ends with the conditional, the offset of
// the branch, in instructions from the start of the module's code, and
// the index of the conditional's next call that is reached when the
// branch is taken.
type branchPlaceT struct {
	id        int
	branch    int
	takenNext int
}

// The counts, from a profile, for a block that ends with a conditional:
// the number of times that the block was executed and the number of
// times that each of the conditional's next calls was reached.
type branchCountsT struct {
	executed  uint64
	nextCount [2]uint64
}

// What the profile has for a module: the checksums of its procedures and
// the number of times that each was called, by the ids of their lambdas,
// and the counts of the blocks that end with conditionals, by the ids of
// their first calls.
type moduleProfileT struct {
	checksums map[int]uint64
	calls     map[int]uint64
	branches  map[int]branchCountsT
}

// The profile that the -profile flag names, by the modules' package
// paths, or nil if there is none.  CompileModule reads it.
var programProfile map[string]*moduleProfileT

// Reads the profile in 'filename', which the emulator wrote, and gets
// the counts of the modules' conditionals from it, using its profile map.
func readProgramProfile(filename string) map[string]*moduleProfileT {
	profile, err := emulator.ReadProfile(filename)
	if err != nil {
		panicf("%s", err)
	}
	if len(profile.Map) < 8 {
		panicf("the profile %s has no profile map", filename)
	}
	base := binary.LittleEndian.Uint64(profile.Map)
	number := func(field string) int {
		value, err := strconv.Atoi(field)
		if err != nil {
			panicf("bad number in the profile map of %s: %s", filename, err)
		}
		return value
	}
	result := map[string]*moduleProfileT{}
	var module *moduleProfileT
	scanner := bufio.NewScanner(bytes.NewReader(profile.Map[8:]))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		switch {
		case len(fields) == 2 && fields[0] == "module":
			module = &moduleProfileT{
				checksums: map[int]uint64{},
				calls:     map[int]uint64{},
				branches:  map[int]branchCountsT{},
			}
			result[fields[1]] = module
		case len(fields) == 3 && fields[0] == "proc" && module != nil:
			checksum, err := strconv.ParseUint(fields[2], 16, 64)
			if err != nil {
				panicf("bad checksum in the profile map of %s: %s", filename, err)
			}
			module.checksums[number(fields[1])] = checksum
		case len(fields) == 3 && fields[0] == "entry" && module != nil:
			module.calls[number(fields[1])] += profile.Calls[base+uint64(number(fields[2]))]
		case len(fields) == 4 && fields[0] == "branch" && module != nil:
			branch := profile.Branches[base+uint64(number(fields[2]))]
			taken := number(fields[3])
			counts := branchCountsT{executed: branch.Executed}
			counts.nextCount[taken] = branch.Taken
			counts.nextCount[1-taken] = branch.Executed - branch.Taken
			module.branches[number(fields[1])] = counts
		default:
			panicf("bad line in the profile map of %s: '%s'", filename, scanner.Text())
		}
	}
	return result
}

// Computes the checksums of 'procs', the procedures of a package
// procedure, as they are just before register allocation, and returns
// the counts of their blocks that the profile has, if there is one, by
// the blocks' first calls.
func (module *moduleT) profileProcs(procs []*cps.CallNodeT) cps.BlockCountsT {
	moduleProfile := programProfile[module.packagePath]
	counts := cps.BlockCountsT{}
	for _, proc := range procs {
		blocks := cps.FindBasicBlocks(proc, cps.MakeBlock)
		checksum := blocksChecksum(blocks)
		module.procChecksums = append(module.procChecksums, procChecksumT{proc.Id, checksum})
		if moduleProfile != nil {
			expected, found := moduleProfile.checksums[proc.Id]
			if found && expected == checksum {
				findCounts(blocks, moduleProfile, counts)
			}
		}
		if module.debug.Contains("profile") {
			printCounts(proc, blocks, counts)
		}
		for _, block := range blocks {
			block.Start.Block = nil
		}
	}
	return counts
}

// A checksum of the structure of 'blocks': the ids of each block's first
// and last calls, the last call's primop, and the ids of the first calls
// of the blocks that it goes to.
func blocksChecksum(blocks []*cps.BlockT) uint64 {
	hash := fnv.New64a()
	for _, block := range blocks {
		fmt.Fprintf(hash, "%d %d %s", block.Start.Id, block.End.Id, block.End.Primop.Name())
		for _, next := range block.Next {
			fmt.Fprintf(hash, " %d", next.Start.Id)
		}
		fmt.Fprintf(hash, ";")
	}
	return hash.Sum64()
}

// Adds the counts of 'blocks', the blocks of a procedure, the first being
// its entry, to 'result', by their first calls, from 'moduleProfile'.
//
// The counts of a block that ends with a conditional and of the
// conditional's next calls are those of the conditional's branch.  The
// entry is executed as many times as the procedure is called.  Every
// other block is entered by jumps, and is executed as many times as the
// blocks that jump to it.
func findCounts(blocks []*cps.BlockT, moduleProfile *moduleProfileT, result cps.BlockCountsT) {
	// The counts from the branches.
	measured := map[*cps.BlockT]uint64{}
	for _, block := range blocks {
		counts, found := moduleProfile.branches[block.Start.Id]
		if found && len(block.Next) == 2 {
			measured[block] = counts.executed
			for i, next := range block.Next {
				measured[next] = counts.nextCount[i]
			}
		}
	}
	entry := blocks[0]
	_, found := measured[entry]
	if !found {
		measured[entry] = moduleProfile.calls[entry.Start.Id]
	}
	// The counts of the other blocks, and whether they can be found.  A
	// block that is reached only from blocks that jump to one another,
	// which would loop forever, can't be.
	counts := map[*cps.BlockT]uint64{}
	unknown := util.NewSet[*cps.BlockT]()
	visiting := util.NewSet[*cps.BlockT]()
	var countOf func(block *cps.BlockT) (uint64, bool)
	countOf = func(block *cps.BlockT) (uint64, bool) {
		count, found := measured[block]
		if found {
			return count, true
		}
		count, found = counts[block]
		if found {
			return count, true
		}
		if unknown.Contains(block) || visiting.Contains(block) {
			return 0, false
		}
		visiting.Add(block)
		// The sum of the counts of the blocks that jump to 'block'.
		found = 0 < len(block.Previous)
		for _, previous := range block.Previous {
			if previous.End.Primop.Name() != "jump" {
				found = false
				break
			}
			previousCount, previousFound := countOf(previous)
			if !previousFound {
				found = false
				break
			}
			count += previousCount
		}
		visiting.Remove(block)
		if found {
			counts[block] = count
		} else {
			unknown.Add(block)
		}
		return count, found
	}
	for _, block := range blocks {
		count, found := countOf(block)
		if found {
			result[block.Start] = count
		}
	}
}

// Prints the count of each of 'blocks', the blocks of 'proc', from
// 'counts', or '?' for one that has none.
func printCounts(proc *cps.CallNodeT, blocks []*cps.BlockT, counts cps.BlockCountsT) {
	fmt.Printf("%s_%d block counts:\n", proc.Name, proc.Id)
	for _, block := range blocks {
		start := block.Start
		count := "?"
		blockCount, found := counts[start]
		if found {
			count = strconv.FormatUint(blockCount, 10)
		}
		fmt.Printf("  %s_%d %s\n", start.Name, start.Id, count)
	}
}

// Adds the section emulator.ProfileMapSection to the object, for
// 'modules', whose code is in .text at the offsets in textOffsets.
func (object *objectBuilderT) addProfileMap(modules []*moduleObjectT) {
	// The procedures that the forwarders jump to, by their symbols: their
	// modules and the ids of their lambdas.
	type procT struct {
		module *moduleObjectT
		id     int
	}
	procs := map[string]procT{}
	for _, module := range modules {
		ids := map[int]int{} // by entry offset
		for _, entry := range module.procEntries {
			ids[entry.offset] = entry.id
		}
		for _, proc := range module.procs {
			id, found := ids[proc.offset]
			if found {
				procs[proc.symbol] = procT{module, id}
			}
		}
	}
	// The forwarders as entries of the procedures that they jump to, by the
	// modules of those procedures, with offsets in bytes from the start of
	// .text.
	forwarderEntries := map[*moduleObjectT][]procEntryT{}
	for _, module := range modules {
		for _, forwarder := range module.forwarderTargets {
			proc, found := procs[forwarder.method]
			if found {
				offset := object.textOffsets[module] + forwarder.offset*4
				forwarderEntries[proc.module] = append(forwarderEntries[proc.module], procEntryT{proc.id, offset})
			}
		}
	}
	var text strings.Builder
	for _, module := range modules {
		if len(module.procChecksums) == 0 {
			continue
		}
		base := object.textOffsets[module]
		fmt.Fprintf(&text, "module %s\n", module.packagePath)
		for _, proc := range module.procChecksums {
			fmt.Fprintf(&text, "proc %d %x\n", proc.id, proc.checksum)
		}
		for _, entry := range module.procEntries {
			fmt.Fprintf(&text, "entry %d %d\n", entry.id, base+entry.offset*4)
		}
		for _, entry := range forwarderEntries[module] {
			fmt.Fprintf(&text, "entry %d %d\n", entry.id, entry.offset)
		}
		for _, place := range module.branchPlaces {
			fmt.Fprintf(&text, "branch %d %d %d\n", place.id, base+place.branch*4, place.takenNext)
		}
	}
	object.contents.AddSection(&emulator.ObjectSectionT{
		Name: emulator.ProfileMapSection,
		Data: append(make([]byte, 8), text.String()...),
		Relocs: []*emulator.RelocT{
			{Offset: 0, Type: elf.R_RISCV_64, Symbol: ".text"},
		},
	})
}
