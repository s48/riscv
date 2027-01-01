// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package tests

// Tests of vectorizing loops (see transform's loop/vectorize.go).  The
// expected outputs are from running these natively.  Each result is mixed
// into the ones before it, so that any element that is wrong changes the
// final one.

func vectorizeMix(sum int, values []int32) int {
	for _, value := range values {
		sum = sum*31 + int(value)
	}
	return sum
}

// Sets 'values' to numbers whose sums include negative ones and ones that
// wrap around.
func vectorizeFill(values []int32, seed int) {
	for i := range values {
		seed = seed*1103515245 + 12345
		values[i] = int32(seed >> 8)
	}
}

func plainAdd(z []int32, x []int32, y []int32) {
	for i := range z {
		z[i] = x[i] + y[i]
	}
}

// Every length up to 'n', with room after the end to see if it is changed.
func vectorizeAdd(n int) int {
	x := make([]int32, n)
	y := make([]int32, n)
	z := make([]int32, n+8)
	vectorizeFill(x, 1)
	vectorizeFill(y, 2)
	sum := 0
	for count := range n + 1 {
		vectorizeFill(z, 3)
		plainAdd(z[:count], x, y)
		sum = vectorizeMix(sum, z)
	}
	print(sum)
	return 0
}

// The store is every distance from each of the loads, from 'n' elements
// behind to 'n' ahead.  The new loop can't be used if it is from one to
// seven ahead of either.
func vectorizeOverlap(n int) int {
	values := make([]int32, 5*n)
	sum := 0
	for count := 1; count <= 2*n; count += 5 {
		for x := range 2*n + 1 {
			for y := range 2*n + 1 {
				vectorizeFill(values, 4)
				plainAdd(values[n:n+count], values[x:], values[y:])
				sum = vectorizeMix(sum, values)
			}
		}
	}
	print(sum)
	return 0
}

// The distances are known when these are compiled.  The first two can be
// vectorized without comparing any addresses, and the last can't be.
func addInPlace(z []int32, n int) {
	for i := 0; i < n; i++ {
		z[i] = z[i] + z[i+3]
	}
}

func addFarBehind(z []int32, n int) {
	for i := 0; i < n; i++ {
		z[i+8] = z[i] + z[i+8]
	}
}

func addBehind(z []int32, n int) {
	for i := 0; i < n; i++ {
		z[i+7] = z[i] + z[i+7]
	}
}

// The number of elements is known too, so nothing has to be tested before the
// loop and there is no need for the original one.
func addToArray(z *[20]int32, y int32) {
	for i := range z {
		z[i] = z[i] + y
	}
}

func vectorizeKnown(n int) int {
	z := make([]int32, n+8)
	vectorizeFill(z, 5)
	for count := range n + 1 {
		addInPlace(z, count)
		addFarBehind(z, count)
		addBehind(z, count)
	}
	print(vectorizeMix(0, z))
	var a [20]int32
	vectorizeFill(a[:], 21)
	addToArray(&a, int32(n))
	print(vectorizeMix(0, a[:]))
	return 0
}

// Different ways of counting.

func addCountDown(z []int32, x []int32, y []int32, n int) {
	i := 0
	for left := n; 0 < left; left-- {
		z[i] = x[i] + y[i]
		i++
	}
}

// This is always done at least once, however small 'n' is.
func addAtLeastOnce(z []int32, x []int32, y []int32, n int) int {
	i := 0
	for {
		z[i] = x[i] + y[i]
		i++
		if n <= i {
			break
		}
	}
	return i
}

func addFrom(z []int32, x []int32, y []int32, start int, end int) int {
	i := start
	for ; i < end; i++ {
		z[i] = x[i-start] + y[i]
	}
	return i
}

func addArrays(z *[20]int32, x *[20]int32) {
	for i := range z {
		z[i] += x[i]
	}
}

func addRows(z []int32, x []int32, rows int, columns int) {
	for i := range rows {
		for j := range columns {
			z[i*columns+j] = z[i*columns+j] + x[j]
		}
	}
}

func vectorizeCounts(n int) int {
	x := make([]int32, 100)
	y := make([]int32, 100)
	z := make([]int32, 100)
	vectorizeFill(x, 6)
	vectorizeFill(y, 7)
	sum := 0
	for count := range n {
		addCountDown(z, x, y, count)
		sum = vectorizeMix(sum, z)
		sum = sum*31 + addAtLeastOnce(z, y, z, count)
		sum = vectorizeMix(sum, z)
		sum = sum*31 + addFrom(z, x, y, count, n)
		sum = vectorizeMix(sum, z)
		addRows(z, x, 3, count)
		sum = vectorizeMix(sum, z)
	}
	// The distance from the start to the limit doesn't fit in an int.
	sum = sum*31 + addAtLeastOnce(z, x, y, -9223372036854775808)
	sum = vectorizeMix(sum, z)
	print(sum)

	var a [20]int32
	var b [20]int32
	vectorizeFill(a[:], 8)
	vectorizeFill(b[:], 9)
	addArrays(&a, &b)
	print(vectorizeMix(0, a[:]))
	return 0
}

// Values that are the same for every element.

func addValue(z []int32, x []int32, y int32) {
	for i := range z {
		z[i] = x[i] + y
	}
}

// Literals from -16 to 15 fit in the instruction.
func addLiterals(z []int32, x []int32) {
	for i := range z {
		z[i] = x[i] + 15
	}
	for i := range z {
		z[i] = -16 + z[i]
	}
	for i := range z {
		z[i] = z[i] + 16
	}
	for i := range z {
		z[i] = z[i] - 17
	}
	for i := range z {
		z[i] = z[i] + 0x7654321
	}
}

// The value that is the same is first, and changes from row to row.
func addToRows(z []int32, x []int32, columns int) {
	for i := range len(z) / columns {
		value := x[i]
		for j := range columns {
			z[i*columns+j] = value + z[i*columns+j]
		}
	}
}

// Two of these values are the same for every element.
func addThree(z []int32, x []int32, y int32, w int32) {
	for i := range z {
		z[i] = y + x[i] + w + z[i]
	}
}

func vectorizeUniform(n int) int {
	x := make([]int32, n)
	z := make([]int32, n+8)
	vectorizeFill(x, 13)
	vectorizeFill(z, 14)
	sum := 0
	for count := range n + 1 {
		addValue(z[:count], x, x[count/2])
		sum = vectorizeMix(sum, z)
		addLiterals(z[:count], z)
		sum = vectorizeMix(sum, z)
		addToRows(z[:n], x, count+1)
		sum = vectorizeMix(sum, z)
		addThree(z[:count], x, int32(count), -2147483648)
		sum = vectorizeMix(sum, z)
	}
	print(sum)
	return 0
}

// Running totals.

func sumElements(x []int32) int32 {
	sum := int32(0)
	for i := range x {
		sum = sum + x[i]
	}
	return sum
}

// The total is used twice after the loop.
func sumFrom(x []int32, start int32) int32 {
	sum := start
	for _, value := range x {
		sum = value + sum
	}
	return sum ^ (sum << 3)
}

func dotProduct(x []int32, y []int32, start int32) int32 {
	sum := start
	for i := range x {
		sum += x[i] * y[i]
	}
	return sum
}

func sumSquares(x []int32) int32 {
	sum := int32(5)
	for _, value := range x {
		sum += value * value
	}
	return sum
}

// There are three totals, one of which has two things added to it, and a store.
func sumAndStore(z []int32, x []int32, y []int32, w int32) int32 {
	xs := int32(0)
	ys := int32(1)
	both := int32(2)
	for i := range z {
		product := x[i] * w
		both += product
		ys += y[i]
		xs += x[i]
		both += y[i]
		z[i] = product + 3
	}
	return xs ^ (ys << 5) ^ (both << 10)
}

// The things added are the same for every element, or are products of those
// that are.
func sumUniform(x []int32, w int32) int32 {
	sum := int32(0)
	scaled := int32(0)
	for i := range x {
		sum = sum + w + x[i]
		scaled += x[i] * -7
	}
	return sum ^ (scaled << 7)
}

// A loop whose total is stored in another loop.
func multiplyRows(z []int32, x []int32, y []int32, columns int) {
	for i := range len(x) / columns {
		sum := z[i]
		for j := range columns {
			sum += x[i*columns+j] * y[j]
		}
		z[i] = sum
	}
}

// The loop that the total is in is itself in a loop that calls a procedure, which
// doesn't preserve the vector registers.
func sumRows(x []int32, columns int) int {
	result := 0
	for i := range len(x) / columns {
		sum := int32(0)
		for j := range columns {
			sum += x[i*columns+j]
		}
		result = result*31 + addDown(int(sum), i)
	}
	return result
}

// This is recursive so that it isn't inlined.
func addDown(sum int, n int) int {
	if n <= 0 {
		return sum
	}
	return addDown(sum+n, n-1)
}

func sumArray(x *[20]int32) int32 {
	sum := int32(0)
	for _, value := range x {
		sum += value
	}
	return sum
}

func vectorizeSums(n int) int {
	x := make([]int32, n)
	y := make([]int32, n)
	z := make([]int32, n+8)
	vectorizeFill(x, 15)
	vectorizeFill(y, 16)
	vectorizeFill(z, 17)
	sum := 0
	for count := range n + 1 {
		sum = sum*31 + int(sumElements(x[:count]))
		sum = sum*31 + int(sumFrom(x[:count], y[count/2]))
		sum = sum*31 + int(dotProduct(x[:count], y, int32(count)))
		sum = sum*31 + int(sumSquares(y[:count]))
		sum = sum*31 + int(sumAndStore(z[:count], x, y, y[count/2]))
		sum = vectorizeMix(sum, z)
		sum = sum*31 + int(sumUniform(x[:count], int32(count)))
		sum = sum*31 + sumRows(x, count+1)
		multiplyRows(z, x, y, count+1)
		sum = vectorizeMix(sum, z)
	}
	print(sum)
	var a [20]int32
	vectorizeFill(a[:], 18)
	print(int(sumArray(&a)))
	return 0
}

// Loops with int8s.

func sumInt8s(x []int8) int32 {
	sum := int32(0)
	for _, value := range x {
		sum += int32(value)
	}
	return sum
}

// The inner loop of the fully connected kernel.
func dotInt8sWithOffsets(x []int8, y []int8, xOffset int32, yOffset int32) int32 {
	sum := int32(0)
	for i := range x {
		xValue := int32(x[i])
		yValue := int32(y[i])
		sum += (yValue + yOffset) * (xValue + xOffset)
	}
	return sum
}

// Only one of these has an offset, which is a constant that is too big to be in
// an instruction, and the values of the other are used twice.
func dotInt8sTwice(x []int8, y []int8) int32 {
	sum := int32(3)
	squares := int32(0)
	for i := range x {
		value := int32(y[i])
		sum += (128 + int32(x[i])) * value
		squares += value * value
	}
	return sum ^ (squares << 8)
}

// The elements that are loaded have different sizes.
func dotMixed(x []int8, weights []int32) int32 {
	sum := int32(0)
	for i := range x {
		sum += weights[i] * int32(x[i])
	}
	return sum
}

// The inner loops of a convolution, whose total goes through all of them.
func convolveInt8s(x []int8, filter []int8, size int, depth int) int32 {
	sum := int32(0)
	for row := range size {
		for column := range size {
			if row == 1 && column == 0 {
				continue
			}
			for i := range depth {
				sum += int32(filter[(row*size+column)*depth+i]) *
					(int32(x[(row+column)*depth+i]) + 9)
			}
		}
	}
	return sum
}

func sumInt8Array(x *[21]int8) int32 {
	sum := int32(0)
	for _, value := range x {
		sum += int32(value)
	}
	return sum
}

func vectorizeFillInt8(values []int8, seed int) {
	for i := range values {
		seed = seed*1103515245 + 12345
		values[i] = int8(seed >> 16)
	}
}

func vectorizeInt8s(n int) int {
	x := make([]int8, 9*n+1)
	y := make([]int8, 9*n+1)
	weights := make([]int32, n)
	vectorizeFillInt8(x, 22)
	vectorizeFillInt8(y, 23)
	vectorizeFill(weights, 24)
	sum := 0
	for count := range n + 1 {
		sum = sum*31 + int(sumInt8s(x[1:1+count]))
		sum = sum*31 + int(dotInt8sWithOffsets(x[:count], y[1:], 128, int32(count)))
		sum = sum*31 + int(dotInt8sTwice(x[count:2*count], y))
		sum = sum*31 + int(dotMixed(x[:count], weights))
		sum = sum*31 + int(convolveInt8s(x, y, 3, count))
	}
	print(sum)
	var a [21]int8
	vectorizeFillInt8(a[:], 25)
	print(int(sumInt8Array(&a)))
	return 0
}

// Loops that can't be vectorized, at least not yet.

// The elements that are loaded and stored have different sizes.
func notExtend(z []int32, x []int8) {
	for i := range z {
		z[i] = int32(x[i])
	}
}

func notAddInt8s(z []int8, x []int8) {
	for i := range z {
		z[i] = z[i] + x[i]
	}
}

func notCopyInt8s(z []int8, x []int8) {
	for i := range z {
		z[i] = x[i]
	}
}

func notInt8Total(x []int8) int8 {
	sum := int8(0)
	for _, value := range x {
		sum += value
	}
	return sum
}

func notWideInt8s(x []int8) int {
	sum := 0
	for _, value := range x {
		sum += int(value)
	}
	return sum
}

func notUnsigned(x []uint8) int32 {
	sum := int32(0)
	for _, value := range x {
		sum += int32(value)
	}
	return sum
}

func notEveryInt8(x []int8, n int) int32 {
	sum := int32(0)
	for i := range n {
		sum += int32(x[4*i])
	}
	return sum
}

func vectorizeNotInt8s(n int) int {
	x := make([]int8, 4*n)
	y := make([]int8, n)
	bytes := make([]uint8, n)
	z := make([]int32, n)
	vectorizeFillInt8(x, 26)
	vectorizeFillInt8(y, 27)
	for i := range bytes {
		bytes[i] = uint8(x[i])
	}
	sum := 0
	for count := range n + 1 {
		notExtend(z[:count], x)
		sum = vectorizeMix(sum, z)
		notAddInt8s(y[:count], x)
		sum = sum*31 + int(notInt8Total(y[:count]))
		sum = sum*31 + notWideInt8s(y)
		sum = sum*31 + int(notUnsigned(bytes[:count]))
		sum = sum*31 + int(notEveryInt8(x, count))
		notCopyInt8s(y[:count], x[count:])
		sum = sum*31 + notWideInt8s(y)
	}
	print(sum)
	return 0
}

// The total is used in the loop.
func notPrefixSum(z []int32, x []int32) {
	sum := int32(0)
	for i := range z {
		sum += x[i]
		z[i] = sum
	}
}

func notHash(x []int32) int32 {
	sum := int32(0)
	for _, value := range x {
		sum = sum*31 + value
	}
	return sum
}

// What one total has added to it goes to the other on the next trip.
func notSwapped(x []int32, y []int32) int32 {
	a := int32(1)
	b := int32(2)
	for i := range x {
		a, b = b+x[i], a+y[i]
	}
	return a ^ (b << 7)
}

// One total is added to the other.
func notTotalOfTotals(x []int32) int32 {
	a := int32(0)
	b := int32(0)
	for _, value := range x {
		a += value
		b += a
	}
	return b
}

func notDoubled(x []int32) int32 {
	sum := int32(1)
	for _, value := range x {
		sum += sum
		sum += value
	}
	return sum
}

func notSubtracted(x []int32) int32 {
	sum := int32(1)
	for _, value := range x {
		sum = value - sum
	}
	return sum
}

// The total before the last addition is used after the loop.
func notPrevious(x []int32, y []int32) int32 {
	sum := int32(1)
	previous := int32(0)
	for i := range x {
		previous = sum + x[i]
		sum = previous + y[i]
	}
	return sum ^ (previous << 9)
}

// The last value added is used after the loop.
func notLast(x []int32) int32 {
	sum := int32(1)
	last := int32(0)
	for _, value := range x {
		last = value
		sum += value
	}
	return sum ^ (last << 9)
}

func notWideSum(x []int32) int {
	sum := 0
	for _, value := range x {
		sum += int(value)
	}
	return sum
}

func vectorizeNotSums(n int) int {
	x := make([]int32, n)
	y := make([]int32, n)
	z := make([]int32, n)
	vectorizeFill(x, 19)
	vectorizeFill(y, 20)
	sum := 0
	for count := range n + 1 {
		notPrefixSum(z[:count], x)
		sum = vectorizeMix(sum, z)
		sum = sum*31 + int(notHash(x[:count]))
		sum = sum*31 + int(notSwapped(x[:count], y))
		sum = sum*31 + int(notTotalOfTotals(x[:count]))
		sum = sum*31 + int(notDoubled(x[:count]))
		sum = sum*31 + int(notSubtracted(x[:count]))
		sum = sum*31 + int(notPrevious(x[:count], y))
		sum = sum*31 + int(notLast(x[:count]))
		sum = sum*31 + notWideSum(x[:count])
	}
	print(sum)
	return 0
}

// The store might change x[3].
func notSameElement(z []int32, x []int32) {
	for i := range z {
		z[i] = x[i] + x[3]
	}
}

func notIndex(z []int32, x []int32) {
	for i := range z {
		z[i] = x[i] + int32(i)
	}
}

func notStride(z []int32, x []int32, n int) {
	for i := range n {
		z[i] = x[2*i] + x[i]
	}
}

func notStoreStride(z []int32, x []int32, n int) {
	for i := range n {
		z[2*i] = x[i] + x[i]
	}
}

func notFill(z []int32, y int32) {
	for i := range z {
		z[i] = y
	}
}

func notBackwards(z []int32, x []int32, n int) {
	for i := n - 1; 0 <= i; i-- {
		z[i] = z[i] + x[i]
	}
}

func notWide(z []int, x []int) {
	for i := range z {
		z[i] = z[i] + x[i]
	}
}

// Each trip's first store is to where the one before it did its second.
func notTwoStores(z []int32, x []int32, n int) {
	for i := range n {
		z[i] = x[i] + x[i]
		z[i+1] = x[i] + x[i+2]
	}
}

func notConditional(z []int32, x []int32) {
	for i := range z {
		if x[i] < 0 {
			z[i] = z[i] + x[i]
		}
	}
}

func notEarlyExit(z []int32, x []int32) int {
	for i := range z {
		z[i] = z[i] + x[i]
		if z[i] < x[i] {
			return i
		}
	}
	return -1
}

func notUsedAfter(z []int32, x []int32, n int) int32 {
	i := 0
	last := int32(0)
	for {
		last = z[i] + x[i]
		z[i] = last
		i++
		if n <= i {
			break
		}
	}
	return last
}

// The index of the last trip, which isn't the one that the next would have.
func notLastIndex(z []int32, x []int32) int {
	last := -1
	for i := range z {
		z[i] = z[i] + x[i]
		last = i
	}
	return last
}

func notCalls(z []int32, x []int32) {
	for i := range z {
		z[i] = z[i] + x[i]
		print(int(z[i]))
	}
}

func vectorizeNot(n int) int {
	x := make([]int32, 2*n)
	y := make([]int32, 2*n)
	z := make([]int32, n)
	vectorizeFill(x, 10)
	vectorizeFill(z, 11)
	wide := make([]int, n)
	for i := range wide {
		wide[i] = i * 0x123456789
	}
	notSameElement(z, x)
	notSameElement(z, z)
	notIndex(y, x)
	sum := vectorizeMix(vectorizeMix(0, y), z)
	notStride(z, x, n)
	notBackwards(z, x, n)
	sum = vectorizeMix(sum, z)
	notWide(wide, wide)
	for _, value := range wide {
		sum = sum*31 + value
	}
	notTwoStores(y, x, n)
	sum = vectorizeMix(vectorizeMix(sum, y), z)
	notConditional(z, x)
	sum = vectorizeMix(sum, z)
	sum = sum*31 + notEarlyExit(z, x)
	sum = sum*31 + int(notUsedAfter(z, x, n))
	sum = sum*31 + notLastIndex(z, x)
	sum = vectorizeMix(sum, z)
	notStoreStride(y, z, n)
	sum = vectorizeMix(sum, y)
	notFill(y, x[0])
	sum = vectorizeMix(sum, y)
	print(sum)
	notCalls(z[:2], x)
	return 0
}

// The only thing that keeps this loop from being vectorized is the early exit.
// Nothing from the loop is used after it, and the two exits have no code in
// common, as that would be in a lambda that is bound in the loop.
func vectorizeNotStop(n int) int {
	x := make([]int32, n)
	z := make([]int32, n)
	vectorizeFill(x, 12)
	for i := range z {
		if x[i] < -2000000000 {
			print(vectorizeMix(1, z))
			return 1
		}
		z[i] = z[i] + x[i]
	}
	print(vectorizeMix(0, z))
	return 0
}
