// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// profileBlock is one line of a Go coverage profile.
type profileBlock struct {
	startLine, endLine int
	stmts, count       int
}

// parseProfile reads a Go coverage profile ("go test -coverprofile") into
// blocks keyed by the profile's file name (import path + "/" + base name).
func parseProfile(r io.Reader) (map[string][]profileBlock, error) {
	out := map[string][]profileBlock{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		// file:startLine.startCol,endLine.endCol numStmts count
		file, rest, ok := strings.Cut(line, ":")
		fields := strings.Fields(rest)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("malformed coverage line %q", line)
		}
		from, to, _ := strings.Cut(fields[0], ",")
		sl, _, _ := strings.Cut(from, ".")
		el, _, _ := strings.Cut(to, ".")
		b := profileBlock{}
		var errs [4]error
		b.startLine, errs[0] = strconv.Atoi(sl)
		b.endLine, errs[1] = strconv.Atoi(el)
		b.stmts, errs[2] = strconv.Atoi(fields[1])
		b.count, errs[3] = strconv.Atoi(fields[2])
		for _, err := range errs {
			if err != nil {
				return nil, fmt.Errorf("malformed coverage line %q: %w", line, err)
			}
		}
		out[file] = append(out[file], b)
	}
	return out, sc.Err()
}

// newCodeCoverage returns covered and total statements among the blocks
// that touch a changed line. Blocks are deduplicated by range (several
// test binaries can report the same block), counting as covered if any
// copy was hit.
func newCodeCoverage(blocks []profileBlock, changed lineSet) (covered, total int) {
	type key struct{ s, e int }
	seen := map[key]profileBlock{}
	for _, b := range blocks {
		if !changed.overlaps(b.startLine, b.endLine) {
			continue
		}
		k := key{b.startLine, b.endLine}
		if prev, ok := seen[k]; ok && prev.count > 0 {
			continue
		}
		seen[k] = b
	}
	for _, b := range seen {
		total += b.stmts
		if b.count > 0 {
			covered += b.stmts
		}
	}
	return covered, total
}
