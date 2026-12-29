package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ghwow/internal/github"
	"ghwow/internal/install"
)

// releases is GitHub with a newest ghwow that can change, and a count of the questions.
type releases struct {
	tag   string
	err   error
	asked int
	install.Source
}

func (r *releases) LatestRelease(context.Context, string) (github.Release, error) {
	r.asked++
	return github.Release{TagName: r.tag}, r.err
}

func versionService(t *testing.T, version string, rel *releases) (*Service, *time.Time) {
	t.Helper()
	s := setupService(t)
	s.Source = rel
	s.Version = version
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	return s, &now
}

func TestANewerGhwowIsToldAndGitHubIsAskedOnceAnHour(t *testing.T) {
	rel := &releases{tag: "v0.2.1"}
	s, now := versionService(t, "v0.2.0", rel)
	ctx := context.Background()
	got, err := s.NewVersion(ctx, false)
	if err != nil || got.Version != "v0.2.1" || got.URL != "https://github.com/nobbe/ghwow/releases/tag/v0.2.1" {
		t.Fatalf("%+v %v", got, err)
	}
	*now = now.Add(59 * time.Minute)
	if got, _ = s.NewVersion(ctx, false); got.Version != "v0.2.1" || rel.asked != 1 {
		t.Fatalf("the answer of this hour is kept: %+v, asked %d", got, rel.asked)
	}
	*now = now.Add(2 * time.Minute)
	rel.tag = "v0.3.0"
	if got, _ = s.NewVersion(ctx, false); got.Version != "v0.3.0" || rel.asked != 2 {
		t.Fatalf("after an hour it asks again: %+v, asked %d", got, rel.asked)
	}
	// a clock that went backwards does not keep the old answer for ever
	*now = now.Add(-72 * time.Hour)
	s.NewVersion(ctx, false)
	if rel.asked != 3 {
		t.Errorf("asked %d", rel.asked)
	}
	// after the update the old answer is old news
	s.Version = "v0.3.0"
	if got, _ = s.NewVersion(ctx, false); got.Version != "" {
		t.Errorf("nothing newer than v0.3.0: %+v", got)
	}
}

func TestNoLookWhenItIsOffOrNotARelease(t *testing.T) {
	rel := &releases{tag: "v0.2.1"}
	s, _ := versionService(t, "v0.2.0", rel)
	ctx := context.Background()
	if err := s.SetVersionCheck(false); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Settings(); st.VersionCheck {
		t.Error("the switch says on")
	}
	if got, err := s.NewVersion(ctx, false); got.Version != "" || err != nil || rel.asked != 0 {
		t.Fatalf("off means no question: %+v %v %d", got, err, rel.asked)
	}
	if got, _ := s.NewVersion(ctx, true); got.Version != "v0.2.1" || rel.asked != 1 {
		t.Errorf("force asks anyway: %+v", got)
	}
	s.SetVersionCheck(true)
	s.Version = "" // a build from source
	if got, _ := s.NewVersion(ctx, true); got.Version != "" || rel.asked != 1 {
		t.Errorf("a build that is no release never asks: %+v", got)
	}
}

func TestAFailedLookIsReportedAndNotRemembered(t *testing.T) {
	rel := &releases{tag: "v0.2.1", err: errors.New("offline")}
	s, _ := versionService(t, "v0.2.0", rel)
	if _, err := s.NewVersion(context.Background(), false); err == nil {
		t.Fatal("the failure was hidden")
	}
	rel.err = nil
	if got, err := s.NewVersion(context.Background(), false); err != nil || got.Version != "v0.2.1" || rel.asked != 2 {
		t.Fatalf("%+v %v %d: asked again right away", got, err, rel.asked)
	}
}

func TestATamperedAnswerOnDiskIsNotTrusted(t *testing.T) {
	s, _ := versionService(t, "v0.2.0", &releases{tag: "v0.2.1"})
	p := s.loadPrefs()
	p.LastCheck, p.LatestSeen = s.now().Unix(), "v9.9.9-x/../../evil?"
	s.savePrefs(p)
	if got, _ := s.NewVersion(context.Background(), false); got.Version != "" || got.URL != "" {
		t.Errorf("%+v", got)
	}
}

func TestAnAnswerThatCannotBeKeptIsAnError(t *testing.T) {
	s, _ := versionService(t, "v0.2.0", &releases{tag: "v0.2.1"})
	file := filepath.Join(t.TempDir(), "afile")
	os.WriteFile(file, nil, 0o644)
	s.Paths.State = filepath.Join(file, "state.json") // a folder that is a file
	if _, err := s.NewVersion(context.Background(), true); err == nil {
		t.Error("the failure to save was hidden")
	}
}

func TestUpgradeAsksForARelease(t *testing.T) {
	s, _ := versionService(t, "dev", &releases{tag: "v0.2.1"})
	if _, err := s.Upgrade(context.Background()); err == nil {
		t.Error("a build that is no release was upgraded")
	}
	s.Version = "v0.2.0"
	s.Exe = func() (string, error) { return "", errors.New("no program") }
	if _, err := s.Upgrade(context.Background()); err == nil {
		t.Error("an unknown program was replaced")
	}
	s.Exe = func() (string, error) { return filepath.Join(t.TempDir(), "ghwow"), nil }
	if _, err := s.Upgrade(context.Background()); err == nil { // the fake release has no files to install
		t.Error("a release without a build was installed")
	}
	s.Version = "v0.2.1"
	if _, err := s.Upgrade(context.Background()); err == nil {
		t.Error("nothing newer: nothing to install")
	}
	if p, err := s.exe(); err != nil || p == "" {
		t.Errorf("%q %v", p, err)
	}
	s.Exe = nil
	if p, err := s.exe(); err != nil || p == "" {
		t.Errorf("the running program: %q %v", p, err)
	}
}

func TestTheClockIsTimeNowByDefault(t *testing.T) {
	if d := time.Since((&Service{}).now()); d < 0 || d > time.Minute {
		t.Errorf("%v", d)
	}
}

func TestANewVersionIsToldAboutOnce(t *testing.T) {
	rel := &releases{tag: "v0.2.1"}
	s, now := versionService(t, "v0.2.0", rel)
	ctx := context.Background()
	if got := s.NewVersionToTell(ctx); got.Version != "v0.2.1" {
		t.Fatalf("%+v", got)
	}
	*now = now.Add(3 * time.Hour)
	if got := s.NewVersionToTell(ctx); got.Version != "" {
		t.Fatalf("told already: %+v", got)
	}
	rel.tag = "v0.2.2"
	*now = now.Add(3 * time.Hour)
	if got := s.NewVersionToTell(ctx); got.Version != "v0.2.2" {
		t.Fatalf("a newer one is news again: %+v", got)
	}
	rel.err = errors.New("offline")
	*now = now.Add(3 * time.Hour)
	if got := s.NewVersionToTell(ctx); got.Version != "" {
		t.Fatalf("%+v", got)
	}
}
