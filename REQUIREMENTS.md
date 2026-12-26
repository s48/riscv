# Requirements and non-requirements

What the system, the riscv compiler and run time, must and need not
do. These are decisions; what the compiler currently implements is in
`compiler/SUBSET.md`. The front end is in `transform`, which is meant
to be more general, so these apply to it only as far as this system
uses it.

## Historic: the TLS device

The TLS work is finished, and the project it was for is not going
ahead, so the requirements in this section no longer apply. They are
kept because they explain why the compiler and run time are as they
are.

### Target

- An embedded device running both the TLS client and the TLS server,
  communicating over a serial line. The TLS code only exchanges
  `[]byte`; there is no network or OS code on the device.
- The heap will be larger than the emulator's 64KB, but probably less
  than 10-20MB.
- The real-time clock and the secure random source are provided by
  whatever runs the TLS code; they are not implemented here.

### Language

Required:

- Methods on struct types, including promoted methods, method values
  and method expressions.
- `error`, as a native type rather than an interface: a pointer to
  the record that `errors.New` makes. An `Error() string` method
  outside package `errors` is refused.
- String concatenation, and a simple `Sprintf`-like formatter for
  ints, for error messages.

Not required:

- Methods on types other than structs, such as strings, slices and
  integers. Some may work (see `compiler/SUBSET.md`), but no code is
  to be added for them.
- Run-time type information, so no interfaces, type switches or type
  assertions. Code that would use them is changed instead.
- Variadic functions. Callers pass a slice instead.
- Go's `testing` package. Code gets its own tests.

### Run time

- The garbage collector is much simpler than Go's. The application is
  event-driven, and collection happens only between events, when
  nothing is on the call stack, so the only roots are the package
  variables.
- The heap must hold everything allocated during any one event, so
  code such as the crypto math reuses space rather than allocating in
  inner loops.

## Performance

- Low-level efficiency work on the generated code and the run time
  waits until there is a more accurate emulator or real hardware.
