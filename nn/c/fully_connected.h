/* Copyright 2019 The TensorFlow Authors. All Rights Reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
==============================================================================*/

// Translated into C in 2026 from TensorFlow Lite Micro's
// tensorflow/lite/micro/kernels/internal/reference/integer_ops/fully_connected.h
// and common.h, for int8 inputs, filters and outputs and int32 biases.
// The shapes are passed as their dimensions instead of as RuntimeShapes.

#ifndef FULLY_CONNECTED_H_
#define FULLY_CONNECTED_H_

#include <stdint.h>

typedef struct {
  int32_t input_offset;
  int32_t weights_offset;
  int32_t output_offset;
  int32_t output_multiplier;
  int output_shift;
  int32_t quantized_activation_min;
  int32_t quantized_activation_max;
} FullyConnectedParams;

// TFLite Micro marks this TFLITE_NOINLINE and defines it in its own
// file, common.cc.
__attribute__((noinline)) int32_t MultiplyByQuantizedMultiplier(
    int32_t x, int32_t quantized_multiplier, int shift);

void FullyConnected(const FullyConnectedParams* params, int batches,
                    int output_depth, int accum_depth,
                    const int8_t* input_data, const int8_t* filter_data,
                    const int32_t* bias_data, int8_t* output_data);

#endif  // FULLY_CONNECTED_H_
