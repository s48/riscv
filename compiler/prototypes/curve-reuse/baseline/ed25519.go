// tls/crypto/ed25519 ported to the subset with its structure unchanged.
// copy and the slice-to-array conversions are loops, FromBytes returns
// a bool, and the hash is the shared subset SHA-512.  Names that would
// clash with x25519.go and ecdsa.go have an 'ed' prefix, and p25519 and
// p25519Ctx are x25519.go's.
package baseline

import "example.com/sha512"

func fieldAdd(a, b IntT) IntT { return ModAdd(a, b, p25519) }
func fieldSub(a, b IntT) IntT { return ModSub(a, b, p25519) }
func fieldMul(a, b IntT) IntT { return p25519Ctx.MulMod(a, b) }

var oneMont = p25519Ctx.ToMont(FromUint64(1))

var scalarL = FromLimbs([]uint32{
	0x5CF5D3ED, 0x5812631A, 0xA2F79CD6, 0x14DEF9DE,
	0x00000000, 0x00000000, 0x00000000, 0x10000000,
})

var lCtx = MustMontCtx(scalarL)

var baseX = FromLimbs([]uint32{
	0x8F25D51A, 0xC9562D60, 0x9525A7B2, 0x692CC760,
	0xFDD6DC5C, 0xC0A4E231, 0xCD6E53FE, 0x216936D3,
})
var baseY = FromLimbs([]uint32{
	0x66666658, 0x66666666, 0x66666666, 0x66666666,
	0x66666666, 0x66666666, 0x66666666, 0x66666666,
})

var curveD = func() IntT {
	num := Sub(p25519, FromUint64(121665))
	den, _ := ModInverse(FromUint64(121666), p25519)
	return MulMod(num, den, p25519)
}()
var curveDMont = p25519Ctx.ToMont(curveD)

func twoTo(n int) IntT {
	v := FromUint64(1)
	for i := 0; i < n; i++ {
		v = Add(v, v)
	}
	return v
}

var sqrtCandidateExp = Sub(twoTo(252), FromUint64(2))

var sqrtMinus1 = func() IntT {
	exp := Sub(twoTo(253), FromUint64(5))
	v, _ := ModExp(FromUint64(2), exp, p25519)
	return v
}()
var sqrtMinus1Mont = p25519Ctx.ToMont(sqrtMinus1)

func sqrtMod5Mod8(a IntT) (IntT, bool) {
	cand, _ := ModExp(a, sqrtCandidateExp, p25519)
	aMont := p25519Ctx.ToMont(a)
	candMont := p25519Ctx.ToMont(cand)
	if fieldMul(candMont, candMont).Cmp(aMont) == 0 {
		return cand, true
	}
	cand2Mont := fieldMul(candMont, sqrtMinus1Mont)
	if fieldMul(cand2Mont, cand2Mont).Cmp(aMont) == 0 {
		return p25519Ctx.FromMont(cand2Mont), true
	}
	return IntT{}, false
}

type edPointT struct{ x, y IntT }

func edPointAdd(p1, p2 edPointT) edPointT {
	x1y2 := fieldMul(p1.x, p2.y)
	y1x2 := fieldMul(p1.y, p2.x)
	y1y2 := fieldMul(p1.y, p2.y)
	x1x2 := fieldMul(p1.x, p2.x)
	dxxyy := fieldMul(curveDMont, fieldMul(x1x2, y1y2))

	xNum := fieldAdd(x1y2, y1x2)
	xDen := fieldAdd(oneMont, dxxyy)
	yNum := fieldAdd(y1y2, x1x2)
	yDen := fieldSub(oneMont, dxxyy)

	prod := fieldMul(xDen, yDen)
	prodInv, _ := ModInverse(p25519Ctx.FromMont(prod), p25519)
	prodInvMont := p25519Ctx.ToMont(prodInv)
	xDenInv := fieldMul(prodInvMont, yDen)
	yDenInv := fieldMul(prodInvMont, xDen)

	x3 := fieldMul(xNum, xDenInv)
	y3 := fieldMul(yNum, yDenInv)

	return edPointT{x3, y3}
}

func edScalarMult(k IntT, p edPointT) edPointT {
	pMont := edPointT{p25519Ctx.ToMont(p.x), p25519Ctx.ToMont(p.y)}
	result := edPointT{FromUint64(0), oneMont}
	for i := k.Bits() - 1; 0 <= i; i-- {
		result = edPointAdd(result, result)
		if k.Bit(i) == 1 {
			result = edPointAdd(result, pMont)
		}
	}
	return edPointT{p25519Ctx.FromMont(result.x), p25519Ctx.FromMont(result.y)}
}

func leBytesToInt(b []byte) IntT {
	be := make([]byte, len(b))
	for i, c := range b {
		be[len(b)-1-i] = c
	}
	v, _ := FromBytes(be)
	return v
}

func intToLE32(v IntT) [32]byte {
	be, _ := v.Bytes(32)
	var out [32]byte
	for i, c := range be {
		out[len(be)-1-i] = c
	}
	return out
}

func edDecodePoint(b []byte) (edPointT, bool) {
	if len(b) != 32 {
		return edPointT{}, false
	}
	var tmp [32]byte
	for i := range 32 {
		tmp[i] = b[i]
	}
	signBit := tmp[31] >> 7
	tmp[31] &= 0x7F

	y := leBytesToInt(tmp[:])
	if 0 <= y.Cmp(p25519) {
		return edPointT{}, false
	}

	yMont := p25519Ctx.ToMont(y)
	y2Mont := fieldMul(yMont, yMont)
	numMont := fieldSub(y2Mont, oneMont)
	denMont := fieldAdd(fieldMul(curveDMont, y2Mont), oneMont)
	if denMont.IsZero() {
		return edPointT{}, false
	}
	denInv, _ := ModInverse(p25519Ctx.FromMont(denMont), p25519)
	x2 := p25519Ctx.FromMont(fieldMul(numMont, p25519Ctx.ToMont(denInv)))

	x, ok := sqrtMod5Mod8(x2)
	if !ok {
		return edPointT{}, false
	}
	if x.IsZero() && signBit == 1 {
		return edPointT{}, false
	}
	if uint32(signBit) != x.Bit(0) {
		x = Sub(p25519, x)
	}

	return edPointT{x, y}, true
}

func edEncodePoint(p edPointT) [32]byte {
	out := intToLE32(p.y)
	if p.x.Bit(0) == 1 {
		out[31] |= 0x80
	}
	return out
}

func sum512(data []byte) [64]byte {
	var d sha512.DigestT
	d.Reset()
	d.Write(data)
	var out [64]byte
	d.Sum(&out)
	return out
}

func hashReduce(a, b, c []byte) [32]byte {
	var d sha512.DigestT
	d.Reset()
	d.Write(a)
	d.Write(b)
	d.Write(c)
	var sum [64]byte
	d.Sum(&sum)

	n := leBytesToInt(sum[:])
	n = Mod(n, scalarL)
	return intToLE32(n)
}

func clampScalar(in [32]byte) [32]byte {
	out := in
	out[0] &= 248
	out[31] &= 127
	out[31] |= 64
	return out
}

func first32(h [64]byte) [32]byte {
	var out [32]byte
	for i := range 32 {
		out[i] = h[i]
	}
	return out
}

func EdPublicKey(seed [32]byte) [32]byte {
	h := sum512(seed[:])
	a := clampScalar(first32(h))
	A := edScalarMult(leBytesToInt(a[:]), edPointT{baseX, baseY})
	return edEncodePoint(A)
}

func EdSign(seed [32]byte, message []byte) [64]byte {
	h := sum512(seed[:])
	a := clampScalar(first32(h))
	prefix := h[32:64]
	aInt := leBytesToInt(a[:])

	A := edScalarMult(aInt, edPointT{baseX, baseY})
	ABytes := edEncodePoint(A)

	rBytes := hashReduce(prefix, message, nil)
	rInt := leBytesToInt(rBytes[:])
	R := edScalarMult(rInt, edPointT{baseX, baseY})
	RBytes := edEncodePoint(R)

	kBytes := hashReduce(RBytes[:], ABytes[:], message)
	kInt := leBytesToInt(kBytes[:])

	kaMont := lCtx.MulMod(lCtx.ToMont(kInt), lCtx.ToMont(aInt))
	s := ModAdd(lCtx.FromMont(kaMont), rInt, scalarL)
	SBytes := intToLE32(s)

	var sig [64]byte
	for i := range 32 {
		sig[i] = RBytes[i]
		sig[32+i] = SBytes[i]
	}
	return sig
}

func EdVerify(publicKey, message, sig []byte) bool {
	if len(publicKey) != 32 || len(sig) != 64 {
		return false
	}

	A, ok := edDecodePoint(publicKey)
	if !ok {
		return false
	}
	R, ok := edDecodePoint(sig[:32])
	if !ok {
		return false
	}

	s := leBytesToInt(sig[32:64])
	if 0 <= s.Cmp(scalarL) {
		return false
	}

	h := hashReduce(sig[:32], publicKey, message)
	hInt := leBytesToInt(h[:])

	b := edPointT{baseX, baseY}
	sB := edScalarMult(s, b)
	hA := edScalarMult(hInt, A)

	rhsMont := edPointAdd(
		edPointT{p25519Ctx.ToMont(R.x), p25519Ctx.ToMont(R.y)},
		edPointT{p25519Ctx.ToMont(hA.x), p25519Ctx.ToMont(hA.y)},
	)
	rhs := edPointT{p25519Ctx.FromMont(rhsMont.x), p25519Ctx.FromMont(rhsMont.y)}

	return sB.x.Cmp(rhs.x) == 0 && sB.y.Cmp(rhs.y) == 0
}
