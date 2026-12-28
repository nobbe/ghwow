package lock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOnlyOneHoldsTheLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state") // made on demand
	ctx := context.Background()
	unlock, err := Take(ctx, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Take(ctx, dir, 0); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second run is turned away: %v", err)
	}
	unlock()
	again, err := Take(ctx, dir, 0)
	if err != nil {
		t.Fatalf("free again after unlock: %v", err)
	}
	again()
}

func TestWaitingGetsTheLockWhenItIsFreed(t *testing.T) {
	dir := t.TempDir()
	unlock, _ := Take(context.Background(), dir, 0)
	go func() { time.Sleep(300 * time.Millisecond); unlock() }()
	start := time.Now()
	got, err := Take(context.Background(), dir, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got()
	if time.Since(start) < 250*time.Millisecond || time.Since(start) > 3*time.Second {
		t.Fatalf("waited %v", time.Since(start))
	}
}

func TestWaitEndsWhenTimeIsUpOrTheContextEnds(t *testing.T) {
	dir := t.TempDir()
	hold, _ := Take(context.Background(), dir, 0)
	defer hold()
	if _, err := Take(context.Background(), dir, 300*time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Fatalf("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := Take(ctx, dir, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
}

func TestUnusableFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	if _, err := Take(context.Background(), file, 0); err == nil {
		t.Fatal("a folder that is a file")
	}
	if _, err := Take(context.Background(), filepath.Join(file, "sub"), 0); err == nil {
		t.Fatal("under a file")
	}
	ro := t.TempDir()
	if os.Geteuid() != 0 {
		os.Chmod(ro, 0o500)
		defer os.Chmod(ro, 0o755)
		if _, err := Take(context.Background(), ro, 0); err == nil {
			t.Fatal("a folder that cannot be written")
		}
	}
}
