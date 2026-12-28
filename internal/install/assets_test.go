package install

import (
	"testing"

	"ghwow/internal/github"
)

func rel(names ...string) github.Release {
	r := github.Release{TagName: "v1"}
	for i, n := range names {
		r.Assets = append(r.Assets, github.Asset{ID: int64(i + 1), Name: n})
	}
	return r
}

func TestPickAsset(t *testing.T) {
	cases := []struct {
		name            string
		rel             github.Release
		pattern, flavor string
		want            int64 // asset ID, 0 = none
	}{
		{"single zip", rel("src.tar.gz", "Addon.zip"), "", "forever", 2},
		{"extension in capitals", rel("Addon.ZIP"), "", "", 1},
		{"no zip", rel("Addon.tar.gz", "notes.txt"), "", "forever", 0},
		{"no assets", rel(), "", "", 0},
		{"flavor preferred", rel("A-retail.zip", "A-classic_era.zip", "A-forever.zip"), "", "forever", 3},
		{"flavor with dash", rel("A-retail.zip", "A-classic-era.zip"), "", "classic_era", 2},
		{"no flavor match takes the first", rel("A-retail.zip", "A-mists.zip"), "", "forever", 1},
		{"pattern", rel("A-retail.zip", "A-forever.zip"), `forever`, "", 2},
		{"pattern beats flavor", rel("A-forever.zip", "A-retail.zip"), `retail`, "forever", 2},
		{"pattern with no hit", rel("A.zip"), `^B`, "", 0},
		{"pattern is case-sensitive", rel("A-Forever.zip"), `forever`, "", 0},
	}
	for _, tc := range cases {
		a, err := PickAsset(tc.rel, tc.pattern, tc.flavor)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		var got int64
		if a != nil {
			got = a.ID
		}
		if got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
	if _, err := PickAsset(rel("A.zip"), "(", ""); err == nil {
		t.Error("a pattern that is not a regex should fail")
	}
}

func TestShort(t *testing.T) {
	sha := "c51fa8839565fc5312760536c443c3d1933bc17f"
	for in, want := range map[string]string{"": "-", sha: "c51fa88", "v8.1.9": "v8.1.9", sha[:39]: sha[:39], "C51FA8839565FC5312760536C443C3D1933BC17F": "C51FA8839565FC5312760536C443C3D1933BC17F"} {
		if got := Short(in); got != want {
			t.Errorf("Short(%q) = %q, want %q", in, got, want)
		}
	}
}
