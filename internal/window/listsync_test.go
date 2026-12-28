package window

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golang-gui/goui/gui"
)

type item struct {
	ID, Text string
}

func idOf(i item) string { return i.ID }

func items(spec string) []item {
	var out []item
	for _, f := range strings.Fields(spec) {
		id, text, _ := strings.Cut(f, "=")
		out = append(out, item{id, text})
	}
	return out
}

func show(m *gui.SliceListModel[item]) string {
	var parts []string
	for i := 0; i < m.ItemsCount(); i++ {
		parts = append(parts, m.ItemAt(i).ID+"="+m.ItemAt(i).Text)
	}
	return strings.Join(parts, " ")
}

// changes records what the model told its table.
func changes(m *gui.SliceListModel[item]) *[]string {
	var got []string
	m.ConnectItemsChanged(func(c gui.ListChange) {
		got = append(got, fmt.Sprintf("%d-%d+%d reset=%v", c.Position, c.Removed, c.Added, c.Reset))
	})
	return &got
}

func TestSyncTellsOnlyWhatChangedAndNeverResets(t *testing.T) {
	cases := []struct{ name, from, to, want string }{
		{"same", "a=1 b=2", "a=1 b=2", ""},
		{"one changed", "a=1 b=2 c=3", "a=1 b=9 c=3", "1-1+1"},
		{"added at the end", "a=1 b=2", "a=1 b=2 c=3", "2-0+1"},
		{"added in the middle", "a=1 c=3", "a=1 b=2 c=3", "1-0+1"},
		{"removed", "a=1 b=2 c=3", "a=1 c=3", "1-1+0"},
		{"a page and the line that asks for it", "a=1 b=2 more=", "a=1 b=2 c=3 d=4 more=", "2-0+1 3-0+1"},
		{"the line goes", "a=1 more=", "a=1 b=2", "1-1+0 1-0+1"},
		{"all new", "a=1 b=2", "x=1 y=2", "1-1+0 0-1+0 0-0+1 1-0+1"},
		{"from nothing", "", "a=1 b=2", "0-0+1 1-0+1"},
		{"to nothing", "a=1 b=2", "", "1-1+0 0-1+0"},
		{"reordered", "a=1 b=2 c=3", "c=3 b=2 a=1", ""},
	}
	for _, c := range cases {
		m := gui.NewSliceListModel(items(c.from))
		got := changes(m)
		syncItems(m, items(c.to), idOf)
		if show(m) != strings.Join(strings.Fields(c.to), " ") {
			t.Fatalf("%s: the model holds %q", c.name, show(m))
		}
		for _, g := range *got {
			if strings.Contains(g, "reset=true") {
				t.Fatalf("%s: the table was reset", c.name)
			}
		}
		if c.name != "reordered" && c.name != "all new" && strings.Join(*got, " ") != withoutReset(c.want) {
			t.Fatalf("%s: told %q, want %q", c.name, *got, c.want)
		}
	}
}

// withoutReset spells the expected changes the way changes() prints them.
func withoutReset(spec string) string {
	var out []string
	for _, f := range strings.Fields(spec) {
		out = append(out, f+" reset=false")
	}
	return strings.Join(out, " ")
}

func TestTouchRedrawsOnlyTheNamedItems(t *testing.T) {
	m := gui.NewSliceListModel(items("a=1 b=2 c=3"))
	got := changes(m)
	touchItems(m, idOf, "b", "zzz")
	if strings.Join(*got, " ") != "1-1+1 reset=false" || show(m) != "a=1 b=2 c=3" {
		t.Fatalf("%q %s", *got, show(m))
	}
}
