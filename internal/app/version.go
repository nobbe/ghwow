package app

import (
	"context"
	"errors"
	"runtime"
	"time"

	"ghwow/internal/selfupdate"
)

// checkEvery is how long an answer about the newest ghwow is kept before GitHub is asked again.
const checkEvery = time.Hour

// NewVersion is a newer ghwow than this one.
type NewVersion struct {
	Version string // "v0.2.1"
	URL     string // the page of the release
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// NewVersion says whether a newer ghwow has been released ("" Version: no). GitHub is asked at most
// once an hour, and not at all when the person has turned the check off or this is not a release
// build; force asks now whatever the person's wish is (for `ghwow self-update --check`).
func (s *Service) NewVersion(ctx context.Context, force bool) (NewVersion, error) {
	p := s.loadPrefs()
	if s.Version == "" || (!force && p.NoVersionCheck) {
		return NewVersion{}, nil
	}
	if age := s.now().Sub(time.Unix(p.LastCheck, 0)); force || p.LastCheck == 0 || age >= checkEvery || age < 0 {
		info, err := selfupdate.Check(ctx, s.Source, s.Version)
		if err != nil {
			s.Log.Printf("%v", err) // the window says nothing about it; the log does
			return NewVersion{}, err
		}
		p = s.loadPrefs() // it may have changed while GitHub was asked
		p.LastCheck, p.LatestSeen = s.now().Unix(), info.Latest
		if err := s.savePrefs(p); err != nil {
			return NewVersion{}, err
		}
	}
	// compared with this build every time: after an update the answer from before is old news
	// (the file is a person's to edit: the tag is checked again before it goes into a link)
	if selfupdate.ValidTag(p.LatestSeen) && selfupdate.Newer(s.Version, p.LatestSeen) {
		return NewVersion{Version: p.LatestSeen, URL: selfupdate.PageOf(p.LatestSeen)}, nil
	}
	return NewVersion{}, nil
}

// NewVersionToTell is NewVersion, but only for a version that has not been told about yet (it is
// told about once, by a desktop message); it is marked as told.
func (s *Service) NewVersionToTell(ctx context.Context) NewVersion {
	nv, err := s.NewVersion(ctx, false)
	if err != nil || nv.Version == "" {
		return NewVersion{}
	}
	p := s.loadPrefs()
	if p.Told == nv.Version {
		return NewVersion{}
	}
	p.Told = nv.Version
	if s.savePrefs(p) != nil {
		return NewVersion{}
	}
	return nv
}

// SetVersionCheck turns the look for a newer ghwow on or off.
func (s *Service) SetVersionCheck(on bool) error {
	p := s.loadPrefs()
	p.NoVersionCheck = !on
	return s.savePrefs(p)
}

// Upgrade installs the newest ghwow over the running program (see selfupdate.Upgrade). The program
// that runs goes on running; the new one is used when ghwow is started again. It answers with the
// version that was installed.
func (s *Service) Upgrade(ctx context.Context) (NewVersion, error) {
	if !selfupdate.IsRelease(s.Version) {
		return NewVersion{}, errors.New("this is not a release build, so it is not upgraded")
	}
	exe, err := s.exe()
	if err != nil {
		return NewVersion{}, err
	}
	info, err := selfupdate.Upgrade(ctx, s.Source, s.Version, runtime.GOOS, runtime.GOARCH, exe)
	if err != nil {
		return NewVersion{}, err
	}
	return NewVersion{Version: info.Latest, URL: info.URL}, nil
}

func (s *Service) exe() (string, error) {
	if s.Exe != nil {
		return s.Exe()
	}
	return selfupdate.Path()
}
