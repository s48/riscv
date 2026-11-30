#!/bin/bash
# Measures heap allocation in the programs here, using copies of the
# riscv and transform working trees (their tracked files, including
# uncommitted changes) with measure.patch applied: a heap of up to
# 1 GB whose blocks are made as they are touched, and CpuT.HeapUsed,
# which the driver prints after each run.
#
# Usage: measure.sh [work-directory]   (default: a new temporary one)
#
# The runs are independent and go JOBS at a time (default 3).  Each
# baseline run can touch hundreds of MB of emulated heap, and the
# slowest take tens of minutes, so mind the memory when raising JOBS.

set -e
here=$(cd "$(dirname "$0")" && pwd)
riscv=$(cd "$here/../../.." && pwd)
transform=$(cd "$riscv/../transform" && pwd)
work=${1:-$(mktemp -d)}
jobs=${JOBS:-3}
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

# The programs, beside the sha512 module that they replace with
# ../sha512.  The baseline is run with MaxBits 4096, as in the TLS code,
# and 768, enough for P-384.
cp -r "$here/rules" "$here/reuse" "$here/sha512" "$work/"
for bits in 4096 768; do
	rm -rf "$work/baseline$bits"
	cp -r "$here/baseline" "$work/baseline$bits"
	sed -i "s/^const MaxBits = 4096.*/const MaxBits = $bits/" "$work/baseline$bits/bignum.go"
done

entries="initOnly x25519Vector edPublicKey edSign edVerify edVerifyBad
	p256Verify p256VerifyBad p384Verify p384VerifyBad"
{
	for entry in rEmpty rLocal rValueParam rValueParam10 rPointerParam10 \
		rResultDefine rResultAssign10 rDestPass10 rLocalArray10 rPassThrough \
		rSliceOfLocal10 cMethod cFunc cDirect cWhole cArray; do
		echo "rules $entry"
	done
	for program in reuse baseline768 baseline4096; do
		for entry in $entries; do
			echo "$program $entry"
		done
	done
} > "$work/queue"

# Runs one entry point, with input 1, and records its result and time.
cat > "$work/runone" <<'RUN'
#!/bin/bash
work=$(dirname "$0")
start=$(date +%s)
result=$("$work/driver/driver" "$work/$1" "$2:1" 2>&1 >/dev/null |
	grep -a 'RESULT\|panic' | head -2 | tr '\n' ' ')
echo "$1 $result($(($(date +%s) - start))s)"
RUN
chmod +x "$work/runone"
xargs -P "$jobs" -L 1 "$work/runone" < "$work/queue" | sort > "$work/results"
cat "$work/results"
