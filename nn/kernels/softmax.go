/* Copyright 2017 The TensorFlow Authors. All Rights Reserved.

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
// tensorflow/lite/micro/kernels/internal/reference/softmax.h (the
// quantized Softmax, for int8 inputs and outputs) and the parts of
// SoftmaxParams in kernels/internal/types.h that it uses.  The shapes
// are passed as the number of rows and their length instead of as
// RuntimeShapes.

package kernels

// The parameters of a softmax.  Multiplying the difference of two inputs
// by InputMultiplier*2^InputLeftShift (see MultiplyByQuantizedMultiplier)
// gives the difference of the numbers that they stand for, times the
// softmax's beta, with 26 fraction bits.
type SoftmaxParamsT struct {
	InputMultiplier int32
	InputLeftShift  int32
	DiffMin         int // differences less than this are too big to rescale
}

// Sets each of the 'outerSize' rows of 'output', which are 'depth' long,
// to the softmax of that row of 'input': e^x for each input x, divided by
// the sum of these for the row.  The output's scale is 1/256 and its zero
// point is -128.
func Softmax(
	params *SoftmaxParamsT,
	outerSize int,
	depth int,
	input []int8,
	output []int8,
) {
	inputBetaMultiplier := params.InputMultiplier
	inputBetaLeftShift := int(params.InputLeftShift)
	diffMin := params.DiffMin
	// The exponents are Q5.26.  Differences that are not skipped may be as
	// low as -32, for which e^x is insignificant.
	const accumulationIntegerBits = 12
	for i := 0; i < outerSize; i++ {
		var maxInRow int8 = -128
		for c := 0; c < depth; c++ {
			maxInRow = max(maxInRow, input[i*depth+c])
		}

		// The exponentials are of each input less the largest one, so they
		// are at most 1.
		var sumOfExps int32 = 0 // Q12.19
		for c := 0; c < depth; c++ {
			inputDiff := int32(input[i*depth+c]) - int32(maxInRow)
			if diffMin <= int(inputDiff) {
				scaledDiff := MultiplyByQuantizedMultiplier(inputDiff,
					inputBetaMultiplier, inputBetaLeftShift)
				sumOfExps += roundingDivideByPOT(expOnNegativeValues(scaledDiff),
					accumulationIntegerBits)
			}
		}

		shiftedScale, numBitsOverUnit := getReciprocal(sumOfExps,
			accumulationIntegerBits)
		exponent := numBitsOverUnit + 31 - 8
		if exponent < 0 || 31 < exponent {
			panic("softmax exponent out of range")
		}

		for c := 0; c < depth; c++ {
			inputDiff := int32(input[i*depth+c]) - int32(maxInRow)
			if diffMin <= int(inputDiff) {
				scaledDiff := MultiplyByQuantizedMultiplier(inputDiff,
					inputBetaMultiplier, inputBetaLeftShift)
				expIn0 := expOnNegativeValues(scaledDiff)
				unsatOutput := roundingDivideByPOT(saturatingRoundingDoublingHighMul(
					shiftedScale, expIn0), exponent)
				shiftedOutput := unsatOutput - 128
				output[i*depth+c] = int8(max(min(shiftedOutput, 127), -128))
			} else {
				output[i*depth+c] = -128
			}
		}
	}
}
