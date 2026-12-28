// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The softmax benchmark of ../benchmarks.go: the softmax of 16 rows of
// 12 values, run 'reps' times, followed by a checksum of the results.
// In the emulator, _start (start.S) passes a0 as 'reps'; natively, it
// is the first argument.

#include "kernels.h"
#include "print.h"
#include "random.h"

using tflite::micro::RuntimeShape;
using tflite::micro::SoftmaxParams;
using tflite::micro::reference_ops::Softmax;

#define ROWS 16
#define DEPTH 12

static int8_t input[ROWS * DEPTH];
static int8_t output[ROWS * DEPTH];

static const int32_t dims[] = {ROWS, DEPTH};

static int softmax(long reps) {
  uint32_t data = 1;
  for (int i = 0; i < ROWS * DEPTH; i++) {
    input[i] = random_int8(&data);
  }
  // Static, so that it starts as zeros without a call to memset, as
  // the programs are linked with no libraries.
  static SoftmaxParams params;
  params.input_multiplier = 1518500250;  // about 0.707 * 2^31
  params.input_left_shift = 21;
  params.diff_min = -992;
  const RuntimeShape shape(2, dims);
  for (long rep = 0; rep < reps; rep++) {
    Softmax(params, shape, input, shape, output);
  }
  long checksum = 0;
  for (int i = 0; i < ROWS * DEPTH; i++) {
    checksum += (i + 1) * (long)output[i];
  }
  print(checksum);
  print(output[0]);
  print(output[ROWS * DEPTH - 1]);
  return 0;
}

#ifdef NATIVE
#include <stdlib.h>
int main(int argc, char** argv) {
  return softmax(1 < argc ? atol(argv[1]) : 1);
}
#else
// C++ requires main's first parameter to be an int.
int main(int reps, char**) { return softmax(reps); }
#endif
