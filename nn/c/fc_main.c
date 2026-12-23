// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The fullyConnected benchmark of ../benchmarks.go: one fully-connected
// layer with 256 inputs and 64 outputs, run 'reps' times, followed by a
// checksum of the results.  In the emulator, _start (start.S) passes
// a0 as 'reps'; natively, it is the first argument.

#include "fully_connected.h"
#include "print.h"
#include "random.h"

#define ACCUM_DEPTH 256
#define OUTPUT_DEPTH 64

static int8_t input[ACCUM_DEPTH];
static int8_t filter[OUTPUT_DEPTH * ACCUM_DEPTH];
static int32_t bias[OUTPUT_DEPTH];
static int8_t output[OUTPUT_DEPTH];

static int fully_connected(long reps) {
  uint32_t data = 1;
  for (int i = 0; i < ACCUM_DEPTH; i++) {
    input[i] = random_int8(&data);
  }
  for (int i = 0; i < OUTPUT_DEPTH * ACCUM_DEPTH; i++) {
    filter[i] = random_int8(&data);
  }
  for (int i = 0; i < OUTPUT_DEPTH; i++) {
    bias[i] = random_bias(&data);
  }
  FullyConnectedParams params = {
      .input_offset = 128,
      .weights_offset = 0,
      .output_offset = -5,
      .output_multiplier = 1518500250,  // about 0.707 * 2^31
      .output_shift = -11,
      .quantized_activation_min = -128,
      .quantized_activation_max = 127,
  };
  for (long rep = 0; rep < reps; rep++) {
    FullyConnected(&params, 1, OUTPUT_DEPTH, ACCUM_DEPTH, input, filter, bias,
                   output);
  }
  long checksum = 0;
  for (int i = 0; i < OUTPUT_DEPTH; i++) {
    checksum += (i + 1) * (long)output[i];
  }
  print(checksum);
  print(output[0]);
  print(output[OUTPUT_DEPTH - 1]);
  return 0;
}

#ifdef NATIVE
#include <stdlib.h>
int main(int argc, char** argv) {
  return fully_connected(1 < argc ? atol(argv[1]) : 1);
}
#else
int main(long reps) { return fully_connected(reps); }
#endif
