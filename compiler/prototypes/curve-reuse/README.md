# Curve space reuse: prototype and measurements

This is the work behind `TLS_GAPS.md` section 4: how much heap the TLS
public-key code allocates when it is compiled by this compiler, and a
rewrite that reuses its space. It covers X25519, Ed25519 (public key,
sign, verify) and ECDSA verification over P-256 and P-384. It dates from
2026-11-30.

Run `./measure.sh` to reproduce the numbers. It builds the compiler and
emulator from the working trees of `riscv` and `transform` with
`measure.patch` applied. The patch allows a heap of up to 1 GB, with
emulator memory blocks made when first touched, and adds
`CpuT.HeapUsed`, which `driver` prints after each run. The runs go
three at a time (`JOBS`), take about 10 minutes, and the largest
touches about 900 MB. Each program directory has its own `go.mod`, as
the compiler's test programs do, so the compiler module's `./...`
leaves them out.

## Programs

- `baseline/`: the TLS `bignum`, `curve25519`, `ed25519` and `ecdsa`
  ported to the subset with their structure unchanged. Values are still
  passed and returned by value. The only changes are for the subset:
  - `copy` and slice-to-array conversions become loops;
  - errors become `bool` results;
  - clashing names get prefixes.

  `measure.sh` runs it with `MaxBits` 4096, as in the TLS code, and
  768, enough for P-384 products.
- `reuse/`: the rewrite.
  - `field.go`: values are passed as `*IntT` and results go into a
    destination, which may be an input. `MontCtx` holds `montMul`'s and
    `Exp`'s scratch space and the inverse exponent, and hot code makes no
    slice expressions or literals. `ModReduce` reduces in place.
  - `x25519.go`, `ed25519.go`, `ecdsa.go`: the same formulas as the TLS
    code, with points in Montgomery form throughout, and each
    algorithm's working values in one static struct.
  - `setup.go`: the single `init`, so that the order is explicit. Go
    runs a package's `init` functions in file-name order, which once ran
    Ed25519's before the field context it needs existed.
  - `debug.go`: prints intermediate values, for comparing with Go.
- `sha512/`: SHA-512 in the subset, shared by both programs through a
  `replace` directive, so that only the curve code differs.
- `vectors/`: writes `vectors.go` for both programs from Go's own
  `crypto/ed25519` and `crypto/ecdsa`. ECDSA signing is randomized, so
  the committed vectors are one run's output, the same in both.
- `rules/`: probes of the compiler's allocation rules.
  - aggregate locals and value parameters cost their size on every
    call or run
  - pointer parameters cost nothing
  - a slice expression costs a 24-byte header
  - package variables are static

Each entry point prints 1 when its result matches Go's crypto
packages. The `...Bad` ones change the message or hash and must print 0.
X25519 prints the RFC 7748 section 5.2 test vector's output.

## Results

Heap allocated by one operation, net of the program's initialization.
All results are correct.

| Operation | baseline, 4096 | baseline, 768 | reuse |
|---|---|---|---|
| X25519 | 31.9 MB | 8.0 MB | 224 B |
| Ed25519 public key | 236 MB | 125 MB | 288 B |
| Ed25519 sign | 482 MB | 254 MB | 920 B |
| Ed25519 verify | 493 MB | 261 MB | 456 B |
| ECDSA P-256 verify | 341 MB | 174 MB | 336 B |
| ECDSA P-384 verify | 866 MB | 459 MB | 336 B |
| initialization | 4.5 MB | 1.5 MB | 3.2 KB |

Reuse's remaining bytes are small one-off values, such as the
`[32]byte` locals in the entry points and the byte arrays for encoded
points, not anything in a loop. Its initialization is mostly the curve
constants' composite literals, which run as code.

The run times, including compiling, are similar in all three, as the
time goes into arithmetic, mostly the inverse in every affine point
addition. They range from 14 s for an Ed25519 public key to about two
minutes for a P-384 verify. Speed was traded for code size in the TLS
code and is not part of this.

## Compiler bugs found

Compiling these found three compiler bugs, all now fixed, with tests:

- `copyAggregate` copied a quarter or a half of an aggregate whose
  alignment is 2 or 4 (riscv `699a53c`, `copyNarrow`).
- A method call on a local aggregate, as the right operand of `||` or
  `&&`, crashed the front end (transform `7a54b0b`, riscv `461febb`,
  `methodInCondition`).
- A conditional branch to a target more than 4 KB away made the
  assembler panic (riscv `5a7d0bb`, `longBranches`).

## Running a program under Go

The programs use only the subset, so Go can run them too, which is how
they were checked before compiling. Copy a directory, change its
package to `main`, point the `replace` at the `sha512` directory, and
add a `main` that calls the entry points. `print` writes to standard
error with no separators; `println` adds them.

## Not done

The rewrite keeps its working values in package variables, which is
safe only in a single-threaded program. The host `cmd/tlsserver` runs
handshakes concurrently, so the move to the TLS code is to give each
operation its own workspace (a local `ladderT` and so on, or one passed
in), with `MontCtx` keeping only constants.
