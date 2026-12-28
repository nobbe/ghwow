package client

import (
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/config"
)

func rootFor(t *testing.T, addons ...string) *config.Root {
	t.Helper()
	p := &config.Prefix{Name: "battlenet"}
	for _, a := range addons {
		p.Clients = append(p.Clients, &config.Client{Name: config.ClientName(a), AddonsDir: a})
	}
	return &config.Root{Prefixes: []*config.Prefix{p}}
}

func TestResolveDetectsAndOverrides(t *testing.T) {
	inst, addons := install(t, "_forever_")
	put(t, filepath.Join(inst, ".build.info"), hdr+row("1.60.1.71619", "wowf"))
	put(t, filepath.Join(inst, "_forever_", "Wow.exe"), "")
	root := rootFor(t, addons)
	v, err := One(root, config.Selector{})
	if err != nil || v.Interface != 16001 || v.Flavor != "forever" || v.Ref.Key() != "battlenet/forever" || v.AddonsDir != addons {
		t.Fatalf("%+v %v", v, err)
	}
	n := 99999
	root.Prefixes[0].Clients[0].Interface = &n
	if v := Resolve(config.ClientRef{Prefix: root.Prefixes[0], Client: root.Prefixes[0].Clients[0]}); v.Interface != 99999 || v.Err != nil || v.Info.Interface != 16001 {
		t.Fatalf("the config's number wins over the detected one: %+v", v)
	}
}

func TestResolveWithoutAnInterfaceNumber(t *testing.T) {
	_, addons := install(t, "_retail_")
	root := rootFor(t, addons)
	if _, err := One(root, config.Selector{}); err == nil || !strings.Contains(err.Error(), "battlenet/retail: cannot detect") {
		t.Fatalf("%v", err)
	}
	views, err := ResolveAll(root, config.Selector{})
	if err != nil || len(views) != 1 || views[0].Err == nil {
		t.Fatalf("ResolveAll keeps the error on the view: %+v %v", views, err)
	}
}

func TestSelectionErrorsPass(t *testing.T) {
	_, a := install(t, "_retail_")
	_, b := install(t, "_forever_")
	root := rootFor(t, a, b)
	if _, err := ResolveAll(root, config.Selector{Prefix: "nope"}); err == nil {
		t.Fatal("no match should fail")
	}
	if _, err := One(root, config.Selector{}); err == nil || !strings.Contains(err.Error(), "several clients") {
		t.Fatalf("%v", err)
	}
	if _, err := One(root, config.Selector{Prefix: "nope"}); err == nil {
		t.Fatal("no match should fail")
	}
}
