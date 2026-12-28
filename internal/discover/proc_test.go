package discover

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// fakeProc makes a process folder like the ones in /proc.
func fakeProc(t *testing.T, root, pid, cmdline, environ, cwd string) {
	d := mk(t, root, pid)
	os.WriteFile(filepath.Join(d, "cmdline"), []byte(strings.ReplaceAll(cmdline, " ", "\x00")), 0o644)
	os.WriteFile(filepath.Join(d, "environ"), []byte(environ), 0o644)
	if cwd != "" {
		os.Symlink(cwd, filepath.Join(d, "cwd"))
	}
}

func TestARunningGameGivesAwayWhereItIs(t *testing.T) {
	odd := t.TempDir() // a game kept somewhere nobody looks
	client := mk(t, odd, "Spel", "World of Warcraft", "_retail_")
	mk(t, client, "WTF")
	proc := t.TempDir()
	fakeProc(t, proc, "100", `C:\Spel\World of Warcraft\_retail_\Wow.exe -launcherlogin`, "HOME=/h\x00WINEPREFIX=/pfx/one\x00", client)
	fakeProc(t, proc, "101", `C:\Program Files (x86)\Battle.net\Battle.net.exe`, "WINEPREFIX=/pfx/two\x00", "")
	fakeProc(t, proc, "102", "firefox", "WINEPREFIX=/pfx/other\x00", "")
	mk(t, proc, "103") // a process that went away: nothing readable in it
	mk(t, proc, "self")

	paths, prefixes := fromProc(proc)
	if len(paths) != 1 || paths[0] != client {
		t.Errorf("paths %v", paths)
	}
	if strings.Join(prefixes, ",") != "/pfx/one,/pfx/two" {
		t.Errorf("prefixes %v", prefixes)
	}
	got := Find(Env{Running: paths})
	if len(got) != 1 || got[0].AddonsDir != filepath.Join(client, "Interface", "AddOns") {
		t.Fatalf("%+v", got)
	}
}

func TestAWinePrefixOfBattleNetIsSearched(t *testing.T) {
	pfx := t.TempDir()
	mk(t, pfx, "drive_c", "Program Files (x86)", "World of Warcraft", "_classic_", "Logs")
	got := Find(Env{Prefixes: []string{pfx, ""}})
	if len(got) != 1 || got[0].Name != "classic" {
		t.Fatalf("%+v", got)
	}
}

func TestTheOutputOfTheSystemsOwnTools(t *testing.T) {
	win := nonEmptyLines([]byte("C:\\Spel\\World of Warcraft\\_retail_\\Wow.exe\r\n\r\n  \nD:\\x\\WowClassic.exe\n"))
	if len(win) != 2 || win[0] != `C:\Spel\World of Warcraft\_retail_\Wow.exe` {
		t.Errorf("%q", win)
	}
	mac := macApps([]byte("/sbin/launchd\n/Applications/World of Warcraft/_retail_/World of Warcraft.app/Contents/MacOS/World of Warcraft -x\n"))
	if len(mac) != 1 || mac[0] != "/Applications/World of Warcraft/_retail_/World of Warcraft.app" {
		t.Errorf("%q", mac)
	}
}

func TestRunningAsksTheToolOfEachSystem(t *testing.T) {
	old := run
	t.Cleanup(func() { run = old })
	var asked string
	run = func(name string, args ...string) ([]byte, error) {
		asked = name
		return []byte("/Applications/World of Warcraft/_retail_/World of Warcraft.app/Contents/MacOS/World of Warcraft\nC:\\x\\Wow.exe\n"), nil
	}
	if paths, _ := runningOn("windows", ""); asked != "powershell" || len(paths) != 2 {
		t.Errorf("%q %v", asked, paths)
	}
	if paths, _ := runningOn("darwin", ""); asked != "ps" || len(paths) != 1 {
		t.Errorf("%q %v", asked, paths)
	}
	run = func(name string, args ...string) ([]byte, error) {
		if !strings.Contains(strings.Join(args, " "), "-U "+strconv.Itoa(os.Getuid())) {
			t.Errorf("not limited to our own processes: %v", args)
		}
		return nil, nil
	}
	runningOn("darwin", "")
	run = func(name string, args ...string) ([]byte, error) { return []byte("/x/Wow.exe\n"), nil }
	if paths, prefixes := runningOn("plan9", ""); paths != nil || prefixes != nil {
		t.Errorf("%v %v", paths, prefixes)
	}
	if paths, _ := runningOn("linux", t.TempDir()); len(paths) != 0 {
		t.Errorf("%v", paths)
	}
	Running() // this computer: whatever is running, it must not fail
}

func TestInstallOfIsTheFolderWithTheClients(t *testing.T) {
	install := mk(t, t.TempDir(), "World of Warcraft")
	mk(t, install, "_retail_", "Interface")
	for _, p := range []string{install, filepath.Join(install, "_retail_"), filepath.Join(install, "_retail_", "Wow.exe"), filepath.Join(install, "_retail_", "Interface")} {
		if got := installOf(p); got != install {
			t.Errorf("%s: %s", p, got)
		}
	}
	if got := installOf(t.TempDir()); got != "" {
		t.Errorf("nothing there, found %s", got)
	}
}

func TestGamesRightUnderADriveAreFound(t *testing.T) {
	drive := t.TempDir()
	mk(t, drive, "Games", "World of Warcraft", "_retail_", "Cache")
	got := Find(Env{Roots: []string{drive, filepath.Join(drive, "missing")}})
	if len(got) != 1 || got[0].Name != "retail" {
		t.Fatalf("%+v", got)
	}
}

func TestUsableDrive(t *testing.T) {
	if !usableDrive(t.TempDir()) || usableDrive(filepath.Join(t.TempDir(), "missing")) {
		t.Error("a folder that exists is usable, one that does not is not")
	}
}

func TestDriveRootsAreTheOnesThatExist(t *testing.T) {
	got := driveRoots(func(p string) bool { return p == `C:\` || p == `E:\` })
	if len(got) != 2 || got[0] != `C:\` || got[1] != `E:\` {
		t.Errorf("%q", got)
	}
}

func TestSystemEnvKnowsThisComputer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ProgramFiles", filepath.Join(home, "pf"))
	t.Setenv("ProgramFiles(x86)", "")
	if env := SystemEnv(); env.Home != home || len(env.ProgramFiles) != 1 {
		t.Errorf("%+v", env)
	}
	old := run
	t.Cleanup(func() { run = old })
	run = func(string, ...string) ([]byte, error) { return nil, nil }
	win := systemEnvOn("windows", func(p string) bool { return p == `D:\` })
	if len(win.Roots) != 1 || win.Roots[0] != `D:\` || len(win.ProgramFiles) != 3 {
		t.Errorf("%+v", win)
	}
	if other := systemEnvOn("linux", func(string) bool { return true }); len(other.Roots) != 0 {
		t.Errorf("drives on linux: %v", other.Roots)
	}
}

func TestRunReallyRunsAProgram(t *testing.T) {
	name, args := "sh", []string{"-c", "echo hello"}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "echo hello"}
	}
	out, err := run(name, args...)
	if err != nil || !strings.Contains(string(out), "hello") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := run("a-program-that-does-not-exist"); err == nil {
		t.Error("a missing program was reported as run")
	}
}
