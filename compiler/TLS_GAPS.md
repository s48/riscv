# What the TLS code uses that the compiler lacks

This compares `~/me/git/tls` (commit `9c5f510`) with the subset in
`SUBSET.md`, as of 2026-11-30. The analysis loaded every non-test
package with full type information (`go/packages` and `go/types`). It
recorded each construct that `SUBSET.md` lists as missing, broken or
silently wrong. Two cases the analysis could not settle were checked
by compiling probes.

## Scope

The target is an embedded device that runs both the client and the
server and talks over a serial line. The TLS code only takes and
returns `[]byte`; reading and writing the serial line happens outside
it.

On the device: `tls13` (both `handshake.go` for the client and
`serverhandshake.go` for the server), `crypto/*`, and `internal/x509`
(parsing only). `tls13` already has no transport code:
`New`/`NewServer`, `Start`, `ProcessIncoming`, `Send` and `Close` take
and return bytes. See **5. Device integration** for what each side
needs from outside the TLS code.

Host only: `cmd/*`, `internal/pemfile`, `internal/rootstore`,
`internal/selfsigned`, and the certificate *encoding* half of
`internal/x509` (`encode.go`). The device library does not import
them. They use `os`, `net`, `flag`, `sync`, `time`, `encoding/pem`,
`defer`, `go`, `unsafe`/`uintptr` (2 each) and generics (2), and are
left out below. `x509.BuildSelfSignedEd25519` and `BuildSignedEd25519`
are called only from `selfsigned` and `gencerts`.

## Not used, or not a problem

These are absent from the device code, or were probed and work:

- maps, other than five small sets (see below)
- struct or array `==`, which would give wrong results
- closures that capture a loop variable, and `&` of a loop variable
  (both would show the missing per-iteration copies)
- labels, `goto`, labeled `break`/`continue`
- `range` over strings
- `defer`, `go`, channels, `select`
- generics, floats, `uintptr`, `unsafe`
- `&^`, unary `+`
- pointer-receiver methods on non-struct types
- `f(g())` with a multi-value `g`
- type switches and type assertions
- all interfaces other than `error`
- String comparisons:
  - `host == ""` inside `||` (`x509/hostname.go:92`) works *(probe)*
  - `string(a) == string(b)` on byte slices, inside `&&` in a `return`
    (`x509/parse.go:379`), works *(probe)*. Each conversion copies,
    which is an allocation.

## 1. Changes to the TLS code (no RTTI, so no interfaces)

**`error`** is the only interface the device code uses, and it is
used everywhere:

| | Count |
|---|---|
| `errors.New` | `tls13` 49, `x509` 31, `bignum` 9 |
| variables, parameters and results of type `error` | about 100 |
| functions that return `error` | 33 |
| `err != nil` / `err == nil` | 55 |
| `err.Error()` | 21 |

No code compares two errors or uses `errors.Is`/`As`. Errors are
created, checked against nil, and turned into message strings. Five
are package-level sentinels, and the rest are made where they are
returned.

**Decision (2026-11-30):** `error` becomes a struct type containing
only a string. If functions return a pointer to it, the 55 nil checks
stay as they are.

**Superseded (2026-12-01):** the compiler represents `error` natively
instead, so the TLS code is unchanged. An error is what the compiler's
own `errors.New` returns, a pointer to a record holding the message,
and `err.Error()` reads it. Since `errors.New` is the only way to make
one, the compiler refuses any other `Error` method. The device code
has none (see `SUBSET.md`). **Done**; `crypto/sha512`, `curve25519`,
`ed25519` and `ecdsa`, and `internal/x509`'s `Parse`, now compile.

Error messages are worth keeping, so the decision is to support them
rather than remove them:

- **String concatenation**, 17 uses: `"tls13: " + err.Error()` and
  similar. All of them build error or panic messages. The compiler
  will implement `+` on strings (a library routine that allocates and
  copies). **Done** (2026-12-01): the `concatStrings` routine.
- **`fmt.Sprintf`**, 5 uses in `tls13`. Every argument is an integer.
  Four have one, such as `"peer sent alert %d"`. `conn.go:492` has
  three: "record %d (%d bytes, seq %d) failed to decrypt".
  `fmt.Sprintf` itself is variadic and takes interface arguments, so
  it is out. Either a simple non-variadic formatter, or `+` with an
  integer-to-decimal function (`"... alert " + itoa(x)`), would cover
  all five. **Done** (2026-12-01): each is `+` with `strconv.Itoa`,
  from the compiler's own `strconv`.
- **`fmt.Printf`**, 3 uses in `x509/der.go:217-236`. These look like
  leftover debugging prints. **Done** (2026-12-01): removed.

**Maps**: `map[uint16]bool` (`tls13/handshake.go:102, 165, 262, 322`,
`serverhandshake.go:92`). These are only sets of extension types
already seen, used to reject duplicates. A small slice or a bitset
would do. **Done** (2026-12-01): `extensionTypesT`, a slice searched
linearly, with no limit on the number of extensions.

**`[]byte(nil)`**, at `handshake.go:412` and `serverhandshake.go:335`,
is in `append([]byte(nil), x...)`, where plain `nil` would not
type-check. **Done** (2026-12-01): the compiler supports `T(nil)`.

## 2. Compiler features, or rewrites in the TLS code

| Feature | Uses on the device | Notes |
|---|---|---|
| `append` | 36: `tls13` 18, `x509` 14, `sha512` 4 | **Done** 2026-12-01 (test `appendBuiltin`): the `appendElements` and `appendSpread` routines. 23 uses at `f52cf8d`. |
| `copy` | 31, in every crypto package, `tls13` and `x509` | **Done** 2026-12-01 (test `copyBuiltin`): the overlap-safe `moveBytes` routine. 18 device uses at `f52cf8d`. |
| slice to array conversion `[N]byte(s)` | 24: `[32]` ×20, `[8]`, `[12]`, `[16]`, `[48]`, `[64]` | **Done** 2026-12-01 (tests `sliceToArray`, `sliceToArrayShort`): the `sliceToArray` routine copies, and traps if `len(s) < N`. 1 use at `f52cf8d`. |
| named results | 11 functions (list below) | **Done** 2026-11-30 (test `namedResults`). |
| variadic calls with separate arguments | `x509.ParseTLVs`, 17 calls (`der.go:181`, `Tags` at `der.go:204`) | **TLS code** (decision): redefine `ParseTLVs` and `Tags` to take a slice. The compiler will not implement variadic calls. The other 30 variadic calls are host-only `Encode*`. **Done** (2026-12-01): both take the tags as a `[]byte`; calls with none pass `nil`. They can be variadic again once escape analysis makes the slice cheap. |
| string `+` | 17 (all error messages) | **Compiler** (decision), see section 1. **Done** (2026-12-01). |
| `panic` | 6. Five are "unreachable" checks in `tls13/schedule.go` and one is `bignum.MustMontCtx`. | Each concatenates `err.Error()`, so these change with the `error` redesign. A trap would do. **Done** (2026-12-01): `panic` traps. The five in `schedule.go` still need string `+` for their arguments. |

The functions with named results: `bignum.montSetup`,
`chacha20poly1305.Seal`, `x509.readHeader`, `x509.civilFromDays`,
`tls13.Progress`, `readExtension`, `readSigAlgs`,
`verifyCertificateVerify`, `openRecord`, `AEADSeal`, `ecdsaSplit`.

## 3. Library routines to write in the subset

| Use | Count | Replacement |
|---|---|---|
| `crypto/rand.Read` | 5 (`tls13`) | Needs a platform entropy source: a syscall or a device. **Out of scope** (see section 5). |
| `encoding/binary.BigEndian` (`sha512`), `LittleEndian` (`chacha20poly1305`) | 4 + 4 | **Done** 2026-12-01: the compiler's own version of the package. |
| `bytes.Equal` | 3 | **Done** 2026-12-01: the compiler's own version of the package. |
| `slices.Concat` | 1 (`tls13`) | **Done** 2026-12-01: the compiler's own version, for `[]byte`. |

**Decision (2026-12-01):** these come from the compiler's own versions
of `bytes`, `encoding/binary` and `slices`, which it loads in place of
the standard packages, keeping their import paths. The TLS code is
unchanged and still builds with the Go toolchain (see `SUBSET.md`).
`crypto/chacha20poly1305` now compiles. `crypto/sha512` still stops at
`error`, which is section 1.

## 4. Memory: allocation in the math code

`bignum.IntT` is `struct { v [MaxLimbs]uint32; n int }` with
`MaxBits = 4096`, so each value is 520 bytes. All of the bignum and
curve code passes and returns `IntT` by value, as in
`func Add(a, b IntT) IntT`.

In Go these values live on the stack. In this compiler every aggregate
is on the heap: the callee copies each aggregate parameter, and
results are copied too. Each call in a chain such as
`addMod` → `ModAdd` → `Add`/`Sub` therefore allocates several 520-byte
values.

Measured on 2026-11-30. I ported `bignum`, X25519, Ed25519 and ECDSA
to the subset with no structural changes. I compiled them with copies
of the compiler and emulator that have a heap of up to 1 GB and a
heap-pointer readout. Every result matches Go's crypto packages (and
the RFC 7748 vector for X25519). Below is the heap allocated by one
operation, net of initialization:

| Operation | current code, `MaxBits` 4096 | current code, 768 | reworked (below) |
|---|---|---|---|
| X25519 | **31.9 MB** | 8.0 MB | **224 B** |
| Ed25519 public key | 236 MB | 125 MB | 288 B |
| Ed25519 sign | 482 MB | 254 MB | 920 B |
| Ed25519 verify | 493 MB | 261 MB | 456 B |
| ECDSA P-256 verify | 341 MB | 174 MB | 336 B |
| ECDSA P-384 verify | **866 MB** | 459 MB | 336 B |

A client handshake does X25519, an Ed25519 signature, and verification
of the server's chain and CertificateVerify, which is one to three
Ed25519 or ECDSA verifies. With the current code that is over 1 GB
allocated, and with the rework a few KB.

Shrinking `IntT` alone is not enough. This compiler's allocation
rules, measured with probes:

| Pattern | Heap cost |
|---|---|
| aggregate local (`var t [16]uint32`, `var a IntT`) | its size, every time the function runs |
| aggregate value parameter | a copy, every call |
| pointer parameter | nothing |
| aggregate result | the callee's local; assigning it to an existing variable copies without allocating |
| slice expression `a[:]` | a 24-byte slice header, every time |
| package variable of aggregate type | nothing (static data) |

The Go spec does not require these costs. It requires value semantics:
a parameter behaves as a copy, and each execution of a declaration
makes a new variable. Where values are stored is up to the
implementation, and the Go FAQ says that heap or stack placement does
not affect semantics. The costs come from this compiler's
representation: an aggregate's value is a pointer to its data, all
such data is on the heap, and a slice is a heap record rather than
three words in registers. See "The compiler route" below.

The current code is built from the expensive rows. `MulMod`,
`ToMont` and `FromMont` copy their inputs into fresh limb arrays.
`montMul` has a local temporary, and every call to it makes four slice
headers. `Mod` and `ModExp` loop over those calls, and `ModExp`
re-runs `montSetup`, which makes slices in its own loop.

**Ed25519 and ECDSA are worse than X25519.** Both use affine
coordinates, so every point addition computes an inverse by `ModExp`,
and a scalar multiplication makes hundreds of point additions. Ed25519
`Sign` and `Verify` each do two scalar multiplications, as does ECDSA
verify. ECDSA's `pointAdd`/`pointDouble` also take the curve constants
`P` and `aMont` by value.

### A design that reuses space

The prototype is in `prototypes/curve-reuse/`. `reuse/` holds
`field.go`, `x25519.go`, `ed25519.go` and `ecdsa.go`. Alongside it are
the baseline port, a subset SHA-512, test vectors from Go's crypto,
the allocation probes, and `measure.sh` to reproduce the numbers.
Compiling it found three compiler bugs, now fixed (see its README).

**Decision (2026-11-30):** the crypto code will be rewritten this way
whether or not the compiler also does stack allocation.

**Done** in the TLS code, commit `8e62701` (2026-11-30), as described
below:
- `IntT` is passed by pointer, and results are written into a
  destination that may be one of the inputs.
- `MaxBits` is 768.
- `MontCtxT` holds a modulus's Montgomery constants. It is made once,
  as a package variable, and only read. `FieldT` adds scratch space,
  with `Mul`, `Add`, `Sub`, `Exp`, `Inverse` and `CSwap`.
- Each curve operation has a workspace of its own (`ladderT`,
  `workT`).
- The original `bignum` is a test-only reference in
  `crypto/bignum/internal/ref`.

The commit message gives a few hundred bytes per operation on the
target, as the prototype measured. The real packages can't be compiled
yet, so that has not been measured on them (see the summary, step 5).

1. **Pointers and destinations.** Every operation writes into its
   first argument: `ctx.Mul(z, a, b *IntT)`, `ctx.Add`, `ctx.Sub`,
   `z.Set(a)`. `z` may be the same as `a` or `b`:
   - `Add` and `Sub` read each limb before they write it.
   - `montMul` writes `z` only at the end, from its temporary.
2. **No slices in hot code.** `montMul`, `limbsCmp` and `limbsSub` take
   `*IntT` or `*[MaxLimbs]uint32` and index directly.
3. **Scratch space in the `MontCtx`.** The context holds `montMul`'s
   temporary `t` and `Exp`'s `r` and `x`. The contexts are package
   variables, so this is static. The operations are not reentrant,
   which is fine in a single-threaded, event-driven program.
4. **Field Add/Sub on the context.** They are modular with exactly
   `ctx.n` limbs, so no `Cmp` on unequal lengths and no intermediate
   values.
5. **Inverse with the context.** `ctx.Exp(z, a, &pMinus2)` uses the
   precomputed `rr` and `n0inv`, instead of `ModInverse` → `ModExp` →
   `montSetup`.
6. **Per-algorithm working values in one static struct**, such as
   X25519's `ladderT` (x1, x2, z2, …, da, cb). The same pattern works
   for Ed25519 and ECDSA point arithmetic: `pointAdd(dst, p1, p2
   *pointT)` with its temporaries in a package-level scratch struct.
7. **`CSwap`** swaps in place under a mask. (The original `cswap`
   returned swapped copies.)
8. **`MaxBits` = 768.** P-384 products, and Ed25519's 512-bit hash
   before `Mod L`, both fit.

Smaller points:

- `x = [MaxLimbs]uint32{}` allocates the literal (96 B); a zeroing
  loop does not.
- Non-Montgomery `Mod` (bit at a time) and `Mul` are used only for
  scalars: Ed25519's `hashReduce` and ECDSA's scalar arithmetic. They
  can be rewritten the same way, with in-place shift-and-subtract.
- Speed is a separate question from space. An affine inverse per point
  addition is about 255 `montMul`s, and projective coordinates would
  avoid it. Speed was deliberately traded for code size, so it is not
  part of this proposal.

The work, in the TLS code: move the prototype over (`field.go`, 324
lines; `x25519.go`, 72; `ed25519.go`, 252; `ecdsa.go` and `curves.go`,
273). Give each operation its own workspace instead of package
variables, since the host server runs handshakes concurrently. Keep the
original `bignum` as a test-only reference. The test
vectors in the existing `_test.go` files can drive the new tests.

### The compiler route: stack allocation with escape analysis

This is an alternative or a complement to the rewrite, and it helps
all code. The measured 31.9 MB is the *total* allocated, and because
collection happens only between events, the total is also the peak.
Nearly all of those objects die when their function returns. If they
were on the stack, the current code's peak heap use for X25519 would
be close to zero, with a few KB of stack instead.

What it would take:

- **Escape analysis for aggregates.** Since an aggregate's value is
  its address, an aggregate escapes when that value outlives the
  procedure. That happens when it is:
  - stored through a pointer, in a field or element, or in a package
    variable;
  - captured by a closure that escapes;
  - passed to a procedure whose parameter escapes (this needs
    per-procedure summaries, which separate compilation can carry for
    exported procedures);
  - returned.

  Aggregates that don't escape go in the frame; `stack_args.go`
  already lays out frame slots.
- **Caller-provided result space.** Returning an aggregate returns the
  callee's data, which can't be in the callee's frame. The caller
  could pass the destination, much as the rewritten crypto code does
  by hand. This also removes the copy that the caller makes now.
- **Slices as values.** A slice header that doesn't escape can be a
  frame slot, or three registers. In the second case `nativeSliceT`
  stops being an aggregate, which touches every slice primop.
  (2026-12-02: `nativeSliceT` and `nativeStringT` are no longer
  aggregates. A slice or a string is a pointer to a record that is
  never changed, so they are never copied, and a record that doesn't
  escape could go in the frame.)
- **Skipping copies of read-only parameters.** A callee that never
  writes a parameter or takes its address can use the caller's data
  without copying it, if nothing can write the caller's original
  during the call. Aliasing is the hard part: in `f(a, &a)`, `f` can
  change `a` through the pointer and then read its parameter, which
  must still hold the old value. Without an alias analysis, this is
  limited to callees that make no stores through pointers and no
  calls.

Even with all of these, the current crypto code copies its inputs into
fresh arrays (`av`, `bv`), re-runs `montSetup` inside every
`ModExp`, and keeps several 520-byte values live on the stack at once.
That costs time and stack depth, which is why the rewrite is worth
doing either way. With both, the crypto code allocates nothing in its
loops, and other code (record handling, X.509 parsing) gets the
benefit of stack allocation without being rewritten.

### Garbage collection plan (decision, 2026-11-30)

- The application is event-driven.
- The collector runs only between events, when nothing is on the call
  stack, so the only roots are the package variables. With no
  polymorphism, every object's layout is known from its static type.
- The heap therefore has to hold everything that the worst single
  event allocates. That is why the cryptography may need to use less
  space.
- Whatever lives across events must be reachable from package
  variables. That includes each `ConnT` and the root store.

What counts as one event matters. `ProcessIncoming` keeps going until
it has used up all of the bytes it is given. If the application hands
it one record per event, the peak is the most work that a single
record causes, and some single records cause a lot:

- **Server:** the ClientHello record leads to X25519, building the
  server flight, and an Ed25519 CertificateVerify signature.
- **Client:** the record or records carrying the server's Certificate,
  CertificateVerify and Finished lead to chain verification, the
  CertificateVerify check, and the client's own Certificate,
  CertificateVerify (an Ed25519 signature) and Finished.

Several public-key operations, each a full scalar multiplication,
fall into one event. So the space per operation has to come down, not
only the number of operations per event.

The measured design above is the way to reduce it.

Smaller allocations elsewhere:

- `sha256` and `sha512` declare `var w [64]uint32` / `[80]uint64` per
  block, and `chacha20` declares `[16]uint32` twice per block. That is
  one allocation each per block, which is moderate. They could be
  fields of the digest or cipher state. (Still so at `f52cf8d`.)
- Records are up to 16 KB plus overhead, and certificate chains are
  several KB. These alone strain the 64 KB test heap.

## 5. Device integration (client and server)

On the host, `cmd/tlsserver` and `cmd/tlsclient` read files and
sockets. On the device, each piece comes from somewhere else:

| Needed by | Host source | On the device |
|---|---|---|
| own certificate chain and Ed25519 seed: `NewServer(certDER [][]byte, seed [32]byte)`, `SetClientCert(...)` | `pemfile.LoadCert`/`LoadKey` (`os`, `encoding/pem`) | Provisioned or compiled-in bytes. A Go `string` constant is static data, and `[]byte(s)` copies it. A large `[]byte{...}` composite literal for a package variable becomes initialization code, one store per byte, so a 1 KB certificate written that way makes a lot of code. |
| trust anchors, a `RootFinderT` (`func(issuerDN []byte) (*x509.CertificateT, bool)`), for both `SetVerify` and `SetClientVerify` | `rootstore` (PEM, `go:embed`, `sync.Once`, `fmt.Errorf`) | A small subset replacement: root DERs as above, `x509.Parse` of each at startup, and a linear search with a byte-equality loop. Procedure values and method values work, so `store.Find` can be passed directly. |
| current time, `now int64` in Unix seconds, for both sides | `time.Now()` | **A real-time clock is required.** `verifyChainTrust` refuses `now == 0` ("the system clock is not set"), so a device without a set clock cannot complete a handshake as either side. |
| randomness, `crypto/rand.Read` | the OS | **A secure random source is required** for both roles: the client's random, session ID and X25519 key (`conn.go:245-253`), and the server's X25519 key and random (`serverhandshake.go:165, 184`). |

**Out of scope (decision, 2026-12-01):** the real-time clock and the
secure random source. They are gaps, as the TLS code needs them, but
they can't be implemented on a bare RISC-V, so they are left out of
the summary of work below. Whatever runs the TLS code has to provide
them.

The server also parses and verifies the client's chain (mTLS is
mandatory), and both sides sign a CertificateVerify with Ed25519.
Each device handshake therefore runs X25519 once and Ed25519 signing
once, plus chain verification (Ed25519 and/or ECDSA verifies). That
makes the memory problem in section 4 apply on both sides.

## Summary of work

1. TLS code. **Done** (2026-12-01): `ParseTLVs` and `Tags` take a
   slice, the `seen` maps and the debugging `fmt.Printf`s are gone,
   and `fmt.Sprintf` is `+` with `strconv.Itoa`. `error` and `panic`
   are done in the compiler instead.
2. Compiler. **Done** (2026-12-01): `append`, `copy`, `[N]T(slice)`,
   string concatenation, and `panic` (a trap).
3. Library. **Done** (2026-12-01): byte-order helpers, `bytes.Equal`,
   `slices.Concat` and `strconv.Itoa`, as the compiler's own versions
   of those packages. Still to do: a device root store in the subset.

`crypto/rand.Read` now comes from the compiler's own `crypto/rand`: a
SHA-256-based generator seeded from the RISC-V `seed` CSR, which the
emulator provides in part, pseudo-randomly (2026-12-01). A real
entropy source remains out of scope (section 5). `tls13` now compiles,
links and loads: the emulator's program space is 1 MB (2026-12-01).
4. Platform: a way to provision the certificate, key and roots. (The
   real-time clock and the secure random source are out of scope; see
   section 5.)
5. Memory. **Done:**
   - the rewrite of the curve code to reuse space (TLS commit
     `8e62701`);
   - the between-events garbage collector, rooted at the package
     variables (see `GC_DESIGN.md`).

   Still to do:
   - Measure each public-key operation's heap use, and the worst
     single event, on the real code. **Partly done** (2026-12-01):
     `cmd/handshake` runs a whole TLS 1.3 connection, with mTLS,
     between `tls13` in the emulator and Go's `crypto/tls`, with the
     device as client and as server, collecting between events. The
     most heap in use at the end of an event, before the collection,
     was 398,264 bytes as the client and 232,928 as the server. Each
     run takes about 70 seconds in the emulator. The heap use of each
     public-key operation is not measured separately yet.
   - Move the per-block arrays in `sha256`, `sha512` and `chacha20`
     into the digest or cipher state.
   - Decide the heap size. Records of up to 16 KB and certificate
     chains of several KB alone strain a 64 KB space, and a handshake
     needs about 400 KB (above). For now the compiler's `-heapspace`
     flag sets it, and `cmd/handshake` uses the emulator's 1 MB
     maximum.
   - Optionally, the compiler route: escape analysis and stack
     allocation (see also `IMPROVEMENTS.md`).
6. Tests: new tests to replace the `_test.go` files, as `testing` is
   out of reach.
