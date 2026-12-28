// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"bytes"
	"fmt"
)

// limits are the quality gate thresholds.
type limits struct {
	maxFileLines  int
	maxComplexity int
	minCoverage   float64
}

// checkFileSize fails a new file over the limit, an existing file that
// crosses it, and a file already over it that grows (ratchet: legacy
// files may shrink or stay, never grow).
func checkFileSize(path string, oldLines, newLines int, isNew bool, lim limits) string {
	if newLines <= lim.maxFileLines {
		return ""
	}
	if isNew || oldLines <= lim.maxFileLines {
		return fmt.Sprintf("%s: %d code lines, limit %d - split it", path, newLines, lim.maxFileLines)
	}
	if newLines > oldLines {
		return fmt.Sprintf("%s: grew from %d to %d code lines, already over the %d limit - it may shrink, not grow", path, oldLines, newLines, lim.maxFileLines)
	}
	return ""
}

// checkComplexity reports touched functions over the cognitive complexity
// limit that are new, crossed the limit, or got more complex (ratchet).
func checkComplexity(path string, old, cur []funcInfo, changed lineSet, lim limits) []string {
	prev := map[string]int{}
	for _, f := range old {
		prev[f.name] = f.complexity
	}
	var msgs []string
	for _, f := range cur {
		if f.complexity <= lim.maxComplexity || !changed.overlaps(f.start, f.end) {
			continue
		}
		before, existed := prev[f.name]
		switch {
		case !existed || before <= lim.maxComplexity:
			msgs = append(msgs, fmt.Sprintf("%s:%d: func %s has cognitive complexity %d, limit %d", path, f.start, f.name, f.complexity, lim.maxComplexity))
		case f.complexity > before:
			msgs = append(msgs, fmt.Sprintf("%s:%d: func %s went from cognitive complexity %d to %d, already over the %d limit - it may drop, not grow", path, f.start, f.name, before, f.complexity, lim.maxComplexity))
		}
	}
	return msgs
}

// checkCoverage fails when covered/total new-code statements fall below
// the minimum. No coverable new code (comments, declarations) passes.
func checkCoverage(path string, covered, total int, lim limits) string {
	if total == 0 {
		return ""
	}
	pct := 100 * float64(covered) / float64(total)
	if pct+1e-9 >= lim.minCoverage {
		return ""
	}
	return fmt.Sprintf("%s: %.1f%% of changed statements covered (%d/%d), minimum %.0f%%", path, pct, covered, total, lim.minCoverage)
}

// isGenerated reports whether src carries the standard generated-code
// marker before its package clause.
func isGenerated(src []byte) bool {
	head, _, _ := bytes.Cut(src, []byte("\npackage "))
	return bytes.Contains(head, []byte("Code generated")) && bytes.Contains(head, []byte("DO NOT EDIT"))
}
