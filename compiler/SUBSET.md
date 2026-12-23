# The Go subset that the compiler implements

The front end is in `transform/front`, the CPS passes in
`transform/cps`, and the RISC-V back end in `riscv/compiler`. The test
driver is `riscv/compiler/cmd/compile.go`, and its test programs are in
`cmd/tests`, `cmd/vartests` and `cmd/multitests`.

Everything below was checked by compiling and running small programs
in the emulator on 2026-11-30 (transform `eeaaa17`, riscv `02d59d0`).
Some results come from probe programs that are not in the test suite.
These are marked *(probe)*. All of the suite's tests passed at that
time.

Most unsupported constructs make the compiler panic with a message.
Three do not, and they are the most important to know about (see
**Wrong results**).

## Programs and packages

- A program is compiled from a package directory with its own `go.mod`.
  The entry point is any top-level function in that package, named by
  the driver; it does not have to be `main`. Its integer parameters
  arrive in a1-a7 (a0 holds the closure). `_start` exits with the
  value the entry point returns.
- The driver converts only the procedures that the entry point
  reaches. An imported package is compiled whole. Each package is
  compiled after the packages that it imports, and all of them, with
  the library routines, written in assembly, are put in one ELF
  object, which GNU `ld` (`riscv64-unknown-elf-ld`) links with a
  start object, which has only `_start`.
- The runtime package, `github.com/s48/riscv/compiler/runtime`, which
  is written in the subset, is compiled with each program that
  imports it, as any other package is. Nothing is prebuilt.
- The runtime package is a module of its own, in `compiler/runtime`,
  with no dependencies, so that test modules can import it with a
  `replace`.
- Imported packages are supported (`cmd/multitests`): cross-package
  calls, variables (read, written, and with `&`), methods, procedure
  values, and exported types.
- Package initialization follows Go: variable initializers in
  dependency order, then the `init` functions (more than one per
  package is allowed). Packages are ordered by import height through
  `.init_array`, with ties broken by import path.
- **The standard library cannot be used**, except for the packages
  the compiler has its own versions of. An imported standard package is
  compiled from source like any other package, and fails:
  - `errors` fails in type checking, on `unsafe` in `internal/abi`.
    *(probe)*
  - `math/bits` fails on `&^`. *(probe)*

  In practice, programs can import only packages written in the
  subset.
- **Substitute standard packages.** The compiler has its own versions
  of `bytes`, `crypto/rand`, `encoding/binary`, `errors`, `slices` and
  `strconv`, written in the subset, in
  `compiler/runtime/std`. An import of one of these loads the
  compiler's version instead (`substitutePackages` in `compiler.go`,
  and `AddSubstituteDirectory` in the front end). The import path stays the
  same, so the code that imports them still builds with the Go
  toolchain. They have only what the TLS code uses:
  - `bytes.Equal`;
  - `crypto/rand.Read`: a SHA-256-based generator seeded from the
    `seed` CSR (see Primitives; test `randomBytes`). It also has
    `Seed`, which reads the CSR and is not in the standard package;
  - `binary.BigEndian` and `binary.LittleEndian`, with `Uint16`,
    `Uint32`, `Uint64` and the matching `Put` methods. There is no
    `ByteOrder` interface;
  - `errors.New` (see `error` below);
  - `slices.Concat`, for `[]byte` only, as there are no generics;
  - `strconv.Itoa` (test `itoa`).

  The test `stdPackages` checks them against the standard ones, which
  it uses when run natively, and `stdBinaryShort` checks that a short
  buffer traps.
- The `print` builtin prints one integer (bools print as 0/1).
  Printing a string or a slice prints its data pointer. *(probe)*
  Otherwise, programs read and write files with the primitives
  `SysRead` and `SysWrite`, the read (63) and write (64) system calls,
  which the emulator connects to the files that whatever runs it sets
  up (`CpuT.Files`).
- The heap's two spaces are 64 KB each by default. The compiler's
  `-heapspace` flag sets their size, in multiples of 64 KB, up to the
  emulator's 1 MB.

## Types

| Type | Status |
|---|---|
| `bool` | yes |
| `int8` … `int64`, `uint8` … `uint64`, `int`, `uint`, `byte`, `rune` | yes; narrow values are kept sign- or zero-extended in registers |
| `uintptr` | **no** ("can't convert Go type 'uintptr'") *(probe)* |
| `float32/64`, `complex` | **no** *(probe)* |
| `string` | yes, with limits (see below) |
| arrays, including nested arrays and arrays of structs | yes |
| slices, including `[][]T` and slices of structs | yes |
| structs, including embedded fields and pointers to their own type | yes |
| pointers | yes |
| function types (procedure values and closures) | yes |
| named types (struct and non-struct) and aliases | yes |
| types declared inside functions | yes *(probe)* |
| maps | **no** *(probe)* |
| interfaces | **no**: method calls through an interface fail ("no binding for method") *(probe)*. **Not planned:** the target system has no run-time type information, so the TLS code must not use interfaces or type switches. |
| `error` | **yes**, as a native type rather than an interface (test `errorValues`). An error is what the compiler's `errors.New` returns, a pointer to a record holding the message: a nil error is zero, `==` compares pointers, and `err.Error()` is the message, with no code. `errors.New` is the only way to make an error: an `Error() string` method anywhere else is a compile error (test `errorMethod`). |
| channels | **no** |
| generic types and functions | **no** ("generic type … is not supported"; "Can't convert … TypeParam") *(probe)* |
| a named non-struct type defined in terms of itself | **no** ("recursive type") |

Representation: arrays and structs are *aggregates*.
An aggregate value is a pointer to its data. Assigning or passing one
copies the data, so Go's value semantics hold: an array passed by value
is not changed by the callee. *(probe)* A slice is three values, its
data pointer, length and capacity: a slice variable is three variables,
and a slice is passed and returned as three values. In memory, as a
field, an element or a package variable, the three are stored in place,
and a local slice whose address is taken is one cell holding all three.
Assigning a slice copies its three values. A nil slice's data pointer
is null, and its length and capacity are zero. A string is two values,
its data pointer and length, which are passed, returned, stored and
copied in the same way. Its bytes are never changed, so slicing and
assigning a string share them, and a literal's bytes are static data.
The zero value of a string, `""`, has a null data pointer and a length
of zero, as does a string in memory that has never been set, such as a
new struct's field.

## Declarations

- Package `var`, `const`, `type`, `func` and `import` declarations.
  Package variables whose initializers are constants, or nil, or that
  have no initializer, are static data. So are array and struct
  composite literals whose elements are all integer constants or such
  literals, such as `var k = [64]uint32{...}` (test `staticLiterals`).
  All other initializers, including composite literals with strings,
  slices or non-constant elements, run at initialization.
- Local `var`, `const` and `type` declarations. `x := ...` with one or
  more variables. `_` discards a value.
- Methods on struct types, including promotion through embedded
  fields, automatic `&`/`*` on the receiver, method values (`x.m`) and
  method expressions (`T.m`).
- Value-receiver methods on non-struct named types, such as
  `type colorT int`. *(probe)*
- Pointer-receiver methods on named array and slice types work, on a
  slice through a pointer or with an explicit `&`, as in `(&b).m()`.
  For a slice variable `b`, `b.m()`, which takes its address
  implicitly, is not supported ("pointer methods of non-struct types
  are not supported"). *(probe)*
- Named results (fixed 2026-11-30; test `namedResults`). They start at
  their zero values, a bare `return` returns their current values,
  and `_` results, aggregate results, closures that capture a result,
  and function literals with named results all work.
- **Not supported**:
  - Pointer-receiver methods on non-aggregate named types, such as
    `func (c *colorT) bump()` ("pointer methods of non-struct types
    are not supported"). *(probe)*
  - Method values (`x.m`) whose receiver is a string or a slice, of a
    named type such as `type nameT string` ("method values of strings
    and slices are not supported"). Calling such a method works.
    *(probe)*
  - **Variadic functions** called with separate arguments fail ("wrong
    number of inputs"). Passing a slice with `f(s...)` works, because
    it is an ordinary slice argument. *(probe)*

## Statements

| Statement | Status |
|---|---|
| assignment, `op=` for `+ - * / % & \| ^ << >>`, `++`, `--` | yes |
| parallel assignment `a, b = b, a`; multi-value assignment from a call, including into struct fields | yes *(probe)* |
| `&^`, `&^=` | **no** ("no primop named '&^'") *(probe)* |
| `if` with init and `else` chains | yes |
| `for` with init/cond/post, cond only, or neither | yes |
| per-iteration loop variables (Go 1.22) | yes (test `loopVariables`); see **Wrong results** for one exception |
| `for range` over an integer, array, `*array` or slice, with key and/or value | yes |
| `for range` over a string | **no**. With a value it is a compile error. With only a key, **the compiler does not terminate**. *(probe)* |
| `switch` with a tag, with no tag, with init, multi-value `case`, `default`, `fallthrough` | yes |
| `break` and `continue` without labels | yes |
| labels, `goto` | yes (fixed 2026-11-30; test `gotoLabels`) |
| labeled `break`/`continue`, on `for`, `range` and `switch` | yes (test `labeledBranches`) |
| `return`, including returning a multi-value call | yes |
| `defer`, `go`, `select` | **no** ("unrecognized statement") *(probe)* |
| type switches, type assertions | **no**, and not planned (no run-time type information) |

## Expressions

- Integer arithmetic `+ - * / % & | ^ << >>`, unary `- ^ !`, with
  wraparound at each type's width. `>>` on signed values is
  arithmetic, and a `uint64` shifted left by 64 gives 0. *(probe)*
  Constant folding is done.
- Unary `+` is **not** supported. *(probe)*
- `&&`, `||` and comparisons, on integers, bools, pointers and
  procedure values against `nil`. *(probe)*
- `==` and `!=` on structs and arrays compare their contents (test
  `aggregateEquality`), except that those containing strings, directly
  or nested, fail to compile ("which contain strings, is not
  supported").
- String comparisons `== != < <= > >=` work when the result is tested
  by an `if` or stored in a local variable. *(probe)* They fail to
  compile when the result is stored elsewhere, for example in an array
  element ("a string comparison whose value is used").
- `&x` for locals, package variables, fields, elements, `*p` and
  composite literals (`&T{...}`).
- Indexing and slicing (`s[i]`, `s[i:j]`, `s[i:j:k]`) of arrays,
  pointers to arrays, slices and strings.
- Composite literals for arrays (including `[...]T`), slices and
  structs, keyed or positional, nested. An element that is a pointer
  with its `&T` elided, as in `[]*T{{X: 1}}`, is **not** supported
  ("makeLiteral of unsupported type pointer(struct(T))"); writing
  `[]*T{&T{X: 1}}` works. (Found 2026-12-09 compiling the protobuf
  emulator test, `protobuf/emutest/device`.)
- Function literals and closures, including closures that assign to
  captured variables. Procedure values, including values stored in
  structs and arrays and returned from functions. Recursive local
  functions (`var f func(...); f = func...`).
- `f(g())` where `g` returns more than one value is **not** supported
  ("argument didn't return one value"). *(probe)*

### Conversions

- Between integer types, including named integer types.
- `string(b)` and `[]byte(s)` copy the bytes. `string(rune)` works.
  *(probe)* A string can be converted to another string type.
- `T(nil)`, such as `[]byte(nil)`, is the nil of type `T`.
- Slice to array, `[N]T(s)`, copies the first N elements into a new
  array, and traps if `s` has fewer (tests `sliceToArray`,
  `sliceToArrayShort`).
- **Not supported** *(probe)*:
  - between named and unnamed slice types (`bytesT(b)`)
  - between struct types with identical fields
  - slice to array pointer (`(*[N]T)(s)`)

### Builtins

| Builtin | Status |
|---|---|
| `len`, `cap` | yes (constant for arrays) |
| `make([]T, n[, c])` | yes, slices only |
| `min`, `max` | integers only, with any number of arguments, compared as signed or unsigned by type (test `minMaxBuiltin`). Constant arguments are folded by the type checker. |
| `print` | one integer or bool |
| `new` | **no**: `new(T)` fails for every `T` (use `&T{}`) *(probe)* |
| `copy` | yes, including overlapping slices and a string source (test `copyBuiltin`) |
| `append` | yes: elements, `x...` of a slice, and `x...` of a string onto a `[]byte` (test `appendBuiltin`). When there is no room it allocates twice the capacity, or the new length if that is more, and copies. |
| `clear`, `delete` | **no** ("no primop named …") *(probe)* |
| `panic` | traps, after evaluating its argument, which is not reported. A function may end with a panic instead of a return (test `panicTrap`). |
| `recover` | **no** *(probe)* |
| `nil` | for pointers, slices and procedures. `s == nil` works for slices. |

### Strings

Supported: literals (static data), `len`, `s[i]`, slicing, `string(b)`
and `[]byte(s)`, `string(rune)`, comparisons (see above), `switch` on
strings, string fields and elements, string package variables, and
concatenation with `+` and `+=`, which makes a new string with the
`concatStrings` library routine (test `stringConcat`).
**Not supported**: `range` over strings (see Statements). Nothing from
`strings` is available, and from `strconv` only `Itoa`.

### Labels

`goto` failed with "can't convert Go type 'invalid type'", because
label variables had the type of their `types.Label` object,
`Typ[Invalid]`. `cpsBlockLabels` now gives them no type, like the
other jump variables.

An array or struct variable declared before a label, in the same
block, can't be used after the label: the front end panics with
"referenced out of scope". `cpsBlockLabels` binds the labeled parts of
the block before the first part, which binds the variable. Variables
held in cells are not affected, as their cells are made at the start
of the block. *(probe)*

## Wrong results

These compile but give wrong answers. *(all probe)*

1. **`for i := range someString`** (key only) hangs the compiler.
2. **A nil pointer dereference** is not checked. The emulator stops on
   an access to address 0 ("address before start 0"), and this is
   reported as an error, not as a trap.
3. **A closure or pointer made in a 3-clause loop's post statement**
   gets the loop's variable, not the next iteration's. The post
   statement runs on the loop's cell, which is copied into the next
   iteration's cell afterwards (see `makeForLoop`). For example, the
   closures made by `i, f = i+1, func() int { return i }` all see the
   same variable.

Fixed: loop variables were not per-iteration, so closures made in a
3-clause `for` loop all saw the final value (`[3 3 3]` instead of
`[0 1 2]`), and so did those made in a `range` loop. Each iteration now
has its own variables. In a 3-clause loop, each variable declared by the
init statement gets a new cell at the start of each iteration, copied
from the loop's cell, and copied back at the end of the iteration,
before the post statement. An array or struct variable is copied the
same way, into a new aggregate made at the start of each iteration, and
back; unlike the cells' copies, these copies are always done. A `range`
loop counts with a hidden counter and binds or assigns the key and value
at the start of each iteration, so assigning to the key in the body no
longer changes which iterations are done, and a key assigned with `=`
ends with the last iteration's value, not the limit. Loops whose
variables are not captured, and are not arrays or structs, compile to
the same code as before. The test is `loopVariables`.

Fixed: labeled `break` and `continue` ignored the label and acted on
the innermost loop. The test is `labeledBranches`.

Fixed: struct and array `==` and `!=` compared the addresses of the
data, not the contents, so two equal structs `{1,2} == {1,2}` gave
false. They now compare the bytes with the `compareBytes` or
`compareDoublewords` library routine. Structs and arrays that contain
strings are refused (see Expressions). The test is `aggregateEquality`.

Fixed: copying an array or struct whose alignment is 2 or 4, with
more than 8 pieces (such as `[24]uint32`), copied a quarter or a half
of it. `copyAggregate` gave `copyBytes` a count of pieces, not bytes.
The test is `copyNarrow`.

Fixed: a conditional branch whose target was more than 4 KB away,
about 1,000 instructions, made the compiler panic ("bFormat imm13 out
of range"). Long functions hit this, such as a loop around a long
body. A branch that can't reach its target now skips over a `jal`,
which reaches 1 MB. The test is `longBranches`.

Fixed: calling a value-receiver method on a local aggregate, as the
right operand of `||` or `&&`, crashed the front end with a nil
pointer dereference. An example is `if a || x.isZero()`. The test is
`methodInCondition`.

## Run-time checks and memory

- Index and slice bounds, `make` with a negative length, and division
  by zero each trap with `ebreak`.
- Every heap object has a header with its type's descriptor, and
  allocation sets its bit in an object-start bitmap, for the garbage
  collector (see `GC_DESIGN.md`). Each module also has a table of its
  package variables that can hold heap addresses, the collector's
  roots.
- The heap has two 64 KB spaces, and allocation bumps a pointer in the
  current one. Running out traps (`heapOverflow`). Every aggregate
  (array, struct) and closure, and every array that `make`, `append`,
  `[]byte(s)`, `string(b)` or `+` on strings makes, is heap-allocated,
  except the objects that the escape analysis finds can't outlive the
  procedure that makes them, which are in its frame
  (`backend/escape.go` in transform, and `frameT` in `assembler.go`).
- The garbage collector, `runtime.Collect()`, is a two-space copying
  collector written in Go (`runtime/collector.go`), much simpler than
  Go's. A program calls it as an ordinary procedure. Its only roots
  are the package variables, so nothing live across the call may be
  in a local variable: the program saves its live values in package
  variables first. Nothing calls it automatically, so running out of
  heap between calls still traps. The TLS math routines (`crypto/bignum` and the curve code)
  should be changed to reuse at least some of their space instead of
  allocating new values in their inner loops.

## Primitives

The package `github.com/s48/riscv/compiler/runtime/primitives`
declares functions that compile to primops of the same name, for code
that works with raw memory. Addresses are `uint64`s.
- `Load(address)` and `Store(address, value)` read and write a 64-bit
  word.
- `CopyWords(to, from, count)` copies words, and does nothing for a
  count of zero.
- `ZeroWords(address, count)` sets words to zero, and does nothing for
  a count of zero.
- `ReadCSR(csr)` reads a CSR without writing it (`csrrs rd, csr,
  zero`), and `SwapCSR(csr, value)` writes one and returns its old
  value (`csrrw rd, csr, rs1`, with `zero` for a constant zero). The
  CSR number must be a constant (test `primitiveCSRs`). The emulator
  has the RISC-V `seed` CSR, from the Zkr extension, only in part: the
  low 16 bits are pseudo-random, the same in every run, and the rest
  are zero. The compiler's `crypto/rand` reads it with
  `SwapCSR(seed, 0)`, as Zkr requires.
- `Thread()` returns the thread object's address. The runtime package
  has constants for its fields.
- `Trap()` stops the program with an `ebreak`.

For now any package may import it. Later the ordinary primitives will
need to be separated from the ones only the system may use.

In a native Go build the functions simulate the primitives on a
simulated memory, which `Simulate` sets up, so that code using them,
such as the runtime package, can run as an ordinary Go program. The
test driver uses this on heap dumps (`cmd/heap_dump.go`): after each
test it checks the heap a second time, natively, through a dump. The
driver's `-dumpheap` flag writes a test's dump to `<test>.heap`, and
`-checkdump <file>` checks a dump file.

## Back-end primops with no Go syntax

`syscall` (an `ecall`) and `loadReg` are primops of the back end. No
tests use them.
