#!/bin/sh
# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

# Builds the C benchmarks in bin/: <name>-clang.elf and <name>-gcc.elf
# for the emulator (rv64im, -O2), and <name>-native to check the results.

set -e
cd "$(dirname "$0")"
mkdir -p bin
GCC=/opt/riscv/bin/riscv64-unknown-elf-gcc
ARCH="-march=rv64im -mabi=lp64 -mcmodel=medany"
OPT=-O2
SOURCES="fc_main.c fully_connected.c common.c"

clang --target=riscv64-unknown-elf $ARCH $OPT -mno-relax -ffreestanding \
  -nostdlib -fuse-ld=lld -Wl,-T,link.ld -o bin/fc-clang.elf start.S $SOURCES
$GCC $ARCH $OPT -mno-relax -ffreestanding -nostdlib -T link.ld -Wl,--no-warn-rwx-segments \
  -o bin/fc-gcc.elf start.S $SOURCES
gcc $OPT -DNATIVE -o bin/fc-native $SOURCES
