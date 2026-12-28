// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"strings"
	"testing"
)

const profile = `mode: set
example.com/m/pkg/a.go:3.10,5.2 2 1
example.com/m/pkg/a.go:6.10,8.2 1 0
example.com/m/pkg/a.go:10.1,12.2 3 1
example.com/m/pkg/b.go:1.1,2.2 1 0
`

func TestParseProfile(t *testing.T) {
	blocks, err := parseProfile(strings.NewReader(profile))
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks["example.com/m/pkg/a.go"]) != 3 || len(blocks["example.com/m/pkg/b.go"]) != 1 {
		t.Errorf("unexpected blocks: %v", blocks)
	}
	if _, err := parseProfile(strings.NewReader("mode: set\ngarbage line\n")); err == nil {
		t.Error("expected error on malformed profile line")
	}
}

func TestNewCodeCoverage(t *testing.T) {
	blocks, _ := parseProfile(strings.NewReader(profile))
	a := blocks["example.com/m/pkg/a.go"]

	// Lines 4 and 7 changed: block 3-5 (2 stmts, covered) + block 6-8 (1 stmt, not).
	cov, total := newCodeCoverage(a, lineSet{4: true, 7: true})
	if total != 3 || cov != 2 {
		t.Errorf("coverage = %d/%d, want 2/3", cov, total)
	}
	// Only a comment/blank line changed: nothing coverable.
	if _, total := newCodeCoverage(a, lineSet{20: true}); total != 0 {
		t.Errorf("total = %d, want 0 for non-code change", total)
	}
	// Duplicate blocks (same range from several test binaries) count once,
	// covered if any copy was hit.
	dup := append(a, profileBlock{startLine: 6, endLine: 8, stmts: 1, count: 1})
	if cov, total := newCodeCoverage(dup, lineSet{7: true}); cov != 1 || total != 1 {
		t.Errorf("dedup coverage = %d/%d, want 1/1", cov, total)
	}
}
