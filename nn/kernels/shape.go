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
// tensorflow/lite/micro/kernels/internal/runtime_shape.h (Offset, for
// four dimensions).

package kernels

// The shape of a four-dimensional tensor: its sizes in each dimension,
// outermost first.  For images these are the batch, the height, the
// width and the depth (the channels).
type ShapeT [4]int

// Returns the index of the element at i0, i1, i2, i3 in a tensor whose
// shape is 'shape', with its elements stored in row-major order.
func Offset(shape *ShapeT, i0 int, i1 int, i2 int, i3 int) int {
	return ((i0*shape[1]+i1)*shape[2]+i2)*shape[3] + i3
}
