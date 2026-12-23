// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Runs an ELF executable in the emulator, with a0 set to -a0, and
// prints what it printed, its exit status and the number of
// instructions it executed.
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
	flag.Parse()

	cpu, err := emulator.LoadElf(*filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
	cpu.Registers[emulator.Arg0] = *a0
	cpu.Run()
	if cpu.Trapped() {
		fmt.Printf("trapped at %X\n", cpu.Pc)
	}
	fmt.Printf("exit status %d, %d instructions executed\n", cpu.ExitStatus, cpu.Retired)
}
