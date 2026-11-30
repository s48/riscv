# Curve space reuse: prototype and measurements

This is the work behind `TLS_GAPS.md` section 4: how much heap the TLS
curve arithmetic allocates when it is compiled by this compiler, and a
rewrite that reuses its space. It dates from 2026-11-30.

Run `./measure.sh` to reproduce the numbers. It builds the compiler
and emulator from the working trees of `riscv` and `transform` with
`measure.patch` applied. The patch gives a 64 MB heap, and adds
`CpuT.HeapUsed`, which `driver` prints after each run. Each program
directory has its own `go.mod`, as the compiler's test programs do, so
the compiler module's `./...` leaves them out.

## Programs

- `rules/`: probes of the compiler's allocation rules.
  - aggregate locals and value parameters cost their size on every
    call or run
  - pointer parameters cost nothing
  - a slice expression costs a 24-byte header
  - package variables are static

  `copy.go` also found the `copyAggregate` count bug, fixed with the
  test `copyNarrow`.
- `baseline/`: `tls/crypto/bignum` and `crypto/curve25519` ported to
  the subset with their structure unchanged. `errors` became `bool`
  results and `copy` became `copyLimbs`. `measure.sh` runs it with
  `MaxBits` 4096, 768 and 256.
- `reuse/`: the rewrite.
  - `field.go` is pointer and destination arithmetic. `MontCtx` holds
    `montMul`'s and `Exp`'s scratch space, and hot code has no slice
    expressions.
  - `x25519.go` keeps the ladder's working values in a static struct.
  - `debug.go` prints intermediate values, for comparing with Go.

All of them compute the RFC 7748 section 5.2 X25519 test vector
(`x25519Vector`).

| Program | Heap per X25519 |
|---|---|
| `baseline`, `MaxBits` 4096 | 31,914,760 B |
| `baseline`, `MaxBits` 768 | 8,028,872 B |
| `baseline`, `MaxBits` 256 | 4,354,120 B |
| `reuse` | 608 B, then 512 B for each later call |

Most of `reuse`'s remaining 512 B are the `z.v = [MaxLimbs]uint32{}`
literals in `SetUint64` and `SetLE`. A zeroing loop would remove them.

## Running a program under Go

The programs use only the subset, so Go can run them too, which is how
`reuse` was checked. Copy a directory, change its package to `main`,
and add `func main() { x25519Vector(1) }`. `print` writes to standard
error with no separators; `println` adds them.

## Not done

Ed25519 and ECDSA have not been converted. They use the same `bignum`
calls, and affine point arithmetic with an inverse for every point
addition. Their point functions would take a destination and pointers,
with their temporaries in a static struct, like X25519's `ladderT`.
