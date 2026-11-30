// Space-reusing field arithmetic, for measuring.  Values are passed by
// pointer and results go into a destination, which may be one of the
// inputs.  Field elements have exactly ctx.n limbs in use, and limbs
// at or above ctx.n are zero.
package reuse

const MaxBits = 768
const MaxLimbs = MaxBits / 32

type IntT struct {
	v [MaxLimbs]uint32
	n int
}

// A modulus and its Montgomery constants, plus montMul's scratch space,
// which makes the context's operations non-reentrant.
type MontCtx struct {
	m     IntT
	n     int
	n0inv uint32
	rr    IntT                // R^2 mod m
	t     [MaxLimbs + 2]uint32 // montMul's scratch
	r     IntT                // Exp's scratch
	x     IntT
}

func (a *IntT) trim() {
	for 0 < a.n && a.v[a.n-1] == 0 {
		a.n--
	}
}

func (z *IntT) Set(a *IntT) {
	z.v = a.v
	z.n = a.n
}

func (z *IntT) SetUint64(v uint64) {
	z.v = [MaxLimbs]uint32{}
	z.v[0] = uint32(v)
	z.v[1] = uint32(v >> 32)
	z.n = 2
	z.trim()
}

// z = a (as little-endian bytes, at most MaxLimbs*4 of them).
func (z *IntT) SetLE(b *[32]byte) {
	z.v = [MaxLimbs]uint32{}
	for i := range 32 {
		z.v[i/4] |= uint32(b[i]) << (8 * uint(i%4))
	}
	z.n = 8
	z.trim()
}

func (a *IntT) LE(out *[32]byte) {
	for i := range 32 {
		out[i] = byte(a.v[i/4] >> (8 * uint(i%4)))
	}
}

// Compare the low n limbs of a and b.
func limbsCmp(a *[MaxLimbs]uint32, b *[MaxLimbs]uint32, n int) int {
	for i := n - 1; 0 <= i; i-- {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// a -= b over the low n limbs; returns the borrow.
func limbsSub(a *[MaxLimbs]uint32, b *[MaxLimbs]uint32, n int) uint32 {
	var borrow uint64
	for i := range n {
		d := uint64(a[i]) - uint64(b[i]) - borrow
		a[i] = uint32(d)
		borrow = (d >> 32) & 1
	}
	return uint32(borrow)
}

func (ctx *MontCtx) Setup(m *IntT) {
	n := m.n
	ctx.m.Set(m)
	ctx.n = n
	x := uint32(1)
	for range 5 {
		x *= 2 - m.v[0]*x
	}
	ctx.n0inv = 0 - x
	// rr = 2^(64n) mod m, by doubling 1.
	rr := &ctx.rr
	rr.SetUint64(1)
	for range 64 * n {
		var carry uint32
		for j := range n {
			hi := rr.v[j] >> 31
			rr.v[j] = (rr.v[j] << 1) | carry
			carry = hi
		}
		if carry != 0 || 0 <= limbsCmp(&rr.v, &m.v, n) {
			limbsSub(&rr.v, &m.v, n)
		}
	}
	rr.n = n
	rr.trim()
}

// z = a*b/R mod m.  z may be a or b.
func (ctx *MontCtx) montMul(z, a, b *IntT) {
	t := &ctx.t
	n := ctx.n
	m := &ctx.m
	for i := range n + 2 {
		t[i] = 0
	}
	for i := range n {
		var carry uint32
		ai := uint64(a.v[i])
		for j := range n {
			p := ai*uint64(b.v[j]) + uint64(t[j]) + uint64(carry)
			t[j] = uint32(p)
			carry = uint32(p >> 32)
		}
		s := uint64(t[n]) + uint64(carry)
		t[n] = uint32(s)
		t[n+1] += uint32(s >> 32)
		mi := uint64(t[0] * ctx.n0inv)
		carry = 0
		for j := range n {
			p := mi*uint64(m.v[j]) + uint64(t[j]) + uint64(carry)
			t[j] = uint32(p)
			carry = uint32(p >> 32)
		}
		s = uint64(t[n]) + uint64(carry)
		t[n] = uint32(s)
		t[n+1] += uint32(s >> 32)
		for j := 0; j <= n; j++ {
			t[j] = t[j+1]
		}
		t[n+1] = 0
	}
	for j := range n {
		z.v[j] = t[j]
	}
	z.n = n
	if t[n] != 0 || 0 <= limbsCmp(&z.v, &m.v, n) {
		limbsSub(&z.v, &m.v, n)
	}
	z.trim()
}

func (ctx *MontCtx) Mul(z, a, b *IntT)   { ctx.montMul(z, a, b) }
func (ctx *MontCtx) ToMont(z, a *IntT)   { ctx.montMul(z, a, &ctx.rr) }
func (ctx *MontCtx) FromMont(z, a *IntT) {
	ctx.x.SetUint64(1)
	ctx.montMul(z, a, &ctx.x)
}

// z = a + b mod m.  z may be a or b.
func (ctx *MontCtx) Add(z, a, b *IntT) {
	n := ctx.n
	var carry uint64
	for i := range n {
		s := uint64(a.v[i]) + uint64(b.v[i]) + carry
		z.v[i] = uint32(s)
		carry = s >> 32
	}
	z.n = n
	if carry != 0 || 0 <= limbsCmp(&z.v, &ctx.m.v, n) {
		limbsSub(&z.v, &ctx.m.v, n)
	}
	z.trim()
}

// z = a - b mod m.  z may be a or b.
func (ctx *MontCtx) Sub(z, a, b *IntT) {
	n := ctx.n
	var borrow uint64
	for i := range n {
		d := uint64(a.v[i]) - uint64(b.v[i]) - borrow
		z.v[i] = uint32(d)
		borrow = (d >> 32) & 1
	}
	if borrow != 0 {
		var carry uint64
		for i := range n {
			s := uint64(z.v[i]) + uint64(ctx.m.v[i]) + carry
			z.v[i] = uint32(s)
			carry = s >> 32
		}
	}
	z.n = n
	z.trim()
}

// z = a^e (all in Montgomery form except e).  z may be a.
func (ctx *MontCtx) Exp(z, a, e *IntT) {
	r := &ctx.r
	ctx.x.SetUint64(1)
	ctx.ToMont(r, &ctx.x)
	bits := e.n * 32
	for bit := bits - 1; 0 <= bit; bit-- {
		ctx.montMul(r, r, r)
		if (e.v[bit/32]>>(uint(bit)%32))&1 != 0 {
			ctx.montMul(r, r, a)
		}
	}
	z.Set(r)
}

// Swap a and b if swap is 1, without branching on it.
func (ctx *MontCtx) CSwap(swap int, a, b *IntT) {
	mask := 0 - uint32(swap)
	for i := range ctx.n {
		d := (a.v[i] ^ b.v[i]) & mask
		a.v[i] ^= d
		b.v[i] ^= d
	}
	dn := (a.n ^ b.n) & int(mask)
	a.n ^= dn
	b.n ^= dn
}
