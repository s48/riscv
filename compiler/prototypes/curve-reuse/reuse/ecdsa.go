// ECDSA verification over P-256 and P-384 with the space-reusing
// arithmetic: the same affine formulas as tls/crypto/ecdsa, with the
// working values in a static struct.
package reuse

type ecPointT struct {
	x, y IntT
	inf  bool
}

// A curve's parameters.  aMont, bMont, and g are in Montgomery form.
type curveT struct {
	bytes        int
	p, n         IntT
	pCtx, nCtx   MontCtx
	aMont, bMont IntT
	g            ecPointT
}

var curveP256 curveT
var curveP384 curveT

type ecScratchT struct {
	// pointDouble and pointAdd
	xx, num, den, lambda, x3, y3 IntT
	// scalarMult
	acc, addend ecPointT
	// Verify
	qx, qy, lhs, rhs, t, r, s, e, w, u1, u2 IntT
	q, p1, p2                               ecPointT
}

var ec ecScratchT

func setupCurve(cv *curveT, bytes int, p, n, b, gx, gy *IntT) {
	cv.bytes = bytes
	cv.p.Set(p)
	cv.n.Set(n)
	cv.pCtx.Setup(p)
	cv.nCtx.Setup(n)
	ctx := &cv.pCtx
	// a == -3 mod p
	ec.t.SetUint64(3)
	ctx.ToMont(&ec.t, &ec.t)
	ec.xx.SetUint64(0)
	ctx.Sub(&cv.aMont, &ec.xx, &ec.t)
	ctx.ToMont(&cv.bMont, b)
	ctx.ToMont(&cv.g.x, gx)
	ctx.ToMont(&cv.g.y, gy)
	cv.g.inf = false
}

func setupEcdsa() {
	setupCurve(&curveP256, 32, &p256P, &p256N, &p256B, &p256GX, &p256GY)
	setupCurve(&curveP384, 48, &p384P, &p384N, &p384B, &p384GX, &p384GY)
}

// dst = 2p.  dst may be p.
func ecPointDouble(cv *curveT, dst, p *ecPointT) {
	if p.inf || p.y.IsZero() {
		dst.inf = true
		return
	}
	ctx := &cv.pCtx
	s := &ec
	ctx.Mul(&s.xx, &p.x, &p.x)
	ctx.Add(&s.num, &s.xx, &s.xx)
	ctx.Add(&s.num, &s.num, &s.xx)
	ctx.Add(&s.num, &s.num, &cv.aMont)
	ctx.Add(&s.den, &p.y, &p.y)
	ctx.Inverse(&s.den, &s.den)
	ctx.Mul(&s.lambda, &s.num, &s.den)
	ctx.Mul(&s.x3, &s.lambda, &s.lambda)
	ctx.Sub(&s.x3, &s.x3, &p.x)
	ctx.Sub(&s.x3, &s.x3, &p.x)
	ctx.Sub(&s.y3, &p.x, &s.x3)
	ctx.Mul(&s.y3, &s.y3, &s.lambda)
	ctx.Sub(&dst.y, &s.y3, &p.y)
	dst.x.Set(&s.x3)
	dst.inf = false
}

// dst = p1 + p2.  dst may be p1 or p2.
func ecPointAdd(cv *curveT, dst, p1, p2 *ecPointT) {
	if p1.inf {
		*dst = *p2
		return
	}
	if p2.inf {
		*dst = *p1
		return
	}
	ctx := &cv.pCtx
	s := &ec
	if p1.x.Cmp(&p2.x) == 0 {
		ctx.Add(&s.num, &p1.y, &p2.y)
		if s.num.IsZero() {
			dst.inf = true
			return
		}
		ecPointDouble(cv, dst, p1)
		return
	}
	ctx.Sub(&s.num, &p2.y, &p1.y)
	ctx.Sub(&s.den, &p2.x, &p1.x)
	ctx.Inverse(&s.den, &s.den)
	ctx.Mul(&s.lambda, &s.num, &s.den)
	ctx.Mul(&s.x3, &s.lambda, &s.lambda)
	ctx.Sub(&s.x3, &s.x3, &p1.x)
	ctx.Sub(&s.x3, &s.x3, &p2.x)
	ctx.Sub(&s.y3, &p1.x, &s.x3)
	ctx.Mul(&s.y3, &s.y3, &s.lambda)
	ctx.Sub(&dst.y, &s.y3, &p1.y)
	dst.x.Set(&s.x3)
	dst.inf = false
}

// dst = k*p, by double-and-add from the low bit.  dst may be p.
func ecScalarMult(cv *curveT, dst *ecPointT, k *IntT, p *ecPointT) {
	s := &ec
	s.acc.inf = true
	s.addend = *p
	for i := range k.Bits() {
		if k.Bit(i) == 1 {
			ecPointAdd(cv, &s.acc, &s.acc, &s.addend)
		}
		ecPointDouble(cv, &s.addend, &s.addend)
	}
	*dst = s.acc
}

func trimLeadingZeros(b []byte) []byte {
	for 0 < len(b) && b[0] == 0 {
		b = b[1:]
	}
	return b
}

// Verify checks an ECDSA signature, as tls/crypto/ecdsa's Verify does.
// curve is 256 or 384.
func EcdsaVerify(curve int, point, r, sig, hash []byte) bool {
	var cv *curveT
	if curve == 256 {
		cv = &curveP256
	} else if curve == 384 {
		cv = &curveP384
	} else {
		return false
	}
	nb := cv.bytes
	if len(point) != nb*2+1 || point[0] != 0x04 {
		return false
	}
	ctx := &cv.pCtx
	s := &ec
	s.qx.SetBE(point[1 : 1+nb])
	s.qy.SetBE(point[1+nb : 1+2*nb])
	if cv.p.Cmp(&s.qx) <= 0 || cv.p.Cmp(&s.qy) <= 0 {
		return false
	}
	// On the curve: y^2 == x^3 - 3x + b.
	ctx.ToMont(&s.q.x, &s.qx)
	ctx.ToMont(&s.q.y, &s.qy)
	s.q.inf = false
	ctx.Mul(&s.lhs, &s.q.y, &s.q.y)
	ctx.Mul(&s.rhs, &s.q.x, &s.q.x)
	ctx.Mul(&s.rhs, &s.rhs, &s.q.x)
	ctx.Add(&s.t, &s.q.x, &s.q.x)
	ctx.Add(&s.t, &s.t, &s.q.x)
	ctx.Sub(&s.rhs, &s.rhs, &s.t)
	ctx.Add(&s.rhs, &s.rhs, &cv.bMont)
	if s.lhs.Cmp(&s.rhs) != 0 {
		return false
	}
	r = trimLeadingZeros(r)
	sig = trimLeadingZeros(sig)
	if len(r) == 0 || nb < len(r) || len(sig) == 0 || nb < len(sig) {
		return false
	}
	s.r.SetBE(r)
	s.s.SetBE(sig)
	if s.r.IsZero() || 0 <= s.r.Cmp(&cv.n) || s.s.IsZero() || 0 <= s.s.Cmp(&cv.n) {
		return false
	}
	// e is the leftmost bytes of the hash.
	if nb <= len(hash) {
		s.e.SetBE(hash[:nb])
	} else {
		s.e.SetBE(hash)
	}
	if 0 <= s.e.Cmp(&cv.n) {
		s.e.SubFrom(&cv.n)
	}
	// w = 1/s, u1 = e*w, u2 = r*w, mod n.
	nCtx := &cv.nCtx
	nCtx.ToMont(&s.w, &s.s)
	nCtx.Inverse(&s.w, &s.w)
	nCtx.ToMont(&s.u1, &s.e)
	nCtx.Mul(&s.u1, &s.u1, &s.w)
	nCtx.FromMont(&s.u1, &s.u1)
	nCtx.ToMont(&s.u2, &s.r)
	nCtx.Mul(&s.u2, &s.u2, &s.w)
	nCtx.FromMont(&s.u2, &s.u2)
	ecScalarMult(cv, &s.p1, &s.u1, &cv.g)
	ecScalarMult(cv, &s.p2, &s.u2, &s.q)
	ecPointAdd(cv, &s.p1, &s.p1, &s.p2)
	if s.p1.inf {
		return false
	}
	// x mod n == r.  One subtraction is enough, as p and n are close.
	ctx.FromMont(&s.t, &s.p1.x)
	if 0 <= s.t.Cmp(&cv.n) {
		s.t.SubFrom(&cv.n)
	}
	return s.t.Cmp(&s.r) == 0
}
