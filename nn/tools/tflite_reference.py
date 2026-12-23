# Copyright 2026 Richard Kelsey. All rights reserved.
# See file LICENSE for notices and license.

"""Runs a TensorFlow Lite model on the benchmarks' pseudo-random input.

    python3 tflite_reference.py model.tflite [outputs]

prints what the benchmark prints (the checksum and the first and last
outputs) as TensorFlow Lite computes them, with its reference kernels.
With a file of outputs, one per line, such as c/bin/ad-native 1 all
prints, it also says where they differ from TensorFlow Lite's.
"""

import sys

import numpy as np
import tensorflow as tf


def random_int8s(count, state=1):
    """The benchmarks' xorshift generator (random/random.go)."""
    values = []
    for _ in range(count):
        state ^= (state << 13) & 0xFFFFFFFF
        state ^= state >> 17
        state ^= (state << 5) & 0xFFFFFFFF
        values.append(np.int8(np.uint8(state >> 24)))
    return np.array(values, dtype=np.int8)


def main():
    if len(sys.argv) not in (2, 3):
        sys.exit(__doc__)
    interpreter = tf.lite.Interpreter(
        model_path=sys.argv[1],
        experimental_op_resolver_type=tf.lite.experimental.OpResolverType.BUILTIN_REF)
    interpreter.allocate_tensors()
    input_details = interpreter.get_input_details()[0]
    output_details = interpreter.get_output_details()[0]
    input = random_int8s(int(np.prod(input_details["shape"])))
    interpreter.set_tensor(input_details["index"], input.reshape(input_details["shape"]))
    interpreter.invoke()
    output = interpreter.get_tensor(output_details["index"]).flatten().astype(np.int64)
    checksum = int(sum((i + 1) * int(x) for i, x in enumerate(output)))
    print("print(%d)\nprint(%d)\nprint(%d)" % (checksum, output[0], output[-1]))
    if len(sys.argv) == 3:
        theirs = np.array([int(line) for line in open(sys.argv[2])], dtype=np.int64)
        differences = np.nonzero(theirs != output)[0]
        print("%d of %d outputs differ" % (len(differences), len(output)))
        for i in differences[:20]:
            print("  output %d: %d instead of %d" % (i, theirs[i], output[i]))


if __name__ == "__main__":
    main()
