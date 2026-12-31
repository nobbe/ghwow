package config

import (
	"errors"
	"strings"
	"testing"
)

func TestAPrefixWithoutClientKeepsItsAddons(t *testing.T) {
	idle := "[[prefix]]\nname = \"old\"\n\n[[prefix.addon]]\nrepo = \"o/a\"\nmode = \"release\"\n"
	root, err := Parse([]byte(idle))
	if !errors.Is(err, ErrEmpty) || root == nil || len(root.Idle) != 1 || len(root.Prefixes) != 0 {
		t.Fatalf("got %+v, %v", root, err)
	}
	if text := string(Marshal(root)); !strings.Contains(text, `repo = "o/a"`) {
		t.Fatalf("not written back: %s", text)
	}
	if err := AddClient(root, "new", &Client{Name: "c", AddonsDir: "/n"}); err != nil || len(root.Idle) != 1 {
		t.Fatalf("another prefix: %+v, %v", root, err)
	}
	if err := AddClient(root, "OLD", &Client{Name: "c", AddonsDir: "/o"}); err != nil {
		t.Fatal(err)
	}
	if len(root.Idle) != 0 || len(root.Prefixes) != 2 || len(root.Prefixes[1].Addons) != 1 {
		t.Fatalf("got %+v", root)
	}
	if _, err := Parse([]byte(idle + "\n[[prefix]]\nname = \"bad\"\n")); err == nil {
		t.Error("a prefix with neither client nor addons is a mistake")
	}
}
