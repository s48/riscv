// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// The instances of TensorFlow Lite Micro's kernels that kernels.h
// declares, and the functions in namespace nn that call its inline
// kernels.

#include "kernels.h"

#include "tensorflow/lite/micro/kernels/internal/reference/integer_ops/conv.h"
#include "tensorflow/lite/micro/kernels/internal/reference/integer_ops/depthwise_conv.h"
#include "tensorflow/lite/micro/kernels/internal/reference/integer_ops/fully_connected.h"
#include "tensorflow/lite/micro/kernels/internal/reference/integer_ops/pooling.h"
#include "tensorflow/lite/micro/kernels/internal/reference/softmax.h"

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

namespace reference_ops {

template void Softmax<int8_t, int8_t>(const SoftmaxParams& params,
                                      const RuntimeShape& input_shape,
                                      const int8_t* input_data,
                                      const RuntimeShape& output_shape,
                                      int8_t* output_data);

}  // namespace reference_ops
}  // namespace micro
}  // namespace tflite

namespace nn {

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
                    int8_t* output_data) {
  tflite::micro::reference_integer_ops::ConvPerChannel(
      params, output_multiplier, output_shift, input_shape, input_data,
      filter_shape, filter_data, bias_shape, bias_data, output_shape,
      output_data);
}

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
                             int8_t* output_data) {
  tflite::micro::reference_integer_ops::DepthwiseConvPerChannel(
      params, output_multiplier, output_shift, input_shape, input_data,
      filter_shape, filter_data, bias_shape, bias_data, output_shape,
      output_data);
}

bool AveragePool(const tflite::micro::PoolParams& params,
                 const tflite::micro::RuntimeShape& input_shape,
                 const int8_t* input_data,
                 const tflite::micro::RuntimeShape& output_shape,
                 int8_t* output_data) {
  return tflite::micro::reference_integer_ops::AveragePool(
      params, input_shape, input_data, output_shape, output_data);
}

}  // namespace nn
