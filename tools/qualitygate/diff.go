// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"strconv"
	"strings"
)

// lineSet is a set of 1-based line numbers.
type lineSet map[int]bool

// overlaps reports whether any line in [start, end] is in the set.
func (s lineSet) overlaps(start, end int) bool {
	for l := range s {
		if l >= start && l <= end {
			return true
		}
	}
	return false
}

// parseAddedLines reads a unified diff produced with -U0 and returns, per
// new-side file path, the line numbers that were added or modified.
func parseAddedLines(diff string) map[string]lineSet {
	out := map[string]lineSet{}
	var cur string
	for _, l := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "+++ "):
			cur = strings.TrimPrefix(strings.TrimPrefix(l, "+++ "), "b/")
			if cur == "/dev/null" {
				cur = ""
			}
		case strings.HasPrefix(l, "@@ ") && cur != "":
			start, count := hunkNewRange(l)
			for i := 0; i < count; i++ {
				if out[cur] == nil {
					out[cur] = lineSet{}
				}
				out[cur][start+i] = true
			}
		}
	}
	return out
}

// hunkNewRange parses the "+c,d" part of "@@ -a,b +c,d @@"; d defaults to 1.
func hunkNewRange(header string) (start, count int) {
	fields := strings.Fields(header)
	if len(fields) < 3 {
		return 0, 0
	}
	spec := strings.TrimPrefix(fields[2], "+")
	s, c, hasCount := strings.Cut(spec, ",")
	start, _ = strconv.Atoi(s)
	count = 1
	if hasCount {
		count, _ = strconv.Atoi(c)
	}
	return start, count
}
