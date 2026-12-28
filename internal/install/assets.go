package install

import (
	"fmt"
	"regexp"
	"strings"

	"ghwow/internal/client"
	"ghwow/internal/github"
)

// PickAsset chooses the .zip of a release to install, or none. A pattern (the entry's `asset`)
// narrows the zips by name; without one, if there are several (a zip per client flavor), the one
// made for this client's flavor is preferred.
func PickAsset(rel github.Release, pattern, flavor string) (*github.Asset, error) {
	var zips []github.Asset
	for _, a := range rel.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".zip") {
			zips = append(zips, a)
		}
	}
	switch {
	case pattern != "":
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("asset %q is not a valid regex: %w", pattern, err)
		}
		var hit []github.Asset
		for _, a := range zips {
			if re.MatchString(a.Name) {
				hit = append(hit, a)
			}
		}
		zips = hit
	case len(zips) > 1:
		if own := ownFlavor(zips, flavor); len(own) > 0 {
			zips = own
		}
	}
	if len(zips) == 0 {
		return nil, nil
	}
	return &zips[0], nil
}

func ownFlavor(zips []github.Asset, flavor string) []github.Asset {
	var own []github.Asset
	for _, a := range zips {
		name := strings.ToLower(a.Name)
		for _, w := range client.FlavorWords(flavor) {
			if strings.Contains(name, w) {
				own = append(own, a)
				break
			}
		}
	}
	return own
}

// Short shortens a commit id to 7 characters and leaves anything else (a tag) alone. "-" is "none".
func Short(v string) string {
	if v == "" {
		return "-"
	}
	if len(v) == 40 && strings.Trim(v, "0123456789abcdef") == "" {
		return v[:7]
	}
	return v
}
