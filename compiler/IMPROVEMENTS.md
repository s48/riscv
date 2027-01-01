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

- **Multiplying by powers of two** compiles to `mul`, where a shift would
  do. It and `divu` were 5.6% of `collectStress`'s instructions;
  `bitmapWord`'s `/8/64*8` was three of them.
  - Dividing by them is done (2026-12-30; see `COMPLETED.md`).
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
- **The register allocator** (noted 2026-12-29) never reconsiders a link
  that it has spilled. Merging now refuses a link only if the coloring
  algorithm would then fail, and spilling one also spills the others that
  are then of no use (see `COMPLETED.md` for both). What is left to improve
  is the order in which links get registers.
  - Constants come last in that order, and loading them is the largest cost
    (measured 2027-01-01, with a profile, `-vectorize` and `-unroll`). In
    `keywordSpotting` 1,567,975 of the 14,921,447 instructions executed load
    constants, and 528,281 load spilled values. The most common constants are
    128 and the sizes of images (10, 49, 5 and 25). Keeping more of them in
    registers would spill other values, and loading a small constant is
    probably cheaper than loading from memory, so this should wait until the
    emulator has a pipeline model.
  - Storing values somewhere other than where they are created isn't worth
    doing. `keywordSpotting` executes 68,774 stores of spilled values, and the
    best places for them, with the same values in registers, would save 4. In
    `collectStress` it would save 900 of 239,412.

  Two things that were tried, before the change to spilling:
  - A link for a variable that is live across a loop but not used in it is
    as long as the whole loop, so that it comes after shorter links with
    similar counts. Counting its length as zero, or putting it before
    others with similar counts, made `depthwiseConvolution` 2-3% slower
    and the other kernels no better. Why hasn't been looked at.
  - Before the change to merging, giving spilled links the registers that
    are free after coloring didn't help. Using any free register added
    moves and made most of the kernels up to 5% slower, and using one only
    if no move was needed into it changed nothing.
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
  - Done for innermost loops with constant coefficients, along with
    linear-function test replacement and loop-invariant code motion
    (see `COMPLETED.md`), and for coefficients that are variables
    (`a[j*n+i]` in a `j` loop, 2026-12-30). Not yet done: outer loops,
    and coefficients that are products of variables.
- **Bounds checks in loops.** Each `x[i]` is checked (`bltu`), two per
  iteration here. Removing them needs facts about the loop's range and
  the slice's length. The `-runtimechecks=false` flag (2026-12-23)
  leaves out all index checks, and the nn benchmarks are measured with
  it, so this only matters for checked code.
- **Load offsets.** A load at a constant offset from a pointer is
  `mv`, `addi`, then the load at offset 0, where one load with the
  offset would do (the parameter loads at the start of
  `FullyConnected`).
  - Done (see `COMPLETED.md`), for offsets that are fixed distances from
    a pointer. Not yet done: a constant that is added to an index, as in
    `a[i+3]`, where the pointer is made from `i+3` and not from `a+i`.

The rest of this section was seen in the convolution benchmarks
(`../nn`, 2026-12-26): `convolution` (3x3), `pointwiseConvolution`
(1x1) and `depthwiseConvolution` (3x3), translated from TensorFlow
Lite Micro's `ConvPerChannel` and `DepthwiseConvPerChannel`. A call is
6,783,230, 4,384,818 and 2,919,808 instructions, unchecked, against
1,370,052, 769,128 and 1,619,577 for g++ -O2 on the C++ (clang++ -O2:
1,442,960, 864,453 and 1,379,026). That is 67.6, 66.9 and 86.2
instructions per multiply-accumulate, against g++'s 13.7, 11.7 and
47.8.
- **Loop-invariant loads.** With `Offset` inlined, the inner loop of
  `pointwiseConvolution` is 27 instructions: each of its two indexes
  loads the shape's three dimensions again, and then multiplies and
  adds them. The loop writes nothing, so the loads give the same
  values in every iteration, but loop-invariant code motion moves
  only calls without side effects, and a load reads state. g++ loads
  the dimensions outside its innermost loop, which is then the same 8
  instructions as `fullyConnected`'s.
  - Done for reads that the loop does in every iteration, which move
    to just before a rotated loop (see `COMPLETED.md`).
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
  - With run-time checks, `arrayIndex` always said it may trap, so
    the address of `shape[1]`, and the load after it, couldn't move.
    Done 2026-12-28 for literal indexes that are in range (see
    `COMPLETED.md`).
- **Induction variables with loop-invariant coefficients.** Done for
  innermost loops (2026-12-30; see `COMPLETED.md`), which doesn't
  matter for the ones here, as their index is the last dimension, with
  a coefficient of 1. The ones that would matter are in outer loops.
- **Division checks.** `ConvPerChannel` divides by `filtersPerGroup`
  once per output, and each division is checked for zero, even with
  `-runtimechecks=false`. This is outside the inner loops, so it
  costs little here.
- **Branch probabilities from runs.** Done for block layout and
  register allocation (2026-12-28). A build with `-writeprofile` has
  the emulator count how often each branch and call runs. A rebuild of
  the same sources with `-profile` gets from those counts how often
  each block ran, just before register allocation.
  - The register allocator orders its searches by the smallest count
    of a path's links, compared by powers of two, and then by length.
    It weights register preferences by how often each move would run.
    This replaced the bypass links (`markBypasses`), which made the
    paths through a block that skips a loop merge last. A block that
    skips a loop that is always entered runs 0 times, so its paths now
    come last because of their counts.
  - Without a profile, each block's count is estimated as 10 raised to
    one more than its loop depth. A conditional's arm that skips a
    loop, when another arm enters it, is divided by 10, as loops are
    assumed to be entered nine times out of ten. Without that,
    `depthwiseConvolution` was 42,561 instructions slower than with
    the bypass links.
  - Powers of two put close counts that fall on either side of one in
    different classes. In `DepthwiseConvPerChannel` the edge back to a
    loop's header ran 3,840 times and the loop's body 4,096, so the
    values carried around the loop ranked below those used within an
    iteration. That costs 16,175 instructions more than ordering by
    loop depth did.
    Moving the boundaries, or ordering by count divided by length,
    fixed that but made other benchmarks slower by about as much.
  - Passes before register allocation, such as inlining, unrolling and
    loop-invariant code motion, don't use counts yet. They could mark
    the node tree so that counts can be connected back to them.
- **Block layout.** With a profile, blocks are ordered by their
  counts (transform's `backend/block_order.go`, 2026-12-28). Blocks are
  joined into chains, taking the edges in order of how many jumps and
  branches each would save by falling through, and the chains are
  placed with the most often run first. Loops come out rotated without
  a separate step. Over all the tests, 1.9% fewer instructions run
  with a profile than without one. Since 2026-12-30 blocks are ordered in the same way
  without a profile, using estimated counts (see `COMPLETED.md`). What
  follows was seen before that.
  - Layout counts the jumps and branches executed, which is what the
    emulator measures. It doesn't try to make each conditional's usual
    case fall through, which real hardware would reward (see "Wait for
    timing").
  - Seen without a profile in `pointwiseConvolution` (2026-12-27),
    whose call is 776,212 instructions, unchecked, against g++'s
    769,128. That is about 3.5 per output, of which there are 2,048.
    Its innermost loop is 2 instructions shorter per output than
    g++'s, and inlining `MultiplyByQuantizedMultiplier` saves about
    11, as g++ calls it. But each output does 8 `j` instructions to
    g++'s 1:
    - The block that adds the bias is out of line, so the usual case,
      with a bias, branches to it and jumps back.
    - The arm of each loop's guard that enters the loop jumps to the
      start of the body, as the block that increments and tests is
      between them.
    - Each loop's exit jumps back to the code that follows the loop,
      which is placed earlier. The simplifier substitutes `L2` into
      the end of `B`, so the increment and test of a loop become the
      exit of the loop inside it, which has two predecessors: that
      loop's test and its guard's arm for zero iterations.
    - A block is placed between one test and the test that follows it.
    - The innermost loop is entered by a jump over its increments.

    The `filterY` and `filterX` loops are done once per output, so
    each of these costs a jump per output. About 7 of the 8 could go,
    about 14,000 instructions per call. The rest of the gap is mostly
    Go's shifts in `MultiplyByQuantizedMultiplier`: a left shift by 64
    or more gives 0 and a signed right shift by 64 or more is one by
    63, which costs 6 instructions (`sltiu`, `neg`, `and`, and
    `sltiu`, `addi`, `or`) that C++, where such shifts are undefined,
    doesn't need.
  - With a profile (2026-12-28), `pointwiseConvolution`'s call,
    unchecked, does 1.04 `j` instructions per output instead of 8.07.
    It is 768,491 instructions, against 776,181 without a profile and
    g++'s 769,128.
  - Leaving out the assembler's `rotateLoops` made all the nn
    benchmarks slower except `depthwiseConvolution` (`fullyConnected`
    went from 149,539 to 165,730), and leaving a header in place when
    the block that jumps back to it ends with a branch changed none of
    them.

The rest of this section was seen in the `averagePool` and `softmax`
benchmarks (`../nn`, 2026-12-28), translated from TensorFlow Lite
Micro's `AveragePool` and `Softmax`. A call is 91,065 and 104,048
instructions, unchecked, against 66,449 and 74,702 for g++ -O2 on the
C++.
- **Induction variables with loop-invariant coefficients**, again (see
  above). `averagePool`'s inner loop goes along a row of the image, so
  its index goes up by the depth, a variable. Done 2026-12-30 (see
  `COMPLETED.md`): the loop is 6 instructions to g++'s 5, and a call is
  77,375.
- **Counters that needn't be kept in a loop.** The other instruction in
  that loop is `filterCount++`. g++ adds the number of iterations once,
  after the loop.
- **Literals moved back into loops.** The simplifier rewrites
  `x + (n+2)` as `(x+n) + 2`, even if `n+2` was computed outside the
  loop that `x` changes in. It was seen in the `factorLoops` test, where
  the step of a reduced value is `n+2`: each step is an `add` and an
  `addi`.
- **Small procedures with branches.** `softmax` makes 2,760 calls a run
  to `saturatingRoundingDoublingHighMul`, which is over the inliner's
  limit. g++ inlines it. At about 20 instructions each, with the call,
  they are about half of the total. Most of the calls have a constant or
  two equal arguments, which would settle some of the tests if they were
  inlined. Done 2026-12-30: it was one over the limit, and two of the calls
  counted were `let`s that bind only jump lambdas, which make no code (see
  "Inlining small procedures" in `COMPLETED.md`). A call of `softmax` is
  now 74,981 instructions.
- **Filters with one input channel.** The first layer of
  `keywordSpotting` is the only large one that is slower than g++'s
  (12,950,872 instructions to 12,085,150). Its input has one channel, so
  the innermost loop of `ConvPerChannel` runs once for each point of the
  filter, and most of the time goes to the code around it: about 48
  instructions a point to g++'s 44. Each point has a `mul` for
  `dilationWidthFactor*filterX`, which is another induction variable
  whose coefficient is a variable, a jump into the innermost loop,
  another back from it, and a reload of a spilled value.

## Simplification

- **Constant package variables.** Reads of integers and booleans at
  known places in package variables that never change are replaced by
  their values (done 2026-12-28; see `COMPLETED.md`). Still to do:
  - Exported variables are never constant, as another package could set
    them, and neither are strings.
  - A composite literal with a boolean in it isn't static data, only
    ones whose elements are all integers are, so it is written when the
    program starts and isn't constant (`staticLiteral` in the front
    end).
  - Reads at places that aren't known, such as `table[i]`, still count
    as reading memory that could change, so they can't move out of a
    loop that writes anything.
  - A variable whose reads are all folded is still in the data.
- **Specializing procedures** to values that their callers know (done
  2026-12-28; see `COMPLETED.md`). Still to do:
  - A value that doesn't make the loops smaller still counts when calls
    are compared, so calls that differ only in it get separate copies. The
    TLS client has three copies of `poly1305Blocks`, 1,332 to 1,416 bytes
    each, whose loops have 131 or 132 calls where the original's have
    133. Two of them differ only in having the length of a slice built
    in.
  - Whether a copy is kept depends only on its own loops, so one whose
    only use would be to pass a value on to another procedure isn't kept.
  - A procedure whose calls have all been changed to call copies is still
    in the code, even if it is in the main package, where nothing else
    can call it.
  - Which inputs are worth building in (`loopInputs`) is a heuristic:
    those that a loop uses, or that a value it uses is computed from. An
    alternative is those that would let a call be folded if they were
    known. Tried 2026-12-29, on the programs there are now, with the same
    check on which copies to keep:

    | Inputs | `keywordSpotting`, unchecked | checked | `anomalyDetection`, unchecked | TLS client, bytes |
    |---|---|---|---|---|
    | Used in a loop (now) | 35.9M | 45.9M | 2.17M | 142,172 |
    | Fold a call other than a conversion | 41.9M | 53.0M | 2.43M | 156,108 |
    | The same, or might be an identity, as in `x + 0` | 40.4M | 51.2M | 2.17M | 160,124 |
    | Used in a loop, or decide a conditional | 35.9M | 45.9M | 2.17M | 160,108 |

    So folding doesn't replace the current rule, but it does find inputs
    that the rule misses:
    - One that decides a conditional before any loop. If a procedure
      starts with a conditional that has a small arm and a large one, a
      call that is known to take the small arm should have just that arm
      inlined. The programs here don't show what this is worth, as none
      of them is known to have such a call in an inner loop.
    - One that decides a value that a loop uses, as in
      `if fast { step = 4 }` before the loop. (Not tried.)
  - Copies aren't considered for inlining, even if building in the values
    makes them small enough (see `cps.IsSmallProc`).
  - Whether a copy is kept depends only on the number of calls in its
    loops, and not on how often they run or on the size of the code.
    Specializing, like inlining, trades code size for speed, so both
    should count. With the last rule in the table the TLS client keeps
    four copies of `EncodeTLV`, each only to remove one small loop. A
    higher threshold isn't the answer, as the copy that makes
    `anomalyDetection` 11% faster removes 1 call of 55. How often the
    code runs could come from a profile.
  - Which procedures to specialize could come from a file of
    instructions, which could be made from a profile.
  - When a copy passes on a pointer that it was given, what it points to
    isn't known in the procedure that it is passed to. Literals that are
    passed on are.
  - Values in local variables, such as parameters that the caller builds
    itself, aren't known.
  - A literal that a loop uses in a register is loaded each time around,
    where a parameter stays in a register. This is why the lengths that
    indexes are checked against aren't built in.
- **Unrolling loops** (with the `-unroll` flag, loops done a small, known
  number of times are replaced by copies, and others are unrolled by a
  factor, with a second loop for the leftovers if there can be any,
  2026-12-29; see `COMPLETED.md`). Still to do:
  - Not unrolling loops that are done only a few times, which can make them
    slower, as in `averagePool`. A profile has the number of trips, but
    isn't attached until just before register allocation, after unrolling.
  - Unrolling in groups when a conditional is between the test and the jump
    back, as in a loop with its test at the top and a `break`.
  - In an unrolled loop the test uses the last copy's pointer, which takes
    an `addi` that would not be needed if the limit were changed instead.
  - Rotating loops that have a `break` or a `return`. What follows such a
    loop is in a lambda that is bound in the loop's header, and
    `RotateLoops` leaves loops with lambdas in their headers as they are.
    The unroller moves these lambdas to before the loop (`moveLambdas`),
    which could be done for all loops.
    Such a loop can be unrolled by a factor without being rotated, but if
    its test is at the top then the trip that only does the test counts as
    one, so a loop of 64 has 65 and is unrolled by five and one of 96 has
    97 and isn't unrolled.
  - Only the size of the copies is limited, and not how much a procedure
    grows in all or how often it runs.
  - A frame whose spill slots go past 2047 bytes makes the compiler panic
    ("sFormat imm12 out of range"), as the saved registers are stored
    after them with offsets from `sp`. Seen only in a prototype with a
    limit of 2000 calls.
- **Better estimates of size and time** (noted 2026-12-29). Inlining,
  unrolling and specializing use `CodeSize` and `LoopTime` in transform's
  `cps/cost.go`, which only count calls, including those that will make
  closures for the lambdas. Each primop should say how much code it is and
  how long it takes. The closures made where package procedures are used as
  values, and the loads of a closure's variables, aren't counted.
- **Common subexpression elimination** (noted 2026-12-29). Transform's
  `simplify/cse.go`, a first step towards eliminating partial redundancies, is
  never called, as it didn't help much with the compiler's previous use.
  It might now: the depthwise convolution in `keywordSpotting`, whose
  filter loops are unrolled, computes `y-1`, `y+1` and `y*5` several times
  each before its inner loops. Values would be live for longer, and that
  procedure already spills many, so it has to be measured.
- **Simplifying again after each pass** (compile time; noted and
  measured 2026-12-28). `foldConstantReads`, the inliner,
  `specializeCalls`, loop rotation, moving loop-invariant code and
  reducing induction variables each call `front.SimplifyTopLevel` on the
  procedures that they change, which is probably more than they need.
  Compiling the TLS client calls it 550 times, including the first time
  for each procedure, and these take 0.77 of the 3.7 seconds: 0.54 in
  the first `SimplifyNext`, 0.13 in the second, 0.06 in the calls to
  `CheckNode`, and 0.03 in everything else. So there is little to gain
  from leaving out the other steps. Why `SimplifyNext` takes that long,
  and how much of it is for the later calls, hasn't been looked at.
  - It repeats the SSA conversion (`SimplifyCells`), which finds the
    basic blocks, live variables and dominators whether or not there are
    any cells, and almost certainly does nothing after the first time.
    One case to check is inlining, which might make a cell convertible
    that wasn't before, by removing the closure that it was used in.
    It takes only 0.012 seconds in all.
  - `SimplifyWithContext` walks the whole tree even if nothing has
    changed. It takes 0.011 seconds. `SimplifyNext` visits only what was
    marked as changed.
  - `CheckNode` is called after every step, seven times in each call to
    `SimplifyTopLevel`.
- **Inlining small procedures** (done, 2026-12-16; see `COMPLETED.md`).
  A procedure is inlined if its size, the number of its calls, is at
  most 16, of which at most 2 may be procedure calls (transform's
  `cps/inline.go`). Still to do:
  - The limit is a placeholder. Ultimately each primop should have a
    cost, as a procedure call costs much more than, say, a type
    conversion.
- **Using the whole program's calls** (noted 2026-12-30). The entire
  program is compiled, so what is inlined and what is kept could depend
  on how often each procedure is used. So far only an unexported
  procedure's uses count: it is erased if it has none, and inlined
  whatever its size if its only use is a call (`inlinePackageProcs` in
  `compiler.go`). Imports are compiled before the packages that use them,
  so an exported procedure's uses aren't known when it is compiled.

  In the finished programs, where "unused" is what can't be reached from
  the start or the initialization procedures:

                                     code   unused          called from one place
      TLS client                  131,920   82 (18,416)     22 (19,504)
      TLS server                  131,456   85 (20,712)     19 (16,744)
      keywordSpotting, unchecked   15,892   26  (9,960)      6  (3,688)

  Code is in bytes. The others are the number of procedures and, in
  parentheses, their bytes. There are three things to do, in this order:
  - Leave out unused procedures. This would save the most and is the
    simplest, as it can be done when linking, without counting uses
    beforehand. Most are exported procedures that the program doesn't
    call, such as `x509.BuildSignedEd25519`, and kernels, such as
    `kernels.Softmax`, all of whose calls go to specialized copies.
  - Inline procedures that are called from one place, which removes the
    call and the original. Most of these are large or rarely called, so it
    would save more space than time, and it could cause more spilling, as
    the caller and the callee would share the registers. Some are
    specialized copies, such as `kws01.Softmax(6)`, which are made after
    inlining is done. Those need only another look after specializing, so
    they could be done first. The exported ones need the count below.
  - Make the size limit depend on the number of uses. Inlining a procedure
    everywhere adds about (uses - 1) * size, less the calls that are
    removed, so one that is called two or three times could have a higher
    limit than 16. Raising the limit to 20 for all of them made the TLS
    client's code 7,792 bytes larger.

  Counting the uses of exported procedures takes a pass over all of the
  type-checked source, from the entry point, before the first package is
  compiled. The numbers of calls would be approximate, as inlining,
  specializing and unrolling copy calls and simplifying removes them.
  Whether a procedure is used as a value has to be exact, as its code is
  then needed even if every call to it is inlined.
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
  - `simplify.RemoveFreshCopies` (transform's `simplify/fresh_copy.go`) removes
    such a copy when the source is newly made and nothing uses it
    afterwards (see `COMPLETED.md`).
  - Copies that are still made, because `simplify.RemoveFreshCopies` can't
    show they're safe to remove:
    - copies in `for` loops, and of values made outside a loop;
    - the results of procedures that are not inlined;
    - parameters, including read-only ones, which needn't be copied
      at all, with care for aliasing such as `f(a, &a)`.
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
    escape (a first version is done, see `COMPLETED.md`);
  - caller-provided space for aggregate results.

  An aggregate's value is its address, so every aggregate is an object
  in memory: in the frame where escape analysis shows that it can't
  outlive the procedure that makes it (see `COMPLETED.md`), and
  otherwise on the heap. That is an implementation choice, not
  something the Go spec requires.

  Slices and strings are their parts (2026-12-03, see `COMPLETED.md`).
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

  A first version of the analysis is done (2026-12-02, see
  `COMPLETED.md`). Still to do:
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
