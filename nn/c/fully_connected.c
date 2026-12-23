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
// (the per-tensor FullyConnected template, with InputType, WeightType
// and OutputType int8_t and BiasType int32_t).

#include "fully_connected.h"

void FullyConnected(const FullyConnectedParams* params, int batches,
                    int output_depth, int accum_depth,
                    const int8_t* input_data, const int8_t* filter_data,
                    const int32_t* bias_data, int8_t* output_data) {
  const int32_t input_offset = params->input_offset;
  const int32_t filter_offset = params->weights_offset;
  const int32_t output_offset = params->output_offset;
  const int32_t output_multiplier = params->output_multiplier;
  const int output_shift = params->output_shift;
  const int32_t output_activation_min = params->quantized_activation_min;
  const int32_t output_activation_max = params->quantized_activation_max;
  for (int b = 0; b < batches; ++b) {
    for (int out_c = 0; out_c < output_depth; ++out_c) {
      int32_t acc = 0;
      for (int d = 0; d < accum_depth; ++d) {
        int32_t input_val = input_data[b * accum_depth + d];
        int32_t filter_val = filter_data[out_c * accum_depth + d];
        acc += (filter_val + filter_offset) * (input_val + input_offset);
      }
      if (bias_data) {
        acc += bias_data[out_c];
      }
      int32_t acc_scaled =
          MultiplyByQuantizedMultiplier(acc, output_multiplier, output_shift);
      acc_scaled += output_offset;
      acc_scaled = acc_scaled < output_activation_min ? output_activation_min
                                                      : acc_scaled;
      acc_scaled = output_activation_max < acc_scaled ? output_activation_max
                                                      : acc_scaled;
      output_data[out_c + output_depth * b] = (int8_t)acc_scaled;
    }
  }
}
