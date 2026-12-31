package client

import (
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/config"
)

func TestResolveSkipsAnUninstalledClient(t *testing.T) {
	resolve := func(addons string, override *int) View {
		p := &config.Prefix{Name: "p"}
		c := &config.Client{Name: "forever", AddonsDir: addons, Interface: override}
		return Resolve(config.ClientRef{Prefix: p, Client: c})
	}
	gone := func(v View) bool { return v.Err != nil && strings.Contains(v.Err.Error(), "no longer installed") }

	// what Battle.net leaves behind: Interface and WTF, no game
	inst, addons := install(t, "_forever_")
	put(t, filepath.Join(inst, "_forever_", "WTF", "Config.wtf"), patch("16001"))
	if v := resolve(addons, nil); !gone(v) {
		t.Fatalf("left-over Config.wtf: %v", v.Err)
	}
	// the other client is still installed, so .build.info is there too
	put(t, filepath.Join(inst, ".build.info"), hdr+row("1.15.8.66000", "wow_classic_era"))
	if v := resolve(addons, nil); !gone(v) {
		t.Fatalf("left-over with .build.info: %v", v.Err)
	}
	n := 16001
	if v := resolve(addons, &n); v.Err != nil {
		t.Fatalf("an override keeps the client: %v", v.Err)
	}
	for _, game := range []string{"Wow.exe", "WowClassic.exe", "World of Warcraft Classic.app/x"} {
		inst, addons := install(t, "_forever_")
		put(t, filepath.Join(inst, "_forever_", "WTF", "Config.wtf"), patch("16001"))
		put(t, filepath.Join(inst, "_forever_", game), "")
		if v := resolve(addons, nil); v.Err != nil {
			t.Fatalf("%s: %v", game, v.Err)
		}
	}
	// a folder that never held a game is not called uninstalled
	_, empty := install(t, "_forever_")
	if v := resolve(empty, nil); gone(v) {
		t.Fatalf("empty folder: %v", v.Err)
	}
}
