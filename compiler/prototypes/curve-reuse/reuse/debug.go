package reuse

func pv(a *IntT) {
	for i := range 8 {
		print(int(a.v[i]))
	}
	print(a.n)
}

func dbg(n int) int {
	pv(&p25519)
	pv(&p25519Ctx.m)
	print(int(p25519Ctx.n0inv))
	pv(&p25519Ctx.rr)
	var a, b, c IntT
	a.SetUint64(5)
	pv(&a)
	b.Set(&a)
	pv(&b)
	p25519Ctx.ToMont(&c, &a)
	pv(&c)
	p25519Ctx.FromMont(&c, &c)
	pv(&c)
	p25519Ctx.Add(&c, &a, &b)
	pv(&c)
	p25519Ctx.Sub(&c, &a, &c)
	pv(&c)
	p25519Ctx.CSwap(1, &a, &c)
	pv(&a)
	return 0
}
