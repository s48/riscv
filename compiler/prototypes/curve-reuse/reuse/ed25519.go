// Ed25519 (RFC 8032) with the space-reusing arithmetic: the same affine
// formulas as tls/crypto/ed25519, with points in Montgomery form
// throughout and the working values in a static struct.
package reuse

import "example.com/sha512"

// L, the order of the base point.
var scalarL = IntT{v: [MaxLimbs]uint32{0x5CF5D3ED, 0x5812631A, 0xA2F79CD6,
	0x14DEF9DE,
	0x00000000, 0x00000000, 0x00000000, 0x10000000}, n: 8}

// The base point, in ordinary form.
var baseX = IntT{v: [MaxLimbs]uint32{0x8F25D51A, 0xC9562D60, 0x9525A7B2, 0x692CC760,
	0xFDD6DC5C, 0xC0A4E231, 0xCD6E53FE, 0x216936D3}, n: 8}
var baseY = IntT{v: [MaxLimbs]uint32{0x66666658, 0x66666666, 0x66666666, 0x66666666,
	0x66666666, 0x66666666, 0x66666666, 0x66666666}, n: 8}

// (p+3)/8 = 2^252-2, for square roots, and (p-1)/4 = 2^253-5, for the
// square root of -1.
var sqrtExp = IntT{v: [MaxLimbs]uint32{0xFFFFFFFE, 0xFFFFFFFF, 0xFFFFFFFF,
	0xFFFFFFFF,
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0x0FFFFFFF}, n: 8}
var sqrtMinus1Exp = IntT{v: [MaxLimbs]uint32{0xFFFFFFFB, 0xFFFFFFFF, 0xFFFFFFFF,
	0xFFFFFFFF,
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0x1FFFFFFF}, n: 8}

type edPointT struct{ x, y IntT }

// Constants, in Montgomery form, made by init.
type edConstantsT struct {
	zero, one, d, sqrtMinus1 IntT
	base                     edPointT
}

var edC edConstantsT
var lCtx MontCtx

// The working values.  Static, as nothing here is reentrant.
type edScratchT struct {
	// pointAdd
	x1y2, y1x2, y1y2, x1x2, dxxyy, xNum, xDen, yNum, yDen, prod, inv IntT
	// scalarMult
	acc edPointT
	// decodePoint
	y2, num, den, cand, check IntT
	// Sign and Verify
	h                   [64]byte
	hInt                IntT
	a, r, k, s, ka      IntT
	aBytes, rBytes, tmp [32]byte
	p1, p2, decA, decR  edPointT
	digest              sha512.DigestT
}

var ed edScratchT

// Needs p25519Ctx.
func setupEd25519() {
	ctx := &p25519Ctx
	edC.zero.SetUint64(0)
	edC.one.SetUint64(1)
	ctx.ToMont(&edC.one, &edC.one)
	// d = -121665/121666
	s := &ed
	s.num.SetUint64(121665)
	ctx.ToMont(&s.num, &s.num)
	ctx.Sub(&s.num, &edC.zero, &s.num)
	s.den.SetUint64(121666)
	ctx.ToMont(&s.den, &s.den)
	ctx.Inverse(&s.den, &s.den)
	ctx.Mul(&edC.d, &s.num, &s.den)
	// sqrt(-1) = 2^((p-1)/4)
	edC.sqrtMinus1.SetUint64(2)
	ctx.ToMont(&edC.sqrtMinus1, &edC.sqrtMinus1)
	ctx.Exp(&edC.sqrtMinus1, &edC.sqrtMinus1, &sqrtMinus1Exp)
	ctx.ToMont(&edC.base.x, &baseX)
	ctx.ToMont(&edC.base.y, &baseY)
	lCtx.Setup(&scalarL)
}

// dst = p1 + p2, with the complete twisted-Edwards addition law, so it
// also doubles.  dst may be p1 or p2: they are only read before dst is
// written.
func edPointAdd(dst, p1, p2 *edPointT) {
	ctx := &p25519Ctx
	s := &ed
	ctx.Mul(&s.x1y2, &p1.x, &p2.y)
	ctx.Mul(&s.y1x2, &p1.y, &p2.x)
	ctx.Mul(&s.y1y2, &p1.y, &p2.y)
	ctx.Mul(&s.x1x2, &p1.x, &p2.x)
	ctx.Mul(&s.dxxyy, &s.x1x2, &s.y1y2)
	ctx.Mul(&s.dxxyy, &edC.d, &s.dxxyy)
	ctx.Add(&s.xNum, &s.x1y2, &s.y1x2)
	ctx.Add(&s.xDen, &edC.one, &s.dxxyy)
	ctx.Add(&s.yNum, &s.y1y2, &s.x1x2) // a == -1
	ctx.Sub(&s.yDen, &edC.one, &s.dxxyy)
	// One inverse, of the product of the denominators, gives both.
	ctx.Mul(&s.prod, &s.xDen, &s.yDen)
	ctx.Inverse(&s.inv, &s.prod)
	ctx.Mul(&dst.x, &s.xNum, &s.yDen)
	ctx.Mul(&dst.x, &dst.x, &s.inv)
	ctx.Mul(&dst.y, &s.yNum, &s.xDen)
	ctx.Mul(&dst.y, &dst.y, &s.inv)
}

// dst = k*p, by double-and-add.  dst may be p.
func edScalarMult(dst *edPointT, k *IntT, p *edPointT) {
	acc := &ed.acc
	acc.x.Set(&edC.zero)
	acc.y.Set(&edC.one)
	for i := k.Bits() - 1; 0 <= i; i-- {
		edPointAdd(acc, acc, acc)
		if k.Bit(i) == 1 {
			edPointAdd(acc, acc, p)
		}
	}
	*dst = *acc
}

// Decodes a compressed point (RFC 8032 section 5.1.3) into dst.
func edDecodePoint(dst *edPointT, b []byte) bool {
	if len(b) != 32 {
		return false
	}
	ctx := &p25519Ctx
	s := &ed
	for i := range 32 {
		s.tmp[i] = b[i]
	}
	sign := uint32(s.tmp[31] >> 7)
	s.tmp[31] &= 0x7F
	dst.y.SetLE(s.tmp[:])
	if 0 <= dst.y.Cmp(&ctx.m) {
		return false
	}
	ctx.ToMont(&dst.y, &dst.y)
	// x^2 = (y^2 - 1) / (d y^2 + 1)
	ctx.Mul(&s.y2, &dst.y, &dst.y)
	ctx.Sub(&s.num, &s.y2, &edC.one)
	ctx.Mul(&s.den, &edC.d, &s.y2)
	ctx.Add(&s.den, &s.den, &edC.one)
	if s.den.IsZero() {
		return false
	}
	ctx.Inverse(&s.den, &s.den)
	ctx.Mul(&s.num, &s.num, &s.den) // x^2
	// x is x2^((p+3)/8), or that times sqrt(-1).
	ctx.Exp(&s.cand, &s.num, &sqrtExp)
	ctx.Mul(&s.check, &s.cand, &s.cand)
	if s.check.Cmp(&s.num) != 0 {
		ctx.Mul(&s.cand, &s.cand, &edC.sqrtMinus1)
		ctx.Mul(&s.check, &s.cand, &s.cand)
		if s.check.Cmp(&s.num) != 0 {
			return false
		}
	}
	// The sign bit is the parity of x in ordinary form.
	ctx.FromMont(&s.check, &s.cand)
	if s.check.IsZero() && sign == 1 {
		return false
	}
	if sign != s.check.Bit(0) {
		ctx.Sub(&s.cand, &edC.zero, &s.cand)
	}
	dst.x.Set(&s.cand)
	return true
}

func edEncodePoint(out *[32]byte, p *edPointT) {
	ctx := &p25519Ctx
	s := &ed
	ctx.FromMont(&s.check, &p.y)
	s.check.PutLE(out[:])
	ctx.FromMont(&s.check, &p.x)
	if s.check.Bit(0) == 1 {
		out[31] |= 0x80
	}
}

// dst = SHA-512(a || b || c) mod L.  dst must not be ed.hInt.
func edHashReduce(dst *IntT, a, b, c []byte) {
	s := &ed
	s.digest.Reset()
	s.digest.Write(a)
	s.digest.Write(b)
	s.digest.Write(c)
	s.digest.Sum(&s.h)
	s.hInt.SetLE(s.h[:])
	ModReduce(dst, &s.hInt, &scalarL)
}

// Sets ed.a to the clamped secret scalar and the rest of ed.h to the
// prefix.
func edExpandSeed(seed *[32]byte) {
	s := &ed
	s.digest.Reset()
	s.digest.Write(seed[:])
	s.digest.Sum(&s.h)
	s.h[0] &= 248
	s.h[31] &= 127
	s.h[31] |= 64
	s.a.SetLE(s.h[:32])
}

func EdPublicKey(out *[32]byte, seed *[32]byte) {
	s := &ed
	edExpandSeed(seed)
	edScalarMult(&s.p1, &s.a, &edC.base)
	edEncodePoint(out, &s.p1)
}

func EdSign(sig *[64]byte, seed *[32]byte, message []byte) {
	s := &ed
	edExpandSeed(seed)
	edScalarMult(&s.p1, &s.a, &edC.base)
	edEncodePoint(&s.aBytes, &s.p1)
	edHashReduce(&s.r, s.h[32:], message, nil)
	edScalarMult(&s.p1, &s.r, &edC.base)
	edEncodePoint(&s.rBytes, &s.p1)
	edHashReduce(&s.k, s.rBytes[:], s.aBytes[:], message)
	// s = k*a + r mod L
	lCtx.ToMont(&s.k, &s.k)
	lCtx.ToMont(&s.ka, &s.a)
	lCtx.Mul(&s.ka, &s.k, &s.ka)
	lCtx.FromMont(&s.ka, &s.ka)
	lCtx.Add(&s.s, &s.ka, &s.r)
	for i := range 32 {
		sig[i] = s.rBytes[i]
	}
	s.s.PutLE(sig[32:])
}

// Checks s*B == R + h*A.
func EdVerify(publicKey, message, sig []byte) bool {
	if len(publicKey) != 32 || len(sig) != 64 {
		return false
	}
	s := &ed
	if !edDecodePoint(&s.decA, publicKey) {
		return false
	}
	if !edDecodePoint(&s.decR, sig[:32]) {
		return false
	}
	s.s.SetLE(sig[32:])
	if 0 <= s.s.Cmp(&scalarL) {
		return false
	}
	edHashReduce(&s.k, sig[:32], publicKey, message)
	edScalarMult(&s.p1, &s.s, &edC.base)
	edScalarMult(&s.p2, &s.k, &s.decA)
	edPointAdd(&s.p2, &s.decR, &s.p2)
	return s.p1.x.Cmp(&s.p2.x) == 0 && s.p1.y.Cmp(&s.p2.y) == 0
}
