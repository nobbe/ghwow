package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustParse(t *testing.T, text string) *Root {
	t.Helper()
	r, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return r
}

// The Python tool wrote testdata/real.toml; writing it back must not change a byte.
func TestRoundTripIsByteIdentical(t *testing.T) {
	want, err := os.ReadFile("testdata/real.toml")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Load("testdata/real.toml")
	if err != nil {
		t.Fatal(err)
	}
	if got := Marshal(r); string(got) != string(want) {
		t.Fatalf("round trip differs:\n--- got\n%s\n--- want\n%s", got, want)
	}
	if len(r.Prefixes) != 1 || len(r.Prefixes[0].Addons) != 5 || r.Sync.Repo != "nobbe/ghwow-config" {
		t.Fatalf("unexpected content: %+v", r)
	}
	if h := r.Prefixes[0].Lutris.Hook; h == nil || !*h {
		t.Fatal("hook should be true")
	}
}

const full = `
[sync]
dir = "/tmp/sync"
branch = "main"
client_id = "Iv1.abc"

[[prefix]]
name = "steam"

[prefix.lutris]
hook = false
game = "wow-steam"
timeout = 12.5
releases_only = true

[[prefix.client]]
name = "retail"
addons_dir = "~/Games/steam/_retail_/Interface/AddOns"
interface = 110105

[[prefix.client]]
addons_dir = "/x/_classic_era_/Interface/AddOns"

[[prefix.addon]]
repo = "a/b"
mode = "release"
branch = "dev"
asset = "^b-.*\\.zip$"
name = "Bee Co"
all_modules = true
subdir = "one"

[[prefix.addon]]
repo = "A/B"
mode = "main"

[[prefix.addon]]
repo = "c/d"
mode = "main"
subdir = ["x/y", "z"]
`

func TestFullConfig(t *testing.T) {
	r := mustParse(t, full)
	p := r.Prefixes[0]
	if r.Sync.Dir != "/tmp/sync" || r.Sync.Branch != "main" || r.Sync.ClientID != "Iv1.abc" {
		t.Fatalf("sync: %+v", r.Sync)
	}
	if len(p.Addons) != 2 {
		t.Fatalf("a repeated repo (different case) should be dropped, got %d addons", len(p.Addons))
	}
	home, _ := os.UserHomeDir()
	if p.Clients[0].AddonsDir != filepath.Join(home, "Games/steam/_retail_/Interface/AddOns") {
		t.Fatalf("~ not expanded: %q", p.Clients[0].AddonsDir)
	}
	if p.Clients[1].Name != "classic_era" || *p.Clients[0].Interface != 110105 {
		t.Fatalf("clients: %+v %+v", p.Clients[0], p.Clients[1])
	}
	if *p.Lutris.Timeout != 12.5 || p.Lutris.Game != "wow-steam" || *p.Lutris.Hook || !*p.Lutris.ReleasesOnly {
		t.Fatalf("lutris: %+v", p.Lutris)
	}
	// writing and reading again must give the same thing
	again := mustParse(t, string(Marshal(r)))
	if string(Marshal(again)) != string(Marshal(r)) {
		t.Fatal("second round trip differs")
	}
}

func TestParseErrors(t *testing.T) {
	const client = "[[prefix.client]]\naddons_dir = \"/x/_a_/Interface/AddOns\"\n"
	cases := map[string]string{
		"not toml":           "[[prefix",
		"old format":         "[client]\naddons_dir = \"/x\"\n",
		"no prefix":          "[sync]\nrepo = \"a/b\"\n",
		"prefix no name":     "[[prefix]]\n" + client,
		"dup prefix":         "[[prefix]]\nname=\"A\"\n" + client + "[[prefix]]\nname=\"a\"\n" + client,
		"no client":          "[[prefix]]\nname=\"A\"\n",
		"no addons_dir":      "[[prefix]]\nname=\"A\"\n[[prefix.client]]\nname=\"x\"\n",
		"dup client":         "[[prefix]]\nname=\"A\"\n" + client + client,
		"bad interface":      "[[prefix]]\nname=\"A\"\n[[prefix.client]]\naddons_dir=\"/x\"\ninterface=\"1\"\n",
		"bad addon":          "[[prefix]]\nname=\"A\"\n" + client + "[[prefix.addon]]\nrepo=\"nope\"\nmode=\"main\"\n",
		"lutris key":         "[[prefix]]\nname=\"A\"\n" + client + "[prefix.lutris]\nfoo = 1\n",
		"lutris type":        "[[prefix]]\nname=\"A\"\n" + client + "[prefix.lutris]\nhook = \"yes\"\n",
		"lutris bool tm":     "[[prefix]]\nname=\"A\"\n" + client + "[prefix.lutris]\ntimeout = true\n",
		"lutris table":       "[[prefix]]\nname=\"A\"\n" + client + "prefix_lutris = 1\n[prefix]\n",
		"sync key":           "[sync]\nfoo = \"x\"\n[[prefix]]\nname=\"A\"\n" + client,
		"sync empty":         "[sync]\nrepo = \"\"\n[[prefix]]\nname=\"A\"\n" + client,
		"sync repo form":     "[sync]\nrepo = \"x\"\n[[prefix]]\nname=\"A\"\n" + client,
		"sync settings type": "[sync]\nrepo = \"a/b\"\nsettings = \"yes\"\n[[prefix]]\nname=\"A\"\n" + client,
		"sync both":          "[sync]\nrepo = \"a/b\"\ndir = \"/x\"\n[[prefix]]\nname=\"A\"\n" + client,
		"sync table":         "sync = 3\n[[prefix]]\nname=\"A\"\n" + client,
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestLutrisWrongKinds(t *testing.T) {
	for _, tc := range []struct {
		k string
		v any
	}{
		{"hook", 1}, {"releases_only", "x"}, {"game", 3}, {"timeout", "5"},
	} {
		if _, err := parseLutris(map[string]any{tc.k: tc.v}); err == nil {
			t.Errorf("%s=%v should fail", tc.k, tc.v)
		}
	}
	if _, err := parseLutris("x"); err == nil {
		t.Error("a non-table [lutris] should fail")
	}
	if l, err := parseLutris(map[string]any{"timeout": int64(60)}); err != nil || *l.Timeout != 60 {
		t.Errorf("integer timeout: %v %v", l, err)
	}
}

func TestParsePrefixAndAddonShapes(t *testing.T) {
	if _, err := parsePrefix("x"); err == nil {
		t.Error("a prefix that is not a table should fail")
	}
	if _, err := parseAddons("p", []any{"x"}); err == nil {
		t.Error("an addon that is not a table should fail")
	}
	if _, err := parseClient("p", "x"); err == nil {
		t.Error("a client that is not a table should fail")
	}
}

func TestLoadAndSaveFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "addons.toml")
	if _, err := Load(path); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}
	r := mustParse(t, full)
	if err := Save(path, r); err != nil {
		t.Fatal(err)
	}
	back, err := Load(path)
	if err != nil || string(Marshal(back)) != string(Marshal(r)) {
		t.Fatalf("load after save: %v", err)
	}
	if err := os.WriteFile(path, []byte("[[prefix"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("a parse error should name the file: %v", err)
	}
	if _, err := Load(dir); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("reading a folder is a plain error: %v", err)
	}
}

func TestQuote(t *testing.T) {
	cases := map[string]string{
		"plain": `"plain"`, `a"b\c`: `"a\"b\\c"`, "tab\t": `"tab\t"`, "å <&>": `"å <&>"`, "del\x7f": `"del\u007f"`,
	}
	for in, want := range cases {
		if got := quote(in); got != want {
			t.Errorf("quote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestMarshalOptionalFields(t *testing.T) {
	tr, f := true, false
	n := 60.0
	r := &Root{Prefixes: []*Prefix{{Name: "p", Lutris: Lutris{Hook: &tr, Timeout: &n, ReleasesOnly: &f},
		Clients: []*Client{{Name: "c", AddonsDir: "/d"}}}}}
	out := string(Marshal(r))
	for _, want := range []string{"hook = true", "timeout = 60\n", "releases_only = false"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "[sync]") || strings.Contains(out, "interface") {
		t.Errorf("unset parts must not be written:\n%s", out)
	}
}

func TestFindAndRemoveAddon(t *testing.T) {
	p := &Prefix{Addons: []Addon{{Repo: "a/Gargul", Mode: "main"}, {Repo: "b/DBM-Vanilla", Mode: "main"}, {Repo: "c/other", Mode: "main"}}}
	for name, want := range map[string]int{"a/gargul": 0, "GARGUL": 0, "dbm-vanilla": 1, "B/DBM-Vanilla": 1, "c/other": 2} {
		if i, err := p.FindAddon(name); err != nil || i != want {
			t.Errorf("%s: %d %v, want %d", name, i, err, want)
		}
	}
	if _, err := p.FindAddon("x/gargul"); err == nil || !strings.Contains(err.Error(), "not in config") {
		t.Fatalf("%v", err)
	}
	p.RemoveAddon(1)
	if len(p.Addons) != 2 || p.Addons[1].Repo != "c/other" {
		t.Fatalf("%+v", p.Addons)
	}
	p.RemoveAddon(0)
	p.RemoveAddon(0)
	if len(p.Addons) != 0 {
		t.Fatal("empty")
	}
}

func TestSyncSettingsSwitch(t *testing.T) {
	const client = "[[prefix.client]]\nname=\"c\"\naddons_dir=\"/x\"\n"
	for text, want := range map[string]bool{
		"[sync]\nrepo = \"a/b\"\n[[prefix]]\nname=\"A\"\n" + client:                   true, // not set: on
		"[sync]\nrepo = \"a/b\"\nsettings = true\n[[prefix]]\nname=\"A\"\n" + client:  true,
		"[sync]\nrepo = \"a/b\"\nsettings = false\n[[prefix]]\nname=\"A\"\n" + client: false,
	} {
		root, err := Parse([]byte(text))
		if err != nil || root.Sync.SyncsSettings() != want {
			t.Fatalf("%q: %v %v", text, root.Sync, err)
		}
		again, err := Parse(Marshal(root))
		if err != nil || again.Sync.SyncsSettings() != want || (root.Sync.Settings == nil) != (again.Sync.Settings == nil) {
			t.Fatalf("a round trip keeps it: %v %v", again.Sync, err)
		}
	}
	root, _ := Parse([]byte("[sync]\nrepo = \"a/b\"\nsettings = false\n[[prefix]]\nname=\"A\"\n" + client))
	if !strings.Contains(string(Marshal(root)), "settings = false\n") {
		t.Fatal("written")
	}
}

func TestSyncOfAndErrEmpty(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.toml")
	os.WriteFile(p, []byte("[sync]\nrepo = \"a/b\"\n"), 0o644)
	if SyncOf(p).Repo != "a/b" {
		t.Error("the sync section was not read")
	}
	if _, err := Load(p); !errors.Is(err, ErrEmpty) {
		t.Errorf("no prefix: %v", err)
	}
	os.WriteFile(p, []byte("[[prefix]]\nname = \"p\"\n"), 0o644)
	if _, err := Load(p); !errors.Is(err, ErrEmpty) {
		t.Errorf("no client: %v", err)
	}
	if (SyncOf(filepath.Join(dir, "missing")) != Sync{}) {
		t.Error("a missing file has no sync")
	}
	os.WriteFile(p, []byte("not [ toml"), 0o644)
	if (SyncOf(p) != Sync{}) {
		t.Error("a broken file has no sync")
	}
}

func TestAddClient(t *testing.T) {
	root := &Root{}
	if err := AddClient(root, "bnet", &Client{Name: "retail", AddonsDir: "/a"}); err != nil || len(root.Prefixes) != 1 {
		t.Fatalf("%v %+v", err, root)
	}
	// another client in the same prefix (the name of the prefix is not case sensitive)
	if err := AddClient(root, "BNET", &Client{Name: "forever", AddonsDir: "/b"}); err != nil || len(root.Prefixes) != 1 || len(root.Prefixes[0].Clients) != 2 {
		t.Fatalf("%v %+v", err, root.Prefixes[0])
	}
	if err := AddClient(root, "bnet", &Client{Name: "other", AddonsDir: "/a"}); err == nil || !strings.Contains(err.Error(), "already configured") {
		t.Errorf("the same folder twice: %v", err)
	}
	if err := AddClient(root, "bnet", &Client{Name: "Retail", AddonsDir: "/c"}); err == nil || !strings.Contains(err.Error(), "already has a client named") {
		t.Errorf("the same name twice: %v", err)
	}
	if err := AddClient(root, "other", &Client{Name: "retail", AddonsDir: "/d"}); err != nil || len(root.Prefixes) != 2 {
		t.Errorf("a new prefix: %v", err)
	}
}

func TestSyncNameOfAPrefixIsKeptAndChecked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "addons.toml")
	text := "[[prefix]]\nname = \"default\"\nsync_name = \"battlenet\"\n\n[[prefix.client]]\nname = \"retail\"\naddons_dir = \"/g/_retail_/Interface/AddOns\"\n"
	os.WriteFile(path, []byte(text), 0o644)
	root, err := Load(path)
	if err != nil || root.Prefixes[0].SyncKey() != "battlenet" || root.Prefixes[0].Name != "default" {
		t.Fatalf("%v", err)
	}
	if err := Save(path, root); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `sync_name = "battlenet"`) {
		t.Errorf("%s", b)
	}
	if (&Prefix{Name: "x"}).SyncKey() != "x" {
		t.Error("without a sync name, the name is used")
	}
	for _, bad := range []string{"../x", "a/b", ".hidden", ""} {
		os.WriteFile(path, []byte(strings.Replace(text, "battlenet", bad, 1)), 0o644)
		if _, err := Load(path); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
