// Space-reusing big-number and field arithmetic.  Values are passed by
// pointer, and results go into a destination, which may be one of the
// inputs.  Limbs at or above a value's n are zero, so that an operation
// on ctx.n limbs can read them.
package reuse

const MaxBits = 768
const MaxLimbs = MaxBits / 32

type IntT struct {
	v [MaxLimbs]uint32 // little-endian limbs
	n int              // limbs in use
}

// A modulus and its Montgomery constants, plus scratch space for
// montMul and Exp, which makes the context's operations non-reentrant.
type MontCtx struct {
	m       IntT
	n       int
	n0inv   uint32
	rr      IntT // R^2 mod m
	mMinus2 IntT // the exponent for inverses
	t       [MaxLimbs + 2]uint32
	r       IntT
	x       IntT
}

//----------------------------------------------------------------
// Values

func (z *IntT) zero() {
	for i := range MaxLimbs {
		z.v[i] = 0
	}
	z.n = 0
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
	z.zero()
	z.v[0] = uint32(v)
	z.v[1] = uint32(v >> 32)
	z.n = 2
	z.trim()
}

// Sets z from little-endian bytes, at most MaxLimbs*4 of them.
func (z *IntT) SetLE(b []byte) {
	z.zero()
	for i := range len(b) {
		z.v[i/4] |= uint32(b[i]) << (8 * uint(i%4))
	}
	z.n = (len(b) + 3) / 4
	z.trim()
}

// Sets z from big-endian bytes; false if there are too many.
func (z *IntT) SetBE(b []byte) bool {
	if MaxLimbs*4 < len(b) {
		return false
	}
	z.zero()
	for i := range len(b) {
		fromEnd := len(b) - 1 - i
		z.v[fromEnd/4] |= uint32(b[i]) << (8 * uint(fromEnd%4))
	}
	z.n = (len(b) + 3) / 4
	z.trim()
	return true
}

// Writes a's low len(out) bytes to out, little-endian.
func (a *IntT) PutLE(out []byte) {
	for i := range len(out) {
		out[i] = byte(a.v[i/4] >> (8 * uint(i%4)))
	}
}

func (a *IntT) IsZero() bool { return a.n == 0 }

func (a *IntT) Bit(i int) uint32 {
	if a.n*32 <= i {
		return 0
	}
	return (a.v[i/32] >> uint(i%32)) & 1
}

func (a *IntT) Bits() int {
	if a.n == 0 {
		return 0
	}
	top := a.v[a.n-1]
	bits := (a.n - 1) * 32
	for top != 0 {
		bits++
		top >>= 1
	}
	return bits
}

// -1, 0 or 1 as a < b, a == b, or b < a.
func (a *IntT) Cmp(b *IntT) int {
	if a.n != b.n {
		if a.n < b.n {
			return -1
		}
		return 1
	}
	return limbsCmp(&a.v, &b.v, a.n)
}

// z -= a, where a <= z.
func (z *IntT) SubFrom(a *IntT) {
	limbsSub(&z.v, &a.v, z.n)
	z.trim()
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

// z = a mod m, a bit at a time, for a of any length.  z must not be a.
func ModReduce(z *IntT, a *IntT, m *IntT) {
	n := m.n
	z.zero()
	for bit := a.Bits() - 1; 0 <= bit; bit-- {
		// z = 2z + bit, over n+1 limbs.
		carry := a.Bit(bit)
		for i := 0; i <= n; i++ {
			hi := z.v[i] >> 31
			z.v[i] = (z.v[i] << 1) | carry
			carry = hi
		}
		if z.v[n] != 0 || 0 <= limbsCmp(&z.v, &m.v, n) {
			z.v[n] -= limbsSub(&z.v, &m.v, n)
		}
	}
	z.n = n
	z.trim()
}

//----------------------------------------------------------------
// Montgomery arithmetic mod ctx.m.  Field elements have at most ctx.n
// limbs and are less than m.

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
	ctx.mMinus2.Set(m)
	ctx.x.SetUint64(2)
	ctx.mMinus2.SubFrom(&ctx.x)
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

func (ctx *MontCtx) Mul(z, a, b *IntT) { ctx.montMul(z, a, b) }
func (ctx *MontCtx) ToMont(z, a *IntT) { ctx.montMul(z, a, &ctx.rr) }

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

// z = a^e, with a and z in Montgomery form and e an ordinary integer.
// z may be a.
func (ctx *MontCtx) Exp(z, a, e *IntT) {
	r := &ctx.r
	ctx.x.SetUint64(1)
	ctx.ToMont(r, &ctx.x)
	for bit := e.Bits() - 1; 0 <= bit; bit-- {
		ctx.montMul(r, r, r)
		if e.Bit(bit) != 0 {
			ctx.montMul(r, r, a)
		}
	}
	z.Set(r)
}

// z = 1/a, in Montgomery form, for a prime modulus.  z may be a.
func (ctx *MontCtx) Inverse(z, a *IntT) { ctx.Exp(z, a, &ctx.mMinus2) }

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
