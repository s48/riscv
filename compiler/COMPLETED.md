# Completed compiler improvements

Improvements from `IMPROVEMENTS.md` that have been done, with what was
measured at the time. Moved here on 2026-12-27. Where an item is only
partly done, its remaining work is in `IMPROVEMENTS.md` under the same
title.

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
    (`transform/loop/induction.go`, primops' `Expression` methods). Not
    yet done: loop-invariant coefficients (`a[j*n+i]` in a `j` loop)
    and outer loops.
  - Done 2026-12-24: linear-function test replacement
    (`transform/loop/test_replacement.go`, primops' `Comparison`
    methods). A loop whose index is used only by its test and its
    increment tests a reduced pointer instead, and `RemoveUnusedInputs`
    removes the index. The inner loop is g++'s 9 instructions. Not yet
    done: a bound computed in the loop's condition, such as `n-1`,
    isn't seen as unchanging until there is loop-invariant code motion.
    The end pointer's computation repeats `outC*accumDepth`, which is
    also computed for the start pointer.
  - Done 2026-12-25: loop-invariant code motion
    (`transform/loop/licm.go`), for all loops, from the most deeply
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
  - Done 2026-12-30: coefficients that are variables, for innermost
    loops. The index of `averagePool`'s inner loop goes up by the depth,
    which is loaded outside the loop, so each iteration multiplied by it
    and added twice where it now has one `add`. A coefficient is a
    constant, or a constant times one variable bound outside the loop,
    its factor. The step is computed once, before the loop, by a copy of
    the multiplication. The loop's tests aren't replaced by tests of
    such a value, as the factor might be negative or zero, so the index
    stays. The test is `inductionVariable`. Per call, unchecked, before
    and after:

                                       default              with -unroll
        averagePool               90,368     77,375      96,833     80,897
        depthwiseConvolution   1,460,466  1,476,338   1,460,466  1,476,338

    The other benchmarks and the TLS programs didn't change.
    `depthwiseConvolution` saves a `mul` in each iteration but gets a
    `j`, from where a block is placed (removed since; see "Blocks that
    leave a loop, placed in it" below), and does more reloading, as the
    new parameter needs a register in a loop that has none to spare.
    With a profile it goes from 1,397,392 to 1,382,000, and
    `averagePool` from 88,558 to 75,629. The size of the code changed in
    seven other tests, by 1 to 11 instructions, for setting up the
    values and the steps.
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
    past it. `rotateLoops` was deleted on 2026-12-30, when ordering blocks
    by their counts replaced it (see "Block layout without a profile").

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
- **Loop-invariant loads.**
  - Done 2026-12-26 (transform's `loop/licm.go`): a call whose only side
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
         - Done 2026-12-26 (transform's `loop/test_replacement.go`): a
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
         `loop/rotate_loop.go`, run before LICM). `exit` is bound at the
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
             than any path. See "Branch probabilities from runs" in
             `IMPROVEMENTS.md`.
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
         - Done 2026-12-26 (transform's `loop/licm.go`). The guard is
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
  - The checked counts didn't change. With run-time checks,
    `arrayIndex` always says it may trap, so the address of
    `shape[1]`, and the load after it, can't move. Go rejects a
    constant index that is out of range for an array, so `arrayIndex`
    with a literal index can't trap.
- **Blocks that leave a loop, placed in it.** Without a profile, the
  block of reloads done when `depthwiseConvolution`'s innermost loop
  exits was placed between the loop's test and the code that the test
  falls into, which cost a `j` in each iteration. Done 2026-12-30
  (`gatherLoops` in transform's `backend/assemble.go`): before
  `rotateLoops`, each loop's blocks are put together, with any others
  that were between them after the last. A profile's block order doesn't
  use this. Per call, unchecked, before and after:

                                     default                  with -unroll
      convolution            1,351,155  1,351,155    1,153,694  1,139,774
      pointwiseConvolution     747,465    747,465      595,922    593,874
      depthwiseConvolution   1,476,338  1,440,242    1,476,338  1,440,242
      softmax                  103,915    103,531      103,372    103,180
      keywordSpotting       32,854,472 32,282,292   24,096,100 24,096,226

  The other three benchmarks didn't change. The TLS client's code went
  from 134,704 bytes to 134,656. Replaced later the same day by the next
  item.
- **Block layout without a profile.** Blocks were placed in the order that
  `cps.FindLoopBlocks` gives them, changed by `gatherLoops` and
  `rotateLoops`. That puts a join before the arms that jump to it, so that
  one arm of `if c {x = 1} else {x = 2}` did two jumps and the other a
  branch and a jump. Done 2026-12-30: the blocks are now always ordered by
  their counts (`orderByCounts` in transform's `backend/block_order.go`),
  which without a profile are estimates (`estimateCounts`). A loop is
  assumed to be left on one trip in ten, and the arms of a conditional are
  otherwise equally likely. `gatherLoops` and `rotateLoops` were deleted.
  Taking the arm that leaves a loop to be as
  likely as the other made `factorExits` 8% slower.
- **Dividing by a power of two.** Done 2026-12-30. Unsigned `/` and `%`
  become `>>` and `&` in the simplifier (`arith_rules.go`), where they
  combine with others. Signed ones are shifts and an add
  (`generatePowerDivision` in `arith_primop.go`), as Go rounds towards
  zero: `/` is up to four instructions and `%` up to six, instead of a `div`
  or `rem` and loading the divisor. That is more instructions but should
  take less time on real hardware, where a division takes many cycles. It
  adds 2,776 instructions to a call of `softmax`.

  Per call, unchecked, before and after block layout, dividing with shifts,
  and not counting lambdas' `let`s (see "Inlining small procedures" below):

                                     default                  with -unroll
      fullyConnected           149,526    149,460      108,639    108,572
      anomalyDetection       2,168,152  2,166,470    1,509,424  1,507,742
      convolution            1,351,155  1,328,888    1,139,774  1,125,251
      pointwiseConvolution     747,465    737,142      593,874    583,551
      depthwiseConvolution   1,440,242  1,377,903    1,440,242  1,377,903
      averagePool               77,375     75,768       80,897     79,162
      softmax                  103,531     74,981      103,180     74,581
      keywordSpotting       32,282,292 31,787,099   24,096,226 23,521,248

  The TLS client's code went from 134,656 bytes to 133,720.

## Simplification

- **Constant package variables** (done, 2026-12-28). A package
  variable is constant if it isn't exported and nothing writes it, or
  passes its address anywhere that it might be written
  (`constant_vars.go`, and `FindReadOnly` in transform's
  `cps/read_only.go`). Each package's object says which parameters'
  data its procedures only read, so an address can be passed to
  another package's procedure. Reads of integers and booleans at known
  places in the constant variables become literals, before and after
  inlining. In `keywordSpotting` all of the kernels' parameters,
  shapes, multipliers and biases are found to be constant. This makes no
  difference by itself, as they are read through the kernels'
  parameters, but specializing uses it.
- **Specializing procedures** (done, 2026-12-28). A call that passes
  literals, or pointers to constant package variables, to a procedure
  that is too large to inline now calls a copy of the procedure with the
  values built in (`specialize.go`). The values built in are those that
  the callee uses in a loop. They and the callee's template are kept in
  its package's object, and the copies belong to the calling package.
  Calls with the same values share a copy. A package has at most four
  copies of a procedure, and if its calls need more, one has the values
  that they agree on. A copy is kept only if its loops have fewer calls
  than the original's. Without that the TLS client got 26 copies, most
  of them for the length of a slice, which made its code 13% larger
  (136,912 bytes to 154,936) with no measurable gain; with it there are 4
  and the code is 142,172 bytes. `-show specialize` prints the values
  built in, the sizes of the loops, and whether the copy was kept.

  | Instructions per call | Before | After |
  |---|---|---|
  | `keywordSpotting`, unchecked | 44,546,259 | 35,938,035 |
  | `keywordSpotting`, checked | 56,017,254 | 45,884,147 |
  | `anomalyDetection`, unchecked | 2,431,225 | 2,168,362 |
  | `anomalyDetection`, checked | 3,499,887 | 3,238,740 |

  Kernels specialized by hand gave 36.0 and 45.9 million for
  `keywordSpotting`. Its nine convolutions use three copies, and the
  program's code grew from 16,832 bytes to 17,488. The ten layers of
  `anomalyDetection` share one copy, whose main gain is not adding a
  weights' offset of zero.
- **Unrolling loops** (done, 2026-12-29). A loop whose counter starts at
  a literal, changes by a literal, and is compared with a literal is
  replaced by a copy for each time that it is done (transform's
  `loop/unroll.go`), before loops are rotated. The literals often come
  from specializing. A loop done at most once is always replaced. Any
  other is replaced if it has no loops in it and the copies have at most
  300 calls in all, which allows both loops of a 3x3 filter. What follows
  a loop is moved out of it first, so that the copies share it. A
  prototype that didn't do this for loops with a `return` in them made
  the TLS client 312,376 bytes, almost all of the growth in
  `processHandshakeMsg`.
  - `keywordSpotting` went from 35.94 to 29.28 million instructions
    unchecked, and from 45.88 to 40.43 checked. Loops that are done at
    most once are about 3.1 million of the unchecked gain. For g++ -O3 in
    one file with the model it is 29.6 million without unrolling and 24.9
    with it. `anomalyDetection` didn't change, as its loops are long.
  - The TLS client's code grew from 142,172 bytes to 151,900, and
    compiling it takes about 6% longer (3.6 seconds to 3.9).
- **Unrolling loops by a factor** (done, 2026-12-29). A loop that is done
  too many times to be replaced by copies does up to eight iterations for
  each test, if the number of times that it is done is known and is a
  multiple of the factor (transform's `loop/unroll_factor.go`). It is done
  after induction variables are reduced, when each array has one pointer
  that is stepped, so that the copies use offsets from it. Unrolling the
  1x1 convolution's loop by four before that, by hand, only went from 8
  instructions per trip to 7.25, as each copy got its own pointers.
  - The number of trips is worked out from the tree (`loop/trip_count.go`)
    and not kept from before the test was replaced, as a later pass might
    make a saved number wrong. Each parameter of the loop is matched with
    the argument that the jump back passes for it, to find one that is
    stepped and tested. Its first value and the limit needn't be known,
    only the distance between them.
    If there are several the smallest count is used.
  - The test can be anywhere that every trip goes through, and there can be
    other conditionals and `break`s. A parameter of the code after a
    conditional that is always passed the same variable is replaced by it
    (`substituteSameArgument` in transform's `simplify/simplify.go`), so that a
    counter that is stepped before an `if` is still seen to be one.
  - `keywordSpotting` went from 29.28 to 24.15 million instructions
    unchecked, against 24.9 for g++ -O3 in one file with the model. The
    1x1 loop is 44 instructions for eight trips. The checked version
    doesn't change, as its tests are of integers that aren't literals.
  - The TLS client's code grew from 140,844 bytes to 149,476, and
    compiling it takes about 2% longer.
- **Unrolling loops in groups** (done, 2026-12-29). When the number of
  times that a loop is done isn't known, or isn't a multiple of a factor, a
  new loop does up to eight iterations for each test for as long as there
  are enough left, and the original loop does the rest (transform's
  `loop/unroll_groups.go`). The test must be `<`, with nothing conditional
  between it and the jump back. A loop that starts at a literal has one
  more test, and any other loop over integers has two, as its limit might
  wrap around when steps are subtracted from it.
  - It isn't done with a factor of less than four, which is for loops of
    more than 30 calls. Their copies save too little. Unrolling the filter
    loop of `depthwiseConvolution` by three made it 5% slower unchecked.
  - Unrolling is now done only with the compiler's `-unroll` flag, as it
    makes the code larger and there is little point in it for TLS. Loops
    that are done at most once are always replaced, which makes the code
    smaller. Without the flag the TLS client is 135,092 bytes, and with it
    184,320.
  - Instructions per call without and with `-unroll`, before the next
    change:

    | | unchecked | with `-unroll` | checked | with `-unroll` |
    |---|---|---|---|---|
    | `fullyConnected` | 149,526 | 108,833 | 215,515 | 202,474 |
    | `anomalyDetection` | 2,168,152 | 1,509,424 | 3,238,510 | 3,017,454 |
    | `convolution` | 1,374,696 | 1,185,307 | 1,775,372 | 1,899,576 |
    | `pointwiseConvolution` | 753,626 | 604,199 | 1,048,604 | 1,034,340 |
    | `depthwiseConvolution` | 1,489,747 | 1,489,747 | 1,624,257 | 1,624,257 |
    | `averagePool` | 90,368 | 97,152 | 98,563 | 105,351 |
    | `softmax` | 104,043 | 103,450 | 110,004 | 109,587 |
    | `keywordSpotting` | 32,854,474 | 24,158,333 | 42,854,898 | 38,966,021 |

  - Loops that are done only a few times can get slower. Each time that
    `averagePool` enters its inner loop, which is done five times and so
    never gets to a group, takes four more instructions, and these are 6,400
    of the 6,784 that unrolling adds. The rest are reloads of spilled
    variables. The checked `convolution` was slower because eight variables
    were spilled around its inner loop. None of them needed to be, and with
    the next change it is faster.
- **An exact test for merging in the register allocator** (done,
  2026-12-29). Two chains were merged, or a link put in a chain, only if
  the Briggs or the George test showed that the result could be colored.
  These only look at the neighbors, and a variable that is live throughout
  an unrolled loop has many, few of them live at the same time. In the
  unrolled `averagePool` links were spilled where at most 21 of the 26
  registers allowed were in use. When both tests fail the coloring's
  removal of chains is now tried to see if it would succeed
  (`staysColorable` in transform's `regs/reg_merge.go`).
  - Unchecked and with `-unroll`, `convolution` went from 1,185,307 to
    1,153,694 instructions, `depthwiseConvolution` from 1,489,747 to
    1,460,466, `pointwiseConvolution` from 604,199 to 595,922, and
    `keywordSpotting` from 24,158,333 to 24,096,100. The checked
    `convolution` went from 1,899,576 to 1,718,695 with `-unroll`, and from
    1,775,372 to 1,764,070 without it.
  - The garbage collector's tests run about 2% fewer instructions. Most of
    the tests don't change, and only `groupExits` is more than 0.1% slower,
    by up to 1%.
  - The TLS client's code shrank from 135,092 bytes to 134,704. Compiling
    and running `averagePool` takes about 1% longer, and 5% with `-unroll`.
- **Spilling by where the loads go** (done, 2027-01-01). When there was no
  register for part of a value's path to a use, the register allocator still
  put as much of the rest of the path in registers as it could. That loads
  the value as early as possible, even if it is only needed on a path that is
  almost never executed. Spilling part of a value now looks at all of the
  value's links that could be in memory, uses a minimum cut to find where
  loading it takes the fewest loads according to the block counts, and spills
  the links that are then of no use, including ones that already had
  registers (`spill` in transform's `regs/reg_spill.go`).
  - Unchecked and with `-unroll`, `keywordSpotting` went from 23,521,248
    instructions to 23,066,598, and from 15,422,207 to 14,967,557 with
    `-vectorize` as well. With a profile the second is 14,913,181, down
    from 15,248,827.
  - With estimated counts `averagePool` executes 64 more instructions, one
    for each output, and `softmax` 45 more. With a profile both execute
    fewer than before.
  - Doing the cut once, after registers had been assigned, was tried first.
    It did as well on most kernels, but the registers that it freed couldn't
    be used for anything else, and `depthwiseConvolution` was 0.3% slower
    with a profile.
  - Constants are only looked at when some part of their path is spilled.
    Doing it for every constant made `depthwiseConvolution` 0.9% slower with
    a profile and none of the kernels faster.
- **Load and store offsets** (done, 2026-12-29). A load or a store at a
  fixed distance from a pointer, such as of a field or an element with a
  constant index, uses the instruction's 12-bit offset instead of
  computing the address first (`load_offset.go`). It is done just before
  register allocation, by changing `pointerRef` and `pointerSet` calls to
  `loadOffset` and `storeOffset`, so that no other pass has to know about
  the offsets.
  - 236 of 519 runs of the tests, with and without run-time checks, are
    faster and none are slower. The kernels that aren't specialized gain
    the most: `convolution` is 2.5% faster unchecked and
    `depthwiseConvolution` 6.1% checked. `keywordSpotting` doesn't
    change, as its kernels are specialized and add their constants to
    indexes instead of to pointers.
  - The TLS client's code shrank from 151,900 bytes to 140,844.
- **Checked array indexes that are literals** (done, 2026-12-28).
  `arrayIndex` with a literal index that is in range is now `dataIndex`,
  which can't trap, so the loads of `shape[1]` and so on move out of the
  loops with the checks too. With checks, a call of `convolution` went
  from 6,410,218 instructions to 1,830,864, `pointwiseConvolution` from
  4,169,972 to 1,077,466, `depthwiseConvolution` from 2,810,740 to
  1,729,499, `averagePool` from 264,075 to 99,581, and
  `keywordSpotting` from 169,668,108 to 56,017,254. An index can become
  a literal that is out of range, by inlining, and it still traps.
- **Inlining small procedures** (done, 2026-12-16). A package
  procedure that is small and not recursive is inlined where it is
  called, both in its own package and in packages that import it,
  from a template stored with its package's object (transform's
  `cps/template.go`). Its size is the number of its calls, at most
  16, of which at most 2 may be procedure calls (transform's
  `cps/inline.go`). The limit was 12 until 2026-12-26, when it was
  raised so that the convolution kernels' `Offset`, 13 calls, is
  inlined.
  - Since 2026-12-30 a `let` or `letrec` that binds only jump lambdas isn't
    counted, as it makes no code (`CodeSize` in transform's
    `cps/cost.go`). That lets `saturatingRoundingDoublingHighMul`, 17
    before, be inlined. By itself it took `softmax` from 103,531
    instructions to 79,947 and left the TLS client's code the same size.
    Raising the limit to 20 instead made that code 7,792 bytes larger.
- **Constant folding.** Integer arithmetic is folded, and identities
  such as `1*x` are removed, by the rewrite rules in `arith_rules.go`
  (2026-12-12).
- **Copy elimination.**
  - `simplify.RemoveFreshCopies` (transform's `simplify/fresh_copy.go`) removes
    a `copyAggregate` call when the source is newly made and nothing uses it
    afterwards. The usual case is a composite literal bound to a
    variable, which then uses the literal's object. It handles
    literals and inlined procedures' results.
  - Slices and strings were never copied while they were records that
    were never changed (2026-12-02), and now are their parts, which
    assigning copies (2026-12-03, see "Heap allocation of aggregates"
    below). In the TLS handshake, with the device as client, making
    slice records that are never changed cut the bytes of slice records
    from 284768 to 114624, and all allocation from 482360 bytes to
    295368.
- **Heap allocation of aggregates** (`TLS_GAPS.md`, "The compiler
  route"):
  - slice headers in frame slots or registers rather than heap records
    (done, 2026-12-03; see below).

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

  A first version of escape analysis is done (2026-12-02, transform's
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
