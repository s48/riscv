# Neural-network kernels

Kernels for neural networks, written in Go for the riscv compiler, and
benchmarks that run TensorFlow Lite Micro's own C++ kernels for
comparison.

- `kernels/`: the kernels, translated from TensorFlow Lite Micro's
  integer reference kernels (Apache 2.0; each file keeps its notice).
- `random/`: the pseudo-random test data.
- `models/`: models converted from TensorFlow Lite, each with its
  `.tflite` file and the generated `model.go`.  So far there are
  `ad01`, MLPerf Tiny's anomaly-detection autoencoder (ten
  fully-connected layers, 264,192 weights), and `kws01`, its
  keyword-spotting model (five convolutions, four depthwise ones,
  average pooling, a fully-connected layer and softmax, 22,016
  weights).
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

    go run . -unroll -runtimechecks=false -test fullyConnected -inputs 1
    go run . -unroll -runtimechecks=false -test fullyConnected -inputs 2

`-unroll` unrolls loops, and all of the results for Go below are with it.
`compiler/COMPLETED.md` has some without it.  g++ doesn't unroll loops at
-O2, which is how TensorFlow Lite Micro builds its kernels, so there are
also results for g++ with `-funroll-loops`.  Those programs end in
`-gcc-unroll.elf`.

The results for g++ marked "vector" are with integer vector instructions
as well (`-march=rv64im_zve64x_zvl128b`), and those programs end in
`-gcc-rvv.elf`.  Those for Go are with `-vectorize` as well as `-unroll`.
The emulator's vector registers are 256 bits, as in the SpacemiT K1.  A
vector instruction counts as one however many elements it does, so these
counts say less about time than the others do.

The C++ versions, from `emulator`, after `../nn/c/build.sh`:

    go run ./cmd/run -elf ../nn/c/bin/fc-gcc.elf -a0 1
    go run ./cmd/run -elf ../nn/c/bin/fc-gcc.elf -a0 2

`c/bin/fc-native`, `c/bin/ad-native` and `c/bin/kws-native` check the
results natively.

| Instructions per call | `fullyConnected` (256 inputs, 64 outputs) | `anomalyDetection` (one inference) |
|---|---|---|
| Go, this compiler, unchecked | 108,572 | 1,507,742 |
| Go, this compiler, unchecked, vector | 27,041 | 428,022 |
| C++, g++ 16.1 -O2 | 149,821 | 2,438,114 |
| C++, g++ 16.1 -O2 -funroll-loops | 107,064 | 1,751,249 |
| C++, g++ 16.1 -O2, vector | 28,091 | 486,816 |
| C++, clang++ 14 -O2 | 166,511 | 2,709,529 |
| Go, this compiler, checked | 201,437 | 3,009,034 |

(C++ 2026-12-26 and, with `-funroll-loops`, 2026-12-29, Go and vector C++ 2026-12-30, vector Go 2026-12-31; `compiler/COMPLETED.md` and `compiler/IMPROVEMENTS.md` say
where the difference is.)

The convolutions are `convolution`, a 3x3 convolution of a 10x10 image
with 8 channels into 16; `pointwiseConvolution`, a 1x1 convolution of
an 8x8 image with 32 channels into 32; and `depthwiseConvolution`, a
3x3 depthwise convolution of a 16x16 image with 16 channels.  Their C++
versions are `conv`, `pw` and `dw` in `c/bin`.

| Instructions per call | `convolution` | `pointwiseConvolution` | `depthwiseConvolution` |
|---|---|---|---|
| Go, this compiler, unchecked | 1,125,251 | 583,551 | 1,377,903 |
| Go, this compiler, unchecked, vector | 811,651 | 329,599 | 1,377,903 |
| C++, g++ 16.1 -O2 | 1,370,052 | 769,128 | 1,619,577 |
| C++, g++ 16.1 -O2 -funroll-loops | 1,143,478 | 602,746 | 1,606,424 |
| C++, g++ 16.1 -O2, vector | 818,245 | 381,815 | 1,619,577 |
| C++, clang++ 14 -O2 | 1,442,960 | 864,453 | 1,379,026 |
| Go, this compiler, checked | 1,690,252 | 976,776 | 1,527,816 |

(C++ 2026-12-26 and, with `-funroll-loops`, 2026-12-29, Go and vector C++ 2026-12-30, vector Go 2026-12-31.)

`averagePool` averages each of the 64 channels of a 25x5 image, the size
of the one in MLPerf Tiny's keyword-spotting model, and `softmax` is of
16 rows of 12 values.  Their C++ versions are `pool` and `softmax` in
`c/bin`.

| Instructions per call | `averagePool` | `softmax` |
|---|---|---|
| Go, this compiler, unchecked | 79,162 | 74,581 |
| Go, this compiler, unchecked, vector | 79,162 | 74,581 |
| C++, g++ 16.1 -O2 | 66,449 | 74,702 |
| C++, g++ 16.1 -O2 -funroll-loops | 80,847 | 74,738 |
| C++, g++ 16.1 -O2, vector | 66,448 | 73,139 |
| C++, clang++ 14 -O2 | 106,370 | 90,761 |
| Go, this compiler, checked | 93,757 | 80,592 |

(C++ 2026-12-28 and, with `-funroll-loops`, 2026-12-29, Go and vector C++ 2026-12-30, vector Go 2026-12-31.)

`keywordSpotting` is one inference with `kws01`, whose C++ version is
`kws` in `c/bin`. `keywordSpottingLayers` runs only the first layers,
and has their number as a second input (`-inputs 1,3` for three layers).
In C++ that is `-a1`, which is 0 for the whole model. A layer's cost is
the difference between the costs of two numbers of layers.

| Instructions per call | Go, unchecked | Go, unchecked, vector | g++ | g++ -funroll-loops | g++, vector | clang++ | Go, checked |
|---|---|---|---|---|---|---|---|
| 1: 10x4 convolution, 1 channel into 64 | 5,151,410 | 5,151,410 | 12,085,150 | 13,437,767 | 14,919,872 | 11,237,665 | 5,996,115 |
| 2: 3x3 depthwise convolution | 1,303,402 | 1,303,402 | 3,029,863 | 3,004,073 | 3,029,850 | 2,616,285 | 1,742,181 |
| 3: 1x1 convolution | 3,270,143 | 1,246,139 | 5,049,156 | 3,728,173 | 1,840,675 | 5,678,090 | 6,214,186 |
| 4-9: 2 and 3, three more times | 13,719,698 | 7,647,686 | 24,236,776 | 20,196,457 | 14,611,294 | 24,883,476 | 23,868,158 |
| 10: average pooling | 70,563 | 70,563 | 66,553 | 80,950 | 66,539 | 106,426 | 85,038 |
| 11: fully connected | 4,632 | 1,607 | 7,477 | 5,503 | 1,932 | 8,305 | 9,092 |
| 12: softmax | 1,437 | 1,437 | 1,631 | 1,600 | 1,558 | 2,059 | 1,561 |
| `keywordSpotting` | 23,521,248 | 15,422,207 | 44,476,606 | 40,454,523 | 34,471,720 | 44,532,306 | 37,916,297 |

The Go compiler makes copies of the kernels with the model's parameters
and shapes built in (see `compiler/specialize.go`), and then unrolls
loops, replacing those that are done only a few times. The C++ compilers
can't, as the kernels are compiled separately from the model, as they are
in TensorFlow Lite Micro. In one file with the model, g++ -O3 does the
same and also unrolls loops: 24.9 million instructions, or 29.6 million
without the unrolling.

Both compilers use vector instructions only for the innermost loops.  In
the convolutions that is the loop over the input channels, so they help
most in the 1x1 convolutions, which have 64.  The first layer has only
one, and g++'s code is slower with them.  The Go compiler has already
removed that loop.  They aren't used at all in the depthwise
convolutions' loops.

The two buffers for the layers' outputs are 16,000 bytes in all, and the
convolutions and depthwise convolutions need all of it. (C++ 2026-12-28 and,
with `-funroll-loops`, 2026-12-29, Go and vector C++ 2026-12-30, vector Go 2026-12-31.)

## Converting a model

From `tools/`:

    python3 tflite_to_go.py ../models/ad01/ad01_int8.tflite ad01 ../models/ad01 ../c
    python3 tflite_to_go.py --layers ../models/kws01/kws_ref_model.tflite kws01 ../models/kws01 ../c

`--layers` adds `InvokeLayers`, which stops after a given number of
layers. The start of `tflite_to_go.py` lists the operators that can be
converted.

The C++ version's outputs can be checked against TensorFlow Lite's:

    ../c/bin/ad-native 1 all | tail -n 640 > /tmp/ad.txt
    python3 tflite_reference.py ../models/ad01/ad01_int8.tflite /tmp/ad.txt

All 640 of `ad01`'s outputs match.

`kws01`'s don't all match, because of rounding. TensorFlow Lite rounds
twice when it rescales a value, and TensorFlow Lite Micro rounds once
unless it is compiled with `-DTFLITE_SINGLE_ROUNDING=0`. For 20 inputs
the layers before softmax differ by up to 5, and 11 of the 240 outputs
differ, by up to 9. Compiled with double rounding, TensorFlow Lite
Micro's kernels give exactly TensorFlow Lite's values for every layer,
with the converter's parameters. The Go kernels round once, and give
exactly what the C++ does when it rounds once. (2026-12-28.)
