#!/bin/sh
# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

# Builds the C benchmarks in bin/: <name>-clang.elf and <name>-gcc.elf
# for the emulator (rv64im, -O2), and <name>-native to check the results.
# fc is the fully-connected kernel and ad the anomaly-detection model.

set -e
cd "$(dirname "$0")"
mkdir -p bin
GCC=/opt/riscv/bin/riscv64-unknown-elf-gcc
ARCH="-march=rv64im -mabi=lp64 -mcmodel=medany"
OPT=-O2
KERNELS="fully_connected.c common.c"

# build <name> <sources>
build() {
  name=$1
  shift
  clang --target=riscv64-unknown-elf $ARCH $OPT -mno-relax -ffreestanding \
    -nostdlib -fuse-ld=lld -Wl,-T,link.ld -o bin/$name-clang.elf start.S "$@"
  $GCC $ARCH $OPT -mno-relax -ffreestanding -nostdlib -T link.ld -Wl,--no-warn-rwx-segments \
    -o bin/$name-gcc.elf start.S "$@"
  gcc $OPT -DNATIVE -o bin/$name-native "$@"
}

build fc fc_main.c $KERNELS
build ad ad_main.c ad01_model.c $KERNELS
