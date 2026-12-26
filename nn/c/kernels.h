// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The TensorFlow Lite Micro kernels that the benchmarks call, declared
// without their bodies.  kernels.cc instantiates them from TFLite
// Micro's own headers.  The benchmarks' parameters are constants, and
// a kernel whose body was visible here could be specialized to them,
// which TFLite Micro's kernels never are: they get their parameters
// from the model when it runs.

#ifndef KERNELS_H_
#define KERNELS_H_

#include <cstdint>

#include "tensorflow/lite/micro/kernels/internal/runtime_shape.h"
#include "tensorflow/lite/micro/kernels/internal/types.h"

namespace tflite {
namespace micro {
namespace reference_integer_ops {

// From kernels/internal/reference/integer_ops/fully_connected.h; the
// benchmarks use it with int8_t inputs, filters and outputs and int32_t
// biases.
template <typename InputType, typename WeightType, typename OutputType,
          typename BiasType>
void FullyConnected(const FullyConnectedParams& params,
                    const RuntimeShape& input_shape,
                    const InputType* input_data,
                    const RuntimeShape& filter_shape,
                    const WeightType* filter_data,
                    const RuntimeShape& bias_shape, const BiasType* bias_data,
                    const RuntimeShape& output_shape, OutputType* output_data);

}  // namespace reference_integer_ops
}  // namespace micro
}  // namespace tflite

#endif  // KERNELS_H_
