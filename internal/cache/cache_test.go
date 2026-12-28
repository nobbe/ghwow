package cache

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGetAndPutWithExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	s := &Store{Dir: filepath.Join(t.TempDir(), "c"), Now: func() time.Time { return now }}
	var got []string
	if s.Get("search", "k", time.Minute, &got) {
		t.Fatal("nothing saved yet")
	}
	if err := s.Put("search", "k", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if !s.Get("search", "k", time.Minute, &got) || len(got) != 2 {
		t.Fatalf("%v", got)
	}
	now = now.Add(2 * time.Minute)
	if s.Get("search", "k", time.Minute, &got) {
		t.Fatal("too old")
	}
	if !s.Get("search", "k", time.Hour, &got) {
		t.Fatal("old but allowed")
	}
	var wrong int
	if s.Get("search", "k", time.Hour, &wrong) {
		t.Fatal("an answer of another kind is no hit")
	}
	if s.Get("other", "k", time.Hour, &got) {
		t.Fatal("another name is another file")
	}
}

func TestOnlyTheNewestEntriesStay(t *testing.T) {
	n := int64(0)
	s := &Store{Dir: t.TempDir(), Now: func() time.Time { n++; return time.Unix(n, 0) }}
	for i := 0; i < maxEntries+5; i++ {
		if err := s.Put("x", fmt.Sprint(i), i); err != nil {
			t.Fatal(err)
		}
	}
	var v int
	if s.Get("x", "0", time.Hour*1000, &v) || !s.Get("x", fmt.Sprint(maxEntries+4), time.Hour*1000, &v) {
		t.Fatal("the oldest went, the newest stayed")
	}
}

func TestDamagedFileIsStartedOver(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.json"), []byte("{not json"), 0o644)
	s := &Store{Dir: dir}
	var v int
	if s.Get("x", "k", time.Hour, &v) {
		t.Fatal("no hit in a damaged file")
	}
	if err := s.Put("x", "k", 5); err != nil || !s.Get("x", "k", time.Hour, &v) || v != 5 {
		t.Fatalf("%v %d", err, v)
	}
}

func TestNilStoreAndErrors(t *testing.T) {
	var s *Store
	var v int
	if s.Get("x", "k", time.Hour, &v) || s.Put("x", "k", 1) != nil {
		t.Fatal("a missing cache does nothing")
	}
	if err := (&Store{Dir: t.TempDir()}).Put("x", "k", make(chan int)); err == nil {
		t.Fatal("something that cannot be saved")
	}
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	if err := (&Store{Dir: filepath.Join(file, "sub")}).Put("x", "k", 1); err == nil {
		t.Fatal("a folder that cannot be made")
	}
}
