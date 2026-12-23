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
		kernels.FullyConnected(&params, 1, outputDepth, accumDepth, input, filter, bias, output)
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
