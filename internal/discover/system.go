package discover

import (
	"os"
	"runtime"
)

// SystemEnv describes this computer: the home folder, the program folders, the drives and what is
// running now.
func SystemEnv() Env {
	return systemEnvOn(runtime.GOOS, func(p string) bool { _, err := os.Stat(p); return err == nil })
}

func systemEnvOn(goos string, exists func(string) bool) Env {
	home, _ := os.UserHomeDir()
	env := Env{Home: home}
	for _, name := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if v := os.Getenv(name); v != "" {
			env.ProgramFiles = append(env.ProgramFiles, v)
		}
	}
	if goos == "windows" {
		env.ProgramFiles = append(env.ProgramFiles, `C:\Program Files (x86)`, `C:\Program Files`)
		env.Roots = driveRoots(exists)
	}
	env.Running, env.Prefixes = runningOn(goos, "/proc")
	return env
}

// driveRoots lists the Windows drives that exist ("C:\" to "Z:\").
func driveRoots(exists func(string) bool) []string {
	var out []string
	for c := 'C'; c <= 'Z'; c++ {
		if root := string(c) + `:\`; exists(root) {
			out = append(out, root)
		}
	}
	return out
}
