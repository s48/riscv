// tls/crypto/ecdsa (curve.go and ecdsa.go) ported to the subset with
// its structure unchanged.  copy is a loop, FromBytes and ModInverse
// return bools, and names that would clash with ed25519.go have an 'ec'
// prefix.
package baseline

// Domain parameters, as little-endian 32-bit limbs.

var p256P = []uint32{
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0x00000000,
	0x00000000, 0x00000000, 0x00000001, 0xFFFFFFFF,
}
var p256N = []uint32{
	0xFC632551, 0xF3B9CAC2, 0xA7179E84, 0xBCE6FAAD,
	0xFFFFFFFF, 0xFFFFFFFF, 0x00000000, 0xFFFFFFFF,
}
var p256B = []uint32{
	0x27D2604B, 0x3BCE3C3E, 0xCC53B0F6, 0x651D06B0,
	0x769886BC, 0xB3EBBD55, 0xAA3A93E7, 0x5AC635D8,
}
var p256GX = []uint32{
	0xD898C296, 0xF4A13945, 0x2DEB33A0, 0x77037D81,
	0x63A440F2, 0xF8BCE6E5, 0xE12C4247, 0x6B17D1F2,
}
var p256GY = []uint32{
	0x37BF51F5, 0xCBB64068, 0x6B315ECE, 0x2BCE3357,
	0x7C0F9E16, 0x8EE7EB4A, 0xFE1A7F9B, 0x4FE342E2,
}

var p384P = []uint32{
	0xFFFFFFFF, 0x00000000, 0x00000000, 0xFFFFFFFF,
	0xFFFFFFFE, 0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF,
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF,
}
var p384N = []uint32{
	0xCCC52973, 0xECEC196A, 0x48B0A77A, 0x581A0DB2,
	0xF4372DDF, 0xC7634D81, 0xFFFFFFFF, 0xFFFFFFFF,
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF,
}
var p384B = []uint32{
	0xD3EC2AEF, 0x2A85C8ED, 0x8A2ED19D, 0xC656398D,
	0x5013875A, 0x0314088F, 0xFE814112, 0x181D9C6E,
	0xE3F82D19, 0x988E056B, 0xE23EE7E4, 0xB3312FA7,
}
var p384GX = []uint32{
	0x72760AB7, 0x3A545E38, 0xBF55296C, 0x5502F25D,
	0x82542A38, 0x59F741E0, 0x8BA79B98, 0x6E1D3B62,
	0xF320AD74, 0x8EB1C71E, 0xBE8B0537, 0xAA87CA22,
}
var p384GY = []uint32{
	0x90EA0E5F, 0x7A431D7C, 0x1D7E819D, 0x0A60B1CE,
	0xB5F0B8C0, 0xE9DA3113, 0x289A147C, 0xF8F41DBD,
	0x9292DC29, 0x5D9E98BF, 0x96262C6F, 0x3617DE4A,
}

// CurveT identifies a supported NIST curve.
type CurveT int

const (
	P256 CurveT = iota
	P384
)

// curveParamsT holds one curve's domain parameters. aMont and bMont,
// the curve coefficients, are in Montgomery form.
type curveParamsT struct {
	bytes           int
	p, n, b, gx, gy IntT
	pCtx, nCtx      MontCtx
	aMont, bMont    IntT
}

func buildCurve(bytes int, p, n, b, gx, gy []uint32) *curveParamsT {
	pInt := FromLimbs(p)
	pCtx := MustMontCtx(pInt)
	bInt := FromLimbs(b)
	a := Sub(pInt, FromUint64(3)) // every NIST curve here has a == -3 mod p

	return &curveParamsT{
		bytes: bytes,
		p:     pInt,
		n:     FromLimbs(n),
		b:     bInt,
		gx:    FromLimbs(gx),
		gy:    FromLimbs(gy),
		pCtx:  pCtx,
		nCtx:  MustMontCtx(FromLimbs(n)),
		aMont: pCtx.ToMont(a),
		bMont: pCtx.ToMont(bInt),
	}
}

var curveP256 = buildCurve(32, p256P, p256N, p256B, p256GX, p256GY)
var curveP384 = buildCurve(48, p384P, p384N, p384B, p384GX, p384GY)

func curveFor(id CurveT) *curveParamsT {
	switch id {
	case P256:
		return curveP256
	case P384:
		return curveP384
	default:
		return nil
	}
}

// PointLen returns the length of an uncompressed point, with its 0x04.
func PointLen(curve CurveT) int {
	if curve == P384 {
		return 97
	}
	return 65
}

type affinePointT struct {
	x, y IntT
	inf  bool
}

// pointDouble doubles p. Points and aMont, the curve coefficient, are
// in Montgomery form.
func ecPointDouble(p affinePointT, P, aMont IntT, pCtx *MontCtx) affinePointT {
	if p.inf || p.y.IsZero() {
		return affinePointT{inf: true}
	}

	xx := pCtx.MulMod(p.x, p.x)
	// Adding avoids putting 3 into Montgomery form.
	threeXX := ModAdd(ModAdd(xx, xx, P), xx, P)
	num := ModAdd(threeXX, aMont, P)
	den := ModAdd(p.y, p.y, P)
	// can't fail: p.y != 0, so den != 0 mod the prime P
	denInv, _ := ModInverse(pCtx.FromMont(den), P)
	lambda := pCtx.MulMod(num, pCtx.ToMont(denInv))

	x3 := ModSub(pCtx.MulMod(lambda, lambda), ModAdd(p.x, p.x, P), P)
	y3 := ModSub(pCtx.MulMod(ModSub(p.x, x3, P), lambda), p.y, P)

	return affinePointT{x: x3, y: y3}
}

// pointAdd adds two points in Montgomery form.
func ecPointAdd(p1, p2 affinePointT, P, aMont IntT, pCtx *MontCtx) affinePointT {
	if p1.inf {
		return p2
	}
	if p2.inf {
		return p1
	}
	if p1.x.Cmp(p2.x) == 0 {
		if ModAdd(p1.y, p2.y, P).IsZero() {
			return affinePointT{inf: true}
		}
		return ecPointDouble(p1, P, aMont, pCtx)
	}

	num := ModSub(p2.y, p1.y, P)
	den := ModSub(p2.x, p1.x, P)
	// can't fail: p1.x != p2.x, so den != 0 mod P
	denInv, _ := ModInverse(pCtx.FromMont(den), P)
	lambda := pCtx.MulMod(num, pCtx.ToMont(denInv))

	x3 := ModSub(ModSub(pCtx.MulMod(lambda, lambda), p1.x, P), p2.x, P)
	y3 := ModSub(pCtx.MulMod(ModSub(p1.x, x3, P), lambda), p1.y, P)

	return affinePointT{x: x3, y: y3}
}

// scalarMult is plain double-and-add. k, p and the result are in
// ordinary form.
func ecScalarMult(
	k IntT,
	p affinePointT,
	P, aMont IntT,
	pCtx *MontCtx,
) affinePointT {
	result := affinePointT{inf: true}
	addend := affinePointT{x: pCtx.ToMont(p.x), y: pCtx.ToMont(p.y)}
	for i := 0; i < k.Bits(); i++ {
		if k.Bit(i) == 1 {
			result = ecPointAdd(result, addend, P, aMont, pCtx)
		}
		addend = ecPointDouble(addend, P, aMont, pCtx)
	}
	return affinePointT{x: pCtx.FromMont(result.x), y: pCtx.FromMont(result.y),
		inf: result.inf}
}

func trimLeadingZeros(b []byte) []byte {
	for 0 < len(b) && b[0] == 0 {
		b = b[1:]
	}
	return b
}

// Verify checks an ECDSA signature. point is an uncompressed SEC1
// public key. r and s are as in a DER ECDSA-Sig-Value: big-endian,
// perhaps short or with a leading zero. hash may be any length; its
// leftmost bits are used, up to the size of the curve order.
//
// It returns false for anything malformed, as well as for a signature
// that does not verify.
func EcdsaVerify(curve CurveT, point_, r, s, hash []byte) bool {
	cv := curveFor(curve)
	if cv == nil {
		return false
	}
	nb := cv.bytes

	// Uncompressed points only.
	if len(point_) != nb*2+1 || point_[0] != 0x04 {
		return false
	}

	P, N := cv.p, cv.n
	pCtx, aMont := &cv.pCtx, cv.aMont

	// Can't fail: nb is well under MaxBits.
	qx, _ := FromBytes(point_[1 : 1+nb])
	qy, _ := FromBytes(point_[1+nb : 1+2*nb])
	if P.Cmp(qx) <= 0 || P.Cmp(qy) <= 0 {
		return false
	}

	// The point must be on the curve: y^2 == x^3 - 3x + b.
	qxMont := pCtx.ToMont(qx)
	qyMont := pCtx.ToMont(qy)
	lhs := pCtx.MulMod(qyMont, qyMont)
	qx2 := pCtx.MulMod(qxMont, qxMont)
	qx3 := pCtx.MulMod(qx2, qxMont)
	// 3*qx via addition, as in pointDouble
	threeX := ModAdd(ModAdd(qxMont, qxMont, P), qxMont, P)
	rhs := ModAdd(ModSub(qx3, threeX, P), cv.bMont, P)
	if lhs.Cmp(rhs) != 0 {
		return false
	}

	// Normalise the DER INTEGERs.
	r = trimLeadingZeros(r)
	s = trimLeadingZeros(s)
	if len(r) == 0 || nb < len(r) || len(s) == 0 || nb < len(s) {
		return false
	}
	R, ok := FromBytes(r)
	if !ok {
		return false
	}
	S, ok := FromBytes(s)
	if !ok {
		return false
	}

	// A zero or out-of-range component is a classic forgery.
	if R.IsZero() || 0 <= R.Cmp(N) {
		return false
	}
	if S.IsZero() || 0 <= S.Cmp(N) {
		return false
	}

	// e is the leftmost bits of the hash (SEC1 section 4.1.4). Both orders
	// are a whole number of bytes.
	eb := make([]byte, nb)
	if nb <= len(hash) {
		for i := range nb {
			eb[i] = hash[i]
		}
	} else {
		for i := range len(hash) {
			eb[nb-len(hash)+i] = hash[i]
		}
	}
	e, ok := FromBytes(eb) // same "can't fail" width as qx/qy above
	if !ok {
		return false
	}
	if 0 <= e.Cmp(N) {
		e = Sub(e, N)
	}

	// w = s^-1, u1 = e*w, u2 = r*w, all mod n. s is invertible, as n is
	// prime.
	w, ok := ModInverse(S, N)
	if !ok {
		return false
	}
	nCtx := &cv.nCtx
	wMont := nCtx.ToMont(w)
	u1 := nCtx.FromMont(nCtx.MulMod(nCtx.ToMont(e), wMont))
	u2 := nCtx.FromMont(nCtx.MulMod(nCtx.ToMont(R), wMont))

	g := affinePointT{x: cv.gx, y: cv.gy}
	q := affinePointT{x: qx, y: qy}

	// scalarMult returns ordinary form; pointAdd takes Montgomery form.
	p1 := ecScalarMult(u1, g, P, aMont, pCtx)
	p2 := ecScalarMult(u2, q, P, aMont, pCtx)
	sumMont := ecPointAdd(
		affinePointT{x: pCtx.ToMont(p1.x), y: pCtx.ToMont(p1.y), inf: p1.inf},
		affinePointT{x: pCtx.ToMont(p2.x), y: pCtx.ToMont(p2.y), inf: p2.inf},
		P, aMont, pCtx,
	)
	if sumMont.inf {
		return false
	}

	// Compare x mod n with r. One subtraction is enough, as p and n are
	// close. x must be in ordinary form, as Montgomery form does not
	// preserve order.
	x := pCtx.FromMont(sumMont.x)
	if 0 <= x.Cmp(N) {
		x = Sub(x, N)
	}

	return x.Cmp(R) == 0
}
