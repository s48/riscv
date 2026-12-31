#!/bin/sh
# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

# Builds the C++ benchmarks in bin/: <name>-clang.elf and <name>-gcc.elf
# for the emulator (rv64im, -O2), <name>-gcc-unroll.elf, which is the
# same with -funroll-loops, to compare with the Go compiler's -unroll,
# <name>-gcc-rvv.elf, which is -gcc.elf with integer vector instructions, and
# <name>-native to check the results.
# fc is the fully-connected kernel, conv, pw and dw are the 3x3,
# pointwise and depthwise convolutions, pool is average pooling, softmax
# is softmax, ad is the anomaly-detection model and kws is the
# keyword-spotting model.
# The kernels are TensorFlow Lite Micro's own, from a checkout of it at
# commit 0afb624 in $TFLM, which is ../../../tflite-micro unless set.

set -e
cd "$(dirname "$0")"
mkdir -p bin
TFLM=${TFLM:-../../../tflite-micro}
GXX=/opt/riscv/bin/riscv64-unknown-elf-g++
ARCH="-march=rv64im -mabi=lp64 -mcmodel=medany"
# Integer vectors of any length from 128 bits up.
VECTOR="-march=rv64im_zve64x_zvl128b"
# TFLite Micro builds its kernels at -O2, and its release builds define
# NDEBUG, which leaves out its DCHECKs.  The programs are hosted ones,
# as libstdc++'s <cmath> isn't available freestanding, but they
# are linked with no libraries.  In the emulator a failed TFLITE_CHECK is
# a trap, as there is no abort(), and clz.cc and memset.cc have the only
# library functions that g++ calls.
CXXFLAGS="-std=c++17 -O2 -DNDEBUG -fno-exceptions -fno-rtti -fno-threadsafe-statics -I$TFLM"
EMULATOR="-DTFLITE_ABORT=__builtin_trap()"
KERNELS="kernels.cc $TFLM/tensorflow/lite/micro/kernels/internal/common.cc"

# build <name> <sources>
build() {
  name=$1
  shift
  # clang++ uses the riscv gcc toolchain's C++ headers.
  clang++ --target=riscv64-unknown-elf --gcc-toolchain=/opt/riscv $ARCH $CXXFLAGS \
    $EMULATOR -mno-relax -nostdlib -fuse-ld=lld -Wl,-T,link.ld -o bin/$name-clang.elf start.S "$@"
  GXXFLAGS="$ARCH $CXXFLAGS $EMULATOR -mno-relax -nostdlib -T link.ld -Wl,--no-warn-rwx-segments"
  $GXX $GXXFLAGS -o bin/$name-gcc.elf start.S clz.cc "$@"
  $GXX $GXXFLAGS -funroll-loops -o bin/$name-gcc-unroll.elf start.S clz.cc "$@"
  # The second -march replaces the first.
  $GXX $GXXFLAGS $VECTOR -o bin/$name-gcc-rvv.elf start.S clz.cc memset.cc "$@"
  g++ $CXXFLAGS -DNATIVE -o bin/$name-native "$@"
}

build fc fc_main.cc $KERNELS
build conv conv_main.cc $KERNELS -DBENCHMARK=convolution
build pw conv_main.cc $KERNELS -DBENCHMARK=pointwise_convolution
build dw conv_main.cc $KERNELS -DBENCHMARK=depthwise_convolution
build pool pool_main.cc $KERNELS
build softmax softmax_main.cc $KERNELS
build ad ad_main.cc ad01_model.cc $KERNELS
build kws kws_main.cc kws01_model.cc $KERNELS
