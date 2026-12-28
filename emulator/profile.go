// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package emulator

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// Profiling a run: counting how many times each conditional branch in
// the program's space is executed and how many times it is taken, and
// how many times each address in it is called, by a jal or jalr that
// saves the return address.  Given the program's control flow, how many
// times every other instruction is executed follows from these.
// WriteProfile puts the counts in a file, along with the executable's
// ProfileMapSection, which the emulator copies without reading.  That
// section is for whatever made the executable, which can use it to
// relate the addresses to its own code.
//
// The file is the bytes of profileMagic, the length of the map section
// and its bytes, the number of branches that were executed, and then,
// for each of those, in order of address, the difference between its
// address and that of the one before it (the first one's is from zero),
// the number of times that it was executed, and the number of times
// that it was taken.  Then comes the number of addresses that were
// called, and, for each of those, in order of address, the difference
// from the one before it, as for the branches, and the number of times
// that it was called.  The numbers are unsigned varints, as
// encoding/binary writes them.

// The name of the executable's section that WriteProfile copies into the
// profile, if the executable has one.
const ProfileMapSection = ".profile_map"

const profileMagic = "riscv profile 1\n"

// The branches' and calls' counts, by (address - MemoryStart) / 4.
type profileT struct {
	executed []uint64
	taken    []uint64
	calls    []uint64
}

// The counts for one conditional branch in a profile: the number of
// times that it was executed, and the number of times that it was taken.
type BranchCountsT struct {
	Executed uint64
	Taken    uint64
}

// What ReadProfile reads from a profile: the executable's
// ProfileMapSection, nil if it had none, the counts of the branches that
// were executed, by address, and the number of times that each address
// that was called was called.
type ProfileT struct {
	Map      []byte
	Branches map[uint64]BranchCountsT
	Calls    map[uint64]uint64
}

// Starts counting the conditional branches that the CPU executes, and
// the calls, from zero.
func (cpu *CpuT) StartProfiling() {
	size := (ProgramLimit - MemoryStart) / 4
	cpu.profile = &profileT{
		executed: make([]uint64, size),
		taken:    make([]uint64, size),
		calls:    make([]uint64, size),
	}
}

// The index of the instruction at 'address' in the profile's counts, and
// whether there is one, as only the program's space is profiled.
func profileIndex(address uint64) (uint64, bool) {
	if MemoryStart <= address && address < ProgramLimit {
		return (address - MemoryStart) / 4, true
	}
	return 0, false
}

// Counts the conditional branch at the pc, which is executed and, if
// 'taken', taken.
func (cpu *CpuT) countBranch(taken bool) {
	index, found := profileIndex(cpu.Pc)
	if found {
		cpu.profile.executed[index] += 1
		if taken {
			cpu.profile.taken[index] += 1
		}
	}
}

// Counts a call to the pc, if 'inst', the jal or jalr that went there,
// saved the return address.
func (cpu *CpuT) countCall(inst uint32) {
	if (inst>>7)&0x1F == 0 {
		return
	}
	index, found := profileIndex(cpu.Pc)
	if found {
		cpu.profile.calls[index] += 1
	}
}

// Writes the counts since StartProfiling, and the executable's
// ProfileMapSection, to 'filename'.
func (cpu *CpuT) WriteProfile(filename string) error {
	if cpu.profile == nil {
		return fmt.Errorf("WriteProfile: the CPU is not profiling")
	}
	file, err := os.Create(filename)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	writer.WriteString(profileMagic)
	writeUvarint := func(value uint64) {
		writer.Write(binary.AppendUvarint(nil, value))
	}
	writeUvarint(uint64(len(cpu.profileMap)))
	writer.Write(cpu.profileMap)
	// Writes the number of the addresses whose 'counts' are not zero and,
	// for each of those, the difference from the one before it and then
	// what 'write' writes for its index.
	writeTable := func(counts []uint64, write func(i int)) {
		count := 0
		for _, value := range counts {
			if value != 0 {
				count += 1
			}
		}
		writeUvarint(uint64(count))
		last := uint64(0)
		for i, value := range counts {
			if value == 0 {
				continue
			}
			address := MemoryStart + uint64(i)*4
			writeUvarint(address - last)
			write(i)
			last = address
		}
	}
	profile := cpu.profile
	writeTable(profile.executed, func(i int) {
		writeUvarint(profile.executed[i])
		writeUvarint(profile.taken[i])
	})
	writeTable(profile.calls, func(i int) {
		writeUvarint(profile.calls[i])
	})
	err = writer.Flush()
	if err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// Reads the profile that WriteProfile wrote to 'filename'.
func ReadProfile(filename string) (*ProfileT, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	magic := make([]byte, len(profileMagic))
	_, err = io.ReadFull(reader, magic)
	if err != nil || string(magic) != profileMagic {
		return nil, fmt.Errorf("%s is not a profile", filename)
	}
	// Stops at the first error, which is then returned.
	readUvarint := func() uint64 {
		if err != nil {
			return 0
		}
		var value uint64
		value, err = binary.ReadUvarint(reader)
		return value
	}
	mapSize := readUvarint()
	var profileMap []byte
	if err == nil && 0 < mapSize {
		profileMap = make([]byte, mapSize)
		_, err = io.ReadFull(reader, profileMap)
	}
	// Reads a table that writeTable wrote, calling 'read' to read what is
	// there for each address.
	readTable := func(read func(address uint64)) {
		count := readUvarint()
		address := uint64(0)
		for range count {
			address += readUvarint()
			if err != nil {
				return
			}
			read(address)
		}
	}
	branches := map[uint64]BranchCountsT{}
	readTable(func(address uint64) {
		executed := readUvarint()
		taken := readUvarint()
		branches[address] = BranchCountsT{Executed: executed, Taken: taken}
	})
	calls := map[uint64]uint64{}
	readTable(func(address uint64) {
		calls[address] = readUvarint()
	})
	if err != nil {
		return nil, fmt.Errorf("reading the profile %s: %w", filename, err)
	}
	return &ProfileT{Map: profileMap, Branches: branches, Calls: calls}, nil
}
