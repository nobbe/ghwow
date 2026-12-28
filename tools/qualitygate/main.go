// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

// Command qualitygate is the pre-commit quality gate, modeled on
// SonarQube's "new code" quality gate. For the staged Go files it checks:
//
//   - file size: at most -max-file-lines lines; files already over the
//     limit may shrink or stay, never grow
//   - readability: touched functions at most -max-complexity cognitive
//     complexity; functions already over it may not get worse
//   - coverage: at least -min-coverage percent of the changed statements
//     in each file covered by the package's own tests
//
// Test files, generated files, vendor/ and testdata/ are exempt. Files
// excluded by build constraints on this OS are reported, not measured.
// Measurement uses the working tree (what the tests actually run against).
//
// Bypass for a genuine exception: git commit --no-verify.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/build"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// emptyTree is git's well-known empty tree, the diff base before the
// first commit.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

func main() {
	os.Exit(cli(os.Args[1:], ".", os.Stdout))
}

// cli runs the gate for the repository containing dir and returns the
// exit code: 0 pass, 1 gate failed, 2 usage or environment error.
func cli(args []string, dir string, out io.Writer) int {
	lim, err := parseLimits(args)
	if err != nil {
		return 2
	}
	root, err := gitOut(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintln(out, "qualitygate: not in a git repository")
		return 2
	}
	report, ok := run(strings.TrimSpace(root), lim)
	fmt.Fprint(out, report)
	if !ok {
		return 1
	}
	return 0
}

func parseLimits(args []string) (limits, error) {
	fs := flag.NewFlagSet("qualitygate", flag.ContinueOnError)
	lim := limits{}
	fs.IntVar(&lim.maxFileLines, "max-file-lines", 800, "maximum lines per non-test Go file")
	fs.IntVar(&lim.maxComplexity, "max-complexity", 15, "maximum cognitive complexity per function")
	fs.Float64Var(&lim.minCoverage, "min-coverage", 85, "minimum coverage of changed statements, percent")
	err := fs.Parse(args)
	return lim, err
}

type result struct {
	failures, notes []string
}

func (r *result) fail(msg string) {
	if msg != "" {
		r.failures = append(r.failures, msg)
	}
}

func (r *result) String() string {
	var b strings.Builder
	for _, n := range r.notes {
		b.WriteString("  note: " + n + "\n")
	}
	if len(r.failures) == 0 {
		return b.String()
	}
	b.WriteString("Quality gate FAILED:\n")
	for _, f := range r.failures {
		b.WriteString("  " + f + "\n")
	}
	b.WriteString("Fix the findings, or bypass a genuine exception with: git commit --no-verify\n")
	return b.String()
}

// run checks the files staged in the repository at root.
func run(root string, lim limits) (string, bool) {
	r := &result{}
	out, err := gitOut(root, "diff", "--cached", "--name-only", "--diff-filter=AMR", "--", "*.go")
	if err != nil {
		r.fail("git diff --cached: " + err.Error())
		return r.String(), false
	}
	files := strings.Fields(out)
	if len(files) == 0 {
		return "", true
	}
	base := "HEAD"
	if _, err := gitOut(root, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		base = emptyTree
	}
	diff, err := gitOut(root, append([]string{"diff", base, "-U0", "--no-color", "--"}, files...)...)
	if err != nil {
		r.fail("git diff: " + err.Error())
		return r.String(), false
	}
	added := parseAddedLines(diff)

	// Per module: every package with a staged file gets its tests run (so
	// a broken test fails the gate), but only non-test files are measured.
	tests := map[string]*moduleRun{}
	for _, f := range files {
		measure := checkFile(root, base, f, added[f], lim, r)
		if !measure && !strings.HasSuffix(f, "_test.go") {
			continue
		}
		full := filepath.Join(root, f)
		mod := moduleRoot(root, filepath.Dir(full))
		if tests[mod] == nil {
			tests[mod] = &moduleRun{pkgs: map[string]bool{}}
		}
		rel, _ := filepath.Rel(mod, filepath.Dir(full))
		tests[mod].pkgs["./"+filepath.ToSlash(rel)] = true
		if measure {
			tests[mod].measure = append(tests[mod].measure, f)
		}
	}
	mods := make([]string, 0, len(tests))
	for m := range tests {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	for _, m := range mods {
		checkCoverageFor(root, m, tests[m], added, lim, r)
	}
	return r.String(), len(r.failures) == 0
}

// moduleRun is the test run for one module: the packages to test and the
// files whose changed statements to measure.
type moduleRun struct {
	pkgs    map[string]bool
	measure []string
}

// checkFile runs the size and complexity checks on one staged file and
// reports whether its coverage should be measured.
func checkFile(root, base, f string, changed lineSet, lim limits, r *result) bool {
	if strings.HasSuffix(f, "_test.go") || strings.Contains("/"+f, "/vendor/") || strings.Contains("/"+f, "/testdata/") {
		return false
	}
	src, err := os.ReadFile(filepath.Join(root, f))
	if err != nil || isGenerated(src) {
		return false
	}
	old, oldErr := gitOut(root, "show", base+":"+f)
	r.fail(checkFileSize(f, codeLines([]byte(old)), codeLines(src), oldErr != nil, lim))

	cur, err := parseFuncs(f, src)
	if err != nil {
		r.fail(fmt.Sprintf("%s: does not parse: %v", f, err))
		return false
	}
	prev, _ := parseFuncs(f, []byte(old))
	r.failures = append(r.failures, checkComplexity(f, prev, cur, changed, lim)...)

	full := filepath.Join(root, f)
	if match, err := build.Default.MatchFile(filepath.Dir(full), filepath.Base(full)); err != nil || !match {
		r.notes = append(r.notes, fmt.Sprintf("%s: excluded by build constraints on %s/%s, coverage not measured", f, build.Default.GOOS, build.Default.GOARCH))
		return false
	}
	return true
}

// checkCoverageFor runs the tests of run's packages (all in the module at
// mod) with a coverage profile and checks each measured file's changed
// statements.
func checkCoverageFor(root, mod string, run *moduleRun, added map[string]lineSet, lim limits, r *result) {
	modPath := modulePath(mod)
	args := []string{"test", "-coverprofile", ""}
	for p := range run.pkgs {
		args = append(args, p)
	}
	sort.Strings(args[3:])

	prof, err := os.CreateTemp("", "qualitygate-*.out")
	if err != nil {
		r.fail("coverage profile: " + err.Error())
		return
	}
	prof.Close()
	defer os.Remove(prof.Name())
	args[2] = prof.Name()

	cmd := exec.Command("go", args...)
	cmd.Dir = mod
	cmd.Env = envWithoutGit()
	if out, err := cmd.CombinedOutput(); err != nil {
		r.fail(fmt.Sprintf("tests failed in %s:\n%s", mod, lastLines(string(out), 30)))
		return
	}
	pf, err := os.Open(prof.Name())
	if err != nil {
		r.fail("coverage profile: " + err.Error())
		return
	}
	defer pf.Close()
	blocks, err := parseProfile(pf)
	if err != nil {
		r.fail("coverage profile: " + err.Error())
		return
	}
	for _, f := range run.measure {
		rel, _ := filepath.Rel(mod, filepath.Join(root, f))
		covered, total := newCodeCoverage(blocks[modPath+"/"+filepath.ToSlash(rel)], added[f])
		r.fail(checkCoverage(f, covered, total, lim))
	}
}

// moduleRoot walks up from dir to the nearest go.mod, not above root.
func moduleRoot(root, dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		if d == root || d == filepath.Dir(d) {
			return root
		}
	}
}

// modulePath reads the module path from mod/go.mod.
func modulePath(mod string) string {
	data, _ := os.ReadFile(filepath.Join(mod, "go.mod"))
	for _, l := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}

func countLines(src []byte) int {
	n := bytes.Count(src, []byte("\n"))
	if len(src) > 0 && src[len(src)-1] != '\n' {
		n++
	}
	return n
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return "    " + strings.Join(lines, "\n    ")
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}
