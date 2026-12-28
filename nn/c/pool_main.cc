// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The averagePool benchmark of ../benchmarks.go: the average of each of
// the 64 channels of a 25x5 image, run 'reps' times, followed by a
// checksum of the results.  In the emulator, _start (start.S) passes
// a0 as 'reps'; natively, it is the first argument.

#include "kernels.h"
#include "print.h"
#include "random.h"

using tflite::micro::PoolParams;
using tflite::micro::RuntimeShape;

#define HEIGHT 25
#define WIDTH 5
#define DEPTH 64

static int8_t input[HEIGHT * WIDTH * DEPTH];
static int8_t output[DEPTH];

static const int32_t input_dims[] = {1, HEIGHT, WIDTH, DEPTH};
static const int32_t output_dims[] = {1, 1, 1, DEPTH};

static int average_pool(long reps) {
  uint32_t data = 1;
  for (int i = 0; i < HEIGHT * WIDTH * DEPTH; i++) {
    input[i] = random_int8(&data);
  }
  // Static, so that it starts as zeros without a call to memset, as
  // the programs are linked with no libraries.
  static PoolParams params;
  params.stride_height = HEIGHT;
  params.stride_width = WIDTH;
  params.filter_height = HEIGHT;
  params.filter_width = WIDTH;
  params.quantized_activation_min = -128;
  params.quantized_activation_max = 127;
  const RuntimeShape input_shape(4, input_dims);
  const RuntimeShape output_shape(4, output_dims);
  for (long rep = 0; rep < reps; rep++) {
    nn::AveragePool(params, input_shape, input, output_shape, output);
  }
  long checksum = 0;
  for (int i = 0; i < DEPTH; i++) {
    checksum += (i + 1) * (long)output[i];
  }
  print(checksum);
  print(output[0]);
  print(output[DEPTH - 1]);
  return 0;
}

#ifdef NATIVE
#include <stdlib.h>
int main(int argc, char** argv) {
  return average_pool(1 < argc ? atol(argv[1]) : 1);
}
#else
// C++ requires main's first parameter to be an int.
int main(int reps, char**) { return average_pool(reps); }
#endif
