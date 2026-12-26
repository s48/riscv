// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The instances of TensorFlow Lite Micro's kernels that kernels.h
// declares.

#include "kernels.h"

#include "tensorflow/lite/micro/kernels/internal/reference/integer_ops/fully_connected.h"

namespace tflite {
namespace micro {
namespace reference_integer_ops {

template void FullyConnected<int8_t, int8_t, int8_t, int32_t>(
    const FullyConnectedParams& params, const RuntimeShape& input_shape,
    const int8_t* input_data, const RuntimeShape& filter_shape,
    const int8_t* filter_data, const RuntimeShape& bias_shape,
    const int32_t* bias_data, const RuntimeShape& output_shape,
    int8_t* output_data);

}  // namespace reference_integer_ops
}  // namespace micro
}  // namespace tflite
