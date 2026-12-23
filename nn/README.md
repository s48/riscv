# Neural-network kernels

Kernels for neural networks, written in Go for the riscv compiler, and
C versions of them for comparison.

- `kernels/`: the kernels, translated from TensorFlow Lite Micro's
  integer reference kernels (Apache 2.0; each file keeps its notice).
- `random/`: the pseudo-random test data.
- `models/`: models converted from TensorFlow Lite, each with its
  `.tflite` file and the generated `model.go`.  So far there is
  `ad01`, MLPerf Tiny's anomaly-detection autoencoder (ten
  fully-connected layers, 264,192 weights).
- `tools/`: `tflite_to_go.py`, which converts a model into Go and C
  (`c/<name>_model.c` and `.h`), and `tflite_reference.py`, which runs
  a model in TensorFlow Lite on the benchmarks' input.  Both need
  TensorFlow.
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

`c/bin/fc-native` and `c/bin/ad-native` check the results natively.

| Instructions per call | `fullyConnected` (256 inputs, 64 outputs) | `anomalyDetection` (one inference) |
|---|---|---|
| Go, this compiler | 363,481 | 5,890,843 |
| C, gcc 16.1 -O2 | 149,990 | 2,441,765 |
| C, clang 14 -O2 | 166,479 | 2,709,110 |

(2026-12-22; `compiler/IMPROVEMENTS.md` says where the difference is.)

## Converting a model

From `tools/`:

    python3 tflite_to_go.py ../models/ad01/ad01_int8.tflite ad01 ../models/ad01 ../c

The C version's outputs can be checked against TensorFlow Lite's:

    ../c/bin/ad-native 1 all | tail -n 640 > /tmp/ad.txt
    python3 tflite_reference.py ../models/ad01/ad01_int8.tflite /tmp/ad.txt

All 640 of `ad01`'s outputs match.
