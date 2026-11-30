package rules

type wT struct {
	v [24]uint32
	n int
}

func (z *wT) set(a *wT) {
	z.v = a.v
	z.n = a.n
}

func setFn(z *wT, a *wT) { z.v = a.v }

func fill(a *wT) {
	for i := range 24 {
		a.v[i] = uint32(i + 1)
	}
}

func show(a *wT) {
	t := 0
	for i := range 24 {
		if a.v[i] != 0 {
			t++
		}
	}
	print(t)
}

// 24 limbs each time
func cMethod(x int) int { var a, b wT; fill(&a); b.set(&a); show(&b); return 0 }
func cFunc(x int) int   { var a, b wT; fill(&a); setFn(&b, &a); show(&b); return 0 }
func cDirect(x int) int { var a, b wT; fill(&a); b.v = a.v; show(&b); return 0 }
func cWhole(x int) int  { var a, b wT; fill(&a); b = a; show(&b); return 0 }
func cArray(x int) int {
	var a, b [24]uint32
	for i := range 24 {
		a[i] = 1
	}
	b = a
	t := 0
	for i := range 24 {
		t += int(b[i])
	}
	print(t)
	return 0
}
