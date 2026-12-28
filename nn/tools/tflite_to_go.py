# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

"""Converts a TensorFlow Lite model into Go and C++ source.

    python3 tflite_to_go.py [--layers] model.tflite name go_dir c_dir

writes go_dir/model.go, Go package 'name', and c_dir/name_model.h and
c_dir/name_model.cc.  Each holds the model's weights, biases and layer
parameters, and an Invoke function (name_invoke in C++) that runs the
model by calling a kernel once for each layer.  The Go kernels are
../kernels' translations; the C++ ones are TensorFlow Lite Micro's own,
declared in c_dir/kernels.h.  With --layers there is also InvokeLayers
(name_invoke_layers), which stops after a given number of layers, for
measuring and checking them one by one.

Only what the models so far need is handled: a chain of int8 operators
on a batch of one, which can be
  FULLY_CONNECTED, with per-tensor quantization
  CONV_2D and DEPTHWISE_CONV_2D, quantized per output channel or per
    tensor, with SAME or VALID padding
  AVERAGE_POOL_2D
  SOFTMAX
  RESHAPE, which becomes nothing, as it moves no data
with no fused activation or a fused ReLU.  Anything else is an error.

The layer parameters are computed as TensorFlow Lite Micro computes
them (conv_common.cc, depthwise_conv_common.cc, pooling_common.cc,
fully_connected_common.cc, softmax_common.cc, kernel_util.cc, padding.h
and internal/quantization_util.cc, all in kernels/, with single
rounding, its default).  Reading the model needs TensorFlow, for its
flatbuffer bindings.
"""

import math
import os
import sys

import numpy as np
from tensorflow.lite.python import schema_py_generated as schema

INT8 = schema.TensorType.INT8
INT32 = schema.TensorType.INT32
ACTIVATION_NONE = schema.ActivationFunctionType.NONE
ACTIVATION_RELU = schema.ActivationFunctionType.RELU
PADDING_SAME = schema.Padding.SAME
PADDING_VALID = schema.Padding.VALID

# TFLite Micro's PaddingTypes.
CPP_PADDING = {PADDING_SAME: "kSame", PADDING_VALID: "kValid"}


def fail(message):
    sys.exit("tflite_to_go: " + message)


class TensorT:
    """A tensor of the model: its shape, type, quantization and, for
    constants, its data."""

    def __init__(self, model, tensor):
        self.name = tensor.name.decode() if isinstance(tensor.name, bytes) else tensor.name
        self.shape = [] if tensor.shape is None else [int(x) for x in tensor.shape]
        self.size = math.prod(self.shape)
        self.type = tensor.type
        # The scales are float32s in the model, and TFLite Micro converts
        # them to double, so the values here are exact.
        self.scales = []
        self.zero_points = []
        self.quantized_dimension = 0
        quantization = tensor.quantization
        if quantization is not None and quantization.scale is not None:
            self.scales = [float(np.float32(x)) for x in quantization.scale]
            self.zero_points = [int(x) for x in quantization.zeroPoint]
            self.quantized_dimension = quantization.quantizedDimension
        buffer = model.buffers[tensor.buffer].data
        self.data = None
        if buffer is not None and 0 < len(buffer):
            dtype = {INT8: np.int8, INT32: np.int32}.get(self.type)
            if dtype is None:
                fail("tensor %s has an unsupported type" % self.name)
            self.data = np.frombuffer(bytes(bytearray(buffer)), dtype=dtype).reshape(self.shape)

    # The scale and zero point of a tensor with per-tensor quantization.

    @property
    def scale(self):
        self.check_per_tensor()
        return self.scales[0]

    @property
    def zero_point(self):
        self.check_per_tensor()
        return self.zero_points[0]

    def check_per_tensor(self):
        if len(self.scales) != 1 or len(self.zero_points) != 1:
            fail("tensor %s does not have per-tensor quantization" % self.name)


def quantize_multiplier(double_multiplier):
    """TFLite Micro's QuantizeMultiplier, with single rounding."""
    if double_multiplier == 0.0:
        return 0, 0
    q, shift = math.frexp(double_multiplier)
    # TfLiteRound is std::round, which rounds halves away from zero.
    q_fixed = int(math.floor(q * (1 << 31) + 0.5))
    if (1 << 31) < q_fixed:
        fail("multiplier %r is out of range" % double_multiplier)
    if q_fixed == (1 << 31):
        q_fixed //= 2
        shift += 1
    if shift < -31:
        shift = 0
        q_fixed = 0
    if 30 < shift:
        shift = 30
        q_fixed = (1 << 31) - 1
    return q_fixed, shift


def windowed_size(padding, in_size, filter_size, stride, dilation):
    """The size of an output dimension of a convolution or pooling
    operator, and the padding before the input: ComputeOutSize and
    ComputePadding in TFLite Micro's kernels/padding.h.  With SAME
    padding, any odd one out goes after the input, where the kernels
    don't need to be told of it."""
    effective_size = (filter_size - 1) * dilation + 1
    if padding == PADDING_SAME:
        out_size = (in_size + stride - 1) // stride
    elif padding == PADDING_VALID:
        out_size = (in_size + stride - effective_size) // stride
    else:
        fail("unknown padding, %d" % padding)
    return out_size, max(0, (out_size - 1) * stride + effective_size - in_size) // 2


def shape_name(shape):
    """The variable that holds 'shape' in the generated code."""
    return "shape" + "x".join(str(x) for x in shape)


class LayerT:
    """One operator and its kernel parameters.  Each kind of operator is
    a subclass, which has
      kind           what it is called in the generated code
      go_params_type, cpp_params_type
                     the types of its parameters
      cpp_uses       the other names that its C++ uses
      cpp_helper     a C++ function that calls the kernel, giving it the
                     shapes of its tensors as RuntimeShapes, as TFLite
                     Micro does
    and methods that give parts of the generated code:
      arrays()       its constant arrays, each a name, an element type
                     ("int8" or "int32"), its values, and how many to put
                     on a line
      shapes()       the shapes that it refers to by name
      go_params(), cpp_params()
                     its parameters, as a composite literal's fields and
                     an initializer's
      go_call(params, source, dest), cpp_call(params, source, dest)
                     a call of the kernel, given expressions for the
                     parameters, the input and the output
      summary()      a line to print."""

    def __init__(self, index, input, output):
        self.index = index
        self.input = input
        self.output = output
        for tensor in (input, output):
            self.check_int8(tensor)

    def fail(self, message):
        fail("layer %d %s" % (self.index, message))

    def check_int8(self, tensor):
        if tensor.type != INT8:
            self.fail("has a tensor, %s, that is not int8" % tensor.name)

    def shapes(self):
        return []

    def arrays(self):
        return []

    def set_activation_range(self, activation):
        """CalculateActivationRangeQuantized, for int8."""
        self.activation_min = -128
        self.activation_max = 127
        if activation == ACTIVATION_RELU:
            # Quantize(0.0) is the zero point.
            self.activation_min = max(-128, self.output.zero_point)
        elif activation != ACTIVATION_NONE:
            self.fail("has an unsupported activation, %d" % activation)

    def set_weights(self, filter, bias, output_depth):
        self.check_int8(filter)
        if filter.data is None:
            self.fail("has a filter that is not constant")
        if any(x != 0 for x in filter.zero_points):
            self.fail("has a filter with a zero point")
        if bias is None or bias.type != INT32 or bias.data is None or bias.size != output_depth:
            self.fail("has no int32 bias")
        self.filter = filter
        self.bias = bias

    def check_image(self, tensor):
        if len(tensor.shape) != 4 or tensor.shape[0] != 1:
            self.fail("has a tensor, %s, that is not one image" % tensor.name)

    def set_window(self, padding, filter_height, filter_width, stride_height, stride_width,
                   dilation_height=1, dilation_width=1):
        """Sets the padding, from the shapes of the input and output."""
        self.check_image(self.input)
        self.check_image(self.output)
        _, in_height, in_width, _ = self.input.shape
        out_height, self.padding_height = windowed_size(
            padding, in_height, filter_height, stride_height, dilation_height)
        out_width, self.padding_width = windowed_size(
            padding, in_width, filter_width, stride_width, dilation_width)
        if [out_height, out_width] != self.output.shape[1:3]:
            self.fail("has an output of the wrong size")


class FullyConnectedT(LayerT):
    """A FULLY_CONNECTED operator with per-tensor quantization."""

    kind = "fullyConnected"
    go_params_type = "FullyConnectedParamsT"
    cpp_params_type = "FullyConnectedParams"
    cpp_uses = ["tflite::micro::reference_integer_ops::FullyConnected"]
    cpp_fields_comment = """// The fields are input_offset, weights_offset, output_offset,
// output_multiplier, output_shift, quantized_activation_min and
// quantized_activation_max.
"""
    cpp_helper = """// Runs one layer, with 'accum_depth' inputs and 'output_depth'
// outputs, giving the kernel the shapes of its tensors, as TFLite
// Micro does.
static void fully_connected(const FullyConnectedParams& params,
                            int output_depth, int accum_depth,
                            const int8_t* input, const int8_t* filter,
                            const int32_t* bias, int8_t* output) {
  const int32_t input_dims[] = {1, accum_depth};
  const int32_t filter_dims[] = {output_depth, accum_depth};
  const int32_t bias_dims[] = {output_depth};
  const int32_t output_dims[] = {1, output_depth};
  FullyConnected(params, RuntimeShape(2, input_dims), input,
                 RuntimeShape(2, filter_dims), filter,
                 RuntimeShape(1, bias_dims), bias,
                 RuntimeShape(2, output_dims), output);
}
"""

    def __init__(self, index, inputs, output, options):
        input, filter, bias = inputs
        super().__init__(index, input, output)
        if options.keepNumDims or options.weightsFormat != 0:
            self.fail("has unsupported options")
        if filter is None or len(filter.shape) != 2:
            self.fail("has a filter that is not a matrix")
        self.output_depth, self.accum_depth = filter.shape
        if input.size != self.accum_depth or output.size != self.output_depth:
            self.fail("has shapes that do not match, or a batch size that is not one")
        self.set_weights(filter, bias, self.output_depth)
        # GetQuantizedConvolutionMultipler and CalculateOpDataFullyConnected.
        input_product_scale = input.scale * filter.scale
        self.multiplier, self.shift = quantize_multiplier(input_product_scale / output.scale)
        self.set_activation_range(options.fusedActivationFunction)

    def arrays(self):
        return [("filter%d" % self.index, "int8", self.filter.data, 16),
                ("bias%d" % self.index, "int32", self.bias.data, 8)]

    def go_params(self):
        return ("InputOffset: %d, WeightsOffset: %d, OutputOffset: %d, "
                "OutputMultiplier: %d, OutputShift: %d, ActivationMin: %d, ActivationMax: %d"
                % self.params())

    def cpp_params(self):
        return "%d, %d, %d, %d, %d, %d, %d" % self.params()

    def params(self):
        return (-self.input.zero_point, -self.filter.zero_point, self.output.zero_point,
                self.multiplier, self.shift, self.activation_min, self.activation_max)

    def go_call(self, params, source, dest):
        return ("kernels.FullyConnected(&%s, 1, %d, %d, %s, filter%d[:], bias%d[:], %s)"
                % (params, self.output_depth, self.accum_depth, source, self.index, self.index, dest))

    def cpp_call(self, params, source, dest):
        return ("fully_connected(%s, %d, %d, %s, filter%d, bias%d, %s)"
                % (params, self.output_depth, self.accum_depth, source, self.index, self.index, dest))

    def summary(self):
        return ("%d x %d, multiplier %d, shift %d, offsets %d %d %d, range %d..%d"
                % ((self.output_depth, self.accum_depth, self.multiplier, self.shift)
                   + self.params()[:3] + (self.activation_min, self.activation_max)))


class ConvolutionT(LayerT):
    """What CONV_2D and DEPTHWISE_CONV_2D operators have in common.  The
    subclasses have the dimension of the filter that has the output's
    channels, which is the one that is quantized per channel, and the
    kernels' names."""

    def set_convolution(self, filter, bias, options):
        if filter is None or len(filter.shape) != 4:
            self.fail("has a filter that does not have four dimensions")
        self.set_window(options.padding, filter.shape[1], filter.shape[2],
                        options.strideH, options.strideW,
                        options.dilationHFactor, options.dilationWFactor)
        self.options = options
        output_depth = filter.shape[self.channel_dimension]
        if self.output.shape[3] != output_depth:
            self.fail("has shapes that do not match")
        self.set_weights(filter, bias, output_depth)
        # PopulateConvolutionQuantizationParams.  A filter with
        # per-tensor quantization has the same scale for each channel.
        scales = filter.scales
        if len(scales) == 1:
            scales = scales * output_depth
        elif len(scales) != output_depth or filter.quantized_dimension != self.channel_dimension:
            self.fail("has a filter that is not quantized by output channel")
        multipliers = [quantize_multiplier(self.input.scale * scale / self.output.scale)
                       for scale in scales]
        self.multipliers = np.array([multiplier for multiplier, _ in multipliers])
        self.shifts = np.array([shift for _, shift in multipliers])
        self.set_activation_range(options.fusedActivationFunction)

    def shapes(self):
        return [self.input.shape, self.filter.shape, self.output.shape]

    def arrays(self):
        return [("filter%d" % self.index, "int8", self.filter.data, 16),
                ("bias%d" % self.index, "int32", self.bias.data, 8),
                ("multipliers%d" % self.index, "int32", self.multipliers, 6),
                ("shifts%d" % self.index, "int32", self.shifts, 16)]

    def go_params(self):
        options = self.options
        return ("PaddingWidth: %d, PaddingHeight: %d, StrideWidth: %d, StrideHeight: %d, "
                "DilationWidthFactor: %d, DilationHeightFactor: %d, %s"
                "InputOffset: %d, OutputOffset: %d, ActivationMin: %d, ActivationMax: %d"
                % (self.padding_width, self.padding_height, options.strideW, options.strideH,
                   options.dilationWFactor, options.dilationHFactor, self.go_depth_multiplier(),
                   -self.input.zero_point, self.output.zero_point,
                   self.activation_min, self.activation_max))

    def cpp_params(self):
        options = self.options
        return ("PaddingType::%s, {%d, %d}, %d, %d, %d, %d, %s%d, 0, %d, 0, 0, %d, %d"
                % (CPP_PADDING[options.padding], self.padding_width, self.padding_height,
                   options.strideW, options.strideH,
                   options.dilationWFactor, options.dilationHFactor, self.cpp_depth_multiplier(),
                   -self.input.zero_point, self.output.zero_point,
                   self.activation_min, self.activation_max))

    def go_call(self, params, source, dest):
        return ("kernels.%s(&%s, multipliers%d[:], shifts%d[:], &%s, %s, &%s, filter%d[:], bias%d[:], &%s, %s)"
                % (self.kernel, params, self.index, self.index,
                   shape_name(self.input.shape), source,
                   shape_name(self.filter.shape), self.index, self.index,
                   shape_name(self.output.shape), dest))

    def cpp_call(self, params, source, dest):
        return ("%s(%s, multipliers%d, shifts%d, %s, %s, %s, filter%d, bias%d, %s, %s)"
                % (self.cpp_function, params, self.index, self.index,
                   shape_name(self.input.shape), source,
                   shape_name(self.filter.shape), self.index, self.index,
                   shape_name(self.output.shape), dest))

    def summary(self):
        return ("%s, filter %s, stride %dx%d, padding %dx%d (height by width), offsets %d %d, range %d..%d"
                % (self.kind, "x".join(str(x) for x in self.filter.shape),
                   self.options.strideH, self.options.strideW,
                   self.padding_height, self.padding_width,
                   -self.input.zero_point, self.output.zero_point,
                   self.activation_min, self.activation_max))


def convolution_helper(function, params_type, kernel, channel_dimension):
    """The C++ helper function for one of the convolutions."""
    return """// Runs one %s layer, giving the kernel the shapes of its
// tensors, as TFLite Micro does.
static void %s(const %s& params, const int32_t* multipliers,
    const int32_t* shifts, const int32_t* input_dims, const int8_t* input,
    const int32_t* filter_dims, const int8_t* filter, const int32_t* bias,
    const int32_t* output_dims, int8_t* output) {
  nn::%s(params, multipliers, shifts,
      RuntimeShape(4, input_dims), input,
      RuntimeShape(4, filter_dims), filter,
      RuntimeShape(1, &filter_dims[%d]), bias,
      RuntimeShape(4, output_dims), output);
}
""" % (function.replace("_", " "), function, params_type, kernel, channel_dimension)


class ConvT(ConvolutionT):
    """A CONV_2D operator."""

    kind = "convolution"
    go_params_type = "ConvParamsT"
    cpp_params_type = "ConvParams"
    cpp_uses = ["tflite::micro::PaddingType"]
    cpp_fields_comment = """// The fields are padding_type, padding_values (width and height),
// stride_width, stride_height, dilation_width_factor,
// dilation_height_factor, input_offset, weights_offset, output_offset,
// output_multiplier and output_shift (which are given per channel
// instead), quantized_activation_min and quantized_activation_max.
"""
    kernel = "ConvPerChannel"
    cpp_function = "convolution"
    channel_dimension = 0
    cpp_helper = convolution_helper("convolution", "ConvParams", "ConvPerChannel", 0)

    def __init__(self, index, inputs, output, options):
        input, filter, bias = inputs
        super().__init__(index, input, output)
        self.set_convolution(filter, bias, options)
        if input.shape[3] % filter.shape[3] != 0:
            self.fail("has shapes that do not match")

    def go_depth_multiplier(self):
        return ""

    def cpp_depth_multiplier(self):
        return ""


class DepthwiseConvT(ConvolutionT):
    """A DEPTHWISE_CONV_2D operator."""

    kind = "depthwise"
    go_params_type = "DepthwiseParamsT"
    cpp_params_type = "DepthwiseParams"
    cpp_uses = ["tflite::micro::PaddingType"]
    cpp_fields_comment = """// The fields are those of ConvParams, with depth_multiplier after
// dilation_height_factor.
"""
    kernel = "DepthwiseConvPerChannel"
    cpp_function = "depthwise_convolution"
    channel_dimension = 3
    cpp_helper = convolution_helper(
        "depthwise_convolution", "DepthwiseParams", "DepthwiseConvPerChannel", 3)

    def __init__(self, index, inputs, output, options):
        input, filter, bias = inputs
        super().__init__(index, input, output)
        self.set_convolution(filter, bias, options)
        if filter.shape[0] != 1 or input.shape[3] * options.depthMultiplier != filter.shape[3]:
            self.fail("has shapes that do not match")

    def go_depth_multiplier(self):
        return "DepthMultiplier: %d, " % self.options.depthMultiplier

    def cpp_depth_multiplier(self):
        return "%d, " % self.options.depthMultiplier


class AveragePoolT(LayerT):
    """An AVERAGE_POOL_2D operator."""

    kind = "pool"
    go_params_type = "PoolParamsT"
    cpp_params_type = "PoolParams"
    cpp_uses = ["tflite::micro::FusedActivationFunctionType", "tflite::micro::PaddingType"]
    cpp_fields_comment = """// The fields are activation (which the kernel doesn't use),
// padding_type, padding_values (width and height), stride_height,
// stride_width, filter_height, filter_width, quantized_activation_min
// and quantized_activation_max.
"""
    cpp_helper = """// Runs one average pooling layer, giving the kernel the shapes of its
// tensors, as TFLite Micro does.
static void average_pool(const PoolParams& params, const int32_t* input_dims,
    const int8_t* input, const int32_t* output_dims, int8_t* output) {
  nn::AveragePool(params, RuntimeShape(4, input_dims), input,
      RuntimeShape(4, output_dims), output);
}
"""

    def __init__(self, index, inputs, output, options):
        input = inputs[0]
        super().__init__(index, input, output)
        self.set_window(options.padding, options.filterHeight, options.filterWidth,
                        options.strideH, options.strideW)
        self.options = options
        if input.shape[3] != output.shape[3]:
            self.fail("has shapes that do not match")
        # As PoolingPrepare checks.
        if 1.0e-6 < abs(input.scale - output.scale) or input.zero_point != output.zero_point:
            self.fail("rescales its input")
        self.set_activation_range(options.fusedActivationFunction)

    def shapes(self):
        return [self.input.shape, self.output.shape]

    def go_params(self):
        options = self.options
        return ("PaddingWidth: %d, PaddingHeight: %d, StrideHeight: %d, StrideWidth: %d, "
                "FilterHeight: %d, FilterWidth: %d, ActivationMin: %d, ActivationMax: %d"
                % (self.padding_width, self.padding_height, options.strideH, options.strideW,
                   options.filterHeight, options.filterWidth,
                   self.activation_min, self.activation_max))

    def cpp_params(self):
        options = self.options
        return ("FusedActivationFunctionType::kNone, PaddingType::%s, {%d, %d}, %d, %d, %d, %d, %d, %d"
                % (CPP_PADDING[options.padding], self.padding_width, self.padding_height,
                   options.strideH, options.strideW, options.filterHeight, options.filterWidth,
                   self.activation_min, self.activation_max))

    def go_call(self, params, source, dest):
        return ("kernels.AveragePool(&%s, &%s, %s, &%s, %s)"
                % (params, shape_name(self.input.shape), source, shape_name(self.output.shape), dest))

    def cpp_call(self, params, source, dest):
        return ("average_pool(%s, %s, %s, %s, %s)"
                % (params, shape_name(self.input.shape), source, shape_name(self.output.shape), dest))

    def summary(self):
        return ("average pool, filter %dx%d, stride %dx%d, padding %dx%d (height by width), range %d..%d"
                % (self.options.filterHeight, self.options.filterWidth,
                   self.options.strideH, self.options.strideW,
                   self.padding_height, self.padding_width,
                   self.activation_min, self.activation_max))


class SoftmaxT(LayerT):
    """A SOFTMAX operator."""

    kind = "softmax"
    go_params_type = "SoftmaxParamsT"
    cpp_params_type = "SoftmaxParams"
    cpp_uses = ["tflite::micro::reference_ops::Softmax"]
    cpp_fields_comment = """// The fields are beta (which is in the multiplier), input_multiplier,
// input_left_shift, reverse_scaling_divisor and
// reverse_scaling_right_shift (which are for log softmax), and diff_min.
"""
    cpp_helper = """// Runs one softmax layer, of 'rows' rows of 'depth' values, giving the
// kernel the shapes of its tensors, as TFLite Micro does.
static void softmax(const SoftmaxParams& params, int rows, int depth,
    const int8_t* input, int8_t* output) {
  const int32_t dims[] = {rows, depth};
  Softmax(params, RuntimeShape(2, dims), input, RuntimeShape(2, dims), output);
}
"""

    def __init__(self, index, inputs, output, options):
        input = inputs[0]
        super().__init__(index, input, output)
        if input.shape != output.shape:
            self.fail("has shapes that do not match")
        self.depth = input.shape[-1]
        self.rows = input.size // self.depth
        # CalculateSoftmaxParams, PreprocessSoftmaxScaling and
        # CalculateInputRadius.  The rescaled differences of the inputs
        # have 5 integer bits.
        if output.scale != 1 / 256 or output.zero_point != -128:
            self.fail("has an output whose quantization is not that of a softmax")
        integer_bits = 5
        real_multiplier = min(options.beta * input.scale * (1 << (31 - integer_bits)),
                              (1 << 30) - 1.0)
        if real_multiplier <= 1.0:
            self.fail("has an input whose scale is too small")
        self.multiplier, self.left_shift = quantize_multiplier(real_multiplier)
        self.diff_min = -(((1 << integer_bits) - 1) * (1 << (31 - integer_bits)) >> self.left_shift)

    def go_params(self):
        return ("InputMultiplier: %d, InputLeftShift: %d, DiffMin: %d"
                % (self.multiplier, self.left_shift, self.diff_min))

    def cpp_params(self):
        return "0, %d, %d, 0, 0, %d" % (self.multiplier, self.left_shift, self.diff_min)

    def go_call(self, params, source, dest):
        return "kernels.Softmax(&%s, %d, %d, %s, %s)" % (params, self.rows, self.depth, source, dest)

    def cpp_call(self, params, source, dest):
        return "softmax(%s, %d, %d, %s, %s)" % (params, self.rows, self.depth, source, dest)

    def summary(self):
        return ("softmax, %d x %d, multiplier %d, shift %d, least difference %d"
                % (self.rows, self.depth, self.multiplier, self.left_shift, self.diff_min))


# The operators that are layers, and how many inputs they have.
LAYER_TYPES = {
    schema.BuiltinOperator.AVERAGE_POOL_2D: (AveragePoolT, 1),
    schema.BuiltinOperator.CONV_2D: (ConvT, 3),
    schema.BuiltinOperator.DEPTHWISE_CONV_2D: (DepthwiseConvT, 3),
    schema.BuiltinOperator.FULLY_CONNECTED: (FullyConnectedT, 3),
    schema.BuiltinOperator.SOFTMAX: (SoftmaxT, 1),
}

OPERATOR_NAMES = {code: name for name, code in vars(schema.BuiltinOperator).items()
                  if isinstance(code, int)}


def read_model(path):
    model = schema.ModelT.InitFromPackedBuf(open(path, "rb").read(), 0)
    if len(model.subgraphs) != 1:
        fail("the model has more than one subgraph")
    graph = model.subgraphs[0]
    if len(graph.inputs) != 1 or len(graph.outputs) != 1:
        fail("the model has more than one input or output")
    tensors = [TensorT(model, tensor) for tensor in graph.tensors]
    layers = []
    previous = int(graph.inputs[0])
    for index, op in enumerate(graph.operators):
        code = model.operatorCodes[op.opcodeIndex]
        code = max(code.builtinCode, code.deprecatedBuiltinCode)
        name = "operator %d, %s," % (index, OPERATOR_NAMES.get(code, code))
        inputs = [int(x) for x in op.inputs]
        outputs = [int(x) for x in op.outputs]
        if inputs[0] != previous or len(outputs) != 1:
            fail(name + " is not part of a chain")
        input = tensors[previous]
        output = tensors[outputs[0]]
        previous = outputs[0]
        if code == schema.BuiltinOperator.RESHAPE:
            # The elements stay where they are, so there is nothing to do.
            if (input.size != output.size or input.type != output.type
                    or input.scale != output.scale or input.zero_point != output.zero_point):
                fail(name + " changes more than the shape")
            continue
        if code not in LAYER_TYPES:
            fail(name + " is not supported")
        layer_type, input_count = LAYER_TYPES[code]
        if input_count < len(inputs):
            fail(name + " has too many inputs")
        # A missing input, such as a bias, is left out or is -1.
        inputs = [tensors[x] if 0 <= x else None for x in inputs]
        inputs += [None] * (input_count - len(inputs))
        layers.append(layer_type(len(layers), inputs, output, op.builtinOptions))
    if len(layers) == 0:
        fail("the model has no layers")
    if previous != int(graph.outputs[0]):
        fail("the last operator's output is not the model's output")
    for tensor in (tensors[int(graph.inputs[0])], tensors[previous]):
        if tensor.shape[0] != 1:
            fail("the batch size is not one")
    return tensors[int(graph.inputs[0])], tensors[previous], layers


def number_lines(values, indent, per_line):
    values = [str(int(x)) for x in values.flatten()]
    lines = []
    for i in range(0, len(values), per_line):
        lines.append(indent + ", ".join(values[i:i + per_line]) + ",")
    return "\n".join(lines)


def model_notice(model_path):
    return """The model is %s, from MLCommons' MLPerf Tiny benchmark
(https://github.com/mlcommons/tiny), which is licensed under the
Apache License, Version 2.0 (http://www.apache.org/licenses/LICENSE-2.0).""" % os.path.basename(model_path)


def group_by_kind(layers):
    """Returns the layers of each kind, in lists, with the kinds in the
    order that they first appear.  Each kind's parameters are in an array,
    called 'params' if it is the only one.  Also returns the expression
    for each layer's parameters."""
    kinds = {}
    for layer in layers:
        kinds.setdefault(layer.kind, []).append(layer)
    names = {kind: "params" if len(kinds) == 1 else kind + "Params" for kind in kinds}
    groups = [(names[kind], group) for kind, group in kinds.items()]
    params = {}
    for name, group in groups:
        for i, layer in enumerate(group):
            params[layer.index] = "%s[%d]" % (name, i)
    return groups, params


def all_shapes(layers):
    """The different shapes that the layers refer to, in order."""
    shapes = []
    for layer in layers:
        for shape in layer.shapes():
            if shape not in shapes:
                shapes.append(shape)
    return shapes


def write_go(path, package, model_path, input, output, layers, by_layer):
    notice = "\n".join("// " + line for line in model_notice(model_path).split("\n"))
    max_hidden = max([layer.output.size for layer in layers[:-1]], default=0)
    groups, params = group_by_kind(layers)
    out = []
    out.append("// Code generated by nn/tools/tflite_to_go.py from %s; DO NOT EDIT.\n"
               % os.path.basename(model_path))
    out.append(notice + "\n")
    out.append("package %s\n" % package)
    out.append('import "example.com/nn/kernels"\n')
    out.append("// The sizes of the input and the output, and their quantization.\n"
               "// The scales are %r and %r.\n" % (input.scale, output.scale))
    out.append("const InputSize = %d\nconst OutputSize = %d\n" % (input.size, output.size))
    out.append("const InputZeroPoint = %d\nconst OutputZeroPoint = %d\n"
               % (input.zero_point, output.zero_point))
    for layer in layers:
        for name, element, values, per_line in layer.arrays():
            out.append("var %s = [%d]%s{\n%s\n}\n"
                       % (name, values.size, element, number_lines(values, "\t", per_line)))
    for shape in all_shapes(layers):
        out.append("var %s = kernels.ShapeT{%s}\n" % (shape_name(shape), ", ".join(map(str, shape))))
    for name, group in groups:
        out.append("var %s = [%d]kernels.%s{\n%s\n}\n"
                   % (name, len(group), group[0].go_params_type,
                      "\n".join("\t{%s}," % layer.go_params() for layer in group)))
    if max_hidden != 0:
        out.append("// The layers' outputs, in turn.\nvar buffer0 [%d]int8\nvar buffer1 [%d]int8\n"
                   % (max_hidden, max_hidden))
    calls = []
    results = []
    source = "input"
    for layer in layers:
        dest = "output" if layer is layers[-1] else "buffer%d[:%d]" % (layer.index % 2, layer.output.size)
        calls.append("\t" + layer.go_call(params[layer.index], source, dest))
        results.append(dest)
        source = dest
    out.append("// Runs the model on 'input', which is InputSize long, and puts the\n"
               "// result in 'output', which is OutputSize long.\n"
               "func Invoke(input []int8, output []int8) {\n%s\n}\n" % "\n".join(calls))
    if by_layer:
        out.append("const LayerCount = %d\n" % len(layers))
        lines = []
        for i in range(len(layers) - 1):
            lines.append("%s\n\tif count == %d {\n\t\treturn %s\n\t}" % (calls[i], i + 1, results[i]))
        lines.append(calls[-1] + "\n\treturn output")
        out.append("// Runs the first 'count' layers, from 1 to LayerCount of them, and returns\n"
                   "// the last one's output.  This is Invoke, for measuring and checking the\n"
                   "// layers one by one.\n"
                   "func InvokeLayers(input []int8, output []int8, count int) []int8 {\n%s\n}\n"
                   % "\n".join(lines))
    with open(path, "w") as file:
        file.write("\n".join(out))


def write_cpp(header_path, source_path, name, model_path, input, output, layers, by_layer):
    notice = "\n".join("// " + line for line in model_notice(model_path).split("\n"))
    generated = ("// Code generated by nn/tools/tflite_to_go.py from %s; DO NOT EDIT.\n\n%s\n"
                 % (os.path.basename(model_path), notice))
    guard = name.upper() + "_MODEL_H_"
    groups, params = group_by_kind(layers)
    with open(header_path, "w") as file:
        file.write(generated)
        file.write("\n#ifndef %s\n#define %s\n\n#include <cstdint>\n\n" % (guard, guard))
        file.write("#define %s_INPUT_SIZE %d\n#define %s_OUTPUT_SIZE %d\n"
                   % (name.upper(), input.size, name.upper(), output.size))
        file.write("#define %s_INPUT_ZERO_POINT %d\n#define %s_OUTPUT_ZERO_POINT %d\n\n"
                   % (name.upper(), input.zero_point, name.upper(), output.zero_point))
        file.write("void %s_invoke(const int8_t* input, int8_t* output);\n\n" % name)
        if by_layer:
            file.write("#define %s_LAYER_COUNT %d\n\n" % (name.upper(), len(layers)))
            file.write("// Runs the first 'count' layers, from 1 to %s_LAYER_COUNT of them, and\n"
                       "// returns the last one's output, whose size is put in 'size'.\n"
                       "const int8_t* %s_invoke_layers(const int8_t* input, int8_t* output,\n"
                       "                               int count, int* size);\n\n" % (name.upper(), name))
        file.write("#endif  // %s\n" % guard)
    max_hidden = max([layer.output.size for layer in layers[:-1]], default=0)
    uses = {"tflite::micro::RuntimeShape"}
    for _, group in groups:
        uses.add("tflite::micro::" + group[0].cpp_params_type)
        uses.update(group[0].cpp_uses)
    out = [generated,
           '#include "%s"\n#include "kernels.h"\n' % os.path.basename(header_path),
           "".join("using %s;\n" % use for use in sorted(uses))]
    for layer in layers:
        for array, element, values, per_line in layer.arrays():
            out.append("static const %s_t %s[%d] = {\n%s\n};\n"
                       % (element, array, values.size, number_lines(values, "    ", per_line)))
    for shape in all_shapes(layers):
        out.append("static const int32_t %s[%d] = {%s};\n"
                   % (shape_name(shape), len(shape), ", ".join(map(str, shape))))
    for array, group in groups:
        out.append("%sstatic const %s %s[%d] = {\n%s\n};\n"
                   % (group[0].cpp_fields_comment, group[0].cpp_params_type, array, len(group),
                      "\n".join("    {%s}," % layer.cpp_params() for layer in group)))
    if max_hidden != 0:
        out.append("static int8_t buffer0[%d];\nstatic int8_t buffer1[%d];\n" % (max_hidden, max_hidden))
    for _, group in groups:
        out.append(group[0].cpp_helper)
    calls = []
    results = []
    source = "input"
    for layer in layers:
        dest = "output" if layer is layers[-1] else "buffer%d" % (layer.index % 2)
        calls.append("  %s;" % layer.cpp_call(params[layer.index], source, dest))
        results.append(dest)
        source = dest
    out.append("void %s_invoke(const int8_t* input, int8_t* output) {\n%s\n}\n"
               % (name, "\n".join(calls)))
    if by_layer:
        lines = []
        for i, layer in enumerate(layers):
            done = "*size = %d;\n%%sreturn %s;" % (layer.output.size, results[i])
            if layer is layers[-1]:
                lines.append("%s\n  %s" % (calls[i], done % "  "))
            else:
                lines.append("%s\n  if (count == %d) {\n    %s\n  }" % (calls[i], i + 1, done % "    "))
        out.append("const int8_t* %s_invoke_layers(const int8_t* input, int8_t* output,\n"
                   "                               int count, int* size) {\n%s\n}\n"
                   % (name, "\n".join(lines)))
    with open(source_path, "w") as file:
        file.write("\n".join(out))


def main():
    args = sys.argv[1:]
    by_layer = "--layers" in args
    if by_layer:
        args.remove("--layers")
    if len(args) != 4:
        sys.exit(__doc__)
    model_path, name, go_dir, c_dir = args
    input, output, layers = read_model(model_path)
    os.makedirs(go_dir, exist_ok=True)
    write_go(os.path.join(go_dir, "model.go"), name, model_path, input, output, layers, by_layer)
    write_cpp(os.path.join(c_dir, name + "_model.h"), os.path.join(c_dir, name + "_model.cc"),
              name, model_path, input, output, layers, by_layer)
    for layer in layers:
        print("layer %d: %s" % (layer.index, layer.summary()))


if __name__ == "__main__":
    main()
