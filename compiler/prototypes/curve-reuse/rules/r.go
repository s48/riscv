package rules

type bT struct {
	v [16]uint32
	n int
}

var sink int

func byValue(a bT) int      { return a.n }
func byPointer(a *bT) int   { return a.n }
func makeOne(x int) bT      { var r bT; r.n = x; return r }
func makeInto(r *bT, x int) { r.n = x }
func passThrough(a bT) bT   { return a }
func arrays(x int) int {
	var t [16]uint32
	t[0] = uint32(x)
	return int(t[0])
}

func rEmpty(x int) int      { print(x); return 0 }
func rLocal(x int) int      { var a bT; a.n = x; print(a.n); return 0 }
func rValueParam(x int) int { var a bT; a.n = x; print(byValue(a)); return 0 }
func rValueParam10(x int) int {
	var a bT
	t := 0
	for i := range 10 {
		a.n = i
		t += byValue(a)
	}
	print(t)
	return 0
}
func rPointerParam10(x int) int {
	var a bT
	t := 0
	for i := range 10 {
		a.n = i
		t += byPointer(&a)
	}
	print(t)
	return 0
}
func rResultDefine(x int) int { a := makeOne(x); print(a.n); return 0 }
func rResultAssign10(x int) int {
	var a bT
	t := 0
	for i := range 10 {
		a = makeOne(i)
		t += a.n
	}
	print(t)
	return 0
}
func rDestPass10(x int) int {
	var a bT
	t := 0
	for i := range 10 {
		makeInto(&a, i)
		t += a.n
	}
	print(t)
	return 0
}
func rLocalArray10(x int) int {
	t := 0
	for i := range 10 {
		t += arrays(i)
	}
	print(t)
	return 0
}
func rPassThrough(x int) int {
	var a bT
	a.n = x
	b := passThrough(a)
	print(b.n)
	return 0
}
func rSliceOfLocal10(x int) int {
	var a [16]uint32
	t := 0
	for i := range 10 {
		s := a[:]
		s[0] = uint32(i)
		t += int(s[0])
	}
	print(t)
	return 0
}
