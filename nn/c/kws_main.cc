// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The keywordSpotting and keywordSpottingLayers benchmarks of
// ../benchmarks.go: MLPerf Tiny's keyword-spotting model, kws01, on one
// pseudo-random input, run 'reps' times, followed by a checksum of the
// output.  If 'layers' isn't zero only that many layers are run, and
// the checksum is of the last one's output.  In the emulator, _start
// (start.S) passes a0 as 'reps' and a1 as 'layers'; natively, they are
// the first two arguments, and a third argument prints the whole
// output, one value per line, to compare with
// ../tools/tflite_reference.py.

#include "kws01_model.h"
#include "print.h"
#include "random.h"

static int8_t input[KWS01_INPUT_SIZE];
static int8_t output[KWS01_OUTPUT_SIZE];

// Returns the output and puts its size in 'size'.
static const int8_t* keyword_spotting(long reps, long layers, int* size) {
  uint32_t data = 1;
  for (int i = 0; i < KWS01_INPUT_SIZE; i++) {
    input[i] = random_int8(&data);
  }
  const int8_t* result = output;
  *size = KWS01_OUTPUT_SIZE;
  for (long rep = 0; rep < reps; rep++) {
    if (layers == 0) {
      kws01_invoke(input, output);
    } else {
      result = kws01_invoke_layers(input, output, layers, size);
    }
  }
  long checksum = 0;
  for (int i = 0; i < *size; i++) {
    checksum += (i + 1) * (long)result[i];
  }
  print(checksum);
  print(result[0]);
  print(result[*size - 1]);
  return result;
}

#ifdef NATIVE
#include <stdlib.h>
int main(int argc, char** argv) {
  int size;
  const int8_t* result = keyword_spotting(
      1 < argc ? atol(argv[1]) : 1, 2 < argc ? atol(argv[2]) : 0, &size);
  if (3 < argc) {
    for (int i = 0; i < size; i++) {
      printf("%d\n", result[i]);
    }
  }
  return 0;
}
#else
// C++ requires main's parameters to be an int and a char**, so the
// second one, which is really 'layers', is converted.
int main(int reps, char** layers) {
  int size;
  keyword_spotting(reps, reinterpret_cast<long>(layers), &size);
  return 0;
}
#endif
