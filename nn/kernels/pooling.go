/* Copyright 2018 The TensorFlow Authors. All Rights Reserved.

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
// tensorflow/lite/micro/kernels/internal/reference/integer_ops/pooling.h
// (AveragePool, for int8 inputs and outputs) and the parts of
// PoolParams in kernels/internal/types.h that it uses.  The shapes are
// passed by pointer, as RuntimeShapes are passed by reference.

package kernels

// The parameters of a pooling operator.
type PoolParamsT struct {
	PaddingWidth  int16
	PaddingHeight int16
	StrideHeight  int
	StrideWidth   int
	FilterHeight  int
	FilterWidth   int
	ActivationMin int32
	ActivationMax int32
}

// Sets each element of 'output' to the average, rounded to the nearest
// integer, of the part of the filter's window that is inside the image,
// in the same channel of 'input'.  The input and the output have the
// same quantization, so nothing is rescaled.  The shapes are batch,
// height, width and depth.  Returns false if a window has no points
// inside the image.
func AveragePool(
	params *PoolParamsT,
	inputShape *ShapeT,
	input []int8,
	outputShape *ShapeT,
	output []int8,
) bool {
	batches := inputShape[0]
	depth := inputShape[3]
	inputHeight := inputShape[1]
	inputWidth := inputShape[2]
	outputHeight := outputShape[1]
	outputWidth := outputShape[2]
	strideHeight := params.StrideHeight
	strideWidth := params.StrideWidth
	for batch := 0; batch < batches; batch++ {
		for outY := 0; outY < outputHeight; outY++ {
			for outX := 0; outX < outputWidth; outX++ {
				for channel := 0; channel < depth; channel++ {
					inXOrigin := (outX * strideWidth) - int(params.PaddingWidth)
					inYOrigin := (outY * strideHeight) - int(params.PaddingHeight)
					// The part of the filter's window that is inside the image.
					filterXStart := max(0, -inXOrigin)
					filterXEnd := min(params.FilterWidth, inputWidth-inXOrigin)
					filterYStart := max(0, -inYOrigin)
					filterYEnd := min(params.FilterHeight, inputHeight-inYOrigin)
					var acc int32 = 0
					var filterCount int32 = 0
					for filterY := filterYStart; filterY < filterYEnd; filterY++ {
						for filterX := filterXStart; filterX < filterXEnd; filterX++ {
							inX := inXOrigin + filterX
							inY := inYOrigin + filterY
							acc += int32(input[Offset(inputShape, batch, inY, inX, channel)])
							filterCount++
						}
					}
					if filterCount == 0 {
						return false
					}
					// Round to the closest integer value.
					if 0 < acc {
						acc = (acc + filterCount/2) / filterCount
					} else {
						acc = (acc - filterCount/2) / filterCount
					}
					acc = max(acc, params.ActivationMin)
					acc = min(acc, params.ActivationMax)
					output[Offset(outputShape, batch, outY, outX, channel)] = int8(acc)
				}
			}
		}
	}
	return true
}
