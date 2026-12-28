package watch

import "os/exec"

// Snapshot lists the programs that run, with tasklist.
func Snapshot() ([]string, error) {
	out, err := exec.Command("tasklist", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return nil, err
	}
	return parseTasklist(string(out)), nil
}
