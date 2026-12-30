#!/bin/sh
# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

# Tests the vector instructions with the programs that
# https://github.com/chipsalliance/riscv-vector-tests generates, one or more
# for each instruction.  They check themselves against results from the Spike
# simulator, which leaves agnostic elements as they were.
#
#	vector_tests.sh [pattern]
#
# The pattern is a regular expression for the names of the instructions to
# test, such as '^vadd', and by default is those that are implemented.
#
# The generator's repository is in $VECTOR_TESTS, or ../../riscv-vector-tests,
# and Spike is installed in $SPIKE, or ../../spike.

set -e
cd "$(dirname "$0")"
VECTOR_TESTS=$(realpath "${VECTOR_TESTS:-../../riscv-vector-tests}")
SPIKE=$(realpath "${SPIKE:-../../spike}")
implemented='^(vadd\.|vmax\.|vmul\.|vmacc\.|vwadd\.|vmsne\.|vmerge\.|vmv|vredsum\.|vredmax\.|vcompress\.|vid\.|vsext\.|vzext\.|vset|vl[1248]re|vs[1248]r\.|vlm\.|vsm\.|vle[0-9]+\.|vse[0-9]+\.|vlse[0-9]+\.|vsse[0-9]+\.)'
pattern=${1:-$implemented}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

go build -o "$work/run" ./cmd/run

# SPLIT keeps the programs small enough for the emulator, and MARCH leaves out
# compressed instructions.
generate() {
	if ! PATH=$SPIKE/bin:/opt/riscv/bin:$PATH make -C "$VECTOR_TESTS" -j12 "$1" --environment-overrides \
		RISCV="$SPIKE" INTEGER=1 VLEN=256 MARCH=rv64gv SPLIT=5000 PATTERN="$pattern" >"$work/make.out" 2>&1; then
		tail -n 20 "$work/make.out"
		exit 1
	fi
}
# This writes the list of tests, which make reads when it starts.
generate generate-stage1
generate all

cat >"$work/one.sh" <<'ONE'
"$1" -keepagnostic -elf "$2" >"$3" 2>&1 || true
if grep -q '^exit status 0,' "$3"; then
	echo passed
else
	echo "FAILED $(basename "$2"): $(grep -m 1 -E '^panic|exit status|segment' "$3")"
fi
ONE
for test in "$VECTOR_TESTS"/out/v256x64machine/bin/stage2/*; do
	echo "$work/run" "$test" "$work/$(basename "$test").out"
done | xargs -P 12 -n 3 sh "$work/one.sh" | sort | uniq -c
