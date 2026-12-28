// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"strings"
	"testing"
)

func TestCodeLinesIgnoresBlankAndCommentOnlyLines(t *testing.T) {
	src := "// SPDX-License-Identifier: AGPL-3.0-only\n" +
		"// Copyright (C) 2026 Allod Solutions AB\n" +
		"\n" +
		"//go:build linux\n" +
		"\n" +
		"// Package a does things.\n" +
		"package a\n" + // 1
		"\n" +
		"/* block\n" +
		"   comment */\n" +
		"func f() int { // trailing comment still counts\n" + // 2
		"\treturn 1\n" + // 3
		"}\n" // 4
	if got := codeLines([]byte(src)); got != 4 {
		t.Fatalf("codeLines = %d, want 4", got)
	}
}

func TestCodeLinesCountsEveryLineOfAMultiLineString(t *testing.T) {
	src := "package a\n" + // 1
		"\n" +
		"const page = `\n" + // 2
		"// not a comment\n" + // 3
		"\n" + // 4
		"`\n" // 5
	if got := codeLines([]byte(src)); got != 5 {
		t.Fatalf("codeLines = %d, want 5 (string content is code)", got)
	}
}

func TestCodeLinesAddingAHeaderDoesNotChangeTheCount(t *testing.T) {
	body := "package a\n\nfunc f() {}\n"
	header := "// SPDX-License-Identifier: AGPL-3.0-only\n// Copyright (C) 2026 Allod Solutions AB\n\n"
	if codeLines([]byte(body)) != codeLines([]byte(header+body)) {
		t.Fatal("a comment header changed the code line count")
	}
}

func TestCodeLinesFallsBackToPhysicalLinesOnUnscannableSource(t *testing.T) {
	// An unterminated raw string cannot be tokenised.
	if got := codeLines([]byte("package a\n\n`oops\n")); got != 3 {
		t.Fatalf("codeLines = %d, want the 3 physical lines", got)
	}
	if codeLines(nil) != 0 {
		t.Fatal("empty source must be 0")
	}
}

func legacyOversizedRepo(t *testing.T) (dir, body string) {
	t.Helper()
	dir = t.TempDir()
	write(t, dir, "go.mod", "module example.com/m\n\ngo 1.22\n")
	var b strings.Builder
	b.WriteString("package pkg\n\nfunc Big() int {\n\tn := 0\n")
	for i := 0; i < 50; i++ { // over the 40 line test limit
		b.WriteString("\tn++\n")
	}
	b.WriteString("\treturn n\n}\n")
	body = b.String()
	write(t, dir, "pkg/big.go", body)
	write(t, dir, "pkg/big_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestBig(t *testing.T) { Big() }\n")
	git(t, dir, "init", "-q")
	git(t, dir, "add", ".")
	git(t, dir, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "base")
	return dir, body
}

func TestRun_CommentsAddedToAnOversizedFileDoNotCountAsGrowth(t *testing.T) {
	dir, body := legacyOversizedRepo(t)
	header := "// SPDX-License-Identifier: AGPL-3.0-only\n// Copyright (C) 2026 Allod Solutions AB\n\n// More documentation.\n// And more.\n\n"
	write(t, dir, "pkg/big.go", header+body)
	git(t, dir, "add", ".")
	if report, ok := run(dir, testLimits); !ok {
		t.Fatalf("comment-only growth must pass:\n%s", report)
	}
}

func TestRun_CodeAddedToAnOversizedFileStillFails(t *testing.T) {
	dir, body := legacyOversizedRepo(t)
	write(t, dir, "pkg/big.go", strings.Replace(body, "\treturn n\n", "\tn++\n\treturn n\n", 1))
	git(t, dir, "add", ".")
	report, ok := run(dir, testLimits)
	if ok || !strings.Contains(report, "grew from") {
		t.Fatalf("real growth must fail, got ok=%v:\n%s", ok, report)
	}
}
