// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import "testing"

// Reference values come from gocognit's README and SonarSource's
// cognitive complexity white paper.
const complexitySrc = `package p

func SumOfPrimes(max int) int {
	var total int
OUT:
	for i := 1; i < max; i++ {
		for j := 2; j < i; j++ {
			if i%j == 0 {
				continue OUT
			}
		}
		total += i
	}
	return total
}

func GetWords(number int) string {
	switch number {
	case 1:
		return "one"
	case 2:
		return "a couple"
	default:
		return "lots"
	}
}

func Chain(a, b, c, d bool) bool {
	if a && b && c || d {
		return true
	} else if a {
		return false
	} else {
		return !(a || b)
	}
}

func Fact(n int) int {
	if n <= 1 {
		return 1
	}
	return n * Fact(n-1)
}

type T struct{}

func (t *T) Nested() {
	f := func() {
		if true {
		}
	}
	f()
	select {}
}

func Flat() int { return 1 }
`

func TestCognitiveComplexity(t *testing.T) {
	funcs, err := parseFuncs("p.go", []byte(complexitySrc))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"SumOfPrimes": 7, // for +1, for +2, if +3, continue label +1
		"GetWords":    1, // switch +1
		"Chain":       6, // if +1, "&& &&" +1, "||" +1, else if +1, else +1, !(a || b) +1
		"Fact":        2, // if +1, recursion +1
		"T.Nested":    3, // func literal nests: if +2; select +1
		"Flat":        0,
	}
	got := map[string]int{}
	for _, f := range funcs {
		got[f.name] = f.complexity
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s complexity = %d, want %d", name, got[name], w)
		}
	}
}

func TestParseFuncsLineRanges(t *testing.T) {
	funcs, _ := parseFuncs("p.go", []byte(complexitySrc))
	for _, f := range funcs {
		if f.name == "GetWords" && (f.start != 17 || f.end != 26) {
			t.Errorf("GetWords range = %d-%d, want 17-26", f.start, f.end)
		}
	}
}

func TestParseFuncsSyntaxError(t *testing.T) {
	if _, err := parseFuncs("bad.go", []byte("package p\nfunc (")); err == nil {
		t.Error("expected a parse error")
	}
}

const kindsSrc = `package p

func Kinds(xs []int, v any, ch chan int) int {
	n := 0
	for _, x := range xs {
		switch v.(type) {
		case int:
			n += x
		}
	}
	select {
	case y := <-ch:
		n += y
	default:
	}
	{
		if (n > 1) && (n < 5) {
			goto end
		}
	}
	defer func() {
		for i := 0; i < 2; i++ {
			break
		}
	}()
end:
	return n
}

type G[T any] struct{}
type M[K comparable, V any] struct{}

func (g *G[T]) One()      {}
func (m M[K, V]) Two()    {}
func (p (P)) Three()      {}
func external()
`

func TestCognitiveComplexity_StatementKinds(t *testing.T) {
	funcs, err := parseFuncs("k.go", []byte(kindsSrc))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, f := range funcs {
		got[f.name] = f.complexity
	}
	// range +1, type switch +2 (nested), select +1, if +1, "&&" +1,
	// goto +1, for inside a func literal +2 (nested), unlabeled break 0.
	if got["Kinds"] != 9 {
		t.Errorf("Kinds complexity = %d, want 9", got["Kinds"])
	}
	for _, name := range []string{"G.One", "M.Two", "P.Three"} {
		if _, ok := got[name]; !ok {
			t.Errorf("missing %s in %v", name, got)
		}
	}
	if _, ok := got["external"]; ok {
		t.Error("a body-less declaration has no complexity to report")
	}
}
