# Compiler improvements

Possible improvements to the code that the compiler produces, both in
code generation and in simplification. Started on 2026-12-01.

None of these are planned yet:

- **Wait for TLS:** they are to be done once the TLS code is running,
  as it will give much better data about what matters than the tests
  do.
- **Wait for timing:** the emulator counts instructions but doesn't
  model timing. Work whose value depends on timing waits for a more
  accurate emulator or real hardware.

Each item says where it was seen.

## How the data was gathered

The profile behind the numbers here came from a temporary change in a
scratch copy, not from anything in the repository:
- the emulator counted executions of each PC;
- the driver wrote the counts to a file;
- a script mapped them to symbols with `riscv64-unknown-elf-nm` and to
  opcodes with `objdump`.

The program was `collectStress`, after the collector's bitmap-search
fix, at 19.8 million instructions. A `-profile` flag in the driver
would make this repeatable on the TLS code.

## Code generation

- **Constant operands.** A constant operand is loaded into a register
  with `li` even where an immediate form exists (`addi`, `andi`,
  `ori`, `xori`, `slli`, `srli`, `slti`, `sltiu`). A zero is loaded
  even where the zero register would do.
  - Done 2026-12-23 for the immediate forms: `+`, `-` (as `addi` of
    the negation), `^`, `|`, `&`, the shifts, and the value-producing
    comparisons use them when the second input is a literal that fits.
    Branches compare with the zero register instead of a loaded zero.
    The rules in `arith_rules.go` for subtracted literals were written
    for loaded literals and need to be reexamined.
  - Done 2026-12-25: subtracting a literal is rewritten as adding its
    negation, which made five reassociation rules unnecessary.  The
    immediate for `+` is the literal sign-extended from its type's
    width, so a uint32 `x - 1` is still `addi -1`.
  - In the collector, `bit--` became `li t1,-1; add`, and `x != 0`
    became `li t1,0; bne`.
  - `li` was 12% of `collectStress`'s executed instructions, and
    `li rd,0` was 4.8%.
  - Also seen in `args40`'s listing on 2026-11-29: no `addi` for adding
    a constant.
  - Also in `fullyConnected`'s inner loop (`../nn`, 2026-12-22): `d++`
    is `li s9,1; add`.
- **Multiplying and dividing by powers of two.** These compile to `mul`
  and `divu`, which were 5.6% of `collectStress`'s instructions, where
  shifts would do (and `andi` for `%` with an unsigned operand).
  - `bitmapWord`'s `/8/64*8` is three of them.
  - On real hardware `divu` takes many cycles, so instruction counts
    understate the cost.
- **Package variable reads and writes** are `auipc`, `addi`, then the
  load or store, three instructions. With the `R_RISCV_PCREL_LO12_I`
  or `_S` relocation on the load or store itself they would be two.
  `auipc` was 5% of `collectStress`'s instructions.
- **The return address is not an allocated register.** A procedure that
  uses its continuation after a call, and some that make no calls,
  move it out of `ra` and back (`mv t1,ra ... mv ra,t1`).
  - An experiment on 2026-11-29 added `ra` to the allocated registers.
    It saved two instructions in each counted test and four in
    `args40`.
  - `ra` should come last among the caller-saved registers, or it
    becomes a general temporary that competes with the continuation.
- **Small literals** shared within a lambda (`MakeVarsForLiterals`)
  stay live in callee-saved registers across calls, instead of being
  loaded where they are used (seen in `args40`).
- **Move-only `convertInt` calls** remain, as their output has a
  different type. One idea is a register use that carries the input's
  live range through to the output, which would remove the move.
- **Register pressure.** All the stack arguments of a call are in
  registers at once around it, which spills when there are many.
  `args40` is 438 instructions. Storing and loading near each value's
  definition and use took it to 354, but that isn't a general
  approach. The real fix is a pass just before register allocation
  that reorders calls to reduce pressure.
- **The block-copy routines** (`copyDoublewords`, `zeroDoublewords`)
  move each word through `t0` alone, so that call sites clobber
  nothing more than before. On real hardware, loading several words
  into separate registers would let the loads overlap, at the cost of
  more clobbered registers at every copy.
  - In `collectStress` most copies were of objects smaller than eight
    words, so they ran the one-word loop.

The rest of this section was seen in the inner loop of the
`fullyConnected` benchmark (`../nn`, 2026-12-22). A call of the kernel
is 363,481 instructions, 22.2 per multiply-accumulate. TensorFlow Lite
Micro's own C++ kernel (`../nn/c`, 2026-12-26) is 149,821 (9.1) with
g++ 16.1 -O2 and 166,511 (10.2) with clang++ 14 -O2; g++ -O3 is
149,935 (9.2), slightly worse than -O2. (Until 2026-12-26 the
comparison was with a C translation of the kernel: 149,990 with gcc
-O2 and 166,479 with clang -O2.) g++'s loop is two loads, two adds of
the offsets, the multiply, the accumulate, two pointer increments and
the branch.
- **Induction variables.** Each index, such as `b*accumDepth+d`, is
  recomputed in every iteration, with a `mul` and an `add`, and then
  added to the slice's base. Two indexes make six instructions where
  g++ has two pointer increments.
  - Done 2026-12-23 for innermost loops with constant coefficients
    (`transform/cps/induction.go`, primops' `Expression` methods). Not
    yet done: loop-invariant coefficients (`a[j*n+i]` in a `j` loop)
    and outer loops.
  - Done 2026-12-24: linear-function test replacement
    (`transform/cps/test_replacement.go`, primops' `Comparison`
    methods). A loop whose index is used only by its test and its
    increment tests a reduced pointer instead, and `RemoveUnusedInputs`
    removes the index. The inner loop is g++'s 9 instructions. Not yet
    done: a bound computed in the loop's condition, such as `n-1`,
    isn't seen as unchanging until there is loop-invariant code motion.
    The end pointer's computation repeats `outC*accumDepth`, which is
    also computed for the start pointer.
  - Done 2026-12-25: loop-invariant code motion
    (`transform/cps/licm.go`), for all loops, from the most deeply
    nested outward. A call without side effects whose inputs are bound
    outside a loop moves to just before it. A bound such as `n-1` in a
    loop's condition is now unchanging, so test replacement applies
    (the `inductionHoisted` test); the inner loop's start and end
    pointers share one multiply, `b*accumDepth`, which is done once per
    `b`; and the inlined `MultiplyByQuantizedMultiplier`'s `totalShift`
    and `round` are computed once per call. LICM runs again after the
    induction pass, so the inner loop's start and end pointers, which
    that pass makes, are computed once per `b` too. The register
    allocator no longer merges a jump argument that is live after the
    jump with the output it is passed to (`transform/regs/reg_alloc.go`,
    `connectJump`), which had cost the start pointer a copy to another
    register and back in every `outC` iteration. A call of the kernel
    went from 150,479 to 149,602 instructions, and an
    `anomalyDetection` inference from 2,456,115 to 2,432,897, both now
    fewer than g++'s on TensorFlow Lite Micro's C++: 149,821 and
    2,438,114 at -O2, and 149,935 and 2,441,318 at -O3. At -O3 g++'s
    multiply-accumulate loop is the same, but it duplicates the code
    that follows the loop for each output and keeps more of the outer
    loops' values on the stack.
- **Bounds checks in loops.** Each `x[i]` is checked (`bltu`), two per
  iteration here. Removing them needs facts about the loop's range and
  the slice's length. The `-runtimechecks=false` flag (2026-12-23)
  leaves out all index checks, and the nn benchmarks are measured with
  it, so this only matters for checked code.
- **Sign extension of 32-bit arithmetic.** An `int32` add or multiply
  is `add`/`mul` followed by `sext.w`, where `addw`/`mulw` would do
  both. Four `sext.w` per iteration here.
  - Done 2026-12-23: an `int32` result of `+`, `-`, `*`, signed `/`,
    negation, or `<<` by a literal under 32 uses `addw`, `addiw`,
    `subw`, `mulw`, `divw`, `negw` or `slliw`.
- **Loop shape.** The test is at the top and each iteration ends with
  `j` back to it, two branches per iteration. Testing at the bottom,
  with one test before the loop, needs one.
  - Done 2026-12-23 in `transform/backend/assemble.go` (`rotateLoops`):
    a loop header that ends with a branch is placed after the block
    that jumps back to it. Entering the loop is a `j`
    to the header, where testing before the loop would be a branch
    past it.
- **Load offsets.** A load at a constant offset from a pointer is
  `mv`, `addi`, then the load at offset 0, where one load with the
  offset would do (the parameter loads at the start of
  `FullyConnected`).

The rest of this section was seen in the convolution benchmarks
(`../nn`, 2026-12-26): `convolution` (3x3), `pointwiseConvolution`
(1x1) and `depthwiseConvolution` (3x3), translated from TensorFlow
Lite Micro's `ConvPerChannel` and `DepthwiseConvPerChannel`. A call is
6,783,230, 4,384,818 and 2,919,808 instructions, unchecked, against
1,370,052, 769,128 and 1,619,577 for g++ -O2 on the C++ (clang++ -O2:
1,442,960, 864,453 and 1,379,026). That is 67.6, 66.9 and 86.2
instructions per multiply-accumulate, against g++'s 13.7, 11.7 and
47.8.
- **`Offset` wasn't inlined.** Each element's index is a call of the
  kernels' `Offset`, which computes it from the tensor's shape, two
  calls per multiply-accumulate. `Offset` is 13 calls (three loads of
  the shape's dimensions, with their addresses, three multiplies,
  three adds and the return), and the limit was 12 (see "Inlining
  small procedures" below).
  - Done 2026-12-26: the limit is 16. The three benchmarks are
    3,212,405, 2,078,733 and 1,560,397 instructions, unchecked (32.0,
    31.7 and 46.1 per multiply-accumulate), and 6,431,384, 4,206,640
    and 2,934,649 checked. `fullyConnected` and `anomalyDetection` are
    unchanged.
- **Loop-invariant loads.** With `Offset` inlined, the inner loop of
  `pointwiseConvolution` is 27 instructions: each of its two indexes
  loads the shape's three dimensions again, and then multiplies and
  adds them. The loop writes nothing, so the loads give the same
  values in every iteration, but loop-invariant code motion moves
  only calls without side effects, and a load reads state. g++ loads
  the dimensions outside its innermost loop, which is then the same 8
  instructions as `fullyConnected`'s.
  - Done 2026-12-26 (transform's `cps/licm.go`): a call whose only side
    effect is reading moves out of a loop in which nothing writes.
    Reading may fault, as through a nil pointer, so a read moves only
    if the loop would have done it: from the header, or from a block
    that every iteration goes through, and in that case behind a copy
    of the header's test, so that it isn't done if the loop runs zero
    times. The loop's exit becomes a join point that both the copied
    test and the header jump to (`needGuard`); g++ has the same test,
    a `blez`, before its inner loop. The `hoistedReads` test has the
    cases. The inner loop of `pointwiseConvolution` is now g++'s 8
    instructions, and the three benchmarks are 1,459,448, 813,072 and
    1,560,397 instructions, unchecked, against g++'s 1,370,052, 769,128
    and 1,619,577. `depthwiseConvolution` didn't change: its reads are
    in the conditional that leaves out the points outside the image,
    so they aren't done on every iteration.
  - Plan: rotate loops in a pass of their own, before LICM and
    induction, and drop the guard. The guard has become complicated
    and is still restricted: it needs a letrec, a single entry, which
    the letrec is moved to if it doesn't follow it (`needGuard`), test
    inputs that are literals, parameters or values from outside the
    loop, as it substitutes the entry's arguments, and a leaving arm
    that uses only parameters. Each entry also does the test twice,
    the guard's and then the header's. Rotation, or loop inversion,
    makes the loop lambda the guard, with a new loop inside it that
    has the test at the bottom, as g++'s loops do:

        (letrec ((L (lambda (i s) (if (< i n) <body> <leave using s>))))
          ... (jump L 0 0) ...)

    becomes

        (let ((exit (lambda (s2) <leave using s2>)))
          (letrec ((L (lambda (i3 s3)
                        (if (< i3 n)
                            (letrec ((B (lambda (i s) <body>[L2/L]))
                                     (L2 (lambda (i4 s4)
                                           (if (< i4 n)
                                               (jump B i4 s4)
                                               (jump exit s4)))))
                              (jump B i3 s3))
                            (jump exit s3)))))
            ... (jump L 0 0) ...))

    - What it needs: a header that ends with a test with two arms, one
      of which leaves the loop. Every entry jumps to `L`, so there may
      be any number of them, and `L` stays where it is. `L` tests its
      own parameters, so the test's inputs may be anything. `exit`
      takes as parameters whatever the leaving arm uses that is bound
      in the header, and both `L` and `L2` pass them, so the arm may
      use the header's values, not only its parameters.
    - Calls in the header before its test: those that change in the
      loop are copied into `L2`, and those that `<body>` uses become
      parameters of `B`. Those that don't change stay only in `L`.
    - `L` is no longer recursive, so it could be bound by a `let`
      (see the open question of whether a `letrec` binds only
      recursive procedures).
    - It costs the copied header and `B`'s extra parameters.
    - LICM then moves every call to one place, `L`'s first arm,
      just before the letrec of `B` and `L2`. That is done only if
      the body is done at least once, from any entry, so reads from
      the header and from the blocks that every iteration goes
      through move there with no guard. This also covers a case that
      the current reads from the header miss: they move to just
      before the letrec that binds the loop lambda, which is safe
      only if that letrec is where the loop is entered. If something
      came between them, the reads could move before a conditional
      that decides whether the loop runs, or out of an enclosing loop
      that writes what they read. `makeForLoop` puts the entry right
      after the letrec, and no test has a loop where they are apart.
    - Steps:
      1. `ReduceInductionVariables` and `replaceTests` handle loops
         with the test at the bottom. After rotation every loop has
         its test there, and the jumps back to `B` pass `L2`'s
         parameter `i4` rather than an increment of `i`. If the
         simplifier substitutes an `L2` used once, the jump back
         passes `i+1`, but the test then uses the increment too, and
         `replaceTests` gives up when an increment is used other than
         by the jumps back. Such loops can come from source code as
         well, so this is worth doing however they arise.
         - Done 2026-12-26 (transform's `cps/test_replacement.go`): a
           test of an increment, `i+s op n`, is replaced as `i op n-s`,
           with `n-s` computed before the loop. For an unsigned `i`,
           only `==` is replaced, as `n-s` wraps for `n = 0`. Biasing
           the limit would avoid the wrap, at the cost of one add per
           iteration; not worth it for now. The test is
           `inductionBottom`. As first committed, the signed loops'
           tests weren't replaced either: the check for a signed type
           used `go/types`, and by then the riscv compiler has
           converted the types to its own. It now uses
           `cps.IntegerTypeT`, and `inductionBottom` went from 424 to
           401 instructions, its signed loops no longer keeping `i`.
           The nn benchmarks didn't change, as none of their loops had
           its test at the bottom.
         - A jump back passing a parameter of another lambda in the
           loop, as `L2`'s `i4`, didn't come up: the front end's
           `continue` lambda has that shape, and loops with a
           `continue` statement are reduced, as the simplifier
           changes it first. To check again once rotation exists.
         It didn't come up with rotation either: the simplifier
         substitutes `L` into its entry and `L2` into the jump back,
         which leaves the test of the increment at the end of `B`.
      2. The rotation pass. Started 2026-12-26 (transform's
         `cps/rotate_loop.go`, run before LICM). `exit` is bound at the
         start of `L` rather than before its letrec, so that the
         leaving arm keeps the scope it had. It found a bug in jump
         elision (transform's `backend/assemble.go`): an empty block
         that only jumps had its jump left out if the blocks after it
         were empty jumps that led to the same place, as if falling
         into an empty jump block went on to the block after it,
         rather than taking its jump. Empty jump blocks are now left
         out of the layout entirely, other than a procedure's first
         block (2026-12-27, see below). The tests pass. Per call,
         unchecked, before, rotating all loops, and rotating only
         innermost loops:

             fullyConnected            149,602    149,540    149,539
             anomalyDetection        2,432,897  2,431,245  2,431,235
             convolution             1,459,448  1,464,985  1,434,808
             pointwiseConvolution      813,072    831,679    808,976
             depthwiseConvolution    1,560,397  1,714,361  1,580,845

         Rotating outer loops costs spills: in
         `DepthwiseConvPerChannel`, a middle loop's exit reloads 18
         registers, once per output point. The innermost loops come
         out as g++'s: `pointwiseConvolution`'s is the same 8
         instructions, and `inductionSlice`'s loops are 4, with the
         step falling through into the body. All loops are rotated,
         by the user's decision: LICM is wanted for middle loops at
         least. Rotating only innermost loops is to be looked at
         again if the lost performance can't be recovered.
         - Recovered 2026-12-27, with three changes in transform:
           - Bypass links (`regs/reg_loop.go`, committed). The block
             in the guard that skips a loop that runs zero times gave
             the values live across the loop, but not used in it, a
             short path around the outer loop. They were merged first,
             took the registers there, and were then reloaded at the
             loop's exit. The links in such blocks now count as longer
             than any path. See "Branch probabilities from runs".
           - Biased coloring (`regs/reg_merge.go`, committed). A
             chain prefers the registers of the chains that its links
             connect to and that are already colored. This removed
             the register permutations at the entry and exit of
             `DepthwiseConvPerChannel`'s `filterY` loop: a cycle of 5
             values unchecked and of about 20 checked.
           - Empty jump blocks (`backend/assemble.go`). Jumps and
             branches to them already went to their targets, but they
             kept their places in the layout. In the innermost loop of
             `DepthwiseConvPerChannel` two of them separated a test
             from its false arm, which cost a jump per iteration.
             `repeatedTests` and `repeatedBool` each lost unreachable
             jumps, going from 36 to 34 and from 18 to 17 instructions.

           Per call, unchecked, before rotation, rotated, and with
           the three changes, then g++:

               fullyConnected            149,602    149,540    149,539    149,821
               anomalyDetection        2,432,897  2,431,245  2,431,235  2,438,114
               convolution             1,459,448  1,464,985  1,409,696  1,370,052
               pointwiseConvolution      813,072    831,679    776,212    769,128
               depthwiseConvolution    1,560,397  1,714,361  1,505,657  1,619,577

           Checked, before rotation, rotated, and with the changes:

               fullyConnected            215,595    215,542    215,533
               anomalyDetection        3,501,609  3,500,047  3,499,957
               convolution             6,431,384  6,452,401  6,410,218
               pointwiseConvolution    4,206,640  4,208,859  4,169,972
               depthwiseConvolution    2,934,649  2,905,062  2,810,742
      3. LICM moves calls to `L`'s first arm, and `needGuard`,
         `makeJump` and `guardT` are deleted (with approval).
         - Done 2026-12-26 (transform's `cps/licm.go`). The guard is
           gone. A read moves if its block is one that every
           iteration goes through, now counting a leave from the
           header as the end of an iteration, and if the letrec that
           binds the loop lambda is just before the loop's only entry,
           or can be moved there (`bindAtEntry`). A loop with its test
           in the header then moves only the header's reads, and a
           rotated loop moves the body's too. This also covers the
           header reads that moved before a letrec that was apart from
           its entry. `hoistedReads` went from 397 to 390
           instructions. The nn benchmarks didn't change from rotating
           all loops: their middle loops either write the output or
           have their reads in the conditional that leaves out the
           points outside the image.
  - Later, as an alternative or an addition to rotation: reads that
    never fault, used for the reads moved out of a loop. A read moves
    because its address doesn't change in the loop, and it can't fault
    if the loop would have done it. A read that the loop might not
    have done, such as one in a conditional, could still fault where
    the loop wouldn't. A read that does nothing, giving 0, when its
    address is bad can move from anywhere in the loop, including from
    the conditional in `depthwiseConvolution`, with no guard and
    whatever the loop's shape.
    - Nil: the moved read checks its address against a range of low
      addresses, as a guard page would, in software, so it works
      whether or not the hardware has one. Taking the address range,
      not just zero, covers fields read through a nil pointer, as
      `q.k` reads address 8 when `q` is nil.
    - Range checks: a read of `s[i]` checks `i` against the length,
      even with `-runtimechecks=false`, as a test in the source, such
      as `if i < len(s)`, may be what kept the original read in
      range.
    - Nothing is left in the loop where a moved read was. The
      programs are assumed to finish correctly, so a program that
      would have stopped on a nil read in the loop needn't stop.
    - The same split, into a computation that can't fault and a check,
      applies to division: RISC-V's `div` doesn't trap, and only Go's
      check for zero does.
    - Each moved read costs a test, outside the loop. Reads that every
      iteration does might still be better moved into a rotated
      loop's guard, which costs one test per entry into the loop.
  - The checked counts didn't change. With run-time checks,
    `arrayIndex` always says it may trap, so the address of
    `shape[1]`, and the load after it, can't move. Go rejects a
    constant index that is out of range for an array, so `arrayIndex`
    with a literal index can't trap.
- **Induction variables with loop-invariant coefficients.** Once the
  dimensions are loaded outside the loop, the indexes are linear in
  the loop's index with coefficients that are variables, not
  literals, which `ReduceInductionVariables` doesn't yet handle (see
  "Induction variables" above). It didn't matter for the innermost
  loops here, as their index is the last dimension, with a
  coefficient of 1.
- **Division checks.** `ConvPerChannel` divides by `filtersPerGroup`
  once per output, and each division is checked for zero, even with
  `-runtimechecks=false`. This is outside the inner loops, so it
  costs little here.
- **Branch probabilities from runs.** Run programs in the emulator to
  get real branch probabilities, and use those instead of heuristics
  like the bypass links.
  - The bypass links are in transform's `regs/reg_loop.go`
    (`markBypasses`, 2026-12-27). The register allocator merges
    shorter paths first. A rotated loop's guard has a block that skips
    the loop when it would run zero times. That block gave the values
    that are live across the loop, but not used in it, a short path
    around the outer loop, so they took the registers there from the
    values that the loop uses. The heuristic assumes that a block
    which skips a loop is rarely run. Its links count as longer than
    any path, so their paths are merged last.
  - Counts of how often each branch goes each way could replace this,
    and could also order the allocator's searches by how often their
    links run rather than by loop depth and length.

## Simplification

- **Inlining small procedures** (done, 2026-12-16). A package
  procedure that is small and not recursive is inlined where it is
  called, both in its own package and in packages that import it,
  from a template stored with its package's object (transform's
  `cps/template.go`). Its size is the number of its calls, at most
  16, of which at most 2 may be procedure calls (transform's
  `cps/inline.go`). The limit was 12 until 2026-12-26, when it was
  raised so that the convolution kernels' `Offset`, 13 calls, is
  inlined. Still to do:
  - The limit is a placeholder. Ultimately each primop should have a
    cost, as a procedure call costs much more than, say, a type
    conversion.
- **Constant folding.** Integer arithmetic is folded, and identities
  such as `1*x` are removed, by the rewrite rules in `arith_rules.go`
  (2026-12-12). Still to do:
  - The `minInt` and `maxInt` primops (in `slice_primop.go`), which
    `min`, `max` and `copy` use, have no folding of their own. Calls
    whose arguments are all constants in the source are folded by the
    type checker. Constants that only appear after simplification,
    such as from inlining, are not folded, nor is `min(x, x)`.
  - Check whether comparisons of a value with itself are simplified,
    `x == x` to true and `x < x` to false, and add them if they
    aren't.
- **Recursive local procedures** (`var f func...` followed by
  `f = func...`) work through cells and indirect calls. A simplifier
  rewrite could turn a group of once-assigned procedure cells into a
  `letrec`, making the calls direct. Closure conversion would then
  need a shared closure record for each group.
- **Copy elimination.** This is about the `copyAggregate` calls that
  implement Go's value semantics for aggregates. Assigning an array or
  struct value, or binding one to a variable, copies it into the
  destination's own object.
  - `cps.RemoveFreshCopies` (transform's `cps/fresh_copy.go`) removes
    such a copy when the source is newly made and nothing uses it
    afterwards. The usual case is a composite literal bound to a
    variable, which then uses the literal's object. It handles
    literals and inlined procedures' results.
  - Copies that are still made, because that check can't show they're
    safe to remove:
    - copies in `for` loops, and of values made outside a loop;
    - the results of procedures that are not inlined;
    - parameters, including read-only ones, which needn't be copied
      at all, with care for aliasing such as `f(a, &a)`.
  - Slices and strings were never copied while they were records that
    were never changed (2026-12-02), and now are their parts, which
    assigning copies (2026-12-03, see "Heap allocation of aggregates"
    below). In the TLS handshake, with the device as client, making
    slice records that are never changed cut the bytes of slice records
    from 284768 to 114624, and all allocation from 482360 bytes to
    295368.
  - Removing these needs flow and aliasing analysis: showing that the
    source isn't used again, and that nothing else points to it.
- **Static closures.** A procedure with no free variables that is used
  as a value gets a new one-word closure on the heap at each use. A
  static closure would need static data that holds code addresses,
  with relocations. It is planned with separate compilation, as is
  hoisting procedures with no free variables to the top level.
- **Heap allocation of aggregates** (`TLS_GAPS.md`, "The compiler
  route"; not decided):
  - escape analysis, and stack allocation for aggregates that don't
    escape;
  - caller-provided space for aggregate results;
  - slice headers in frame slots or registers rather than heap records
    (done, 2026-12-03; see below).

  Every aggregate is on the heap now, as an aggregate's value is its
  address. That is an implementation choice, not something the Go spec
  requires.

  Slices have no records (2026-12-03). The front end represents each
  value as a list of parts, given by a function that the back end
  passes to `MakeFrontEnd` (riscv's `valueParts`), and a slice has
  three: its data pointer, length and capacity. A slice variable is
  three variables, a procedure takes and returns a slice as three
  values, and a primop takes a slice's parts and keeps only those it
  uses, as `len` becomes the length. In memory, as a field, an element
  or a package variable, a slice's three words are stored in place, and
  a local slice whose address is taken is one cell holding all three.
  This replaced a first version (riscv's `makeSlice` and
  `slice_split.go`) that made each record and removed it where it
  wasn't needed. That got most of the way: in the TLS handshake, with
  the device as client, allocation went from 95384 bytes to 76056. With
  the parts it is 67928, and the largest event 37880, down from 61800;
  `.text` went from 130924 bytes to 117708, and the instructions
  executed in the 105 functions whose code changed from 2113384 to
  1964289. Structs and arrays that hold slices are bigger, 24 bytes for
  each slice rather than 8, so `append` grows larger arrays
  (`x509.ParseTLVs`' `TLVT` went from 24 bytes to 56), and
  `generateMove` copies them a byte at a time; and a loop that keeps a
  slice across a call keeps three values rather than one.

  Strings followed (2026-12-03): a string has two parts, its data
  pointer and length, stored in place, and riscv's `constantParts`
  splits a string constant into its parts. The handshake makes no
  string records, so this made little difference there: allocation went
  from 67928 bytes to 67976, as the five errors it makes, each a record
  holding a string, have the string's two words rather than a pointer;
  `.data` went from 31264 bytes to 28680, without the literals'
  records; `.text` from 117708 to 118160, from loading each string
  literal's length as well as its address (184 more `li` instructions,
  less 38 null-pointer tests for empty strings); and the instructions
  executed in the 28 functions whose code changed from 26511 to 26313.
  A comparison of two string constants, which inlining can make, is no
  longer folded, as `simplifyCond` folds only comparisons of single
  values; comparing the lengths when they are literals would settle
  most of them.

  Escape analysis is separate from copy elimination. It asks whether an
  object can outlive the procedure that makes it. If it can't, the
  object can live in the frame instead of the heap. It removes heap
  allocations, not copies. The two are related, as both depend on
  knowing what can point to an aggregate. Not copying read-only
  parameters, which is listed under copy elimination, is where they
  meet.

  A first version of the analysis is done (2026-12-02, transform's
  `backend/escape.go`): it marks each `new` whose object can go in the
  frame, as none of the references to it, or to pointers into it, is
  returned, in a nested procedure as a free variable, passed to a jump
  or to a parameter that escapes, or kept by a primop. A value passed
  to one of the package's procedures, or to a procedure nested in one
  that is bound by `let` or `letrec` (2026-12-03), is checked through
  the references to the parameter, and an array whose slice is taken
  through the references to the slice's data pointer. Which parameters
  of each procedure escape is kept in its `objectProcT`, and the
  procedure-call primop gives it to the analysis for calls to the
  procedures of packages compiled earlier. The objects that it marks
  are in the frame (2026-12-02, see `frameT` in `assembler.go`), each
  in a place of its own, zeroed where it is made, as `copyTemplate`
  assumes zeros. In the TLS handshake, with the device as client, they
  were 175544 of the 294504 bytes allocated (153184 without slices of
  local arrays, 88088 without other packages' procedures as well, and
  69800 without following parameters at all), the most being
  `ChaCha20IETF`'s slices and `sha256.compress`'s `w` array. With them
  in frames, the handshake allocates 118960 bytes, and its largest
  event 83960, down from 228808. Following the nested procedures made
  no difference to the handshake: its linked programs are unchanged.
  Still to do:
  - Values passed to jumps, which don't fit the analysis's structure. A
    version that followed them (2026-12-02, not kept) marked 195768
    bytes. A slice is passed to a jump as its parts, its data pointer
    among them (2026-12-03), so a parameter that is sliced into a loop
    variable still escapes, as `msg` does in `Poly1305T.Hash`, by
    `msg = msg[n:]`.
  - Objects that are never live at the same time could share a place
    in the frame. Frames larger than 2047 bytes adjust `sp`, and load
    the incoming stack arguments, by way of `rTemp`; a frame pointer
    would avoid that, and allow objects of sizes known only at run
    time.
  - An object in the frame that is wholly written once it is made,
    such as a parameter's copy, needn't be zeroed first.
  - Arrays made by `make`, and by `[]byte` and `string` conversions,
    stay on the heap, as they are made by `newArray` and the analysis
    follows only `new`. Measured on 2026-12-03 with the handshake's
    `-allocprofile`, and with a scratch copy of the analysis that also
    followed `newArray`: with the device as client, these arrays were
    10624 of the 95384 bytes allocated (10552 of 98200 as server), and
    most escape, as they are returned, kept in `outBufs`, or stored
    where they escape. Those that don't escape, and are made in the
    handshake, are `HmacSha256`'s `k` and `pad`, 64 bytes each, 3360
    bytes in all; `ExpandLabel`'s `info`, at most 1472 (the profile
    gives only the function, and `hkdfExpand`, inlined there, makes
    `out`, which escapes); `sealRecord`'s `plainWithType`, 608; and the
    device's `string(received)`, 96. Only `HmacSha256`'s have a size
    known when compiling, and they could be treated as a `new` of an
    array. The others, at most 2176 bytes (2.3%), would need a frame
    pointer, and a limit with a fallback to the heap, as
    `plainWithType` is as large as a record's body, up to 16 KB.
    `append` allocated more, 30536 bytes, as each call returned a new
    slice record: 9440 in `sha512`'s `Sum`, which appends its padding a
    byte at a time, 10528 in `x509.ParseTLVs`, and 6592 in
    `ExpandLabel`, from its appends to `info` and `hkdfExpand`'s to
    `block`. Since 2026-12-03 it returns the slice's parts instead, and
    allocates only the arrays that it grows: 11112 bytes, or 18440 once
    slices were stored in place, as arrays that hold slices are bigger.
