package syncer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/prefs"
)

func (w *world) program(local prefs.Shared, o Options) ProgramResult {
	w.t.Helper()
	o.Host = "h"
	r, err := Program(context.Background(), w.tr, w.store, local, o)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

func (w *world) programFile() string {
	b, err := os.ReadFile(filepath.Join(w.dir, "remote", programFile))
	if err != nil {
		return ""
	}
	return string(b)
}

var on = prefs.Shared{AutoUpdate: true}

func TestAChangeMadeHereTravelsToTheOtherMachine(t *testing.T) {
	a := newWorld(t)
	b := otherMachine(a)
	if r := a.program(prefs.Shared{}, Options{Action: Both}); r.Pushed || a.programFile() != "" {
		t.Fatalf("nothing is shared until something is set: %+v", r)
	}
	r := a.program(on, Options{Action: Both})
	if !r.Pushed || r.Pulled || !strings.Contains(a.programFile(), `"auto_update": true`) {
		t.Fatalf("%+v %s", r, a.programFile())
	}
	r = b.program(prefs.Shared{}, Options{Action: Both})
	if !r.Pulled || r.Merged != on || r.Pushed {
		t.Fatalf("the other machine takes it: %+v", r)
	}
	// and it stays: the next run on b, with the value saved, changes nothing
	if r = b.program(on, Options{Action: Both}); r.Pulled || r.Pushed || r.WillPush {
		t.Fatalf("%+v", r)
	}
	// turning it off on b goes back to a
	off := prefs.Shared{}
	if r = b.program(off, Options{Action: Both}); !r.Pushed || r.Merged != off {
		t.Fatalf("%+v", r)
	}
	if r = a.program(on, Options{Action: Both}); !r.Pulled || r.Merged != off {
		t.Fatalf("%+v", r)
	}
}

func TestPushOnlyDoesNotTakeAndPullOnlyDoesNotGive(t *testing.T) {
	a := newWorld(t)
	b := otherMachine(a)
	a.program(on, Options{Action: Both})
	if r := b.program(prefs.Shared{}, Options{Action: Push}); r.Pulled || r.Pushed {
		t.Fatalf("a push brings nothing home and the remote already agrees: %+v", r)
	}
	if r := b.program(prefs.Shared{}, Options{Action: Pull}); !r.Pulled || r.Merged != on {
		t.Fatalf("%+v", r)
	}
}

func TestAChangeMadeHereSurvivesAPullAndIsSentByTheNextPush(t *testing.T) {
	a := newWorld(t)
	a.program(prefs.Shared{}, Options{Action: Both})
	a.program(on, Options{Action: Both})
	a.program(prefs.Shared{}, Options{Action: Both}) // the target now says off
	c := otherMachine(a)
	r := c.program(on, Options{Action: Pull}) // c turned it on and has never synced
	if r.Pulled || r.Pushed || !r.WillPush || r.Merged != on {
		t.Fatalf("a pull keeps what was changed here: %+v", r)
	}
	if r = c.program(on, Options{Action: Push}); !r.Pushed || !strings.Contains(a.programFile(), "true") {
		t.Fatalf("the next push sends it: %+v %s", r, a.programFile())
	}
}

func TestStatusAndDryRunChangeNothingForTheProgramSettings(t *testing.T) {
	w := newWorld(t)
	for _, o := range []Options{{Action: Status}, {Action: Both, DryRun: true}} {
		r := w.program(on, o)
		if !r.WillPush || r.Pushed || w.programFile() != "" {
			t.Fatalf("%+v %+v", o, r)
		}
	}
	if b, _ := w.store.ProgramBase(); b.AutoUpdate {
		t.Fatal("no base was saved")
	}
}

func TestADamagedOrHugeFileIsAnError(t *testing.T) {
	w := newWorld(t)
	os.MkdirAll(filepath.Join(w.dir, "remote"), 0o755)
	os.WriteFile(filepath.Join(w.dir, "remote", programFile), []byte("{nope"), 0o644)
	if _, err := Program(context.Background(), w.tr, w.store, on, Options{Action: Both}); err == nil {
		t.Fatal("damaged")
	}
	os.WriteFile(filepath.Join(w.dir, "remote", programFile), []byte(strings.Repeat(" ", maxProgramFile+1)), 0o644)
	if _, err := Program(context.Background(), w.tr, w.store, on, Options{Action: Both}); err == nil {
		t.Fatal("huge")
	}
	os.WriteFile(w.store.Path(), []byte(`{"program":{"shared":"x"}}`), 0o644)
	if _, err := Program(context.Background(), w.tr, w.store, on, Options{Action: Both}); err == nil {
		t.Fatal("a damaged base")
	}
}

func TestAFailingPutIsAnError(t *testing.T) {
	w := newWorld(t)
	w.tr = &Dir{Path: filepath.Join(w.dir, "file")}
	os.WriteFile(w.tr.Path, []byte("x"), 0o644) // a folder cannot be made inside a file
	if _, err := Program(context.Background(), w.tr, w.store, on, Options{Action: Both}); err == nil {
		t.Fatal("the put failed")
	}
}

func TestEachSettingTravelsOnItsOwn(t *testing.T) {
	a := newWorld(t)
	b := otherMachine(a)
	both := prefs.Shared{AutoUpdate: true, SkipLaunchUpdate: true}
	a.program(both, Options{Action: Both})
	r := b.program(prefs.Shared{}, Options{Action: Both})
	if !r.Pulled || r.Merged != both {
		t.Fatalf("both came: %+v", r)
	}
	// b turns only the launch update back on; a's other setting stays
	back := prefs.Shared{AutoUpdate: true}
	if r = b.program(back, Options{Action: Both}); !r.Pushed || r.Merged != back {
		t.Fatalf("%+v", r)
	}
	if r = a.program(both, Options{Action: Both}); !r.Pulled || r.Merged != back {
		t.Fatalf("%+v", r)
	}
}
