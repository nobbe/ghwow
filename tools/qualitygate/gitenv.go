// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"os"
	"strings"
)

// envWithoutGit is the environment minus GIT_*. A git hook sets GIT_DIR and
// GIT_INDEX_FILE, and a test that runs git with them writes to the real
// repository instead of its temporary one.
func envWithoutGit() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return env
}
