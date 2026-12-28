package watch

import "ghwow/internal/quiet"

// Snapshot lists the programs that run, with tasklist.
func Snapshot() ([]string, error) {
	out, err := quiet.Command("tasklist", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return nil, err
	}
	return parseTasklist(string(out)), nil
}
