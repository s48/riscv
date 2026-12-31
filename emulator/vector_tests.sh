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
# test, such as '^vadd\.', and by default is all that are implemented.
#
# Building the programs takes about six minutes and 4GB, and running them a few
# seconds, so they are kept and are built again only if the list of
# instructions below, or the generator, has changed.
#
# The generator's repository is in $VECTOR_TESTS, or ../../riscv-vector-tests,
# and Spike is installed in $SPIKE, or ../../spike.

set -e
cd "$(dirname "$0")"
VECTOR_TESTS=$(realpath "${VECTOR_TESTS:-../../riscv-vector-tests}")
SPIKE=$(realpath "${SPIKE:-../../spike}")
implemented='^(vadd|vsub|vrsub|vminu?|vmaxu?|vand|vor|vxor|vsll|vsrl|vsra|vmul|vmulhu?|vmulhsu|vmadd|vnmsub|vmacc|vnmsac|vwaddu?|vwsubu?|vwmulu?|vwmulsu|vwmaccu?|vwmaccsu|vwmaccus|vnsrl|vnsra|vsmul|vssrl|vssra|vnclipu?|vsaddu?|vssubu?|vms(eq|ne|ltu?|leu?|gtu?)|vmerge|vmv.*|vm(and|nand|andn|or|nor|orn|xor|xnor)|vcpop|vfirst|vms[bio]f|viota|vid|vred.*|vwredsumu?|vslide.*|vrgather(ei16)?|vcompress|vsext|vzext|vset.*|vl[1248]re[0-9]+|vs[1248]r|vlm|vsm|vle[0-9]+|vse[0-9]+|vlse[0-9]+|vsse[0-9]+)\.'
pattern=${1:-.}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

go build -o "$work/run" ./cmd/run

# SPLIT keeps the programs small enough for the emulator, and MARCH leaves out
# compressed instructions.  The Makefile has a different use for $SPIKE.
settings="INTEGER=1 VLEN=256 MARCH=rv64gv SPLIT=5000"
generate() {
	if ! env -u SPIKE PATH="$SPIKE/bin:/opt/riscv/bin:$PATH" make -C "$VECTOR_TESTS" -j12 "$1" --environment-overrides \
		RISCV="$SPIKE" $settings PATTERN="$implemented" >"$work/make.out" 2>&1; then
		tail -n 20 "$work/make.out"
		exit 1
	fi
}

# What the programs were built from.  This is written last, so that they are
# built again if this script is stopped part of the way through.
programs=$VECTOR_TESTS/out/v256x64machine/bin/stage2
built=$VECTOR_TESTS/out/built-from
source="$(git -C "$VECTOR_TESTS" rev-parse HEAD) $settings $implemented"
if [ "$(cat "$built" 2>/dev/null)" != "$source" ]; then
	echo "building the tests, which takes several minutes"
	rm -rf "$built" "$VECTOR_TESTS/out/v256x64machine"
	# This writes the list of tests, which make reads when it starts.
	generate generate-stage1
	generate all
	echo "$source" >"$built"
fi

cat >"$work/one.sh" <<'ONE'
out=$1/$3.out
"$1/run" -keepagnostic -elf "$2/$3" >"$out" 2>&1 || true
if grep -q '^exit status 0,' "$out"; then
	echo passed
else
	echo "FAILED $3: $(grep -m 1 -E '^panic|exit status|segment' "$out")"
fi
ONE
# The programs are named after the instructions, as in vadd_vv-0 for vadd.vv.
ls "$programs" | sed 's/_/./g' | (grep -E "$pattern" || true) | sed 's/\./_/g' >"$work/names"
if [ ! -s "$work/names" ]; then
	echo "no tests match '$pattern'"
	exit 1
fi
xargs -P 12 -n 1 sh "$work/one.sh" "$work" "$programs" <"$work/names" | sort | uniq -c
