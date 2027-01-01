// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package compiler

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/s48/transform/simplify"
)

var patternUsesFile = flag.String("patternuses", "",
	"Add a line to this CSV file for each package compiled: its path, its entry point, and the number of times each pattern rule was applied, in rule order (see -patterns).")

// Prints the pattern rules, each preceded by its index.
func PrintPatternRules() {
	for i, text := range simplify.PatternRuleTexts() {
		fmt.Printf("%d %s\n", i, text)
	}
}

// Adds a line to the -patternuses file, if there is one, for the package
// just compiled.
func writePatternUses(packagePath string, entryPointName string) {
	if *patternUsesFile == "" {
		return
	}
	uses := simplify.PatternUses()
	ruleCount := len(simplify.PatternRuleTexts())
	line := make([]string, 2+ruleCount)
	line[0] = packagePath
	line[1] = entryPointName
	for i := range ruleCount {
		line[2+i] = strconv.Itoa(uses[i])
	}
	file, err := os.OpenFile(*patternUsesFile,
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err == nil {
		writer := csv.NewWriter(file)
		writer.Write(line)
		writer.Flush()
		err = writer.Error()
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		panicf("writing %s: %s", *patternUsesFile, err)
	}
}

// Rewrite rules for integer arithmetic.  The notation is described in
// transform/simplify/pattern.go.
//
// Literals are put second in the inputs of commutative operators, which
// makes code generation easier, and the rules are written with literals
// second.  Rules match inputs only in the order written, so other orders
// are written out, as for (+ x (+ y 'a)).  Go's integer arithmetic
// wraps, which makes reassociating +, * and the bitwise operators sound.
// Moving a literal across a < is not: for a uint8 x of 250, x + 10 < 100
// is true and x < 90 is false.

func init() {
	// The integer types, by their Go names, for rules.
	patternTypes := map[string]*atomicTypeT{
		"int8":   theInt8Type,
		"uint8":  theUint8Type,
		"int16":  theInt16Type,
		"uint16": theUint16Type,
		"int32":  theInt32Type,
		"uint32": theUint32Type,
		"int64":  theInt64Type,
		"uint64": theUint64Type,
		"int":    theInt64Type,
		"uint":   theUint64Type,
	}
	for name, typ := range patternTypes {
		simplify.AddPatternType(name, typ)
	}
	simplify.AddPatternRules(arithmeticRules)
	simplify.AddPatternRules(conversionRules)
}

const arithmeticRules = `
; Folding.  A zero divisor is not folded, so that the simplifier
; reports it.
((+ 'a 'b) '(+ a b))
((- 'a 'b) '(- a b))
((* 'a 'b) '(* a b))
((/ 'a 'b) '(/ a b))
((% 'a 'b) '(% a b))
((& 'a 'b) '(& a b))
((| 'a 'b) '(| a b))
((^ 'a 'b) '(^ a b))
((<< 'a 'b) '(<< a b))
((>> 'a 'b) '(>> a b))
((negate 'a) '(negate a))
((bitwiseNot 'a) '(bitwiseNot a))

; A single literal goes second.  x is not a literal, as the folding
; rules come first.
((+ 'a x) (+ x 'a))
((* 'a x) (* x 'a))
((& 'a x) (& x 'a))
((| 'a x) (| x 'a))
((^ 'a x) (^ x 'a))

; Identities
((+ x 0) x)
((- x 0) x)
((* x 1) x)
((* x 0) 0)
((/ x 1) x)
((& x 0) 0)
((| x 0) x)
((^ x 0) x)
((<< x 0) x)
((>> x 0) x)
((- x x) 0)
((^ x x) 0)
((& x x) x)
((| x x) x)
((negate (negate x)) x)
((bitwiseNot (bitwiseNot x)) x)
((negate (- x y)) (- y x))
((negate (+ x 'a)) (- '(negate a) x))
((+ x (negate y)) (- x y))
((+ (negate y) x) (- x y))
((+ (bitwiseNot x) 1) (negate x))
((negate (bitwiseNot (T x))) (+ x (T 1)))
((bitwiseNot (+ (T x) 'a)) (negate x)
 (== a (T -1)))

; -1 has every bit set.  (T -1) is -1 wrapped to T, as an unsigned
; literal with every bit set is stored as a positive number.
((* (T x) 'a) (negate x)
 (== a (T -1)))
((^ (T x) 'a) (bitwiseNot x)
 (== a (T -1)))
((& (T x) 'a) x
 (== a (T -1)))
((| (T x) 'a) -1
 (== a (T -1)))

; x and ^x have no bits in common, and together have every bit set.
((& x (bitwiseNot x)) 0)
((& (bitwiseNot x) x) 0)
((| x (bitwiseNot x)) -1)
((| (bitwiseNot x) x) -1)
((^ x (bitwiseNot x)) -1)
((^ (bitwiseNot x) x) -1)
((+ x (bitwiseNot x)) -1)
((+ (bitwiseNot x) x) -1)

; Zero shifted is zero.  The count must be unsigned, as a negative
; count panics.
((<< 0 (U x)) 0
 (not (signed U)))
((>> 0 (U x)) 0
 (not (signed U)))

; Unsigned division by a power of two.  Signed division rounds towards
; zero, where a shift rounds down, so it takes more than a shift (see
; signedPowerDivisor in arith_primop.go).
((/ (T x) 'a) (>> x '(log2 a))
 (and (not (signed T)) (powerOfTwo a)))
((% (T x) 'a) (& x '(- a 1))
 (and (not (signed T)) (powerOfTwo a)))

; Subtracting a literal is adding its negation, which leaves fewer
; forms to reassociate.
((- x 'a) (+ x '(negate a)))

; Reassociation
((+ (+ x 'a) 'b) (+ x '(+ a b)))
((+ (- 'a x) 'b) (- '(+ a b) x))
((- 'a (+ x 'b)) (- '(- a b) x))
((- 'a (- 'b x)) (+ x '(- a b)))
((+ (+ (T x) 'a) (+ y 'b)) (+ (T (+ x y)) '(+ a b)))
((+ (T x) (+ y 'a)) (+ (T (+ x y)) 'a))
((+ (+ (T y) 'a) x) (+ (T (+ y x)) 'a))
((* (* x 'a) 'b) (* x '(* a b)))
((& (& x 'a) 'b) (& x '(& a b)))
((| (| x 'a) 'b) (| x '(| a b)))
((^ (^ x 'a) 'b) (^ x '(^ a b)))

; The rules for multiplying or xoring by -1 come first, so (x * a) * -1
; and (x ^ a) ^ -1 arrive here as negations.
((negate (* x 'a)) (* x '(negate a)))
((bitwiseNot (^ x 'a)) (^ x '(bitwiseNot a)))

; A shift by 64 or more is 0, except that a signed value shifted right
; is -1 if it is negative, which is the same as shifting it right by 63.
((<< x 'a) 0
 (<= 64 a))
((>> (T x) 'a) 0
 (and (<= 64 a) (not (signed T))))
((>> (T x) (U 'a)) (>> x (U 63))
 (and (<= 64 a) (signed T)))

; Shifts by literals add.
((<< (<< x 'a) 'b) (<< x '(+ a b))
 (and (<= 0 a) (<= 0 b) (< (+ a b) 64)))
((<< (<< x 'a) 'b) 0
 (and (<= 0 a) (<= 0 b) (<= 64 (+ a b))))
((>> (>> x 'a) 'b) (>> x '(+ a b))
 (and (<= 0 a) (<= 0 b) (< (+ a b) 64)))
((>> (>> (T x) 'a) 'b) 0
 (and (<= 0 a) (<= 0 b) (<= 64 (+ a b)) (not (signed T))))
((>> (>> (T x) 'a) (U 'b)) (>> x (U 63))
 (and (<= 0 a) (<= 0 b) (<= 64 (+ a b)) (signed T)))
`

// Conversions between integer types.  T is the type converted to, U an
// intermediate type, and V the type of the value converted.
const conversionRules = `
; Folding
((T (convert 'a)) '(T a))

; A conversion to the type a value already has.
((T (convert (T x))) x)

; Two conversions in a row.  T(U(x)) is T(x) if U is no narrower than
; T, as narrowing a value only drops its high bits, or if U holds every
; value of V.
((T (convert (U (convert (V x))))) (T (convert x))
 (or (<= (size T) (size U))
     (and (< (size V) (size U)) (or (not (signed V)) (signed U)))))
`
