// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The convolution, pointwiseConvolution and depthwiseConvolution
// benchmarks of ../benchmarks.go, each running its kernel 'reps' times,
// followed by a checksum of the results.  BENCHMARK, defined when
// compiling, names the one that main runs.  In the emulator, _start
// (start.S) passes a0 as 'reps'; natively, it is the first argument.

#include "kernels.h"
#include "print.h"
#include "random.h"

using tflite::micro::ConvParams;
using tflite::micro::DepthwiseParams;
using tflite::micro::RuntimeShape;

// The largest of the benchmarks' tensors has 4096 elements.
#define MAX_SIZE 4096

static int8_t input[MAX_SIZE];
static int8_t filter[MAX_SIZE];
static int32_t bias[MAX_SIZE];
static int32_t multipliers[MAX_SIZE];
static int32_t shifts[MAX_SIZE];
static int8_t output[MAX_SIZE];

// Sets the first 'n' elements of 'values' to pseudo-random values from
// 'data'.
static void random_int8s(uint32_t* data, int8_t* values, int n) {
  for (int i = 0; i < n; i++) {
    values[i] = random_int8(data);
  }
}

// Sets the first 'n' elements of 'values' to pseudo-random biases from
// 'data'.
static void random_biases(uint32_t* data, int32_t* values, int n) {
  for (int i = 0; i < n; i++) {
    values[i] = random_bias(data);
  }
}

// Sets the first 'n' elements of 'values' to pseudo-random fixed-point
// multipliers from 'data'.
static void random_multipliers(uint32_t* data, int32_t* values, int n) {
  for (int i = 0; i < n; i++) {
    values[i] = random_multiplier(data);
  }
}

// Prints a checksum of the first 'n' values of 'output', then the first
// and the last of them.
static int print_checksum(int n) {
  long checksum = 0;
  for (int i = 0; i < n; i++) {
    checksum += (i + 1) * (long)output[i];
  }
  print(checksum);
  print(output[0]);
  print(output[n - 1]);
  return 0;
}

// Runs a convolution 'reps' times, of a 'size' x 'size' image with
// 'input_depth' channels into 'output_depth' channels, with a
// 'filter_size' x 'filter_size' filter, stride 1 and padding to keep
// the size.  Each output channel is rescaled by a pseudo-random
// multiplier and by 2^'shift'.
static int run_convolution(long reps, int size, int input_depth,
                           int output_depth, int filter_size, int shift) {
  uint32_t data = 1;
  const int32_t input_dims[] = {1, size, size, input_depth};
  const int32_t filter_dims[] = {output_depth, filter_size, filter_size,
                                 input_depth};
  const int32_t bias_dims[] = {output_depth};
  const int32_t output_dims[] = {1, size, size, output_depth};
  const RuntimeShape input_shape(4, input_dims);
  const RuntimeShape filter_shape(4, filter_dims);
  const RuntimeShape bias_shape(1, bias_dims);
  const RuntimeShape output_shape(4, output_dims);
  random_int8s(&data, input, size * size * input_depth);
  random_int8s(&data, filter,
               output_depth * filter_size * filter_size * input_depth);
  random_biases(&data, bias, output_depth);
  random_multipliers(&data, multipliers, output_depth);
  for (int i = 0; i < output_depth; i++) {
    shifts[i] = shift;
  }
  // Static, so that it starts as zeros without a call to memset, as
  // the programs are linked with no libraries.
  static ConvParams params;
  params.padding_type = tflite::micro::PaddingType::kSame;
  params.padding_values.width = filter_size / 2;
  params.padding_values.height = filter_size / 2;
  params.stride_width = 1;
  params.stride_height = 1;
  params.dilation_width_factor = 1;
  params.dilation_height_factor = 1;
  params.input_offset = 128;
  params.output_offset = -5;
  params.quantized_activation_min = -128;
  params.quantized_activation_max = 127;
  for (long rep = 0; rep < reps; rep++) {
    nn::ConvPerChannel(params, multipliers, shifts, input_shape, input,
                       filter_shape, filter, bias_shape, bias, output_shape,
                       output);
  }
  return print_checksum(size * size * output_depth);
}

// A 3x3 convolution of a 10x10 image with 8 channels into 16 channels,
// with padding to keep the size.
static int convolution(long reps) {
  return run_convolution(reps, 10, 8, 16, 3, -9);
}

// A 1x1 (pointwise) convolution of an 8x8 image with 32 channels into 32
// channels.
static int pointwise_convolution(long reps) {
  return run_convolution(reps, 8, 32, 32, 1, -8);
}

// A 3x3 depthwise convolution of a 16x16 image with 16 channels, with a
// depth multiplier of 1 and padding to keep the size.
static int depthwise_convolution(long reps) {
  const int size = 16;
  const int depth = 16;
  const int filter_size = 3;
  uint32_t data = 1;
  const int32_t input_dims[] = {1, size, size, depth};
  const int32_t filter_dims[] = {1, filter_size, filter_size, depth};
  const int32_t bias_dims[] = {depth};
  const int32_t output_dims[] = {1, size, size, depth};
  const RuntimeShape input_shape(4, input_dims);
  const RuntimeShape filter_shape(4, filter_dims);
  const RuntimeShape bias_shape(1, bias_dims);
  const RuntimeShape output_shape(4, output_dims);
  random_int8s(&data, input, size * size * depth);
  random_int8s(&data, filter, filter_size * filter_size * depth);
  random_biases(&data, bias, depth);
  random_multipliers(&data, multipliers, depth);
  for (int i = 0; i < depth; i++) {
    shifts[i] = -6;
  }
  // Static, so that it starts as zeros without a call to memset, as
  // the programs are linked with no libraries.
  static DepthwiseParams params;
  params.padding_type = tflite::micro::PaddingType::kSame;
  params.padding_values.width = filter_size / 2;
  params.padding_values.height = filter_size / 2;
  params.stride_width = 1;
  params.stride_height = 1;
  params.dilation_width_factor = 1;
  params.dilation_height_factor = 1;
  params.depth_multiplier = 1;
  params.input_offset = 128;
  params.output_offset = -5;
  params.quantized_activation_min = -128;
  params.quantized_activation_max = 127;
  for (long rep = 0; rep < reps; rep++) {
    nn::DepthwiseConvPerChannel(params, multipliers, shifts, input_shape,
                                input, filter_shape, filter, bias_shape, bias,
                                output_shape, output);
  }
  return print_checksum(size * size * depth);
}

#ifdef NATIVE
#include <stdlib.h>
int main(int argc, char** argv) {
  return BENCHMARK(1 < argc ? atol(argv[1]) : 1);
}
#else
// C++ requires main's first parameter to be an int.
int main(int reps, char**) { return BENCHMARK(reps); }
#endif
