// Port of tls/crypto/bignum to the compiler's subset, for measuring
// allocation.  Same structure and value semantics as the original;
// errors become bool results and copy becomes copyLimbs.
package baseline

const MaxBits = 4096 // measure.sh also runs 768
const MaxLimbs = MaxBits / 32

type IntT struct {
	v [MaxLimbs]uint32
	n int
}

func copyLimbs(dst []uint32, src []uint32) int {
	n := len(src)
	if len(dst) < n {
		n = len(dst)
	}
	for i := range n {
		dst[i] = src[i]
	}
	return n
}

func (a *IntT) trim() {
	for 0 < a.n && a.v[a.n-1] == 0 {
		a.n--
	}
}

func FromBytes(data []byte) (IntT, bool) {
	var a IntT
	for 0 < len(data) && data[0] == 0 {
		data = data[1:]
	}
	if MaxLimbs*4 < len(data) {
		return IntT{}, false
	}
	for i, b := range data {
		byteFromEnd := len(data) - 1 - i
		a.v[byteFromEnd/4] |= uint32(b) << (8 * uint(byteFromEnd%4))
	}
	a.n = (len(data) + 3) / 4
	a.trim()
	return a, true
}

func (a IntT) Bytes(length int) ([]byte, bool) {
	need := (a.Bits() + 7) / 8
	if length < need {
		return nil, false
	}
	out := make([]byte, length)
	for i := 0; i < need; i++ {
		byteFromEnd := i
		out[length-1-i] = byte(a.v[byteFromEnd/4] >> (8 * uint(byteFromEnd%4)))
	}
	return out, true
}

func (a IntT) Bits() int {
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

func (a IntT) Cmp(b IntT) int {
	n := a.n
	if n < b.n {
		n = b.n
	}
	for i := n - 1; 0 <= i; i-- {
		var x, y uint32
		if i < a.n {
			x = a.v[i]
		}
		if i < b.n {
			y = b.v[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func limbsSub(r, m []uint32, n int) uint32 {
	var borrow uint64
	for i := 0; i < n; i++ {
		d := uint64(r[i]) - uint64(m[i]) - borrow
		r[i] = uint32(d)
		if d>>32 != 0 {
			borrow = 1
		} else {
			borrow = 0
		}
	}
	return uint32(borrow)
}

func limbsCmp(a, b []uint32, n int) int {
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

func montN0Inv(n0 uint32) uint32 {
	x := uint32(1)
	for i := 0; i < 5; i++ {
		x *= 2 - n0*x
	}
	return 0 - x
}

func montMul(out, a, b, m []uint32, n int, n0inv uint32) {
	var t [MaxLimbs + 2]uint32
	for i := 0; i < n; i++ {
		var carry uint32
		for j := 0; j < n; j++ {
			p := uint64(a[i])*uint64(b[j]) + uint64(t[j]) + uint64(carry)
			t[j] = uint32(p)
			carry = uint32(p >> 32)
		}
		{
			s := uint64(t[n]) + uint64(carry)
			t[n] = uint32(s)
			t[n+1] += uint32(s >> 32)
		}
		mi := t[0] * n0inv
		carry = 0
		for j := 0; j < n; j++ {
			p := uint64(mi)*uint64(m[j]) + uint64(t[j]) + uint64(carry)
			t[j] = uint32(p)
			carry = uint32(p >> 32)
		}
		{
			s := uint64(t[n]) + uint64(carry)
			t[n] = uint32(s)
			t[n+1] += uint32(s >> 32)
		}
		for j := 0; j <= n; j++ {
			t[j] = t[j+1]
		}
		t[n+1] = 0
	}
	if t[n] != 0 || 0 <= limbsCmp(t[:n], m[:n], n) {
		limbsSub(t[:n], m[:n], n)
	}
	copyLimbs(out[:n], t[:n])
}

func montSetup(m IntT, n int) (n0inv uint32, rr [MaxLimbs]uint32) {
	n0inv = montN0Inv(m.v[0])
	normalised := m.v[n-1]&0x80000000 != 0
	var start int
	if normalised {
		var borrow uint64
		for j := 0; j < n; j++ {
			d := uint64(0) - uint64(m.v[j]) - borrow
			rr[j] = uint32(d)
			if d>>32 != 0 {
				borrow = 1
			} else {
				borrow = 0
			}
		}
		start = 32 * n
	} else {
		rr[0] = 1
		start = 0
	}
	for i := start; i < 64*n; i++ {
		var carry uint32
		for j := 0; j < n; j++ {
			hi := rr[j] >> 31
			rr[j] = (rr[j] << 1) | carry
			carry = hi
		}
		if carry != 0 || 0 <= limbsCmp(rr[:n], m.v[:n], n) {
			limbsSub(rr[:n], m.v[:n], n)
		}
	}
	return n0inv, rr
}

type MontCtx struct {
	m     IntT
	n     int
	n0inv uint32
	rr    [MaxLimbs]uint32
}

func NewMontCtx(m IntT) (MontCtx, bool) {
	n := m.n
	if n == 0 || m.v[0]&1 == 0 || MaxLimbs < n {
		return MontCtx{}, false
	}
	n0inv, rr := montSetup(m, n)
	return MontCtx{m: m, n: n, n0inv: n0inv, rr: rr}, true
}

func MustMontCtx(m IntT) MontCtx {
	ctx, _ := NewMontCtx(m)
	return ctx
}

func (ctx *MontCtx) ToMont(a IntT) IntT {
	var av [MaxLimbs]uint32
	copyLimbs(av[:a.n], a.v[:a.n])
	var out [MaxLimbs]uint32
	montMul(out[:], av[:], ctx.rr[:], ctx.m.v[:], ctx.n, ctx.n0inv)
	return FromLimbs(out[:ctx.n])
}

func (ctx *MontCtx) FromMont(a IntT) IntT {
	var av, one [MaxLimbs]uint32
	copyLimbs(av[:a.n], a.v[:a.n])
	one[0] = 1
	var out [MaxLimbs]uint32
	montMul(out[:], av[:], one[:], ctx.m.v[:], ctx.n, ctx.n0inv)
	return FromLimbs(out[:ctx.n])
}

func (ctx *MontCtx) MulMod(a, b IntT) IntT {
	var av, bv [MaxLimbs]uint32
	copyLimbs(av[:a.n], a.v[:a.n])
	copyLimbs(bv[:b.n], b.v[:b.n])
	var out [MaxLimbs]uint32
	montMul(out[:], av[:], bv[:], ctx.m.v[:], ctx.n, ctx.n0inv)
	return FromLimbs(out[:ctx.n])
}

func ModExp(base, exp, m IntT) (IntT, bool) {
	n := m.n
	if n == 0 || m.v[0]&1 == 0 || MaxLimbs < n {
		return IntT{}, false
	}
	n0inv, rr := montSetup(m, n)
	if 0 <= base.Cmp(m) {
		return IntT{}, false
	}
	var b [MaxLimbs]uint32
	copyLimbs(b[:base.n], base.v[:base.n])
	var x [MaxLimbs]uint32
	montMul(x[:], b[:], rr[:], m.v[:], n, n0inv)
	var r [MaxLimbs]uint32
	{
		var one [MaxLimbs]uint32
		one[0] = 1
		montMul(r[:], one[:], rr[:], m.v[:], n, n0inv)
	}
	for bit := exp.Bits() - 1; 0 <= bit; bit-- {
		montMul(r[:], r[:], r[:], m.v[:], n, n0inv)
		if (exp.v[bit/32]>>(uint(bit)%32))&1 != 0 {
			montMul(r[:], r[:], x[:], m.v[:], n, n0inv)
		}
	}
	{
		var one [MaxLimbs]uint32
		one[0] = 1
		montMul(r[:], r[:], one[:], m.v[:], n, n0inv)
	}
	var out IntT
	copyLimbs(out.v[:n], r[:n])
	out.n = n
	out.trim()
	return out, true
}

func FromUint64(v uint64) IntT {
	var a IntT
	a.v[0] = uint32(v)
	a.v[1] = uint32(v >> 32)
	a.n = 2
	a.trim()
	return a
}

func FromLimbs(limbs []uint32) IntT {
	var a IntT
	a.n = copyLimbs(a.v[:], limbs)
	a.trim()
	return a
}

func Add(a, b IntT) IntT {
	n := a.n
	if n < b.n {
		n = b.n
	}
	var out IntT
	var carry uint64
	for i := 0; i < n; i++ {
		var x, y uint32
		if i < a.n {
			x = a.v[i]
		}
		if i < b.n {
			y = b.v[i]
		}
		s := uint64(x) + uint64(y) + carry
		out.v[i] = uint32(s)
		carry = s >> 32
	}
	if carry != 0 {
		out.v[n] = uint32(carry)
		n++
	}
	out.n = n
	out.trim()
	return out
}

func Sub(a, b IntT) IntT {
	var out IntT
	var borrow uint64
	for i := 0; i < a.n; i++ {
		var y uint32
		if i < b.n {
			y = b.v[i]
		}
		d := uint64(a.v[i]) - uint64(y) - borrow
		out.v[i] = uint32(d)
		if d>>32 != 0 {
			borrow = 1
		} else {
			borrow = 0
		}
	}
	out.n = a.n
	out.trim()
	return out
}

func ModAdd(a, b, m IntT) IntT {
	s := Add(a, b)
	if 0 <= s.Cmp(m) {
		s = Sub(s, m)
	}
	return s
}

func ModSub(a, b, m IntT) IntT {
	if 0 <= a.Cmp(b) {
		return Sub(a, b)
	}
	return Sub(Add(a, m), b)
}

func ModInverse(a, m IntT) (IntT, bool) {
	return ModExp(a, Sub(m, FromUint64(2)), m)
}

// From tls/crypto/bignum/arith.go, as the rest of this file is.

func (a IntT) IsZero() bool { return a.n == 0 }

func (a IntT) Bit(i int) uint32 {
	limb := i / 32
	if a.n <= limb {
		return 0
	}
	return (a.v[limb] >> uint(i%32)) & 1
}

func Mul(a, b IntT) IntT {
	var t [MaxLimbs]uint32
	for i := 0; i < a.n; i++ {
		var carry uint64
		for j := 0; j < b.n; j++ {
			p := uint64(a.v[i])*uint64(b.v[j]) + uint64(t[i+j]) + carry
			t[i+j] = uint32(p)
			carry = p >> 32
		}
		k := i + b.n
		for carry != 0 {
			s := uint64(t[k]) + carry
			t[k] = uint32(s)
			carry = s >> 32
			k++
		}
	}
	var out IntT
	out.v = t
	out.n = a.n + b.n
	out.trim()
	return out
}

func Mod(a, m IntT) IntT {
	var r IntT
	for bit := a.Bits() - 1; 0 <= bit; bit-- {
		r = Add(r, r)
		if a.Bit(bit) != 0 {
			r = Add(r, FromUint64(1))
		}
		if 0 <= r.Cmp(m) {
			r = Sub(r, m)
		}
	}
	return r
}

func MulMod(a, b, m IntT) IntT { return Mod(Mul(a, b), m) }
