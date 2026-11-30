#!/bin/bash
# Measures heap allocation in the programs here, using copies of the
# riscv and transform working trees (their tracked files, including
# uncommitted changes) with measure.patch applied: a 64 MB heap, and
# CpuT.HeapUsed, which the driver prints after each run.
#
# Usage: measure.sh [work-directory]   (default: a new temporary one)

set -e
here=$(cd "$(dirname "$0")" && pwd)
riscv=$(cd "$here/../../.." && pwd)
transform=$(cd "$riscv/../transform" && pwd)
work=${1:-$(mktemp -d)}
echo "working in $work"

# The tracked files of a repository's working tree.
snapshot() {
	local rev
	rev=$(git -C "$1" stash create)
	mkdir -p "$2"
	git -C "$1" archive "${rev:-HEAD}" | tar -x -C "$2"
}
snapshot "$riscv" "$work/riscv"
snapshot "$transform" "$work/transform"
patch -s -p1 -d "$work/riscv" < "$here/measure.patch"

mkdir -p "$work/driver"
cp "$here/driver/main.go" "$work/driver/"
cp "$riscv/compiler/go.sum" "$work/driver/"
cat > "$work/driver/go.mod" <<MOD
module driver

go 1.27.1

require github.com/s48/riscv/compiler v0.0.0
require github.com/s48/riscv/emulator v0.0.0
require github.com/s48/transform v0.1.20

replace github.com/s48/riscv/compiler => $work/riscv/compiler
replace github.com/s48/transform => $work/transform
replace github.com/s48/riscv/emulator => $work/riscv/emulator
MOD
(cd "$work/driver" && GOFLAGS=-mod=mod go build -o driver .)

# Runs entry points of the program in directory $1, each with input 1.
run() {
	local dir=$1
	shift
	"$work/driver/driver" "$dir" "${@/%/:1}" 2>&1 >/dev/null | grep -a RESULT
}

cp -r "$here/rules" "$here/reuse" "$work/"
echo "== allocation rules"
run "$work/rules" rEmpty rLocal rValueParam rValueParam10 rPointerParam10 \
	rResultDefine rResultAssign10 rDestPass10 rLocalArray10 rPassThrough \
	rSliceOfLocal10 cMethod cFunc cDirect cWhole cArray
for bits in 4096 768 256; do
	echo "== baseline, MaxBits $bits"
	rm -rf "$work/baseline"
	cp -r "$here/baseline" "$work/"
	sed -i "s/^const MaxBits = 4096.*/const MaxBits = $bits/" "$work/baseline/bignum.go"
	run "$work/baseline" initOnly x25519Vector
done
echo "== reworked"
run "$work/reuse" initOnly x25519Vector x25519Twice
