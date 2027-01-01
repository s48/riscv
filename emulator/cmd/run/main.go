// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Runs an ELF executable in the emulator, with a0 set to -a0 and a1 to
// -a1, and prints what it printed, its exit status and the number of
// instructions it executed.  If any were vector instructions, it also prints
// how many, and the total with each of them counted as the work that it does
// (see emulator.CpuT).  With -profile, the run's profile is written
// to that file (see emulator.WriteProfile).
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/s48/riscv/emulator"
)

func main() {
	filename := flag.String("elf", "", "ELF file")
	a0 := flag.Uint64("a0", 0, "the value of a0 at the start")
	a1 := flag.Uint64("a1", 0, "the value of a1 at the start")
	profile := flag.String("profile", "",
		"write the run's branch profile to this file")
	keepAgnostic := flag.Bool("keepagnostic", false,
		"leave the elements of vector registers that the program doesn't care about as they were")
	flag.Parse()

	cpu, err := emulator.LoadElf(*filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
	cpu.Registers[emulator.Arg0] = *a0
	cpu.Registers[emulator.Arg0+1] = *a1
	cpu.KeepAgnostic = *keepAgnostic
	if *profile != "" {
		cpu.StartProfiling()
	}
	cpu.Run()
	if *profile != "" {
		err := cpu.WriteProfile(*profile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", err)
			os.Exit(1)
		}
	}
	if cpu.Trapped() {
		fmt.Printf("trapped at %X\n", cpu.Pc)
	}
	fmt.Printf("exit status %d, %d instructions executed\n", cpu.ExitStatus,
		cpu.Retired)
	if cpu.VectorRetired != 0 {
		fmt.Printf("%d vector instructions, %d in all weighted by work\n",
			cpu.VectorRetired, cpu.Retired-cpu.VectorRetired+cpu.VectorWork)
	}
}
