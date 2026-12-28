package syncer

import (
	"context"
	"path/filepath"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/state"
)

func TestTwoPrefixesWithOneSyncNameShareTheList(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a := &config.Prefix{Name: "battlenet", Addons: []config.Addon{{Repo: "o/a", Mode: "release"}}}
	res, err := List(context.Background(), tr, state.New(filepath.Join(t.TempDir(), "s.json")), a, nil, Options{Host: "h"})
	if err != nil || res.File != "battlenet.json" {
		t.Fatalf("%+v %v", res, err)
	}
	b := &config.Prefix{Name: "default", SyncName: "battlenet"}
	res, err = List(context.Background(), tr, state.New(filepath.Join(t.TempDir(), "s2.json")), b, nil, Options{Host: "h", Action: Pull})
	if err != nil || res.File != "battlenet.json" {
		t.Fatalf("%+v %v", res, err)
	}
}
