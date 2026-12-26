#!/bin/sh
# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

# Builds the C++ benchmarks in bin/: <name>-clang.elf and <name>-gcc.elf
# for the emulator (rv64im, -O2), and <name>-native to check the results.
# fc is the fully-connected kernel, conv, pw and dw are the 3x3,
# pointwise and depthwise convolutions, and ad is the anomaly-detection
# model.
# The kernels are TensorFlow Lite Micro's own, from a checkout of it at
# commit 0afb624 in $TFLM, which is ../../../tflite-micro unless set.

set -e
cd "$(dirname "$0")"
mkdir -p bin
TFLM=${TFLM:-../../../tflite-micro}
GXX=/opt/riscv/bin/riscv64-unknown-elf-g++
ARCH="-march=rv64im -mabi=lp64 -mcmodel=medany"
# TFLite Micro builds its kernels at -O2, and its release builds define
# NDEBUG, which leaves out its DCHECKs.  The programs are hosted ones,
# as libstdc++'s <cmath> isn't available freestanding, but they are
# linked with no libraries.
CXXFLAGS="-std=c++17 -O2 -DNDEBUG -fno-exceptions -fno-rtti -fno-threadsafe-statics -I$TFLM"
KERNELS="kernels.cc $TFLM/tensorflow/lite/micro/kernels/internal/common.cc"

# build <name> <sources>
build() {
  name=$1
  shift
  # clang++ uses the riscv gcc toolchain's C++ headers.
  clang++ --target=riscv64-unknown-elf --gcc-toolchain=/opt/riscv $ARCH $CXXFLAGS \
    -mno-relax -nostdlib -fuse-ld=lld -Wl,-T,link.ld -o bin/$name-clang.elf start.S "$@"
  $GXX $ARCH $CXXFLAGS -mno-relax -nostdlib -T link.ld -Wl,--no-warn-rwx-segments \
    -o bin/$name-gcc.elf start.S "$@"
  g++ $CXXFLAGS -DNATIVE -o bin/$name-native "$@"
}

build fc fc_main.cc $KERNELS
build conv conv_main.cc $KERNELS -DBENCHMARK=convolution
build pw conv_main.cc $KERNELS -DBENCHMARK=pointwise_convolution
build dw conv_main.cc $KERNELS -DBENCHMARK=depthwise_convolution
build ad ad_main.cc ad01_model.cc $KERNELS
