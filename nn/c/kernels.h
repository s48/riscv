// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The TensorFlow Lite Micro kernels that the benchmarks call, declared
// without their bodies.  kernels.cc instantiates them from TFLite
// Micro's own headers.  The benchmarks' parameters are constants, and
// a kernel whose body was visible here could be specialized to them,
// which TFLite Micro's kernels never are: they get their parameters
// from the model when it runs.  The kernels that TFLite Micro defines
// as inline functions, rather than templates, are called through
// functions of the same name in namespace nn, which kernels.cc
// defines, as TFLite Micro calls them from its operators' Eval
// functions.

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

namespace reference_ops {

// From kernels/internal/reference/softmax.h; the benchmarks use it with
// int8_t inputs and outputs.
template <typename InputT, typename OutputT>
void Softmax(const SoftmaxParams& params, const RuntimeShape& input_shape,
             const InputT* input_data, const RuntimeShape& output_shape,
             OutputT* output_data);

}  // namespace reference_ops
}  // namespace micro
}  // namespace tflite

namespace nn {

// TFLite Micro's ConvPerChannel, from
// kernels/internal/reference/integer_ops/conv.h, for int8_t inputs and
// outputs.
void ConvPerChannel(const tflite::micro::ConvParams& params,
                    const int32_t* output_multiplier,
                    const int32_t* output_shift,
                    const tflite::micro::RuntimeShape& input_shape,
                    const int8_t* input_data,
                    const tflite::micro::RuntimeShape& filter_shape,
                    const int8_t* filter_data,
                    const tflite::micro::RuntimeShape& bias_shape,
                    const int32_t* bias_data,
                    const tflite::micro::RuntimeShape& output_shape,
                    int8_t* output_data);

// TFLite Micro's DepthwiseConvPerChannel, from
// kernels/internal/reference/integer_ops/depthwise_conv.h, for int8_t
// inputs and outputs.
void DepthwiseConvPerChannel(const tflite::micro::DepthwiseParams& params,
                             const int32_t* output_multiplier,
                             const int32_t* output_shift,
                             const tflite::micro::RuntimeShape& input_shape,
                             const int8_t* input_data,
                             const tflite::micro::RuntimeShape& filter_shape,
                             const int8_t* filter_data,
                             const tflite::micro::RuntimeShape& bias_shape,
                             const int32_t* bias_data,
                             const tflite::micro::RuntimeShape& output_shape,
                             int8_t* output_data);

// TFLite Micro's AveragePool, from
// kernels/internal/reference/integer_ops/pooling.h, for int8_t inputs
// and outputs.
bool AveragePool(const tflite::micro::PoolParams& params,
                 const tflite::micro::RuntimeShape& input_shape,
                 const int8_t* input_data,
                 const tflite::micro::RuntimeShape& output_shape,
                 int8_t* output_data);

}  // namespace nn

#endif  // KERNELS_H_
