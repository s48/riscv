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
// tensorflow/lite/micro/kernels/internal/reference/integer_ops/conv.h
// (ConvPerChannel, for int8 inputs and outputs) and the parts of
// ConvParams in kernels/internal/types.h that it uses.  The shapes are
// passed by pointer, as RuntimeShapes are passed by reference.
// TFLite Micro also passes the bias's shape, which is used only in a
// DCHECK.

package kernels

// The parameters of a convolution.  InputOffset is the negation of the
// input's zero point, and OutputOffset is the output's zero point.
type ConvParamsT struct {
	PaddingWidth         int16
	PaddingHeight        int16
	StrideWidth          int16
	StrideHeight         int16
	DilationWidthFactor  int16
	DilationHeightFactor int16
	InputOffset          int32
	OutputOffset         int32
	ActivationMin        int32
	ActivationMax        int32
}

// Convolves 'input' with 'filter', adds 'bias', if it is not nil, and
// rescales the results into 'output', with each output channel c
// rescaled by outputMultiplier[c] and outputShift[c] (see
// MultiplyByQuantizedMultiplier).  The shapes of 'input' and 'output'
// are batch, height, width and depth; that of 'filter' is the output
// depth, the filter's height and width, and its input depth.  A filter
// whose input depth is less than the input's applies to one group of
// the input's channels, as given by the output channel.
func ConvPerChannel(
	params *ConvParamsT,
	outputMultiplier []int32,
	outputShift []int32,
	inputShape *ShapeT,
	input []int8,
	filterShape *ShapeT,
	filter []int8,
	bias []int32,
	outputShape *ShapeT,
	output []int8,
) {
	inputOffset := params.InputOffset
	strideWidth := int(params.StrideWidth)
	strideHeight := int(params.StrideHeight)
	dilationWidthFactor := int(params.DilationWidthFactor)
	dilationHeightFactor := int(params.DilationHeightFactor)
	padWidth := int(params.PaddingWidth)
	padHeight := int(params.PaddingHeight)
	outputOffset := params.OutputOffset
	outputActivationMin := params.ActivationMin
	outputActivationMax := params.ActivationMax

	batches := inputShape[0]
	inputDepth := inputShape[3]
	outputDepth := filterShape[0]
	inputHeight := inputShape[1]
	inputWidth := inputShape[2]
	filterHeight := filterShape[1]
	filterWidth := filterShape[2]
	filterInputDepth := filterShape[3]
	groups := inputDepth / filterInputDepth
	filtersPerGroup := outputDepth / groups
	outputHeight := outputShape[1]
	outputWidth := outputShape[2]
	for batch := 0; batch < batches; batch++ {
		for outY := 0; outY < outputHeight; outY++ {
			inYOrigin := (outY * strideHeight) - padHeight
			for outX := 0; outX < outputWidth; outX++ {
				inXOrigin := (outX * strideWidth) - padWidth
				for outChannel := 0; outChannel < outputDepth; outChannel++ {
					group := outChannel / filtersPerGroup
					var acc int32 = 0
					for filterY := 0; filterY < filterHeight; filterY++ {
						inY := inYOrigin + dilationHeightFactor*filterY
						for filterX := 0; filterX < filterWidth; filterX++ {
							inX := inXOrigin + dilationWidthFactor*filterX
							// Zero padding, by leaving out the points outside
							// the image.
							isPointInsideImage := 0 <= inX && inX < inputWidth &&
								0 <= inY && inY < inputHeight
							if !isPointInsideImage {
								continue
							}
							for inChannel := 0; inChannel < filterInputDepth; inChannel++ {
								inputVal := int32(input[Offset(inputShape, batch, inY, inX, inChannel+group*filterInputDepth)])
								filterVal := int32(filter[Offset(filterShape, outChannel, filterY, filterX, inChannel)])
								acc += filterVal * (inputVal + inputOffset)
							}
						}
					}
					if bias != nil {
						acc += bias[outChannel]
					}
					acc = MultiplyByQuantizedMultiplier(acc,
						outputMultiplier[outChannel], int(outputShift[outChannel]))
					acc += outputOffset
					acc = max(acc, outputActivationMin)
					acc = min(acc, outputActivationMax)
					output[Offset(outputShape, batch, outY, outX, outChannel)] = int8(acc)
				}
			}
		}
	}
}
