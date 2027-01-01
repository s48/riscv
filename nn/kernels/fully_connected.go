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

// Translated into Go in 2026 from TensorFlow Lite Micro's
// tensorflow/lite/micro/kernels/internal/reference/integer_ops/fully_connected.h
// (FullyConnected, per-tensor quantization) and
// tensorflow/lite/micro/kernels/internal/common.cc
// (MultiplyByQuantizedMultiplier, single rounding, the default).
// The shapes are passed as their dimensions instead of as RuntimeShapes.

package kernels

// The quantization parameters of a fully-connected layer.  InputOffset
// and WeightsOffset are the negations of their tensors' zero points, and
// OutputOffset is the output's zero point.
type FullyConnectedParamsT struct {
	InputOffset      int32
	WeightsOffset    int32
	OutputOffset     int32
	OutputMultiplier int32 // a fixed-point number with the point at bit 31
	OutputShift      int   // negative for a right shift
	ActivationMin    int32
	ActivationMax    int32
}

// Multiplies each of the 'batches' rows of 'input', which are
// 'accumDepth' long, by the outputDepth x accumDepth matrix 'filter',
// adds 'bias', if it is not nil, and rescales the results into 'output'.
func FullyConnected(
	params *FullyConnectedParamsT,
	batches int,
	outputDepth int,
	accumDepth int,
	input []int8,
	filter []int8,
	bias []int32,
	output []int8,
) {
	inputOffset := params.InputOffset
	filterOffset := params.WeightsOffset
	outputOffset := params.OutputOffset
	outputMultiplier := params.OutputMultiplier
	outputShift := params.OutputShift
	outputActivationMin := params.ActivationMin
	outputActivationMax := params.ActivationMax
	for b := 0; b < batches; b++ {
		for outC := 0; outC < outputDepth; outC++ {
			var acc int32 = 0
			for d := 0; d < accumDepth; d++ {
				inputVal := int32(input[b*accumDepth+d])
				filterVal := int32(filter[outC*accumDepth+d])
				acc += (filterVal + filterOffset) * (inputVal + inputOffset)
			}
			if bias != nil {
				acc += bias[outC]
			}
			accScaled := MultiplyByQuantizedMultiplier(acc, outputMultiplier,
				outputShift)
			accScaled += outputOffset
			accScaled = max(accScaled, outputActivationMin)
			accScaled = min(accScaled, outputActivationMax)
			output[outC+outputDepth*b] = int8(accScaled)
		}
	}
}

// Returns x * quantizedMultiplier * 2^shift, rounded, where
// quantizedMultiplier is a fixed-point number with the point at bit 31.
// 'shift' is from -31 to 30, and the result must fit in an int32.
func MultiplyByQuantizedMultiplier(
	x int32,
	quantizedMultiplier int32,
	shift int,
) int32 {
	totalShift := 31 - shift
	round := int64(1) << (totalShift - 1)
	result := int64(x)*int64(quantizedMultiplier) + round
	return int32(result >> totalShift)
}
