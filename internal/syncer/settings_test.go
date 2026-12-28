package syncer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghwow/internal/state"
)

// machine is one installation: a WTF folder with one account, and its own state.
type machine struct {
	t      *testing.T
	wtf    string
	store  *state.Store
	backup string
	spec   Spec
}

func newMachine(t *testing.T, folders ...string) *machine {
	dir := t.TempDir()
	m := &machine{t: t, wtf: filepath.Join(dir, "WTF"), store: state.New(filepath.Join(dir, "state.json")), backup: filepath.Join(dir, "backup")}
	m.spec = Spec{Prefix: "p", Flavor: "forever", WTF: m.wtf, Folders: folders}
	return m
}

func (m *machine) write(rel, text string, mtime int64) string {
	m.t.Helper()
	p := filepath.Join(m.wtf, "Account", "ACCT", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
	if mtime > 0 {
		os.Chtimes(p, time.Now(), time.Unix(mtime, 0))
	}
	return p
}

func (m *machine) read(rel string) string {
	b, err := os.ReadFile(filepath.Join(m.wtf, "Account", "ACCT", filepath.FromSlash(rel)))
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

func (m *machine) sync(tr Transport, mod func(*SettingsOptions)) SettingsResult {
	m.t.Helper()
	opt := SettingsOptions{Pull: true, Push: true, BackupDir: m.backup, Host: "h"}
	if mod != nil {
		mod(&opt)
	}
	r, err := Settings(context.Background(), tr, m.store, m.spec, opt)
	if err != nil {
		m.t.Fatal(err)
	}
	return r
}

func TestSettingsTravelBetweenMachines(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a := newMachine(t, "DBM", "Gargul")
	a.write("SavedVariables/DBM.lua", "DBM = {1}\n", 1000)
	a.write("SavedVariables/Other.lua", "not ours", 1000) // not an installed addon
	a.write("Srv/Char/SavedVariables/Gargul.lua", "G = {}\n", 1000)
	r := a.sync(tr, nil)
	if strings.Join(r.Pushed, ",") != "acct/de05d0472ebbabc9/account/DBM.lua,acct/de05d0472ebbabc9/char/Srv/Char/Gargul.lua" || len(r.Pulled) != 0 {
		t.Fatalf("%+v", r)
	}
	data, _, _, _ := tr.Get(context.Background(), "p.forever.settings.json")
	if strings.Contains(string(data), "Other") || !strings.Contains(string(data), `"DBM = {1}"`) {
		t.Fatalf("%s", data)
	}

	// a second machine with the same addons: the account file arrives; the character is not there
	b := newMachine(t, "DBM", "Gargul")
	b.write("SavedVariables/Gargul.lua", "", 0) // account folder exists
	os.Remove(filepath.Join(b.wtf, "Account", "ACCT", "SavedVariables", "Gargul.lua"))
	r = b.sync(tr, nil)
	if b.read("SavedVariables/DBM.lua") != "DBM = {1}\n" || strings.Join(r.Pulled, ",") != "acct/de05d0472ebbabc9/account/DBM.lua" {
		t.Fatalf("%+v", r)
	}
	if b.read("Srv/Char/SavedVariables/Gargul.lua") != "<missing>" {
		t.Fatal("a character that is not on this machine gets nothing")
	}
	if fi, _ := os.Stat(filepath.Join(b.wtf, "Account", "ACCT", "SavedVariables", "DBM.lua")); fi.ModTime().Unix() != 1000 {
		t.Fatal("the file keeps the time it was made")
	}
	// when the character shows up, its settings come
	os.MkdirAll(filepath.Join(b.wtf, "Account", "ACCT", "Srv", "Char"), 0o755)
	b.sync(tr, nil)
	if b.read("Srv/Char/SavedVariables/Gargul.lua") != "G = {}\n" {
		t.Fatal("the character's settings arrive")
	}
	if r := b.sync(tr, nil); len(r.Pulled)+len(r.Pushed) != 0 {
		t.Fatalf("nothing more to do: %+v", r)
	}
}

func TestEditedOnOneSideOnlyGoesThatWay(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a, b := newMachine(t, "DBM"), newMachine(t, "DBM")
	a.write("SavedVariables/DBM.lua", "v1", 1000)
	a.sync(tr, nil)
	b.write("SavedVariables/DBM.lua", "v1", 1000)
	b.sync(tr, nil)
	a.write("SavedVariables/DBM.lua", "v2", 2000)
	r := a.sync(tr, nil)
	if len(r.Pushed) != 1 || len(r.RemoteWon)+len(r.LocalWon) != 0 {
		t.Fatalf("%+v", r)
	}
	r = b.sync(tr, nil)
	if b.read("SavedVariables/DBM.lua") != "v2" || len(r.Pulled) != 1 || len(r.RemoteWon) != 0 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(b.backup); err == nil {
		t.Fatal("no conflict, no backup")
	}
}

func TestBothEditedTheNewerWinsAndTheOlderIsKept(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a, b := newMachine(t, "DBM"), newMachine(t, "DBM")
	a.write("SavedVariables/DBM.lua", "v1", 1000)
	a.sync(tr, nil)
	b.write("SavedVariables/DBM.lua", "v1", 1000)
	b.sync(tr, nil)

	// a edits and syncs first; then b, which also edited, but earlier than a did: a's file wins
	a.write("SavedVariables/DBM.lua", "from a", 3000)
	a.sync(tr, nil)
	b.write("SavedVariables/DBM.lua", "from b", 2000)
	r := b.sync(tr, nil)
	if b.read("SavedVariables/DBM.lua") != "from a" || len(r.RemoteWon) != 1 || len(r.Pushed) != 0 {
		t.Fatalf("%+v", r)
	}
	kept, err := os.ReadFile(filepath.Join(b.backup, "acct_de05d0472ebbabc9_account_DBM.lua"))
	if err != nil || string(kept) != "from b" {
		t.Fatalf("the replaced file is kept: %q %v", kept, err)
	}

	// and the other way round: b's edit is the newer one, so it goes out and a gets it
	b.write("SavedVariables/DBM.lua", "b again", 5000)
	a.write("SavedVariables/DBM.lua", "a again", 4000)
	r = b.sync(tr, nil)
	if len(r.Pushed) != 1 || b.read("SavedVariables/DBM.lua") != "b again" {
		t.Fatalf("%+v", r)
	}
	r = a.sync(tr, nil)
	if a.read("SavedVariables/DBM.lua") != "b again" || len(r.RemoteWon) != 1 {
		t.Fatalf("a edited too, but earlier, so b's wins: %+v", r)
	}
	if kept, _ := os.ReadFile(filepath.Join(a.backup, "acct_de05d0472ebbabc9_account_DBM.lua")); string(kept) != "a again" {
		t.Fatalf("%q", kept)
	}
}

func TestANewerLocalFileWinsAConflictAndGoesOut(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a, b := newMachine(t, "DBM"), newMachine(t, "DBM")
	a.write("SavedVariables/DBM.lua", "v1", 1000)
	a.sync(tr, nil)
	b.write("SavedVariables/DBM.lua", "v1", 1000)
	b.sync(tr, nil)
	a.write("SavedVariables/DBM.lua", "from a", 2000)
	a.sync(tr, nil)
	b.write("SavedVariables/DBM.lua", "from b", 3000) // both changed since the last sync; b's is newer
	r := b.sync(tr, nil)
	if len(r.LocalWon) != 1 || len(r.Pushed) != 1 || b.read("SavedVariables/DBM.lua") != "from b" {
		t.Fatalf("%+v", r)
	}
}

func TestFirstSyncWithDifferentFilesIsAConflictNotALoss(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a, b := newMachine(t, "DBM"), newMachine(t, "DBM")
	a.write("SavedVariables/DBM.lua", "mine, old", 1000)
	a.sync(tr, nil)
	b.write("SavedVariables/DBM.lua", "fresh install", 5000)
	r := b.sync(tr, nil)
	if len(r.LocalWon) != 1 {
		t.Fatalf("no base, so the newer file wins: %+v", r)
	}
	c := newMachine(t, "DBM")
	c.write("SavedVariables/DBM.lua", "defaults", 10)
	r = c.sync(tr, nil)
	if c.read("SavedVariables/DBM.lua") != "fresh install" || len(r.RemoteWon) != 1 {
		t.Fatalf("%+v", r)
	}
	if kept, _ := os.ReadFile(filepath.Join(c.backup, "acct_de05d0472ebbabc9_account_DBM.lua")); string(kept) != "defaults" {
		t.Fatalf("%q", kept)
	}
}

func TestPullIsBlockedWhileWoWRuns(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a, b := newMachine(t, "DBM"), newMachine(t, "DBM")
	a.write("SavedVariables/DBM.lua", "v1", 1000)
	a.sync(tr, nil)
	b.write("SavedVariables/Other.lua", "x", 0)
	r := b.sync(tr, func(o *SettingsOptions) { o.Running = func() bool { return true } })
	if !strings.Contains(r.Skipped, "WoW is running") || b.read("SavedVariables/DBM.lua") != "<missing>" || len(r.Pulled) != 0 {
		t.Fatalf("%+v", r)
	}
	r = b.sync(tr, func(o *SettingsOptions) { o.Running = func() bool { return false } })
	if b.read("SavedVariables/DBM.lua") != "v1" || r.Skipped != "" {
		t.Fatalf("%+v", r)
	}
	// pushing is fine while it runs
	b.write("SavedVariables/DBM.lua", "v2", 9000)
	r = b.sync(tr, func(o *SettingsOptions) { o.Running = func() bool { return true } })
	if len(r.Pushed) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestDryRunAndPullOnlyAndPushOnly(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a := newMachine(t, "DBM")
	a.write("SavedVariables/DBM.lua", "v1", 1000)
	r := a.sync(tr, func(o *SettingsOptions) { o.DryRun = true })
	if len(r.Pushed) != 1 {
		t.Fatalf("%+v", r)
	}
	if _, _, found, _ := tr.Get(context.Background(), "p.forever.settings.json"); found {
		t.Fatal("dry-run sends nothing")
	}
	if b, _ := a.store.SettingsBase("p/forever"); len(b) != 0 {
		t.Fatal("dry-run remembers nothing")
	}
	a.sync(tr, func(o *SettingsOptions) { o.Push = false })
	if _, _, found, _ := tr.Get(context.Background(), "p.forever.settings.json"); found {
		t.Fatal("pull only sends nothing")
	}
	a.sync(tr, func(o *SettingsOptions) { o.Pull = false })
	if _, _, found, _ := tr.Get(context.Background(), "p.forever.settings.json"); !found {
		t.Fatal("push only sends")
	}
}

func TestNoAccountYet(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a := newMachine(t, "DBM")
	a.write("SavedVariables/DBM.lua", "v1", 1000)
	a.sync(tr, nil)
	b := newMachine(t, "DBM") // never logged in
	r := b.sync(tr, nil)
	if !strings.Contains(r.Skipped, "log in once") || len(r.Pulled) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestAccountFoldersAreFoundAndNamed(t *testing.T) {
	m := newMachine(t, "DBM")
	base := filepath.Join(m.wtf, "Account")
	os.MkdirAll(filepath.Join(base, "SavedVariables"), 0o755)
	if got := AccountFolders(m.wtf); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	if _, _, err := m.spec.here(); err != ErrNoAccount {
		t.Fatalf("%v", err)
	}
	os.MkdirAll(filepath.Join(base, "ONE"), 0o755)
	os.MkdirAll(filepath.Join(base, "TWO#1"), 0o755)
	if got := AccountFolders(m.wtf); strings.Join(got, ",") != "ONE,TWO#1" {
		t.Fatalf("%v", got)
	}
	id := accountID("ONE")
	for k, want := range map[string]bool{"acct/" + id + "/account/X.lua": true, "acct/" + id + "/char/S/C/X.lua": true,
		"acct/ONE/account/X.lua": false, "acct/../account/X.lua": false, "acct/" + id + "/acct/" + id + "/account/X.lua": false,
		"acct/" + id + "/x": false, "acct//account/X.lua": false, "acct/" + id[:15] + "/account/X.lua": false, "acct/" + strings.ToUpper(id) + "/account/X.lua": false} {
		if got := ValidPath(k); got != want {
			t.Errorf("%q: %v", k, got)
		}
	}
	// the id hides the name, and is the same every time
	if strings.Contains(id, "ONE") || id != accountID("ONE") || id == accountID("TWO") {
		t.Errorf("%s", id)
	}
}

func TestSeveralAccountsAreSyncedSideBySide(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a := newMachine(t, "DBM")
	for _, acct := range []string{"ONE", "TWO"} {
		p := filepath.Join(a.wtf, "Account", acct, "SavedVariables", "DBM.lua")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("DBM = {'"+acct+"'}\n"), 0o644)
	}
	r := a.sync(tr, nil)
	if strings.Join(r.Pushed, ",") != "acct/30e5cff706f8f343/account/DBM.lua,acct/def96c28abe45d68/account/DBM.lua" {
		t.Fatalf("%+v", r)
	}
	// another computer has both accounts, and one that the first does not have
	b := newMachine(t, "DBM")
	for _, acct := range []string{"ONE", "TWO", "THREE"} {
		os.MkdirAll(filepath.Join(b.wtf, "Account", acct, "SavedVariables"), 0o755)
	}
	r = b.sync(tr, nil)
	read := func(acct string) string {
		d, _ := os.ReadFile(filepath.Join(b.wtf, "Account", acct, "SavedVariables", "DBM.lua"))
		return string(d)
	}
	if read("ONE") != "DBM = {'ONE'}\n" || read("TWO") != "DBM = {'TWO'}\n" || read("THREE") != "" || len(r.Pulled) != 2 {
		t.Fatalf("%+v %q %q %q", r, read("ONE"), read("TWO"), read("THREE"))
	}
	// a computer with one account, named like one of them, takes that one's settings only
	c := newMachine(t, "DBM")
	os.MkdirAll(filepath.Join(c.wtf, "Account", "TWO", "SavedVariables"), 0o755)
	if r := c.sync(tr, nil); len(r.Pulled) != 1 || r.Pulled[0] != "acct/def96c28abe45d68/account/DBM.lua" {
		t.Fatalf("%+v", r)
	}
}

func TestOldPathsWithoutAnAccountBelongToTheOnlyAccount(t *testing.T) {
	remote := map[string]file{"account/DBM.lua": {1, []byte("old")}, "char/S/C/X.lua": {1, []byte("c")}, "acct/30e5cff706f8f343/account/Own.lua": {2, []byte("own")},
		"acct/30e5cff706f8f343/account/DBM.lua": {3, []byte("new")}}
	normalize(remote, []string{"TWO", "ONE"}) // several accounts: nobody knows whose they are
	if len(remote) != 4 {
		t.Fatalf("%v", remote)
	}
	normalize(remote, []string{"ONE"})
	// the old one is dropped for the account's own copy, and the others are named for the account
	if string(remote["acct/30e5cff706f8f343/account/DBM.lua"].Data) != "new" || string(remote["acct/30e5cff706f8f343/char/S/C/X.lua"].Data) != "c" || len(remote) != 3 {
		t.Fatalf("%v", remote)
	}
	if _, ok := remote["account/DBM.lua"]; ok {
		t.Error("the old path stays")
	}
}

func TestBundleIsValidatedAndBinaryFilesSurvive(t *testing.T) {
	bin := []byte{0xff, 0xfe, 0x00, 'x'}
	data, err := encodeBundle("forever", map[string]file{"account/B.lua": {5, bin}, "account/T.lua": {6, []byte("a\nb")}})
	if err != nil || !strings.Contains(string(data), `"b64"`) {
		t.Fatalf("%s %v", data, err)
	}
	got, err := decodeBundle(data)
	if err != nil || string(got["account/B.lua"].Data) != string(bin) || string(got["account/T.lua"].Data) != "a\nb" || got["account/T.lua"].MTime != 6 {
		t.Fatalf("%+v %v", got, err)
	}
	for text, want := range map[string]string{
		"junk": "not JSON", `{"format":2,"files":{}}`: "not a ghwow settings bundle", `{"format":1}`: "not a ghwow settings bundle",
		`{"format":1,"files":{"../x.lua":{}}}`:                "bad file name",
		`{"format":1,"files":{"char/../b/X.lua":{}}}`:         "bad file name",
		`{"format":1,"files":{"account/X.lua":{"b64":"!!"}}}`: "bad base64",
	} {
		if _, err := decodeBundle([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	if _, err := decodeBundle(make([]byte, MaxBundle+1)); err == nil {
		t.Fatal("too large")
	}
	if _, err := fromWire(wireFile{Lines: []string{strings.Repeat("x", MaxFile+1)}}); err == nil {
		t.Fatal("a file that is too large")
	}
	for p, ok := range map[string]bool{"account/DBM.lua": true, "account/a b.lua": true, "char/Srv/Ch/X.lua": true, "char/./Ch/X.lua": false,
		"char/Srv/../X.lua": false, "account/x.txt": false, "account/../x.lua": false, "x": false, `account/a\b.lua`: false} {
		if ValidPath(p) != ok {
			t.Errorf("ValidPath(%q) != %v", p, ok)
		}
	}
}

func TestSettingsErrors(t *testing.T) {
	m := newMachine(t, "DBM")
	m.write("SavedVariables/DBM.lua", "v1", 1000)
	tr := &Dir{Path: t.TempDir()}
	tr.Put(context.Background(), "p.forever.settings.json", []byte("junk"), "", "")
	if _, err := Settings(context.Background(), tr, m.store, m.spec, SettingsOptions{Pull: true}); err == nil {
		t.Fatal("a bad bundle")
	}
	good := &Dir{Path: t.TempDir()}
	os.WriteFile(filepath.Join(m.wtf, "..", "state.json"), []byte("{"), 0o644)
	if _, err := Settings(context.Background(), good, m.store, m.spec, SettingsOptions{Pull: true}); err == nil {
		t.Fatal("a bad state file")
	}
	m2 := newMachine(t, "DBM")
	m2.write("SavedVariables/DBM.lua", "v1", 1000)
	ro := t.TempDir()
	os.Chmod(ro, 0o500)
	defer os.Chmod(ro, 0o755)
	if os.Geteuid() != 0 {
		if _, err := Settings(context.Background(), &Dir{Path: filepath.Join(ro, "sub")}, m2.store, m2.spec, SettingsOptions{Push: true}); err == nil {
			t.Fatal("a target that cannot be written")
		}
	}
	// a pulled file that cannot be written
	src := newMachine(t, "DBM")
	src.write("SavedVariables/DBM.lua", "remote", 1000)
	shared := &Dir{Path: t.TempDir()}
	src.sync(shared, nil)
	dst := newMachine(t, "DBM")
	dst.write("SavedVariables/Other.lua", "x", 0)
	sv := filepath.Join(dst.wtf, "Account", "ACCT", "SavedVariables")
	os.Chmod(sv, 0o500)
	defer os.Chmod(sv, 0o755)
	if os.Geteuid() != 0 {
		if _, err := Settings(context.Background(), shared, dst.store, dst.spec, SettingsOptions{Pull: true}); err == nil || !strings.Contains(err.Error(), "acct/de05d0472ebbabc9/account/DBM.lua") {
			t.Fatalf("%v", err)
		}
	}
}

func TestInstallBackupFailure(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "X.lua")
	os.WriteFile(dest, []byte("old"), 0o644)
	os.WriteFile(filepath.Join(dir, "bk"), nil, 0o644) // a file where the backup folder should be
	if err := install(dest, file{1, []byte("new")}, filepath.Join(dir, "bk"), "account/X.lua"); err == nil || !strings.Contains(err.Error(), "backup") {
		t.Fatalf("%v", err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "old" {
		t.Fatal("no backup, no overwrite")
	}
	if err := install(dest, file{0, []byte("new")}, "", "account/X.lua"); err != nil {
		t.Fatal(err)
	}
}

func TestReadSVNeverReadsAFileForAnInvalidName(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lua")
	os.WriteFile(p, []byte("X = 1\n"), 0o644)
	if _, ok, err := readSV(p, "account/../../x.lua"); ok || err != nil {
		t.Errorf("an invalid name is skipped quietly: %v %v", ok, err)
	}
	if _, ok, err := readSV(p, "account/x.lua"); !ok || err != nil {
		t.Errorf("a valid name is read: %v %v", ok, err)
	}
}

func TestAFileOverTheLimitIsLeftOutOnBothSides(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	big := strings.Repeat("x", MaxSyncFile+1)
	a, b := newMachine(t, "Details", "DBM"), newMachine(t, "Details", "DBM")
	a.write("SavedVariables/DBM.lua", "DBM = {1}\n", 1000)
	a.write("SavedVariables/Details.lua", "small at first", 1000)
	a.sync(tr, nil) // both go up while Details is still small
	// Details grows over the limit here: it stays as it is, and the old copy is not pulled over it
	a.write("SavedVariables/Details.lua", big, 2000)
	a.write("SavedVariables/DBM.lua", "DBM = {2}\n", 2000)
	r := a.sync(tr, nil)
	if len(r.TooBig) != 1 || !strings.HasPrefix(r.TooBig[0], "account/Details.lua (") {
		t.Fatalf("%+v", r)
	}
	if a.read("SavedVariables/Details.lua") != big || strings.Join(r.Pushed, ",") != "acct/de05d0472ebbabc9/account/DBM.lua" {
		t.Fatalf("%+v", r)
	}
	// the bundle no longer holds Details, so another machine does not get the old copy
	data, _, _, _ := tr.Get(context.Background(), "p.forever.settings.json")
	if strings.Contains(string(data), "Details") || !strings.Contains(string(data), "DBM = {2}") {
		t.Fatalf("%s", data)
	}
	b.write("SavedVariables/DBM.lua", "old", 500)
	if r := b.sync(tr, nil); len(r.TooBig) != 0 || b.read("SavedVariables/Details.lua") != "<missing>" {
		t.Fatalf("%+v", r)
	}
	// a file that is too big in the bundle (another version let it up) is not pulled either
	path, _ := os.ReadFile(filepath.Join(tr.Path, "p.forever.settings.json"))
	_ = path
	files, _ := decodeBundle(path)
	files["acct/de05d0472ebbabc9/account/Details.lua"] = file{3000, []byte(big)}
	enc, _ := encodeBundle("forever", files)
	os.WriteFile(filepath.Join(tr.Path, "p.forever.settings.json"), enc, 0o644)
	c := newMachine(t, "Details", "DBM")
	c.write("SavedVariables/DBM.lua", "x", 4000)
	if r := c.sync(tr, nil); len(r.TooBig) != 1 || c.read("SavedVariables/Details.lua") != "<missing>" {
		t.Fatalf("%+v", r)
	}
}
