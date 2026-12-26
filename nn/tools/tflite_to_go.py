# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

"""Converts a TensorFlow Lite model into Go and C++ source.

    python3 tflite_to_go.py model.tflite name go_dir c_dir

writes go_dir/model.go, Go package 'name', and c_dir/name_model.h and
c_dir/name_model.cc.  Each holds the model's weights, biases and layer
parameters, and an Invoke function (name_invoke in C++) that runs the
model by calling the FullyConnected kernel once for each layer.  The
Go kernel is ../kernels' translation; the C++ one is TensorFlow Lite
Micro's own, declared in c_dir/kernels.h.

Only what the models so far need is handled: a chain of int8
FULLY_CONNECTED operators with per-tensor quantization, a batch of one,
and no fused activation or a fused ReLU.  Anything else is an error.

The layer parameters are computed as TensorFlow Lite Micro computes
them (kernels/fully_connected_common.cc, kernels/kernel_util.cc and
kernels/internal/quantization_util.cc, with single rounding, its
default).  Reading the model needs TensorFlow, for its flatbuffer
bindings.
"""

import math
import os
import sys

import numpy as np
from tensorflow.lite.python import schema_py_generated as schema

FULLY_CONNECTED = 9
INT8 = 9
INT32 = 2
ACTIVATION_NONE = 0
ACTIVATION_RELU = 1


def fail(message):
    sys.exit("tflite_to_go: " + message)


class TensorT:
    """A tensor of the model: its shape, type, quantization and, for
    constants, its data."""

    def __init__(self, model, tensor):
        self.name = tensor.name.decode() if isinstance(tensor.name, bytes) else tensor.name
        self.shape = [int(x) for x in tensor.shape]
        self.type = tensor.type
        quantization = tensor.quantization
        if quantization is None or quantization.scale is None or len(quantization.scale) != 1:
            fail("tensor %s does not have per-tensor quantization" % self.name)
        # The scale is a float32 in the model, and TFLite Micro converts
        # it to double, so the value here is exact.
        self.scale = float(np.float32(quantization.scale[0]))
        self.zero_point = int(quantization.zeroPoint[0])
        buffer = model.buffers[tensor.buffer].data
        self.data = None
        if buffer is not None and 0 < len(buffer):
            dtype = {INT8: np.int8, INT32: np.int32}.get(self.type)
            if dtype is None:
                fail("tensor %s has an unsupported type" % self.name)
            self.data = np.frombuffer(bytes(bytearray(buffer)), dtype=dtype).reshape(self.shape)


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


class LayerT:
    """One FULLY_CONNECTED operator and its kernel parameters."""

    def __init__(self, index, input, filter, bias, output, activation):
        self.index = index
        self.output_depth, self.accum_depth = filter.shape
        if input.shape[-1] != self.accum_depth or output.shape[-1] != self.output_depth:
            fail("layer %d's shapes do not match" % index)
        for tensor in (input, filter, output):
            if tensor.type != INT8:
                fail("layer %d's tensor %s is not int8" % (index, tensor.name))
        if bias is None or bias.type != INT32 or bias.data is None:
            fail("layer %d has no int32 bias" % index)
        if filter.zero_point != 0:
            fail("layer %d's filter has a zero point" % index)
        self.filter = filter.data
        self.bias = bias.data
        # GetQuantizedConvolutionMultipler and CalculateOpDataFullyConnected.
        input_product_scale = input.scale * filter.scale
        self.multiplier, self.shift = quantize_multiplier(input_product_scale / output.scale)
        self.input_offset = -input.zero_point
        self.weights_offset = -filter.zero_point
        self.output_offset = output.zero_point
        # CalculateActivationRangeQuantized, for int8.
        self.activation_min = -128
        self.activation_max = 127
        if activation == ACTIVATION_RELU:
            # Quantize(0.0) is the zero point.
            self.activation_min = max(-128, output.zero_point)
        elif activation != ACTIVATION_NONE:
            fail("layer %d has an unsupported activation, %d" % (index, activation))


def read_model(path):
    model = schema.ModelT.InitFromPackedBuf(open(path, "rb").read(), 0)
    if len(model.subgraphs) != 1:
        fail("the model has more than one subgraph")
    graph = model.subgraphs[0]
    tensors = [TensorT(model, tensor) for tensor in graph.tensors]
    layers = []
    previous = int(graph.inputs[0])
    for index, op in enumerate(graph.operators):
        code = model.operatorCodes[op.opcodeIndex]
        if max(code.builtinCode, code.deprecatedBuiltinCode) != FULLY_CONNECTED:
            fail("operator %d is not FULLY_CONNECTED" % index)
        inputs = [int(x) for x in op.inputs]
        outputs = [int(x) for x in op.outputs]
        if inputs[0] != previous or len(outputs) != 1:
            fail("operator %d is not part of a chain" % index)
        options = op.builtinOptions
        if options.keepNumDims or options.weightsFormat != 0:
            fail("operator %d has unsupported options" % index)
        bias = tensors[inputs[2]] if 2 < len(inputs) and 0 <= inputs[2] else None
        layers.append(LayerT(index, tensors[inputs[0]], tensors[inputs[1]], bias,
                             tensors[outputs[0]], options.fusedActivationFunction))
        previous = outputs[0]
    if previous != int(graph.outputs[0]):
        fail("the last operator's output is not the model's output")
    for tensor in (tensors[int(graph.inputs[0])], tensors[previous]):
        if tensor.shape[0] != 1:
            fail("the batch size is not one")
    return tensors[int(graph.inputs[0])], tensors[previous], layers


def number_lines(values, indent, per_line=16):
    values = [str(int(x)) for x in values.flatten()]
    lines = []
    for i in range(0, len(values), per_line):
        lines.append(indent + ", ".join(values[i:i + per_line]) + ",")
    return "\n".join(lines)


def model_notice(model_path):
    return """The model is %s, from MLCommons' MLPerf Tiny benchmark
(https://github.com/mlcommons/tiny), which is licensed under the
Apache License, Version 2.0 (http://www.apache.org/licenses/LICENSE-2.0).""" % os.path.basename(model_path)


def write_go(path, package, model_path, input, output, layers):
    notice = "\n".join("// " + line for line in model_notice(model_path).split("\n"))
    max_hidden = max(layer.output_depth for layer in layers[:-1])
    out = []
    out.append("// Code generated by nn/tools/tflite_to_go.py from %s; DO NOT EDIT.\n"
               % os.path.basename(model_path))
    out.append(notice + "\n")
    out.append("package %s\n" % package)
    out.append('import "example.com/nn/kernels"\n')
    out.append("// The sizes of the input and the output, and their quantization.\n"
               "// The scales are %r and %r.\n" % (input.scale, output.scale))
    out.append("const InputSize = %d\nconst OutputSize = %d\n" % (input.shape[-1], output.shape[-1]))
    out.append("const InputZeroPoint = %d\nconst OutputZeroPoint = %d\n"
               % (input.zero_point, output.zero_point))
    for layer in layers:
        out.append("var filter%d = [%d]int8{\n%s\n}\n"
                   % (layer.index, layer.filter.size, number_lines(layer.filter, "\t")))
        out.append("var bias%d = [%d]int32{\n%s\n}\n"
                   % (layer.index, layer.bias.size, number_lines(layer.bias, "\t", 8)))
    params = []
    for layer in layers:
        params.append("\t{InputOffset: %d, WeightsOffset: %d, OutputOffset: %d, "
                      "OutputMultiplier: %d, OutputShift: %d, ActivationMin: %d, ActivationMax: %d},"
                      % (layer.input_offset, layer.weights_offset, layer.output_offset,
                         layer.multiplier, layer.shift, layer.activation_min, layer.activation_max))
    out.append("var params = [%d]kernels.FullyConnectedParamsT{\n%s\n}\n"
               % (len(layers), "\n".join(params)))
    out.append("// The layers' outputs, in turn.\nvar buffer0 [%d]int8\nvar buffer1 [%d]int8\n"
               % (max_hidden, max_hidden))
    calls = []
    for layer in layers:
        source = "input" if layer.index == 0 else "buffer%d[:%d]" % ((layer.index - 1) % 2, layer.accum_depth)
        dest = "output" if layer is layers[-1] else "buffer%d[:%d]" % (layer.index % 2, layer.output_depth)
        calls.append("\tkernels.FullyConnected(&params[%d], 1, %d, %d, %s, filter%d[:], bias%d[:], %s)"
                     % (layer.index, layer.output_depth, layer.accum_depth, source,
                        layer.index, layer.index, dest))
    out.append("// Runs the model on 'input', which is InputSize long, and puts the\n"
               "// result in 'output', which is OutputSize long.\n"
               "func Invoke(input []int8, output []int8) {\n%s\n}\n" % "\n".join(calls))
    with open(path, "w") as file:
        file.write("\n".join(out))


def write_cpp(header_path, source_path, name, model_path, input, output, layers):
    notice = "\n".join("// " + line for line in model_notice(model_path).split("\n"))
    generated = ("// Code generated by nn/tools/tflite_to_go.py from %s; DO NOT EDIT.\n\n%s\n"
                 % (os.path.basename(model_path), notice))
    guard = name.upper() + "_MODEL_H_"
    with open(header_path, "w") as file:
        file.write(generated)
        file.write("\n#ifndef %s\n#define %s\n\n#include <cstdint>\n\n" % (guard, guard))
        file.write("#define %s_INPUT_SIZE %d\n#define %s_OUTPUT_SIZE %d\n"
                   % (name.upper(), input.shape[-1], name.upper(), output.shape[-1]))
        file.write("#define %s_INPUT_ZERO_POINT %d\n#define %s_OUTPUT_ZERO_POINT %d\n\n"
                   % (name.upper(), input.zero_point, name.upper(), output.zero_point))
        file.write("void %s_invoke(const int8_t* input, int8_t* output);\n\n#endif  // %s\n"
                   % (name, guard))
    max_hidden = max(layer.output_depth for layer in layers[:-1])
    out = [generated,
           '#include "%s"\n#include "kernels.h"\n' % os.path.basename(header_path),
           "using tflite::micro::FullyConnectedParams;\n"
           "using tflite::micro::RuntimeShape;\n"
           "using tflite::micro::reference_integer_ops::FullyConnected;\n"]
    for layer in layers:
        out.append("static const int8_t filter%d[%d] = {\n%s\n};\n"
                   % (layer.index, layer.filter.size, number_lines(layer.filter, "    ")))
        out.append("static const int32_t bias%d[%d] = {\n%s\n};\n"
                   % (layer.index, layer.bias.size, number_lines(layer.bias, "    ", 8)))
    params = []
    for layer in layers:
        params.append("    {%d, %d, %d, %d, %d, %d, %d},"
                      % (layer.input_offset, layer.weights_offset, layer.output_offset,
                         layer.multiplier, layer.shift, layer.activation_min, layer.activation_max))
    out.append("// The fields are input_offset, weights_offset, output_offset,\n"
               "// output_multiplier, output_shift, quantized_activation_min and\n"
               "// quantized_activation_max.\n"
               "static const FullyConnectedParams params[%d] = {\n%s\n};\n"
               % (len(layers), "\n".join(params)))
    out.append("static int8_t buffer0[%d];\nstatic int8_t buffer1[%d];\n" % (max_hidden, max_hidden))
    out.append("""// Runs one layer, with 'accum_depth' inputs and 'output_depth'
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
""")
    calls = []
    for layer in layers:
        source = "input" if layer.index == 0 else "buffer%d" % ((layer.index - 1) % 2)
        dest = "output" if layer is layers[-1] else "buffer%d" % (layer.index % 2)
        calls.append("  fully_connected(params[%d], %d, %d, %s, filter%d, bias%d, %s);"
                     % (layer.index, layer.output_depth, layer.accum_depth, source,
                        layer.index, layer.index, dest))
    out.append("void %s_invoke(const int8_t* input, int8_t* output) {\n%s\n}\n"
               % (name, "\n".join(calls)))
    with open(source_path, "w") as file:
        file.write("\n".join(out))


def main():
    if len(sys.argv) != 5:
        sys.exit(__doc__)
    model_path, name, go_dir, c_dir = sys.argv[1:]
    input, output, layers = read_model(model_path)
    os.makedirs(go_dir, exist_ok=True)
    write_go(os.path.join(go_dir, "model.go"), name, model_path, input, output, layers)
    write_cpp(os.path.join(c_dir, name + "_model.h"), os.path.join(c_dir, name + "_model.cc"),
              name, model_path, input, output, layers)
    for layer in layers:
        print("layer %d: %d x %d, multiplier %d, shift %d, offsets %d %d %d, range %d..%d"
              % (layer.index, layer.output_depth, layer.accum_depth, layer.multiplier, layer.shift,
                 layer.input_offset, layer.weights_offset, layer.output_offset,
                 layer.activation_min, layer.activation_max))


if __name__ == "__main__":
    main()
