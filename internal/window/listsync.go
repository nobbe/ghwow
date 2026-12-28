package window

import (
	"reflect"

	"github.com/golang-gui/goui/gui"
)

// A list that is given all its items again (SetItems) starts over: the table scrolls back to the
// top and forgets where it was. These keep the table where it is by telling the model only what
// changed.

// syncItems makes the model hold items by changing as little as it can: an item that is the same
// stays, one that differs is replaced where it stands, and what is added or removed is inserted or
// removed at its place. The items are told apart by id.
func syncItems[T any](m *gui.SliceListModel[T], items []T, id func(T) string) {
	old := make([]T, m.ItemsCount())
	for i := range old {
		old[i] = m.ItemAt(i)
	}
	// what is the same at the start and at the end stays where it is
	p := 0
	for p < len(old) && p < len(items) && id(old[p]) == id(items[p]) {
		p++
	}
	s := 0
	for s < len(old)-p && s < len(items)-p && id(old[len(old)-1-s]) == id(items[len(items)-1-s]) {
		s++
	}
	for i := 0; i < p; i++ {
		replaceIfChanged(m, i, old[i], items[i])
	}
	for i := 0; i < s; i++ {
		replaceIfChanged(m, len(old)-1-i, old[len(old)-1-i], items[len(items)-1-i])
	}
	for i := len(old) - s - 1; i >= p; i-- { // from the end, so that the places stay right
		m.Remove(i)
	}
	for i := p; i < len(items)-s; i++ {
		m.Insert(i, items[i])
	}
}

func replaceIfChanged[T any](m *gui.SliceListModel[T], at int, was, now T) {
	if !reflect.DeepEqual(was, now) {
		m.Set(at, now)
	}
}

// touchItems makes the table draw the items with these ids again, for when what they look like
// changed but not what they hold (a line that was opened or shut).
func touchItems[T any](m *gui.SliceListModel[T], id func(T) string, ids ...string) {
	for i := 0; i < m.ItemsCount(); i++ {
		it := m.ItemAt(i)
		for _, want := range ids {
			if id(it) == want {
				m.Set(i, it)
				break
			}
		}
	}
}
