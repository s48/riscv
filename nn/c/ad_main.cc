// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The anomalyDetection benchmark of ../benchmarks.go: MLPerf Tiny's
// anomaly-detection autoencoder, ad01, on one pseudo-random input, run
// 'reps' times, followed by a checksum of the output.  In the emulator,
// _start (start.S) passes a0 as 'reps'; natively, it is the first
// argument, and a second argument prints the whole output, one value
// per line, to compare with ../tools/tflite_reference.py.

#include "ad01_model.h"
#include "print.h"
#include "random.h"

static int8_t input[AD01_INPUT_SIZE];
static int8_t output[AD01_OUTPUT_SIZE];

static int anomaly_detection(long reps) {
  uint32_t data = 1;
  for (int i = 0; i < AD01_INPUT_SIZE; i++) {
    input[i] = random_int8(&data);
  }
  for (long rep = 0; rep < reps; rep++) {
    ad01_invoke(input, output);
  }
  long checksum = 0;
  for (int i = 0; i < AD01_OUTPUT_SIZE; i++) {
    checksum += (i + 1) * (long)output[i];
  }
  print(checksum);
  print(output[0]);
  print(output[AD01_OUTPUT_SIZE - 1]);
  return 0;
}

#ifdef NATIVE
#include <stdlib.h>
int main(int argc, char** argv) {
  int result = anomaly_detection(1 < argc ? atol(argv[1]) : 1);
  if (2 < argc) {
    for (int i = 0; i < AD01_OUTPUT_SIZE; i++) {
      printf("%d\n", output[i]);
    }
  }
  return result;
}
#else
// C++ requires main's first parameter to be an int.
int main(int reps, char**) { return anomaly_detection(reps); }
#endif
