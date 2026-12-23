# Neural-network kernels

Kernels for neural networks, written in Go for the riscv compiler, and
C versions of them for comparison.

- `kernels/`: the kernels, translated from TensorFlow Lite Micro's
  integer reference kernels (Apache 2.0; each file keeps its notice).
- `random/`: the pseudo-random test data.
- `benchmarks.go`: the benchmarks, which are entry points for the
  compiler's test driver.  Each takes the number of times to run its
  kernel and prints a checksum of the results.
- `c/`: the same benchmarks in C, with `build.sh` to build them with
  clang and gcc for the emulator, and natively.

## Instruction counts

The cost of one call of a kernel is the difference between the
instructions executed with two runs of it and with one.

The Go version, from `compiler/cmd`:

    go run . -test fullyConnected -inputs 1
    go run . -test fullyConnected -inputs 2

The C versions, from `emulator`, after `../nn/c/build.sh`:

    go run ./cmd/run -elf ../nn/c/bin/fc-gcc.elf -a0 1
    go run ./cmd/run -elf ../nn/c/bin/fc-gcc.elf -a0 2

`c/bin/fc-native` checks the results natively.

| `fullyConnected` (256 inputs, 64 outputs) | instructions per call |
|---|---|
| Go, this compiler | 363,481 |
| C, gcc 16.1 -O2 | 149,990 |
| C, clang 14 -O2 | 166,479 |

(2026-12-22; `compiler/IMPROVEMENTS.md` says where the difference is.)
