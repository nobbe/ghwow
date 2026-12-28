// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"path/filepath"
	"testing"
)

func TestRun_TestsDoNotInheritGitEnv(t *testing.T) {
	dir := tempRepo(t)
	write(t, dir, "pkg/a.go", "package pkg\n\nfunc One() int { return 1 }\n")
	write(t, dir, "pkg/a_test.go", "package pkg\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestOne(t *testing.T) {\n\tif One() != 1 || os.Getenv(\"GIT_DIR\") != \"\" {\n\t\tt.Fatal(\"GIT_DIR inherited\")\n\t}\n}\n")
	git(t, dir, "add", "-A")
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	t.Setenv("GIT_WORK_TREE", dir)

	if report, ok := run(dir, testLimits); !ok {
		t.Fatalf("gate failed:\n%s", report)
	}
}
