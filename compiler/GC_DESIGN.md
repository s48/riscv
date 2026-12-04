# Garbage collector design

A first garbage collector for the riscv compiler's programs, as of
2026-11-30. It is a two-space copying collector, written in the Go
subset, that runs between events. The design should also allow a more
capable collector later.

## Goals and constraints

- **Event-driven.** The application handles one event at a time, and
  collection happens between events. Only the package variables, and
  the frame of the procedure that asks for the collection, can hold
  heap pointers then (see **Roots**). For now, only the package
  variables can (decision 10).
- **No polymorphism.** Every value has a static type, and there are no
  interfaces or run-time type information. The layout of every object
  is known at compile time, but it still has to be recorded in each
  object, as the next section explains.
- **Written in Go**, in the compiler's subset, using a few primops for
  raw memory access. Two-space copying will probably not be enough for
  the final system, and Go is easier to change than assembly.
- **The collector does not use the heap.** Its state is in package
  variables, which are static, and its tables are read-only data.
- **Read-only descriptors.** The compiler describes every heap object's
  type and every package variable, in read-only data that is not in
  the heap.
- **Tests** run a top-level loop that alternates calls to the collector
  with calls to other code.

## How values are represented now

These are the facts the design depends on.

- An aggregate (array, struct) is referred to by the address of its
  data. A value of aggregate type *is* that address.
- A slice is three values, the address of its first element, its
  length and its capacity, which a variable, field or element of a
  slice type holds in place, one after another. A nil slice's data
  pointer is null (2026-12-03; from 2026-12-02 a slice's value was the
  address of a record of the three, and before that a slice was an
  aggregate, stored in place).
- A string is two values, the address of its first byte and its length,
  which a variable, field or element of a string type holds in place,
  like a slice's first two. A string that has never been set has a null
  data pointer and a length of zero (2026-12-03; from 2026-12-02 a
  string's value was the address of a record of the two, which was
  never changed once made, and before that strings were aggregates,
  stored in place).
- Aggregates nested in arrays and structs are stored in place, so an
  aggregate part's value is an address inside its containing object.
- Objects have no headers. Allocation bumps `thread.heapPointer`
  (`allocate` and `allocateDynamic` in `core_primop.go`), traps at
  `thread.heapLimit`, and never frees anything.
- There are four allocation sites:
  - `new`: aggregates, and closures made by closure conversion. An
    object that the escape analysis finds can't outlive the procedure
    that makes it is in the procedure's frame instead, with no header
    (2026-12-02, see `frameT` in `assembler.go`). Frames aren't
    scanned, and no object that the collector can reach points into
    one;
  - `makeCell`: cells for local variables that are captured and
    assigned, or whose addresses are taken: 8 bytes, 16 for a
    string, or 24 for a slice;
  - `methodValue`: a 16-byte `{entry, receiver}` closure;
  - `make`: the array behind a slice, whose size is known only at run
    time.
- Pointers that are not into the heap:
  - string literals' bytes, templates, and package variables, all in
    `.data`;
  - code addresses, including the first word of every closure;
  - the zero-size object in the thread object.
- Values cross calls in callee-saved registers or in frame slots
  (`frameT`).

## Object layout

Every heap object has a one-word **header** just before its data. The
object's value (its address) is still the address of its data, so code
that uses objects does not change. Only allocation writes the header.

| Kind | Header | Data |
|---|---|---|
| fixed-size object | descriptor address | `size` bytes |
| `make`'d array | descriptor address, then the element count | count × element size |

Descriptors are 8-byte aligned, so the header's low bit is free. During
collection, a copied object's header is replaced by its new address
with the low bit set: the **forwarding pointer**.

The header costs 8 bytes per object, and 16 for a `make`'d array. Each
allocation also sets the object's bit in the object-start bitmap (see
**Interior pointers**). Writing the header takes about three more
instructions: load the descriptor address (`auipc`/`addi`, relocated)
and store it. Setting the bit takes about eight: the bit's index from
the object's offset in the heap, then a load, `or` and store of its
bitmap word. The tests with exact instruction counts will change.

**Done (step 1): allocation calls a library routine.** Inline, the
header and the bit would make about seventeen instructions at every
allocation site, and need more scratch registers than a primop has.
The routines are `allocateObject` and `allocateArray`, in `library.go`.
- Arguments: a0 is the data size, a1 the descriptor's address, and, for
  `allocateArray`, a2 the element count.
- Result: the data's address in a0.
- Registers changed: ra and a0-a3.

A call site is about five instructions: the size, the descriptor's
`auipc`/`addi`, and the `auipc`/`jalr` call. `arrayLiteralNested` went
from 51 instructions to 50.

## Descriptors

A descriptor gives a type's size and the offsets of the words in it
that hold pointers. Your answer 2 chose offset arrays over bitmaps, as
faster and easier to use. As implemented in step 1 (`heap_descriptor.go`), it is a
sequence of 64-bit words:

| Word | Contents |
|---|---|
| 0 | element size, in bytes |
| 1 | element count, or 0 for a `make`'d array, whose count is in its header |
| 2 | the number of pointer words in each element |
| 3 … | their byte offsets in the element, in increasing order |

An object that is not an array has one element. Its data is its
elements, one after another, rounded up to 8 bytes.

- **Arrays**, whether fixed-size or `make`'d, are their element's
  layout and a count, so `[1000]T` does not list a thousand offsets.
  Arrays nested inside other types are expanded: each of their pointer
  words is listed.
- **Pointer words** are pointers, the data pointers of slices and
  strings, which are their first words, procedure values (pointers to
  closures), and captured references to cells or aggregates. A method
  value's receiver is one when it is an address. Code addresses are not
  listed: they are outside the heap, and the collector would skip them
  anyway.
- Each module writes the descriptors it uses into a `.rodata` section.
  (You had no preference between `.rodata` and `.text`.) `.rodata`
  keeps data out of the code, so `objdump` doesn't disassemble it, and
  the linker script can put it in the existing read-only segment after
  `.text`, so no new segment is needed. Two modules may each have a
  copy of the same type's descriptor; the collector never compares
  descriptors, so this is harmless.
- Closure conversion makes the closure record types, so a closure's
  descriptor is made from its record type, the same way as for any
  struct.

## Roots

- **Package variables.** Each module writes a table of
  `{address, descriptor}` entries, one per package variable that holds
  or contains pointers, into a section of its own, such as `.gcroots`.
  The collector scans each variable with its descriptor, using the same
  code that scans heap objects. Per-variable entries also help with
  debugging, as each entry names a variable.
  The linker script collects the tables between start and end symbols,
  as it does `.init_array`, so the collector reads one table for the
  whole program. The addresses are `R_RISCV_64` relocations against
  `.data` or the variables' symbols.
  - **As implemented in step 2** (`gcRoots` and `addGcRoots` in
    `object.go`): each entry is two words, the variable's address and
    its descriptor's address, relocated against `.data` and `.rodata`.
    A variable's descriptor is the one a heap object of its type would
    have, so an array variable is its element's layout and a count. A
    slice or string variable holds its parts, three words or two, of
    which the first is a pointer.
  - The linker script puts `.gcroots` after `.rodata`, in the
    read-only segment, between `__gcroots_start` and `__gcroots_end`.
  - **Decision (2026-12-01):** `_start` stores the two bounds in the
    thread object, as it does the heap's, so neither the collector nor
    the test driver needs the linker's symbols.
- **The frame of the procedure that asks for the collection.** This is
  your answer 5, which is more flexible than forbidding live pointers
  across the call.
  - **Superseded for now (2026-12-01, decision 10):** the compiler is
    not involved in collector calls. The program calls the collector
    as an ordinary procedure, and nothing live across the call holds a
    heap pointer: a program saves its live values in package variables
    explicitly before the call. There are few collector calls, and how
    the real runtime will call the collector isn't known yet, so a
    general mechanism isn't worth the effort. The rest of this item
    is the earlier plan, kept for when frames are scanned.
  - The call to the collector is a primop that clobbers every
    allocatable register. The register allocator therefore puts every
    value live across it in a frame slot, including the procedure's
    own closure, if it has one.
  - At that call the compiler writes a **frame descriptor**: the frame
    offsets of the slots that hold pointers. It passes its address and
    the stack pointer to the collector, which updates those slots.
  - Frames further down the stack are not scanned. They have to hold no
    heap pointers. In a program whose event loop is called by `_start`,
    they don't. A later collector can have a descriptor for every call
    site and scan the whole stack the same way.

## Interior pointers

This is the main open question. A copying collector must copy each
object whole and only once, so that sharing survives. When a pointer
points into the middle of an object, the collector has to find where
that object starts. Interior pointers come from:

1. **A slice of an array that is a whole heap object**, such as
   `make([]byte, n)[i:]` or a slice of a heap-allocated array.
2. **A slice of an array inside a struct or another array**, such as
   `w.tmp[:]` or `x.rows[i][:]`. Its capacity reaches the end of the
   inner array, not of the object.
3. **Plain pointers** such as `&x.f`, `&a[i]`, and `&x.arr`. They carry
   no capacity at all.

Pointers that are not stored in the heap, in package variables or in
the top frame at a collection don't matter. That covers most of the
crypto code's use of `w.tmp[:]` and `&w.x1`, as they are only passed
down to callees. But nothing stops a program from storing any of these
three kinds, so the collector has to handle all of them.

Your answer 3 handles case 1, either way:

- **A base pointer in every slice.** Every slice becomes four
  words. This handles case 2 as well, if the base of the containing
  object is known where the slice is made. It isn't always known: when
  the array is reached through a pointer that is itself interior, such
  as `(*p).arr[:]`, the base has to come from somewhere. Following that
  through means fat pointers for case 3 too.
- **A length word at the end of every array, as well as its header.**
  Data plus capacity reaches the trailer, and from there the start.
  This works only for case 1.

**Decision (2026-11-30): an object-start bitmap, with bits set at
allocation time.** This covers all three cases.

- **Layout:** one bit per 8 bytes of the heap, marking the address of
  each object's header. A single bitmap covers both semispaces, so a
  bit's position depends only on the address, and stays the same when
  the spaces swap. It is 1/64 of the heap's size, and lies outside the
  semispaces.
- **Allocation** sets the new object's bit. The size is known right
  there, and the cost is a few instructions per allocation, not a
  pass over the heap at each collection. (Making the bitmap at the
  start of a collection would make each collection's cost depend on
  the size of from-space, not only on the live data.)
- **The collector** sets each copied object's bit in to-space as it
  copies it. After the collection, it clears the bitmap words that
  cover the part of from-space that had been allocated. That is one
  store per 512 bytes allocated, which is small next to the
  allocations themselves.
- **Finding an object's start:** search backward from the pointer for
  the nearest set bit. A 64-bit bitmap word covers 512 bytes, so the
  search is short except inside large arrays.
- **Slices and pointers stay as they are:** no base pointers, no
  trailers.
- **A pointer just past the end of an array**, as from `a[len(a):]`,
  lands on the next object's header. The collector must not take that
  pointer as belonging to the next object. It is resolved by finding
  the nearest object start strictly *below* the pointer, as no pointer
  ever points at a header itself, only at data, which starts 8 or 16
  bytes after it.
  - **Decision (2026-12-01):** the "strictly below" rule is the fix.
    Keeping the original pointer when the new capacity is zero, as Go
    does, would cost a test in every `slicePointer`. The rule costs
    nothing, as the search just starts a word lower. The TODO in
    `type.go` that proposed Go's approach was replaced by a note.
    `collectBasics` and `collectLoop` each keep such a slice live,
    with garbage right after its array.

## The collector

A Cheney two-space collector:

1. Forward each root: each word at a root-table entry's offsets (and,
   once frames are scanned, each slot in the frame descriptor).
   - A word that isn't an address in from-space is left as it is.
   - Otherwise, find the object's start from the bitmap. If its header
     is a forwarding pointer, use it. If not, copy the header and data
     to to-space, set the copy's bit in the bitmap, and write the
     forwarding pointer into the old header.
   - Store the new start plus the word's offset within the object.
2. Scan to-space from its start, object by object, using each header's
   descriptor (or array count) to forward each pointer word. Stop when
   the scan reaches the allocation pointer.
3. Clear the bitmap words for the allocated part of from-space.
4. Swap the spaces: the heap pointer becomes the end of the copied
   data, and the limit becomes to-space's end.

Running out of space during an event still traps, as now. The heap has
to be large enough for the worst single event.

### Runtime support

- **Thread object fields:** the two semispaces' bounds, and the
  bitmap's address and the heap base that bit indexes count from, set
  up by `_start`. Allocation reads the bitmap fields as it reads the
  heap pointer and limit.
  - **As of step 3:** the thread object is:
    - the current space's start (0), the heap pointer (8), and the
      current space's end (16);
    - the zero-size object (24);
    - the bitmap's address (32), and the address its first bit is
      for (40);
    - the other space's start (48) and end (56);
    - the root table's start (64) and end (72).
  - **Memory, as of step 3:** the thread object, with the bitmap right
    after it, is at the start of the emulator block at 0x80050000.
    The two spaces, 64 KB each (`spaceSize` in `object.go`), are the
    next two blocks, space 0 at 0x80060000 and space 1 at
    0x80070000. The program allocates from space 0 first.
    **Since 2026-12-01** the emulator's layout has a 1 MB program
    space and a 256 KB stack, so the thread object is at the
    emulator's `ThreadAddress`, 0x80140000, and the spaces are at
    0x80150000 and 0x80160000. The bitmap
    covers both spaces, 2 KB, and its first bit is for space 0's
    start, whichever space is current.
- **Primops,** usable only by the runtime package
  (`github.com/s48/riscv/compiler/runtime`, already reserved for
  routines written in Go):
  - load and store a 64-bit word at an address held in a `uint64`;
  - copy words;
  - the address of the thread object, which holds the heap's and the
    root table's bounds;
  - the collector call that clobbers every register and passes the
    frame descriptor and stack pointer. Not needed for now
    (decision 10).
  - **As of step 3:** `Load`, `Store`, `CopyWords`, `Thread` and
    `Trap`, declared in the package `runtime/primitives`. **Decision
    (2026-12-01):** for now any package may use them; the ordinary
    primitives will be separated from the system-only ones later.
    `Trap` was added for errors the runtime can't recover from.
- **No allocation in the collector.** It keeps its state in package
  variables. The compiler can enforce this by rejecting any
  allocation primop in the runtime package.

## Order of work

1. **Done.** Headers, descriptors and the bitmap.
   - `new`, `makeCell`, `methodValue` and `newArray` (used by `make` and
     the string conversions) call the allocation routines.
   - Each module writes its descriptors into `.rodata`.
   - The test driver runs `checkHeap` (`cmd/check_heap.go`) after every test,
     instead of using new primops. It walks the heap from its base to
     the heap pointer and checks:
     - every header, descriptor and bitmap bit;
     - that every word a descriptor lists holds zero or an address,
       pointing into some object's data if it is in the heap;
     - that no unlisted word holds such an address.
   - The test `heapObjects` makes every kind of object. Leaving slice
     pointers out of descriptors, listing integer words as pointers, and
     not setting a bitmap bit were each caught by the check.
2. **Done.** Root tables and the linker script.
   - Each module writes a `.gcroots` table with an entry for each
     package variable that can hold a heap address, and the linker
     collects the tables into one.
   - `_start` stores the table's bounds in the thread object.
   - `checkHeap` also checks each root's words as it does a heap
     object's: a listed word holds zero or an address, in some object's
     data if it is in the heap, and no unlisted word holds such an
     address.
   - The test `rootVars` gives package variables of every kind heap
     values. Root descriptors with no pointer offsets, and root
     addresses off by a word, were each caught by the check.
3. The two spaces, then the raw-memory primops, and the runtime
   package compiled into the runtime library.
   - **Done:** the two spaces. `_start` sets up both and the bitmap
     base, and allocation indexes the bitmap from that base.
     `checkHeap` also checks that no bit is set for either space
     except at an object's header.
   - **Done:** the primops and the runtime package.
     - The runtime package and `primitives` are a module of their own,
       `compiler/runtime`, with no dependencies, so that test modules
       can import them with a `replace`.
     - **Decision (2026-12-01):** every program links the runtime
       package, so nothing has to track which programs need it.
     - **Decision (2026-12-01):** the runtime package and the assembly
       library routines are compiled once, as a library: one object,
       which `go run . -buildruntime` in `cmd` writes, by default to
       `compiler/runtime/runtime.o` (the `-runtime` flag). It is rebuilt
       by hand when either changes, and linking fails with a message
       if it is missing. Only `_start` is still generated for each
       program, in its own start object.
     - **Decision (2026-12-02), replacing the two above:** nothing is
       prebuilt. The runtime package is compiled with each program
       that imports it, like any other package, so that packages
       compiled after it can know about its procedures, and the
       library routines are generated for every program. Prebuilding
       can come back when compiled packages are cached.
     - The runtime package has the thread object's offsets as
       constants, which a compiler test (`thread_test.go`) checks
       against the compiler's, and `HeapUsed`.
     - Tests: `primitiveOps` uses each primop and `HeapUsed`, and
       `primitiveTrap` traps.
4. **Not needed for now.** The collector call, with its frame
   descriptor. Decision 10 removes the compiler's part: the collector
   is an ordinary procedure in the runtime package that the program
   calls, after saving its live values in package variables.
5. Running the collector as a native Go program, so that it can be
   tested and debugged before it runs in the emulator.
   - Simulated primitives. The bodies of the functions in
     `runtime/primitives/primitives.go` become a simulation, used only
     when the collector is built natively. The compiler never compiles
     those bodies, since it turns each call into a primop, so no build
     tags are needed.
     - The simulated memory is word arrays at their emulator
       addresses.
     - `Load`, `Store`, and `CopyWords` read and write that memory.
     - `Thread` returns the simulated thread object's address.
     - `Trap` panics.
   - Heap dumps. A driver flag, such as `-dumpheap <file>`, writes the
     memory that the collector reads after a test program has run:
     - the thread object and the bitmap;
     - both spaces;
     - `.rodata`, which has the descriptors and the root table;
     - `.data`, which has the roots' variables.

     The file is a list of regions, each an address and its words. A
     native test loads a dump into the simulated memory, runs the
     collector, and checks the result.
   - `checkHeap` takes a function that reads a word, instead of the
     emulator's CPU, so that it can check simulated memory as well as
     the emulator's.
   - **Done:**
     - `Simulate(thread, regions)` in `primitives` sets up the
       simulated memory, whose regions are word slices at emulator
       addresses. `Load` and `Store` panic on an unaligned address or
       one outside the regions. The package still imports nothing.
     - The dump (`cmd/heap_dump.go`) has the program's loaded
       segments, which the emulator now records, the thread object,
       the bitmap, and both spaces. Its file is little-endian words:
       the thread's address, then each region's address, length in
       words, and words.
     - After every test the driver checks the heap natively as well:
       the dump goes through the file encoding, `checkHeap` reads it
       with `primitives.Load`, and the native `runtime.HeapUsed` must
       agree with the emulator. `-dumpheap` writes `<test>.heap`, and
       `-checkdump <file>` checks a dump file. A dump with a corrupted
       header, and a truncated one, were each caught.
     - `ThreadSize` is exported, for the dump.
6. **Done.** The collector itself, `Collect` in
   `runtime/collector.go`.
   - It follows **The collector** above. After swapping the spaces it
     also zeroes the old space's allocated part, so that the free part
     of each space is always zeros, which allocation relies on.
   - Its state is in package variables, and it doesn't allocate. The
     runtime package has the header sizes, which `thread_test.go`
     checks against the compiler's.
   - `&^` isn't in the subset, so the collector doesn't use it.
   - After every test, the driver runs the collector natively on the
     test's heap dump twice, so the spaces swap and swap back. After
     each collection it checks the heap with `checkHeap`, and compares
     it with a copy of the heap from before (`compareHeaps` in
     `cmd/check_heap.go`):
     - each root keeps its words;
     - each reachable object has one copy, with the same descriptor,
       count and words;
     - a pointer refers to the same place in the copy, so sharing is
       kept;
     - nothing else is left.
   - `checkHeap` also checks that the free memory, the rest of the
     current space and all of the other one, is zeros.
   - The test `collectBasics` calls the collector twice in the
     emulator. It has a list, garbage, an array and a struct that are
     reached only through interior pointers, two slices sharing the
     array, and a slice just past the array's end that points to the
     start of a garbage object.
   - Faults put into the collector were each caught: skipping the
     roots or the scan, ignoring forwarding pointers, losing a
     pointer's offset, not zeroing the old space, not clearing its
     bitmap, not setting a copy's bit, and searching the bitmap from
     the pointer itself rather than strictly below it. The last was
     caught only by `collectBasics` in the emulator: in the native run
     the garbage after the array is already gone.
7. **Done.** Tests: a top-level loop alternating collections with code that
   builds and changes structures, checking them afterwards. Cases to
   cover:
   - lists and trees;
   - slices that share an array, checking that a change through one
     shows through the other after the copy;
   - interior pointers of all three kinds;
   - closures, cells and method values;
   - strings, both literals and made at run time;
   - package variables of every kind.

   The tests' main code saves all of its live values in package
   variables before each collection (decision 10).

   A stress mode would make the emulator's heap small enough that every
   iteration collects.
   - **As done** (`cmd/tests/gc_loop.go`): `collectLoop` runs the loop.
     - Each iteration has three parts. `loopBuild` builds and changes
       the structures, and its locals are dead by the time the loop
       calls `runtime.Collect`. Then `loopCheck` checks them, using
       only package variables.
     - It covers every case above, plus garbage in every iteration
       and a slice just past an array's end, with garbage after the
       array.
     - It counts failed checks, and reports the first one and its
       iteration. It also prints the final list and tree sums and the
       string's bytes, which were computed by running the same code
       natively without collections.
   - Instead of a smaller heap, the stress test `collectStress` runs
     300 iterations. That allocates several times a space's size, so
     with the collection left out it runs out of heap.
   - Faults put into the emulator's collector were each caught by
     both tests:
     - no roots, or no zeroing: the program follows a bad pointer;
     - ignoring forwarding pointers, or dropping a pointer's offset:
       wrong output;
     - searching the bitmap from the pointer itself: the native
       comparison finds a garbage object copied.
8. Fast primitives for zeroing and copying large blocks of memory.
   - Zeroing: after each collection the collector zeroes the old
     space's allocated part and clears its bitmap words, a word at a
     time, which is expensive.
   - Copying: `CopyWords`, which the collector uses to copy each
     object, calls the `copyDoublewords` routine, which copies one
     word per loop iteration.

   Both loops can be unrolled even where the hardware has no support
   for block operations.
   - **Done:**
     - A new primitive, `ZeroWords(address, count)`, calls a new
       library routine, `zeroDoublewords`.
     - `copyDoublewords` is unrolled too. It is used by `CopyWords` and
       by the compiler's own aggregate copies.
     - Both routines do eight words per iteration while at least
       eight are left, then one at a time.
       - They keep the count eight lower inside the unrolled loop, so
         the loop test is against zero and needs no other register.
       - Their clobbered registers haven't changed, and the copy still
         moves each word through t0 before the next, so overlapping
         copies behave as before.
       - Using more registers would let a real pipeline overlap the
         loads, but every copy site would then clobber them.
     - The collector clears the bitmap and zeroes the old space with
       `ZeroWords`.
     - The test `primitiveBlocks` uses counts that exercise both loops
       and the boundary of exactly eight words.
     - Executed instructions, counted with a temporary counter in the
       emulator: `collectStress` went from 32.5 million to 31.1
       million, and `collectLoop` from 200,305 to 184,592. Zeroing and
       copying are a small part of the cost.
   - **Profiling** (2026-12-01) found that `objectStart`'s search for
     the highest set bit started at bit 63 every time. On average it
     took 33 steps per forwarded pointer, a third of all of
     `collectStress`'s instructions. The masked-off higher bits can't be
     set, so the search now starts at the highest possible start's bit.
     It restarts at bit 63 only when it moves to an earlier word, which
     is rare. `bitmapWord(fromBase)`, which was recomputed for every
     pointer, is computed once per collection. Measured in a scratch
     copy, `collectStress` went from 31.1 million instructions to 19.8
     million.
     - Faults put into the new code were each caught by the tests:
       not restarting at bit 63, and starting one bit too low.
     - **Decision (2026-12-01):** further efficiency work waits for a
       more accurate emulator or real hardware. Profiling also showed
       code-generation costs:
       - constants loaded into registers instead of used as
         immediates or the zero register, 12% of instructions;
       - `mul` and `divu` by powers of two;
       - package variable reads taking three instructions;
       - calls to tiny procedures.

## Decisions

Made on 2026-11-30:

1. Heap objects have headers, which also hold the forwarding pointer.
2. Descriptors list pointer offsets, not bitmaps.
3. The collector is written in Go, with primops for raw memory.
4. The compiler writes a descriptor for the top stack frame at the
   collector call. (Superseded for now by decision 10.)
5. Interior pointers are resolved with an object-start bitmap whose
   bits are set at allocation time.
6. Descriptors go in `.rodata` (no preference was expressed between
   that and `.text`).
7. Root tables have one entry per package variable.

Made later:

8. Allocation calls library routines rather than being inline (step 1,
   by code size).
9. `_start` stores the root table's bounds in the thread object
   (2026-12-01).
10. The compiler is not involved in collector calls (2026-12-01). The
    program calls the collector as an ordinary procedure and saves
    its live values in package variables first, so no frame is
    scanned. A general mechanism waits until it's known how the real
    runtime will operate.
