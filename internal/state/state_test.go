package state

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/prefs"
)

func copyFixture(t *testing.T) *Store {
	t.Helper()
	data, err := os.ReadFile("testdata/real.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "d", "state.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return New(path)
}

func fileText(t *testing.T, s *Store) string {
	t.Helper()
	b, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The Python tool wrote testdata/real.json; saving what was read must not change a byte.
func TestRoundTripIsByteIdentical(t *testing.T) {
	s := copyFixture(t)
	want := fileText(t, s)
	entries, err := s.Client("battlenet/forever")
	if err != nil || len(entries) != 5 {
		t.Fatalf("client: %v, %d entries", err, len(entries))
	}
	if e := entries["papa-smurf/Gargul"]; e.Version != "v8.1.9" || e.Mode != "release" || len(e.Folders) != 2 {
		t.Fatalf("entry: %+v", e)
	}
	if err := s.SaveClient("battlenet/forever", entries); err != nil {
		t.Fatal(err)
	}
	base, err := s.SyncBase("battlenet")
	if err != nil || len(base) != 5 || base[0].Subdir[0] != "OneForAll" {
		t.Fatalf("sync base: %v %+v", err, base)
	}
	if err := s.SaveSyncBase("battlenet", base); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, s); got != want {
		t.Fatalf("round trip differs:\n--- got\n%s\n--- want\n%s", got, want)
	}
}

func TestMissingFileIsEmpty(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "none", "state.json"))
	if e, err := s.Client("a/b"); err != nil || len(e) != 0 {
		t.Fatalf("%v %v", e, err)
	}
	if b, err := s.SyncBase("a"); err != nil || len(b) != 0 {
		t.Fatalf("%v %v", b, err)
	}
	if err := s.SaveClient("a/b", nil); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, s); got != "{\n  \"clients\": {\n    \"a/b\": {}\n  }\n}" {
		t.Fatalf("file: %q", got)
	}
}

func TestSaveKeepsEverythingElse(t *testing.T) {
	s := copyFixture(t)
	other := `{"clients":{"x/y":{"r/r":{"folders":["F"],"mode":"main","version":"1","future":{"a":[1,2]}}}},"sync":{"x":[]},"newthing":true}`
	if err := os.WriteFile(s.Path(), []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveClient("a/b", map[string]Entry{"o/n": {Version: "2", Mode: "release", Folders: []string{"N"}}}); err != nil {
		t.Fatal(err)
	}
	text := fileText(t, s)
	for _, want := range []string{`"newthing": true`, `"future": {`, `"x/y"`, `"a/b"`, `"sync"`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	e, err := s.Client("x/y")
	var compact bytes.Buffer
	if err == nil {
		err = json.Compact(&compact, e["r/r"].Extra["future"])
	}
	if err != nil || compact.String() != `{"a":[1,2]}` {
		t.Fatalf("extras should survive a read: %v %+v", err, e)
	}
}

func TestEntryForms(t *testing.T) {
	inc, err := json.Marshal(Entry{Incompatible: "9.9", Mode: "release"})
	if err != nil || string(inc) != `{"folders":[],"incompatible":"9.9","mode":"release"}` {
		t.Fatalf("%s %v", inc, err)
	}
	var back Entry
	if err := json.Unmarshal(inc, &back); err != nil || back.Incompatible != "9.9" || back.Version != "" {
		t.Fatalf("%+v %v", back, err)
	}
	withExtra := Entry{Version: "1", Mode: "main", Extra: map[string]json.RawMessage{"x": json.RawMessage(`1`), "mode": json.RawMessage(`"evil"`)}}
	b, _ := json.Marshal(withExtra)
	if string(b) != `{"folders":[],"mode":"main","version":"1","x":1}` {
		t.Fatalf("an extra must not override a known key: %s", b)
	}
	for _, bad := range []string{`[]`, `{"folders":"x"}`, `{"version":1}`} {
		if err := json.Unmarshal([]byte(bad), &back); err == nil {
			t.Errorf("%s should fail", bad)
		}
	}
	s := New(filepath.Join(t.TempDir(), "state.json"))
	if err := s.SaveClient("a/b", map[string]Entry{"o/n": {Mode: "main", Folders: []string{"A<B>&C"}}}); err != nil {
		t.Fatal(err)
	}
	if text := fileText(t, s); !strings.Contains(text, "A<B>&C") {
		t.Fatalf("< > & should stay as they are: %s", text)
	}
}

func TestBrokenFiles(t *testing.T) {
	for name, text := range map[string]string{
		"not json":      "{",
		"empty":         "",
		"clients array": `{"clients":[]}`,
		"client number": `{"clients":{"a/b":3}}`,
		"sync array":    `{"sync":[]}`,
		"sync number":   `{"sync":{"p":3}}`,
		"entry wrong":   `{"clients":{"a/b":{"o/n":{"folders":3}}}}`,
	} {
		ops := []func(*Store) error{
			func(s *Store) error { _, err := s.Client("a/b"); return err },
			func(s *Store) error { _, err := s.SyncBase("p"); return err },
			func(s *Store) error { return s.SaveClient("a/b", nil) },
			func(s *Store) error { return s.SaveSyncBase("p", nil) },
		}
		failed := 0
		for i, op := range ops {
			s := New(filepath.Join(t.TempDir(), "state.json"))
			if err := os.WriteFile(s.Path(), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			if op(s) == nil {
				continue
			}
			failed++
			if got := fileText(t, s); got != text {
				t.Errorf("%s, op %d: a failed save must leave the file alone, now %q", name, i, got)
			}
		}
		if failed == 0 {
			t.Errorf("%s: nothing failed", name)
		}
	}
}

func TestNullFileAndUnreadable(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "state.json"))
	if err := os.WriteFile(s.Path(), []byte("null"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveClient("a/b", nil); err != nil {
		t.Fatalf("null counts as empty: %v", err)
	}
	dir := New(t.TempDir())
	if _, err := dir.Client("a/b"); err == nil {
		t.Fatal("a folder cannot be read as the state file")
	}
}

func TestConcurrentSavesLoseNothing(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "state.json"))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := Key("p", string(rune('a'+i)))
			if err := s.SaveClient(key, map[string]Entry{"o/n": {Mode: "main", Version: "v"}}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < 20; i++ {
		if e, err := s.Client(Key("p", string(rune('a'+i)))); err != nil || len(e) != 1 {
			t.Fatalf("client %d: %v %v", i, e, err)
		}
	}
}

func TestByRepo(t *testing.T) {
	m := ByRepo([]config.Addon{{Repo: "A/B", Mode: "main"}, {Repo: "c/d", Mode: "release"}})
	if m["a/b"].Mode != "main" || len(m) != 2 {
		t.Fatalf("%+v", m)
	}
}

func TestSettingsBaseRoundTripKeepsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := New(path)
	if b, err := s.SettingsBase("p/forever"); err != nil || len(b) != 0 {
		t.Fatalf("%v %v", b, err)
	}
	if err := s.SaveClient("p/forever", map[string]Entry{"o/a": {Version: "v1", Folders: []string{"A"}, Mode: "release"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettingsBase("p/forever", map[string]string{"account/A.lua": "abc"}); err != nil {
		t.Fatal(err)
	}
	s.SaveSettingsBase("p/classic", nil)
	got, err := New(path).SettingsBase("p/forever")
	if err != nil || got["account/A.lua"] != "abc" {
		t.Fatalf("%v %v", got, err)
	}
	if c, _ := s.Client("p/forever"); c["o/a"].Version != "v1" {
		t.Fatal("the rest of the file is kept")
	}
	os.WriteFile(path, []byte(`{"settings":{"p/forever":"nope"}}`), 0o644)
	if _, err := s.SettingsBase("p/forever"); err == nil {
		t.Fatal("a damaged section")
	}
	os.WriteFile(path, []byte(`{"settings":5}`), 0o644)
	if _, err := s.SettingsBase("x"); err == nil {
		t.Fatal("a damaged file")
	}
	os.WriteFile(path, []byte("{"), 0o644)
	if _, err := s.SettingsBase("x"); err == nil {
		t.Fatal("a broken file")
	}
}

func TestProgramBaseIsKeptApartFromThePrefixes(t *testing.T) {
	s := copyFixture(t)
	if b, err := s.ProgramBase(); err != nil || b.AutoUpdate {
		t.Fatalf("no base yet: %+v %v", b, err)
	}
	if err := s.SaveProgramBase(prefs.Shared{AutoUpdate: true}); err != nil {
		t.Fatal(err)
	}
	if b, err := s.ProgramBase(); err != nil || !b.AutoUpdate {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := s.SyncBase("shared"); err != nil {
		t.Fatalf("a prefix called shared is not in the way: %v", err)
	}
	os.WriteFile(s.Path(), []byte(`{"program":{"shared":"x"}}`), 0o644)
	if _, err := s.ProgramBase(); err == nil {
		t.Fatal("a damaged base is an error")
	}
}

func TestEntryKeepsTheRecordedFiles(t *testing.T) {
	e := Entry{Version: "1", Mode: "main", Folders: []string{"A"}, Files: map[string]string{"A/a.lua": "0123456789abcdef"}}
	b, err := json.Marshal(e)
	if err != nil || string(b) != `{"files":{"A/a.lua":"0123456789abcdef"},"folders":["A"],"mode":"main","version":"1"}` {
		t.Fatalf("%s %v", b, err)
	}
	var back Entry
	if err := json.Unmarshal(b, &back); err != nil || back.Files["A/a.lua"] != "0123456789abcdef" || back.Extra != nil {
		t.Fatalf("%+v %v", back, err)
	}
	if b, _ := json.Marshal(Entry{Mode: "main"}); strings.Contains(string(b), "files") {
		t.Errorf("no files, no key: %s", b)
	}
}
