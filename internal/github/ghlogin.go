package github

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"ghwow/internal/quiet"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

// GhInstalled says whether the gh tool can be found.
func GhInstalled() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

var (
	codeRE = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4}\b`)
	urlRE  = regexp.MustCompile(`https://\S+`)
)

// GhLogin lets the gh tool log in to GitHub in the browser: it starts `gh auth login --web`, or
// `gh auth refresh` when refresh is set (gh is logged in already but lacks the scope), and tells
// show the one-time code the user is to type, and the page to type it on. It returns when gh is
// done, that is when the user has approved the login in the browser (or ctx ends).
func GhLogin(ctx context.Context, refresh bool, scope string, show func(DeviceCode)) error {
	path, err := exec.LookPath("gh")
	if err != nil {
		return errors.New("the gh tool is not installed (https://cli.github.com)")
	}
	args := []string{"auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web", "--skip-ssh-key", "--scopes", scope}
	if refresh {
		args = []string{"auth", "refresh", "--hostname", "github.com", "--scopes", scope}
	}
	cmd := quiet.CommandContext(ctx, path, args...)
	// gh may ask for Enter before it opens the browser; a pipe that is written to answers it.
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start gh: %w", err)
	}
	done := make(chan error, 1)
	go func() { err := cmd.Wait(); pw.Close(); done <- err }()
	var out strings.Builder
	shown := false
	sc := bufio.NewScanner(pr)
	for sc.Scan() {
		line := sc.Text()
		out.WriteString(line + "\n")
		if shown {
			continue
		}
		if code := codeRE.FindString(line); code != "" {
			page := "https://github.com/login/device"
			if u := urlRE.FindString(out.String()); u != "" {
				page = strings.TrimRight(u, ".,)")
			}
			shown = true
			show(DeviceCode{UserCode: code, VerificationURI: page})
			io.WriteString(in, "\n")
		}
	}
	in.Close()
	if err := <-done; err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("gh could not log in: %s", lastLine(out.String(), err))
	}
	return nil
}

func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return l
	}
	return err.Error()
}
