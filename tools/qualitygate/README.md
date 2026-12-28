# qualitygate

Pre-commit quality gate modeled on SonarQube's "new code" quality gate.
Run from `.githooks/pre-commit` as `go run ./tools/qualitygate`; it checks
the staged Go files:

| Check | Rule | Default |
|-------|------|---------|
| File size | non-test file at most N code lines (blank lines and comment-only lines such as licence headers are not counted); a file already over may shrink or stay, never grow | 800 (`-max-file-lines`) |
| Readability | touched functions at most N cognitive complexity (SonarSource's metric, as in gocognit); a function already over may not get worse | 15 (`-max-complexity`) |
| Coverage | at least N% of the *changed* statements in each file covered by its package's tests; tests of every package with a staged file must pass | 85 (`-min-coverage`) |

Coverage is measured on changed lines, not whole files - the SonarQube
"coverage on new code" rule. Whole-file coverage would block every change
to a large legacy file regardless of how well the change itself is tested.

Exempt: `_test.go`, generated files (`// Code generated ... DO NOT EDIT.`),
`vendor/`, `testdata/`. Files excluded by build constraints on the
committing machine (e.g. `_windows.go` on Linux) are listed as notes, not
measured. Measurement runs against the working tree, which is what the
tests compile.

Bypass a genuine exception with `git commit --no-verify`.

This tool is copied verbatim into allodswg, allodweb, allodlicense and
allodvrm (`tools/qualitygate`); keep the copies identical.

Licence: MIT, see `LICENSE` in this directory. The copy in ghwow carries MIT headers; the
copies in the other repositories keep their own.
