package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestCleanEntryAccepts(t *testing.T) {
	got, err := CleanEntry(map[string]any{
		"repo": "o/n", "mode": "release", "branch": "feat/x-1.2", "asset": `^n-\d+\.zip$`,
		"name": "My Addon_1.0", "subdir": []any{"a", "b/c"}, "all_modules": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Addon{Repo: "o/n", Mode: "release", Branch: "feat/x-1.2", Asset: `^n-\d+\.zip$`, Name: "My Addon_1.0",
		Subdir: []string{"a", "b/c"}, AllModules: true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if one, err := CleanEntry(map[string]any{"repo": "o/n", "mode": "main", "subdir": "d"}); err != nil || !reflect.DeepEqual(one.Subdir, []string{"d"}) {
		t.Fatalf("a single subdir string: %+v %v", one, err)
	}
	if sl, err := CleanEntry(map[string]any{"repo": "o/n", "mode": "main", "subdir": []string{"d", "e"}}); err != nil || len(sl.Subdir) != 2 {
		t.Fatalf("a string slice: %+v %v", sl, err)
	}
	if f, err := CleanEntry(map[string]any{"repo": "o/n", "mode": "main", "all_modules": false}); err != nil || f.AllModules {
		t.Fatalf("all_modules=false: %+v %v", f, err)
	}
}

func TestCleanEntryRejects(t *testing.T) {
	base := func(k string, v any) map[string]any {
		return map[string]any{"repo": "o/n", "mode": "main", k: v}
	}
	cases := map[string]map[string]any{
		"unknown key":    base("evil", 1),
		"no repo":        {"mode": "main"},
		"repo shape":     {"repo": "o/n/x", "mode": "main"},
		"repo not str":   {"repo": 3, "mode": "main"},
		"no mode":        {"repo": "o/n"},
		"mode value":     {"repo": "o/n", "mode": "tag"},
		"branch dots":    base("branch", "a..b"),
		"branch start":   base("branch", "-x"),
		"branch type":    base("branch", 1),
		"asset type":     base("asset", 1),
		"asset regex":    base("asset", "("),
		"name chars":     base("name", "../x"),
		"name type":      base("name", 1),
		"subdir abs":     base("subdir", "/etc"),
		"subdir dotdot":  base("subdir", "a/../b"),
		"subdir slash":   base("subdir", "a\\b"),
		"subdir empty":   base("subdir", ""),
		"subdir double":  base("subdir", "a//b"),
		"subdir dot":     base("subdir", "./a"),
		"subdir item":    base("subdir", []any{1}),
		"all_modules ty": base("all_modules", "yes"),
	}
	for name, raw := range cases {
		if _, err := CleanEntry(raw); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	_, err := CleanEntry(base("zeta", 1))
	if err == nil || !strings.Contains(err.Error(), "zeta") {
		t.Fatalf("the error should name the key: %v", err)
	}
}

func TestValidRepo(t *testing.T) {
	for s, want := range map[string]bool{"a/b": true, "a-b/c.d_e": true, "-a/b": true, "a/b/c": false, "a": false, "": false, "a b/c": false, ".a/b": false} {
		if ValidRepo(s) != want {
			t.Errorf("ValidRepo(%q) != %v", s, want)
		}
	}
}
