package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/s48/riscv/compiler"
)

// usage: driver dir name[:input,input] ...
func main() {
	dir := os.Args[1]
	for _, arg := range os.Args[2:] {
		fmt.Fprintf(os.Stderr, "RESULT %s: %s\n", arg, run(dir, arg))
	}
}

func run(dir string, arg string) (result string) {
	defer func() {
		err := recover()
		if err != nil {
			msg := fmt.Sprint(err)
			if 300 < len(msg) {
				msg = msg[:300]
			}
			result = "COMPILE PANIC: " + msg
		}
	}()
	name, inputStr, _ := strings.Cut(arg, ":")
	cpu, inputs, _ := compiler.CompileModule(dir, name, "")
	if inputStr != "" {
		for i, s := range strings.Split(inputStr, ",") {
			v, _ := strconv.ParseInt(s, 10, 64)
			cpu.Registers[inputs[i]] = uint64(v)
		}
	}
	cpu.Run()
	out := []int64{}
	for _, v := range cpu.Output {
		out = append(out, int64(v))
	}
	trap := ""
	if cpu.Trapped() {
		trap = fmt.Sprintf(" TRAPPED at %X", cpu.Pc)
	}
	return fmt.Sprintf("output %v heap %d%s", out, cpu.HeapUsed(), trap)
}
