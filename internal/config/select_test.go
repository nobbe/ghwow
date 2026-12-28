package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sample() *Root {
	return &Root{Prefixes: []*Prefix{
		{Name: "battlenet", Clients: []*Client{{Name: "forever"}, {Name: "retail"}}},
		{Name: "steam", Clients: []*Client{{Name: "classic_era"}}},
	}}
}

func TestClientsSelection(t *testing.T) {
	r := sample()
	for _, tc := range []struct {
		sel  Selector
		want []string
	}{
		{Selector{}, []string{"battlenet/forever", "battlenet/retail", "steam/classic_era"}},
		{Selector{Prefix: "BATTLENET"}, []string{"battlenet/forever", "battlenet/retail"}},
		{Selector{Client: "Retail"}, []string{"battlenet/retail"}},
		{Selector{Prefix: "steam", Client: "classic_era"}, []string{"steam/classic_era"}},
	} {
		refs, err := r.Clients(tc.sel)
		if err != nil {
			t.Fatalf("%+v: %v", tc.sel, err)
		}
		var got []string
		for _, ref := range refs {
			got = append(got, ref.Key())
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%+v: got %v, want %v", tc.sel, got, tc.want)
		}
	}
	_, err := r.Clients(Selector{Prefix: "nope"})
	if err == nil || !strings.Contains(err.Error(), "--prefix nope --client *") || !strings.Contains(err.Error(), "steam/classic_era") {
		t.Fatalf("no match: %v", err)
	}
}

func TestOneClient(t *testing.T) {
	r := sample()
	ref, err := r.OneClient(Selector{Client: "retail"})
	if err != nil || ref.Key() != "battlenet/retail" {
		t.Fatalf("%v %v", ref, err)
	}
	if _, err := r.OneClient(Selector{}); err == nil || !strings.Contains(err.Error(), "several clients") {
		t.Fatalf("ambiguous: %v", err)
	}
	if _, err := r.OneClient(Selector{Prefix: "x"}); err == nil {
		t.Fatal("no match should fail")
	}
}

func TestOnePrefix(t *testing.T) {
	r := sample()
	if p, err := r.OnePrefix(Selector{Prefix: "Steam"}); err != nil || p.Name != "steam" {
		t.Fatalf("%v %v", p, err)
	}
	if _, err := r.OnePrefix(Selector{}); err == nil || !strings.Contains(err.Error(), "several prefixes") {
		t.Fatalf("ambiguous: %v", err)
	}
	if _, err := r.OnePrefix(Selector{Prefix: "x"}); err == nil || !strings.Contains(err.Error(), `"x"`) {
		t.Fatalf("unknown: %v", err)
	}
	one := &Root{Prefixes: r.Prefixes[:1]}
	if p, err := one.OnePrefix(Selector{}); err != nil || p.Name != "battlenet" {
		t.Fatalf("a single prefix needs no flag: %v %v", p, err)
	}
}

func TestSelectorFromEnvAndPaths(t *testing.T) {
	t.Setenv("GHWOW_PREFIX", "p")
	t.Setenv("GHWOW_CLIENT", "c")
	if s := SelectorFromEnv(); s.Prefix != "p" || s.Client != "c" {
		t.Fatalf("%+v", s)
	}
	t.Setenv("GHWOW_CONFIG", "")
	t.Setenv("WOW_ADDONS_CONFIG", "/old/addons.toml")
	t.Setenv("GHWOW_STATE", "/new/state.json")
	t.Setenv("WOW_ADDONS_STATE", "/old/state.json")
	p, err := DefaultPaths()
	if err != nil || p.Config != "/old/addons.toml" || p.State != "/new/state.json" {
		t.Fatalf("%+v %v", p, err)
	}
	t.Setenv("WOW_ADDONS_CONFIG", "")
	t.Setenv("GHWOW_STATE", "")
	t.Setenv("WOW_ADDONS_STATE", "")
	t.Setenv("HOME", "/h")
	p, err = DefaultPaths()
	if err != nil || p.Config != filepath.Join("/h", ".config/ghwow/addons.toml") || p.State != filepath.Join("/h", ".local/share/ghwow/state.json") {
		t.Fatalf("defaults: %+v %v", p, err)
	}
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if _, err := DefaultPaths(); err == nil {
		t.Fatal("no home folder and nothing set should fail")
	}
	t.Setenv("GHWOW_CONFIG", "/c")
	t.Setenv("GHWOW_STATE", "/s")
	if _, err := DefaultPaths(); err == nil {
		t.Fatal("the cache folder needs a home unless it is set too")
	}
	t.Setenv("GHWOW_CACHE", "/k")
	if p, err := DefaultPaths(); err != nil || p.Config != "/c" || p.State != "/s" || p.Cache != "/k" {
		t.Fatalf("all set needs no home: %+v %v", p, err)
	}
}

func TestNames(t *testing.T) {
	for dir, want := range map[string]string{
		"/g/battlenet/drive_c/Program Files (x86)/World of Warcraft/_classic_era_/Interface/AddOns": "classic_era",
		"/x/Retail/Interface/AddOns": "Retail",
		"/x/_/Interface/AddOns":      "_",
	} {
		if got := ClientName(dir); got != want {
			t.Errorf("ClientName(%q) = %q, want %q", dir, got, want)
		}
	}
	for dir, want := range map[string]string{
		"/g/battlenet/drive_c/Program Files/WoW": "battlenet",
		"/g/steam/pfx/drive_c/Program Files/WoW": "steam",
		"/pfx/drive_c/x":                         "default",
		"/drive_c/x":                             "default",
		"drive_c/x":                              "default",
		"/no/wine/here":                          "default",
		"/g/a/drive_c/b/drive_c/c":               "a",
		"/a/pfx/drive_c":                         "a",
	} {
		if got := PrefixName(dir); got != want {
			t.Errorf("PrefixName(%q) = %q, want %q", dir, got, want)
		}
	}
	t.Setenv("HOME", "/h")
	for in, want := range map[string]string{"~": "/h", "~/a": "/h/a", "/a": "/a", "~x/a": "~x/a", "a~": "a~"} {
		if got := ExpandUser(in); got != want {
			t.Errorf("ExpandUser(%q) = %q, want %q", in, got, want)
		}
	}
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if got := ExpandUser("~/a"); got != "~/a" {
		t.Errorf("without a home folder ~ stays: %q", got)
	}
	_ = os.Getenv
}

func TestCacheFolder(t *testing.T) {
	for _, k := range []string{"GHWOW_CONFIG", "WOW_ADDONS_CONFIG", "GHWOW_STATE", "WOW_ADDONS_STATE", "GHWOW_CACHE", "WOW_ADDONS_CACHE"} {
		t.Setenv(k, "")
	}
	t.Setenv("HOME", "/h")
	t.Setenv("XDG_CACHE_HOME", "")
	if p, _ := DefaultPaths(); p.Cache != "/h/.cache/ghwow" {
		t.Fatalf("%q", p.Cache)
	}
	t.Setenv("XDG_CACHE_HOME", "/x")
	if p, _ := DefaultPaths(); p.Cache != "/x/ghwow" {
		t.Fatalf("%q", p.Cache)
	}
	t.Setenv("WOW_ADDONS_CACHE", "/old")
	if p, _ := DefaultPaths(); p.Cache != "/old" {
		t.Fatalf("the old name still works: %q", p.Cache)
	}
}
