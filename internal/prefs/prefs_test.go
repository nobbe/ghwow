package prefs

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSaveAndLoadKeepEverything(t *testing.T) {
	path := Path(filepath.Join(t.TempDir(), "state", "state.json"))
	if got := Load(path); !reflect.DeepEqual(got, Prefs{}) {
		t.Fatalf("no file is empty prefs: %+v", got)
	}
	want := Prefs{Client: "p/forever", Shared: Shared{AutoUpdate: true}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	if got := Load(path); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "{\"client\":\"p/forever\",\"auto_update\":true,\"skip_launch_update\":false}\n" {
		t.Fatalf("the shared fields sit beside the others: %s", b)
	}
	if !(Shared{}).UpdatesOnLaunch() || (Shared{SkipLaunchUpdate: true}).UpdatesOnLaunch() {
		t.Fatal("updating on launch is the default")
	}
	os.WriteFile(path, []byte("{not json"), 0o644)
	if got := Load(path); !reflect.DeepEqual(got, Prefs{}) {
		t.Fatalf("a damaged file is empty prefs: %+v", got)
	}
}
