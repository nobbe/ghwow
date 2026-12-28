// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"go/scanner"
	"go/token"
	"strings"
)

// codeLines counts the lines of a Go file that hold code: blank lines and
// lines with only comments are not counted (the "ncloc" metric of SonarQube),
// so licence headers and documentation do not push a file over the size
// limit. Every line of a multi-line string counts, as it is data the file
// carries. Source that cannot be tokenised falls back to physical lines.
func codeLines(src []byte) int {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	failed := false
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) { failed = true }, scanner.ScanComments)

	seen := map[int]bool{}
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT || (tok == token.SEMICOLON && lit == "\n") {
			continue
		}
		start := file.Line(pos)
		end := start
		if tok == token.STRING || tok == token.CHAR {
			end += strings.Count(lit, "\n")
		}
		for l := start; l <= end; l++ {
			seen[l] = true
		}
	}
	if failed {
		return countLines(src)
	}
	return len(seen)
}
