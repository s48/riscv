package baseline

var p25519 = FromLimbs([]uint32{
	0xFFFFFFED, 0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF,
	0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0x7FFFFFFF,
})
var p25519Ctx = MustMontCtx(p25519)
var a24 = FromUint64(121665)
var a24Mont = p25519Ctx.ToMont(a24)

func trimScalar(in [32]byte) [32]byte {
	out := in
	out[0] &= 248
	out[31] &= 127
	out[31] |= 64
	return out
}

func scalarBit(s []byte, i int) int32 {
	return int32((s[i>>3] >> uint(i&7)) & 1)
}

func decodeU(b [32]byte) IntT {
	b[31] &= 0x7F
	be := make([]byte, 32)
	for i := range b {
		be[31-i] = b[i]
	}
	v, _ := FromBytes(be)
	return v
}

func encodeU(v IntT) [32]byte {
	be, _ := v.Bytes(32)
	var out [32]byte
	for i, c := range be {
		out[len(be)-1-i] = c
	}
	return out
}

func cswap(flag int, a, b IntT) (IntT, IntT) {
	if flag == 1 {
		return b, a
	}
	return a, b
}

func addMod(a, b IntT) IntT { return ModAdd(a, b, p25519) }
func subMod(a, b IntT) IntT { return ModSub(a, b, p25519) }
func mulMod(a, b IntT) IntT { return p25519Ctx.MulMod(a, b) }

func X25519(scalar, pointT [32]byte) [32]byte {
	k := trimScalar(scalar)
	x1 := decodeU(pointT)
	x1Mont := p25519Ctx.ToMont(x1)
	oneMont := p25519Ctx.ToMont(FromUint64(1))

	x2 := oneMont
	z2 := FromUint64(0)
	x3 := x1Mont
	z3 := oneMont
	swap := 0

	for t := 254; 0 <= t; t-- {
		kt := int(scalarBit(k[:], t))
		swap ^= kt
		x2, x3 = cswap(swap, x2, x3)
		z2, z3 = cswap(swap, z2, z3)
		swap = kt

		a := addMod(x2, z2)
		aa := mulMod(a, a)
		b := subMod(x2, z2)
		bb := mulMod(b, b)
		e := subMod(aa, bb)
		c := addMod(x3, z3)
		d := subMod(x3, z3)
		da := mulMod(d, a)
		cb := mulMod(c, b)
		x3 = mulMod(addMod(da, cb), addMod(da, cb))
		z3 = mulMod(x1Mont, mulMod(subMod(da, cb), subMod(da, cb)))
		x2 = mulMod(aa, bb)
		z2 = mulMod(e, addMod(aa, mulMod(a24Mont, e)))
	}
	x2, x3 = cswap(swap, x2, x3)
	z2, _ = cswap(swap, z2, z3)

	zInv, _ := ModInverse(p25519Ctx.FromMont(z2), p25519)
	x2 = mulMod(x2, p25519Ctx.ToMont(zInv))
	return encodeU(p25519Ctx.FromMont(x2))
}
