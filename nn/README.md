# Neural-network kernels

Kernels for neural networks, written in Go for the riscv compiler, and
benchmarks that run TensorFlow Lite Micro's own C++ kernels for
comparison.

- `kernels/`: the kernels, translated from TensorFlow Lite Micro's
  integer reference kernels (Apache 2.0; each file keeps its notice).
- `random/`: the pseudo-random test data.
- `models/`: models converted from TensorFlow Lite, each with its
  `.tflite` file and the generated `model.go`.  So far there is
  `ad01`, MLPerf Tiny's anomaly-detection autoencoder (ten
  fully-connected layers, 264,192 weights).
- `tools/`: `tflite_to_go.py`, which converts a model into Go and C++
  (`c/<name>_model.cc` and `.h`), and `tflite_reference.py`, which runs
  a model in TensorFlow Lite on the benchmarks' input.  Both need
  TensorFlow.
- `benchmarks.go`: the benchmarks, which are entry points for the
  compiler's test driver.  Each takes the number of times to run its
  kernel and prints a checksum of the results.
- `c/`: the same benchmarks in C++, calling TensorFlow Lite Micro's
  kernels, with `build.sh` to build them with clang++ and g++ for the
  emulator, and natively.  The kernels come from a checkout of
  [TensorFlow Lite Micro](https://github.com/tensorflow/tflite-micro)
  at commit 0afb624 (2026-12-17), which `build.sh` expects in
  `../../../tflite-micro` (next to this repository) unless `TFLM`
  names another place.  `kernels.cc` instantiates them in a file of
  their own, as the benchmarks' parameters are constants, and a kernel
  compiled with its caller could be specialized to them.  TensorFlow
  Lite Micro's kernels never are, as they get their parameters from
  the model when it runs.

## Unchecked Go

The Go benchmarks are compiled with the compiler's
`-runtimechecks=false` flag, which changes the language: the program
is assumed to be correct, so indexes, the bounds in slice expressions,
and shift counts are not checked.  An index out of range reads or
writes whatever memory is there, instead of panicking, and a negative
shift count acts as a count of 64 or more.  The C++ versions don't
check either: they are built with `NDEBUG`, as TensorFlow Lite Micro's
release builds are, which leaves out its DCHECKs.  Everything else is still checked: division by zero, the sizes
given to `make`, converting a slice to an array, and running out of
heap.

## Instruction counts

The cost of one call of a kernel is the difference between the
instructions executed with two runs of it and with one.

The Go version, from `compiler/cmd`:

    go run . -runtimechecks=false -test fullyConnected -inputs 1
    go run . -runtimechecks=false -test fullyConnected -inputs 2

The C++ versions, from `emulator`, after `../nn/c/build.sh`:

    go run ./cmd/run -elf ../nn/c/bin/fc-gcc.elf -a0 1
    go run ./cmd/run -elf ../nn/c/bin/fc-gcc.elf -a0 2

`c/bin/fc-native` and `c/bin/ad-native` check the results natively.

| Instructions per call | `fullyConnected` (256 inputs, 64 outputs) | `anomalyDetection` (one inference) |
|---|---|---|
| Go, this compiler, unchecked | 149,602 | 2,432,897 |
| C++, g++ 16.1 -O2 | 149,821 | 2,438,114 |
| C++, clang++ 14 -O2 | 166,511 | 2,709,529 |
| Go, this compiler, checked | 215,595 | 3,501,609 |

(2026-12-26; `compiler/COMPLETED.md` and `compiler/IMPROVEMENTS.md` say
where the difference is.)

The convolutions are `convolution`, a 3x3 convolution of a 10x10 image
with 8 channels into 16; `pointwiseConvolution`, a 1x1 convolution of
an 8x8 image with 32 channels into 32; and `depthwiseConvolution`, a
3x3 depthwise convolution of a 16x16 image with 16 channels.  Their C++
versions are `conv`, `pw` and `dw` in `c/bin`.

| Instructions per call | `convolution` | `pointwiseConvolution` | `depthwiseConvolution` |
|---|---|---|---|
| Go, this compiler, unchecked | 1,459,448 | 813,072 | 1,560,397 |
| C++, g++ 16.1 -O2 | 1,370,052 | 769,128 | 1,619,577 |
| C++, clang++ 14 -O2 | 1,442,960 | 864,453 | 1,379,026 |
| Go, this compiler, checked | 6,431,384 | 4,206,640 | 2,934,649 |

(2026-12-26.)

## Converting a model

From `tools/`:

    python3 tflite_to_go.py ../models/ad01/ad01_int8.tflite ad01 ../models/ad01 ../c

The C++ version's outputs can be checked against TensorFlow Lite's:

    ../c/bin/ad-native 1 all | tail -n 640 > /tmp/ad.txt
    python3 tflite_reference.py ../models/ad01/ad01_int8.tflite /tmp/ad.txt

All 640 of `ad01`'s outputs match.
