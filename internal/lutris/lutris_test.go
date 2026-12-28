package lutris

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghwow/internal/config"
)

const game = `name: Battle.net
game_slug: battlenet
runner: wine
script:
  game:
    exe: /home/u/Games/battlenet/drive_c/Battle.net.exe
    prefix: /home/u/Games/battlenet
system:
  gamemode: true
  env:
    A: b

wine:
  version: ge-proton
`

func TestGetSetUnset(t *testing.T) {
	if c, w := Get(game); c != "" || w != "" {
		t.Fatalf("%q %q", c, w)
	}
	with := Set(game, `/bin/ghwow prelaunch --prefix 'a b'`)
	c, w := Get(with)
	if c != `/bin/ghwow prelaunch --prefix 'a b'` || w != "true" {
		t.Fatalf("%q %q\n%s", c, w, with)
	}
	if !strings.Contains(with, "system:\n  prelaunch_command: \"/bin/ghwow prelaunch --prefix 'a b'\"\n  prelaunch_wait: true\n  gamemode: true\n") {
		t.Fatalf("placement:\n%s", with)
	}
	if Set(with, "x prelaunch ghwow") == with || strings.Count(Set(with, "x"), "prelaunch_command") != 1 {
		t.Fatal("Set must replace, not add")
	}
	if Unset(with) != game {
		t.Fatalf("Unset must give the original back:\n%s", Unset(with))
	}
	if Unset(game) != game || Unset("") != "\n" {
		t.Fatal("nothing to remove")
	}
}

func TestSetWithoutASystemBlock(t *testing.T) {
	got := Set("name: x\n", "c")
	if got != "name: x\nsystem:\n  prelaunch_command: \"c\"\n  prelaunch_wait: true\n" {
		t.Fatalf("%q", got)
	}
	if got := Set("", "c"); got != "\nsystem:\n  prelaunch_command: \"c\"\n  prelaunch_wait: true\n" {
		t.Fatalf("%q", got)
	}
	// only the top-level system: counts, not a nested one
	nested := "script:\n  system:\n    x: 1\n"
	if got := Set(nested, "c"); !strings.HasSuffix(got, "system:\n  prelaunch_command: \"c\"\n  prelaunch_wait: true\n") {
		t.Fatalf("%q", got)
	}
}

func TestGetReadsAllQuotings(t *testing.T) {
	for in, want := range map[string]string{
		`plain words`:      "plain words",
		`'single ''q'' x'`: "single 'q' x",
		`"double \"q\" x"`: `double "q" x`,
		`"bad \q"`:         `bad \q`,
		`'`:                "'",
	} {
		if got, _ := Get("system:\n  prelaunch_command: " + in + "\n"); got != want {
			t.Errorf("%s -> %q, want %q", in, got, want)
		}
	}
}

func TestQuoteKeepsHTMLCharacters(t *testing.T) {
	if got := quote(`a&b<c>"d"\`); got != `"a&b<c>\"d\"\\"` {
		t.Fatal(got)
	}
}

func TestOurs(t *testing.T) {
	for cmd, want := range map[string]bool{
		"/home/u/.local/bin/ghwow prelaunch --timeout 60": true,
		"wow-addons prelaunch":                            true,
		"/usr/bin/ghwow update":                           false,
		"/usr/bin/other prelaunch":                        false,
		"":                                                false,
	} {
		if Ours(cmd) != want {
			t.Errorf("Ours(%q) != %v", cmd, want)
		}
	}
}

func TestShellQuoteAndCommand(t *testing.T) {
	for in, want := range map[string]string{"abc/d-e_f.g:1": "abc/d-e_f.g:1", "a b": "'a b'", "it's": `'it'"'"'s'`} {
		if shellQuote(in) != want {
			t.Errorf("%q -> %q", in, shellQuote(in))
		}
	}
	h := Hook{Exe: "/my bin/ghwow"}
	if got := h.Command(60, false, "battlenet"); got != "'/my bin/ghwow' prelaunch --timeout 60 --prefix battlenet" {
		t.Fatal(got)
	}
	if got := h.Command(7.5, true, ""); got != "'/my bin/ghwow' prelaunch --timeout 7.5 --releases-only" {
		t.Fatal(got)
	}
}

func TestSettings(t *testing.T) {
	if tm, r := Settings(config.Lutris{}); tm != 60 || r {
		t.Fatal(tm, r)
	}
	f, tr := 30.0, true
	if tm, r := Settings(config.Lutris{Timeout: &f, ReleasesOnly: &tr}); tm != 30 || !r {
		t.Fatal(tm, r)
	}
}

type env struct {
	t     *testing.T
	home  string
	games string
	file  string
	h     Hook
	run   bool
}

func newEnv(t *testing.T, text string) *env {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	e := &env{t: t, home: home, games: GamesDir(home)}
	if err := os.MkdirAll(e.games, 0o755); err != nil {
		t.Fatal(err)
	}
	e.file = filepath.Join(e.games, "battlenet-1.yml")
	text = strings.ReplaceAll(text, "/home/u", home)
	if err := os.WriteFile(e.file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	e.h = Hook{Games: e.games, Home: home, Exe: "/bin/ghwow", Running: func() bool { return e.run },
		Now: func() time.Time { return time.Date(2026, 12, 26, 1, 2, 3, 0, time.UTC) }}
	return e
}

func (e *env) prefix(hook *bool) *config.Prefix {
	return &config.Prefix{Name: "battlenet", Lutris: config.Lutris{Hook: hook},
		Clients: []*config.Client{{Name: "forever", AddonsDir: e.home + "/Games/battlenet/drive_c/WoW/_forever_/Interface/AddOns"}}}
}

func (e *env) text() string {
	b, _ := os.ReadFile(e.file)
	return string(b)
}

func ptr(b bool) *bool { return &b }

func TestEnsureInstallsFixesAndRemoves(t *testing.T) {
	e := newEnv(t, game)
	p := e.prefix(ptr(true))
	msg, err := e.h.Ensure(p, false)
	if err != nil || !strings.Contains(msg, "installed in battlenet-1") {
		t.Fatalf("%q %v", msg, err)
	}
	c, w := Get(e.text())
	if c != "/bin/ghwow prelaunch --timeout 60 --prefix battlenet" || w != "true" {
		t.Fatalf("%q %q", c, w)
	}
	if _, err := os.Stat(e.file + ".bak-2026-12-26"); err != nil {
		t.Fatal("a backup is kept")
	}
	if msg, _ := e.h.Ensure(p, false); msg != "" {
		t.Fatalf("already right: %q", msg)
	}
	tm := 30.0
	p.Lutris.Timeout = &tm
	if msg, _ := e.h.Ensure(p, false); !strings.Contains(msg, "installed") || !strings.Contains(e.text(), "--timeout 30") {
		t.Fatalf("a changed setting is written: %q", msg)
	}
	bak, _ := os.ReadFile(e.file + ".bak-2026-12-26")
	if string(bak) != strings.ReplaceAll(game, "/home/u", e.home) {
		t.Fatal("the backup is of the first state of the day, and is not overwritten")
	}
	p.Lutris.Hook = ptr(false)
	if msg, _ := e.h.Ensure(p, false); !strings.Contains(msg, "removed in battlenet-1") || strings.Contains(e.text(), "prelaunch") {
		t.Fatalf("%q\n%s", msg, e.text())
	}
	if msg, _ := e.h.Ensure(p, false); msg != "" {
		t.Fatalf("nothing to remove: %q", msg)
	}
}

func TestEnsureLeavesOtherCommandsAndUnsetAlone(t *testing.T) {
	other := strings.Replace(game, "system:\n", "system:\n  prelaunch_command: /usr/bin/mine\n", 1)
	e := newEnv(t, other)
	msg, _ := e.h.Ensure(e.prefix(ptr(true)), false)
	if !strings.Contains(msg, "another pre-launch command (/usr/bin/mine)") || !strings.Contains(e.text(), "/usr/bin/mine") {
		t.Fatalf("%q", msg)
	}
	if msg, _ := e.h.Ensure(e.prefix(ptr(false)), false); msg != "" || !strings.Contains(e.text(), "/usr/bin/mine") {
		t.Fatalf("not ours, so not removed: %q", msg)
	}
	before := e.text()
	if msg, _ := e.h.Ensure(e.prefix(nil), false); msg != "" || e.text() != before {
		t.Fatal("hook not set means hands off")
	}
}

func TestEnsureWaitsForLutris(t *testing.T) {
	e := newEnv(t, game)
	e.run = true
	msg, err := e.h.Ensure(e.prefix(ptr(true)), false)
	if err != nil || !strings.Contains(msg, "Lutris is running") || strings.Contains(e.text(), "prelaunch") {
		t.Fatalf("%q %v", msg, err)
	}
}

func TestEnsureWithoutAGameIsNotAnError(t *testing.T) {
	e := newEnv(t, game)
	p := e.prefix(ptr(true))
	p.Clients[0].AddonsDir = "/elsewhere/AddOns"
	if msg, err := e.h.Ensure(p, false); msg != "" || err != nil {
		t.Fatalf("%q %v", msg, err)
	}
	p.Clients = nil
	if msg, err := e.h.Ensure(p, false); msg != "" || err != nil {
		t.Fatalf("%q %v", msg, err)
	}
	e.h.Games = filepath.Join(e.home, "no-lutris")
	if msg, err := e.h.Ensure(e.prefix(ptr(true)), false); msg != "" || err != nil {
		t.Fatalf("%q %v", msg, err)
	}
}

func TestEnsureReportsAWriteFailure(t *testing.T) {
	e := newEnv(t, game)
	if err := os.Chmod(e.games, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(e.games, 0o755)
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	if _, err := e.h.Ensure(e.prefix(ptr(true)), false); err == nil {
		t.Fatal("want an error")
	}
}

func TestEnsureWithAnUnreadableGameFile(t *testing.T) {
	e := newEnv(t, game)
	if err := os.Chmod(e.file, 0); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	if msg, err := e.h.Ensure(e.prefix(ptr(true)), false); msg != "" || err != nil {
		t.Fatalf("%q %v", msg, err)
	}
}

func TestFind(t *testing.T) {
	e := newEnv(t, game)
	dir := e.home + "/Games/battlenet/drive_c/WoW/_forever_/Interface/AddOns"
	if f, err := Find(e.games, e.home, dir, ""); err != nil || f != e.file {
		t.Fatalf("%q %v", f, err)
	}
	if _, err := Find(e.games, e.home, e.home+"/Games/battlenet2/AddOns", ""); err == nil || !strings.Contains(err.Error(), "no Lutris game uses") {
		t.Fatalf("%v", err)
	}
	// by file name, and by title, without regard to case
	for _, want := range []string{"BATTLENET", "Battle.net"} {
		if f, err := Find(e.games, e.home, "/x", want); err != nil || f != e.file {
			t.Fatalf("%s: %q %v", want, f, err)
		}
	}
	if _, err := Find(e.games, e.home, "/x", "nothing"); err == nil {
		t.Fatal("no game by that name")
	}
	// "~" prefixes, "$" prefixes and a second match
	tilde := filepath.Join(e.games, "tilde.yml")
	os.WriteFile(tilde, []byte("script:\n  prefix: ~/Games/other\n"), 0o644)
	os.WriteFile(filepath.Join(e.games, "var.yml"), []byte("script:\n  prefix: $HOME/Games/x\n"), 0o644)
	os.WriteFile(filepath.Join(e.games, "bad.yml"), nil, 0o000)
	if f, err := Find(e.games, e.home, e.home+"/Games/other/AddOns", ""); err != nil || f != tilde {
		t.Fatalf("%q %v", f, err)
	}
	os.WriteFile(filepath.Join(e.games, "second.yml"), []byte("script:\n  prefix: "+e.home+"/Games/battlenet\n"), 0o644)
	if _, err := Find(e.games, e.home, dir, ""); err == nil || !strings.Contains(err.Error(), "several Lutris games match: battlenet-1, second") {
		t.Fatalf("%v", err)
	}
	if _, err := Find(filepath.Join(e.home, "none"), e.home, dir, ""); err == nil || !strings.Contains(err.Error(), "no Lutris games folder") {
		t.Fatalf("%v", err)
	}
}

func TestExpandAndGamesDir(t *testing.T) {
	if expand("~", "/h") != "/h" || expand("~/x", "/h") != "/h/x" || expand("/a", "/h") != "/a" {
		t.Fatal("expand")
	}
	t.Setenv("XDG_DATA_HOME", "")
	if GamesDir("/h") != "/h/.local/share/lutris/games" {
		t.Fatal(GamesDir("/h"))
	}
}

func TestWrite(t *testing.T) {
	e := newEnv(t, game)
	if _, err := Write(e.file+".none", "x", time.Now()); err == nil {
		t.Fatal("a missing file")
	}
	bak, err := Write(e.file, "new\n", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil || filepath.Base(bak) != "battlenet-1.yml.bak-2026-01-02" || e.text() != "new\n" {
		t.Fatalf("%q %v", bak, err)
	}
	// a backup that cannot be made stops the write
	os.Chmod(e.games, 0o500)
	defer os.Chmod(e.games, 0o755)
	if os.Geteuid() != 0 {
		if _, err := Write(e.file, "again\n", time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)); err == nil || e.text() != "new\n" {
			t.Fatalf("%v %q", err, e.text())
		}
	}
}

func TestRunningDoesNotPanic(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no pgrep: not running
	if Running() {
		t.Fatal("no pgrep means no")
	}
}

func TestHookWithoutClockOrRunningFunc(t *testing.T) {
	e := newEnv(t, game)
	h := Hook{Games: e.games, Home: e.home, Exe: "/bin/ghwow"}
	if h.IsRunning() {
		t.Fatal("no Running func means not running")
	}
	if msg, err := h.Ensure(e.prefix(ptr(true)), false); err != nil || msg == "" {
		t.Fatalf("%q %v", msg, err)
	}
	if h.now().IsZero() {
		t.Fatal("clock")
	}
}

func TestEnsureKeepsThePostExitCommandInStep(t *testing.T) {
	e := newEnv(t, game)
	p := e.prefix(ptr(true))
	msg, err := e.h.Ensure(p, true)
	if err != nil || !strings.Contains(msg, "installed, post-exit installed in battlenet-1") {
		t.Fatalf("%q %v", msg, err)
	}
	if got := GetPost(e.text()); got != "/bin/ghwow postexit --timeout 60 --prefix battlenet" {
		t.Fatalf("%q", got)
	}
	if msg, _ := e.h.Ensure(p, true); msg != "" {
		t.Fatalf("already right: %q", msg)
	}
	// sync switched off: only our post-exit command goes
	if msg, _ := e.h.Ensure(p, false); !strings.Contains(msg, "post-exit removed") || GetPost(e.text()) != "" || !strings.Contains(e.text(), "prelaunch_command") {
		t.Fatalf("%q\n%s", msg, e.text())
	}
	// hook off: both go
	e.h.Ensure(p, true)
	p.Lutris.Hook = ptr(false)
	if msg, _ := e.h.Ensure(p, true); !strings.Contains(msg, "removed, post-exit removed") || strings.Contains(e.text(), "ghwow") {
		t.Fatalf("%q\n%s", msg, e.text())
	}
	// another post-exit command is left alone
	other := strings.Replace(game, "system:\n", "system:\n  postexit_command: /usr/bin/mine\n", 1)
	e2 := newEnv(t, other)
	msg, _ = e2.h.Ensure(e2.prefix(ptr(true)), true)
	if !strings.Contains(msg, "installed in") || GetPost(e2.text()) != "/usr/bin/mine" {
		t.Fatalf("the pre-launch hook still goes in: %q", msg)
	}
	if msg, _ := e2.h.Ensure(e2.prefix(ptr(true)), true); !strings.Contains(msg, "another post-exit command (/usr/bin/mine)") {
		t.Fatalf("%q", msg)
	}
	if msg, _ := e2.h.Ensure(e2.prefix(ptr(false)), true); !strings.Contains(msg, "removed in") || strings.Contains(msg, "post-exit") || GetPost(e2.text()) != "/usr/bin/mine" {
		t.Fatalf("ours goes, the other post-exit command stays: %q", msg)
	}
}

func TestPostCommandAndYml(t *testing.T) {
	h := Hook{Exe: "/my bin/ghwow"}
	if got := h.PostCommand(30, "p x"); got != "'/my bin/ghwow' postexit --timeout 30 --prefix 'p x'" {
		t.Fatal(got)
	}
	if got := h.PostCommand(30, ""); got != "'/my bin/ghwow' postexit --timeout 30" {
		t.Fatal(got)
	}
	with := SetPost(Set(game, "g prelaunch ghwow"), "g postexit ghwow")
	if UnsetPost(with) == with || Unset(UnsetPost(with)) != game {
		t.Fatalf("each goes without the other:\n%s", with)
	}
	if GetPost(with) != "g postexit ghwow" || !OursPost("wow-addons postexit") || OursPost("x postexit") || OursPost("ghwow prelaunch") {
		t.Fatal("OursPost")
	}
}
