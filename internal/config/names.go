package config

import (
	"os"
	"path/filepath"
	"strings"
)

// ClientName derives a client's name from its AddOns folder:
// .../_classic_era_/Interface/AddOns -> classic_era.
func ClientName(addonsDir string) string {
	n := filepath.Base(filepath.Dir(filepath.Dir(filepath.Clean(addonsDir))))
	if strings.HasPrefix(n, "_") && strings.HasSuffix(n, "_") && len(n) > 1 {
		return strings.Trim(n, "_")
	}
	return n
}

// PrefixName derives a prefix's name from a path inside it:
// .../Games/battlenet/drive_c/... -> battlenet. A Proton "pfx" folder is skipped.
// A path with no usable folder name above drive_c gives "default".
func PrefixName(addonsDir string) string {
	parts := strings.Split(filepath.Clean(addonsDir), string(filepath.Separator))
	for i, p := range parts {
		if p != "drive_c" {
			continue
		}
		name := ""
		switch {
		case i > 1 && parts[i-1] == "pfx":
			name = parts[i-2]
		case i > 0:
			name = parts[i-1]
		}
		if name != "" {
			return name
		}
	}
	return "default"
}

// ExpandUser turns a leading ~ or ~/ into the home folder.
func ExpandUser(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(home, p[1:])
}
