package reuse

var p25519 = IntT{v: [MaxLimbs]uint32{0xFFFFFFED, 0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF,
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0x7FFFFFFF}, n: 8}
var pMinus2 = IntT{v: [MaxLimbs]uint32{0xFFFFFFEB, 0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF,
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0x7FFFFFFF}, n: 8}
var p25519Ctx MontCtx
var a24Mont IntT

func init() {
	p25519Ctx.Setup(&p25519)
	a24Mont.SetUint64(121665)
	p25519Ctx.ToMont(&a24Mont, &a24Mont)
}

// The ladder's working values.  Static, as nothing is reentrant.
type ladderT struct {
	x1, x2, z2, x3, z3, a, aa, b, bb, e, c, d, da, cb IntT
	k                                                 [32]byte
}

var ladder ladderT

func X25519(out *[32]byte, scalar *[32]byte, point *[32]byte) {
	s := &ladder
	ctx := &p25519Ctx
	s.k = *scalar
	s.k[0] &= 248
	s.k[31] &= 127
	s.k[31] |= 64
	var u [32]byte
	u = *point
	u[31] &= 0x7F
	s.x1.SetLE(&u)
	ctx.ToMont(&s.x1, &s.x1)
	s.x2.SetUint64(1)
	ctx.ToMont(&s.x2, &s.x2)
	s.z2.SetUint64(0)
	s.x3.Set(&s.x1)
	s.z3.Set(&s.x2)
	swap := 0
	for t := 254; 0 <= t; t-- {
		kt := int((s.k[t>>3] >> uint(t&7)) & 1)
		swap ^= kt
		ctx.CSwap(swap, &s.x2, &s.x3)
		ctx.CSwap(swap, &s.z2, &s.z3)
		swap = kt

		ctx.Add(&s.a, &s.x2, &s.z2)
		ctx.Mul(&s.aa, &s.a, &s.a)
		ctx.Sub(&s.b, &s.x2, &s.z2)
		ctx.Mul(&s.bb, &s.b, &s.b)
		ctx.Sub(&s.e, &s.aa, &s.bb)
		ctx.Add(&s.c, &s.x3, &s.z3)
		ctx.Sub(&s.d, &s.x3, &s.z3)
		ctx.Mul(&s.da, &s.d, &s.a)
		ctx.Mul(&s.cb, &s.c, &s.b)
		ctx.Add(&s.x3, &s.da, &s.cb)
		ctx.Mul(&s.x3, &s.x3, &s.x3)
		ctx.Sub(&s.z3, &s.da, &s.cb)
		ctx.Mul(&s.z3, &s.z3, &s.z3)
		ctx.Mul(&s.z3, &s.z3, &s.x1)
		ctx.Mul(&s.x2, &s.aa, &s.bb)
		ctx.Mul(&s.z2, &a24Mont, &s.e)
		ctx.Add(&s.z2, &s.z2, &s.aa)
		ctx.Mul(&s.z2, &s.z2, &s.e)
	}
	ctx.CSwap(swap, &s.x2, &s.x3)
	ctx.CSwap(swap, &s.z2, &s.z3)
	ctx.Exp(&s.z2, &s.z2, &pMinus2) // 1/z2, in Montgomery form
	ctx.Mul(&s.x2, &s.x2, &s.z2)
	ctx.FromMont(&s.x2, &s.x2)
	s.x2.LE(out)
}
