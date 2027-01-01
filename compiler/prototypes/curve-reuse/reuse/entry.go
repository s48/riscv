package reuse

func initOnly(n int) int { print(n); return 0 }

func x25519Vector(n int) int {
	scalar := [32]byte{0xa5, 0x46, 0xe3, 0x6b, 0xf0, 0x52, 0x7c, 0x9d, 0x3b, 0x16,
		0x15, 0x4b, 0x82, 0x46, 0x5e, 0xdd,
		0x62, 0x14, 0x4c, 0x0a, 0xc1, 0xfc, 0x5a, 0x18, 0x50, 0x6a, 0x22, 0x44, 0xba,
		0x44, 0x9a, 0xc4}
	u := [32]byte{0xe6, 0xdb, 0x68, 0x67, 0x58, 0x30, 0x30, 0xdb, 0x35, 0x94, 0xc1,
		0xa4, 0x24, 0xb1, 0x5f, 0x7c,
		0x72, 0x66, 0x24, 0xec, 0x26, 0xb3, 0x35, 0x3b, 0x10, 0xa9, 0x03, 0xa6, 0xd0,
		0xab, 0x1c, 0x4c}
	var out [32]byte
	X25519(&out, &scalar, &u)
	for i := range 32 {
		print(int(out[i]))
	}
	return 0
}

// Two in a row, to see that the second allocates the same.
func x25519Twice(n int) int {
	scalar := [32]byte{0xa5, 0x46, 0xe3, 0x6b, 0xf0, 0x52, 0x7c, 0x9d, 0x3b, 0x16,
		0x15, 0x4b, 0x82, 0x46, 0x5e, 0xdd,
		0x62, 0x14, 0x4c, 0x0a, 0xc1, 0xfc, 0x5a, 0x18, 0x50, 0x6a, 0x22, 0x44, 0xba,
		0x44, 0x9a, 0xc4}
	u := [32]byte{0xe6, 0xdb, 0x68, 0x67, 0x58, 0x30, 0x30, 0xdb, 0x35, 0x94, 0xc1,
		0xa4, 0x24, 0xb1, 0x5f, 0x7c,
		0x72, 0x66, 0x24, 0xec, 0x26, 0xb3, 0x35, 0x3b, 0x10, 0xa9, 0x03, 0xa6, 0xd0,
		0xab, 0x1c, 0x4c}
	var out [32]byte
	X25519(&out, &scalar, &u)
	X25519(&out, &scalar, &u)
	print(int(out[0]))
	return 0
}

func bytesEqual(a []byte, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func seed32() [32]byte {
	var seed [32]byte
	for i := range 32 {
		seed[i] = edSeed[i]
	}
	return seed
}

// Each of these prints 1 if the result matches Go's crypto packages.
func edPublicKey(n int) int {
	seed := seed32()
	var pub [32]byte
	EdPublicKey(&pub, &seed)
	print(b2i(bytesEqual(pub[:], edPublic)))
	return 0
}

func edSign(n int) int {
	seed := seed32()
	var sig [64]byte
	EdSign(&sig, &seed, edMessage)
	print(b2i(bytesEqual(sig[:], edSignature)))
	return 0
}

func edVerify(n int) int {
	print(b2i(EdVerify(edPublic, edMessage, edSignature)))
	return 0
}

// A changed message must not verify: prints 0.
func edVerifyBad(n int) int {
	edMessage[0] ^= 1
	print(b2i(EdVerify(edPublic, edMessage, edSignature)))
	return 0
}

func p256Verify(n int) int {
	print(b2i(EcdsaVerify(256, p256Point, p256R, p256S, p256Hash)))
	return 0
}

func p256VerifyBad(n int) int {
	p256Hash[0] ^= 1
	print(b2i(EcdsaVerify(256, p256Point, p256R, p256S, p256Hash)))
	return 0
}

func p384Verify(n int) int {
	print(b2i(EcdsaVerify(384, p384Point, p384R, p384S, p384Hash)))
	return 0
}

func p384VerifyBad(n int) int {
	p384Hash[0] ^= 1
	print(b2i(EcdsaVerify(384, p384Point, p384R, p384S, p384Hash)))
	return 0
}
