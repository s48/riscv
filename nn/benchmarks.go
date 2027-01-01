// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Benchmarks of the kernels, run by the compiler's test driver
// (compiler/cmd).  Each one makes its data, runs its kernel 'reps'
// times and prints a checksum of the results, which is the same for
// any 'reps' of at least one.  The difference between the instruction
// counts of runs with different 'reps' is the cost of the kernel alone.
// The C versions are in c/.
package nn

import (
	"example.com/nn/kernels"
	"example.com/nn/models/ad01"
	"example.com/nn/models/kws01"
	"example.com/nn/random"
)

// One fully-connected layer with 256 inputs and 64 outputs.
func fullyConnected(reps int) int {
	const accumDepth = 256
	const outputDepth = 64
	data := random.RandomT{State: 1}
	input := make([]int8, accumDepth)
	for i := range input {
		input[i] = data.Int8()
	}
	filter := make([]int8, outputDepth*accumDepth)
	for i := range filter {
		filter[i] = data.Int8()
	}
	bias := make([]int32, outputDepth)
	for i := range bias {
		bias[i] = data.Bias()
	}
	output := make([]int8, outputDepth)
	params := kernels.FullyConnectedParamsT{
		InputOffset:      128,
		WeightsOffset:    0,
		OutputOffset:     -5,
		OutputMultiplier: 1518500250, // about 0.707 * 2^31
		OutputShift:      -11,
		ActivationMin:    -128,
		ActivationMax:    127,
	}
	for rep := 0; rep < reps; rep++ {
		kernels.FullyConnected(&params, 1, outputDepth, accumDepth, input, filter,
			bias, output)
	}
	checksum := 0
	for i, x := range output {
		checksum += (i + 1) * int(x)
	}
	print(checksum)
	print(int(output[0]))
	print(int(output[outputDepth-1]))
	return 0
}

// MLPerf Tiny's anomaly-detection autoencoder, ad01, on one pseudo-random
// input.
func anomalyDetection(reps int) int {
	data := random.RandomT{State: 1}
	input := make([]int8, ad01.InputSize)
	for i := range input {
		input[i] = data.Int8()
	}
	output := make([]int8, ad01.OutputSize)
	for rep := 0; rep < reps; rep++ {
		ad01.Invoke(input, output)
	}
	checksum := 0
	for i, x := range output {
		checksum += (i + 1) * int(x)
	}
	print(checksum)
	print(int(output[0]))
	print(int(output[ad01.OutputSize-1]))
	return 0
}

// MLPerf Tiny's keyword-spotting model, kws01, on one pseudo-random
// input.
func keywordSpotting(reps int) int {
	input := keywordInput()
	output := make([]int8, kws01.OutputSize)
	for rep := 0; rep < reps; rep++ {
		kws01.Invoke(input, output)
	}
	return printKeywordResult(output)
}

// The first 'layers' layers of kws01, from 1 to kws01.LayerCount of them,
// on the same input as keywordSpotting.  The difference between the costs
// of 'layers' and 'layers'-1 is the cost of one layer.  The result is the
// last layer's output, which is a better check than the whole model's, as
// softmax makes most of its outputs the same.
func keywordSpottingLayers(reps int, layers int) int {
	input := keywordInput()
	output := make([]int8, kws01.OutputSize)
	result := output
	for rep := 0; rep < reps; rep++ {
		result = kws01.InvokeLayers(input, output, layers)
	}
	return printKeywordResult(result)
}

func keywordInput() []int8 {
	data := random.RandomT{State: 1}
	input := make([]int8, kws01.InputSize)
	for i := range input {
		input[i] = data.Int8()
	}
	return input
}

func printKeywordResult(result []int8) int {
	checksum := 0
	for i, x := range result {
		checksum += (i + 1) * int(x)
	}
	print(checksum)
	print(int(result[0]))
	print(int(result[len(result)-1]))
	return 0
}

// A 3x3 convolution of a 10x10 image with 8 channels into 16 channels,
// with padding to keep the size.
func convolution(reps int) int {
	return runConvolution(reps, 10, 8, 16, 3, -9)
}

// A 1x1 (pointwise) convolution of an 8x8 image with 32 channels into 32
// channels.
func pointwiseConvolution(reps int) int {
	return runConvolution(reps, 8, 32, 32, 1, -8)
}

// Runs a convolution 'reps' times, of a 'size' x 'size' image with
// 'inputDepth' channels into 'outputDepth' channels, with a 'filterSize'
// x 'filterSize' filter, stride 1 and padding to keep the size.  Each
// output channel is rescaled by a pseudo-random multiplier and by
// 2^'shift'.
func runConvolution(
	reps int,
	size int,
	inputDepth int,
	outputDepth int,
	filterSize int,
	shift int32,
) int {
	data := random.RandomT{State: 1}
	inputShape := kernels.ShapeT{1, size, size, inputDepth}
	filterShape := kernels.ShapeT{outputDepth, filterSize, filterSize, inputDepth}
	outputShape := kernels.ShapeT{1, size, size, outputDepth}
	input := randomInt8s(&data, size*size*inputDepth)
	filter := randomInt8s(&data, outputDepth*filterSize*filterSize*inputDepth)
	bias := randomBiases(&data, outputDepth)
	multipliers := randomMultipliers(&data, outputDepth)
	shifts := make([]int32, outputDepth)
	for i := range shifts {
		shifts[i] = shift
	}
	output := make([]int8, size*size*outputDepth)
	params := kernels.ConvParamsT{
		PaddingWidth:         int16(filterSize / 2),
		PaddingHeight:        int16(filterSize / 2),
		StrideWidth:          1,
		StrideHeight:         1,
		DilationWidthFactor:  1,
		DilationHeightFactor: 1,
		InputOffset:          128,
		OutputOffset:         -5,
		ActivationMin:        -128,
		ActivationMax:        127,
	}
	for rep := 0; rep < reps; rep++ {
		kernels.ConvPerChannel(&params, multipliers, shifts, &inputShape, input,
			&filterShape, filter, bias, &outputShape, output)
	}
	return printChecksum(output)
}

// A 3x3 depthwise convolution of a 16x16 image with 16 channels, with a
// depth multiplier of 1 and padding to keep the size.
func depthwiseConvolution(reps int) int {
	const size = 16
	const depth = 16
	const filterSize = 3
	data := random.RandomT{State: 1}
	inputShape := kernels.ShapeT{1, size, size, depth}
	filterShape := kernels.ShapeT{1, filterSize, filterSize, depth}
	outputShape := kernels.ShapeT{1, size, size, depth}
	input := randomInt8s(&data, size*size*depth)
	filter := randomInt8s(&data, filterSize*filterSize*depth)
	bias := randomBiases(&data, depth)
	multipliers := randomMultipliers(&data, depth)
	shifts := make([]int32, depth)
	for i := range shifts {
		shifts[i] = -6
	}
	output := make([]int8, size*size*depth)
	params := kernels.DepthwiseParamsT{
		PaddingWidth:         filterSize / 2,
		PaddingHeight:        filterSize / 2,
		StrideWidth:          1,
		StrideHeight:         1,
		DilationWidthFactor:  1,
		DilationHeightFactor: 1,
		DepthMultiplier:      1,
		InputOffset:          128,
		OutputOffset:         -5,
		ActivationMin:        -128,
		ActivationMax:        127,
	}
	for rep := 0; rep < reps; rep++ {
		kernels.DepthwiseConvPerChannel(&params, multipliers, shifts,
			&inputShape, input,
			&filterShape, filter, bias, &outputShape, output)
	}
	return printChecksum(output)
}

// The average of each of the 64 channels of a 25x5 image.
func averagePool(reps int) int {
	const height = 25
	const width = 5
	const depth = 64
	data := random.RandomT{State: 1}
	inputShape := kernels.ShapeT{1, height, width, depth}
	outputShape := kernels.ShapeT{1, 1, 1, depth}
	input := randomInt8s(&data, height*width*depth)
	output := make([]int8, depth)
	params := kernels.PoolParamsT{
		PaddingWidth:  0,
		PaddingHeight: 0,
		StrideHeight:  height,
		StrideWidth:   width,
		FilterHeight:  height,
		FilterWidth:   width,
		ActivationMin: -128,
		ActivationMax: 127,
	}
	for rep := 0; rep < reps; rep++ {
		kernels.AveragePool(&params, &inputShape, input, &outputShape, output)
	}
	return printChecksum(output)
}

// The softmax of 16 rows of 12 values.
func softmax(reps int) int {
	const rows = 16
	const depth = 12
	data := random.RandomT{State: 1}
	input := randomInt8s(&data, rows*depth)
	output := make([]int8, rows*depth)
	params := kernels.SoftmaxParamsT{
		InputMultiplier: 1518500250, // about 0.707 * 2^31
		InputLeftShift:  21,
		DiffMin:         -992,
	}
	for rep := 0; rep < reps; rep++ {
		kernels.Softmax(&params, rows, depth, input, output)
	}
	return printChecksum(output)
}

// Returns 'n' pseudo-random int8 values from 'data'.
func randomInt8s(data *random.RandomT, n int) []int8 {
	values := make([]int8, n)
	for i := range values {
		values[i] = data.Int8()
	}
	return values
}

// Returns 'n' pseudo-random biases from 'data'.
func randomBiases(data *random.RandomT, n int) []int32 {
	values := make([]int32, n)
	for i := range values {
		values[i] = data.Bias()
	}
	return values
}

// Returns 'n' pseudo-random fixed-point multipliers from 'data'.
func randomMultipliers(data *random.RandomT, n int) []int32 {
	values := make([]int32, n)
	for i := range values {
		values[i] = data.Multiplier()
	}
	return values
}

// Prints a checksum of 'output', then its first and last values.
func printChecksum(output []int8) int {
	checksum := 0
	for i, x := range output {
		checksum += (i + 1) * int(x)
	}
	print(checksum)
	print(int(output[0]))
	print(int(output[len(output)-1]))
	return 0
}
