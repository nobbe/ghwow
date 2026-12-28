package lutris

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ghwow/internal/config"
)

// Hook is what is needed to keep a game file in step with the config.
type Hook struct {
	Games   string           // Lutris's games folder
	Home    string           // the user's home, for "~" in prefixes
	Exe     string           // the ghwow program the command will run
	Running func() bool      // is Lutris running? (it may rewrite the file when it is); nil means no
	Now     func() time.Time // for the backup's name; nil means time.Now
}

func (h Hook) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// IsRunning says whether Lutris is running; a Hook with no Running func says no.
func (h Hook) IsRunning() bool { return h.Running != nil && h.Running() }

// Running tells whether Lutris is running right now.
func Running() bool {
	return exec.Command("pgrep", "-f", "[/ ]lutris$|bin/lutris ").Run() == nil
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_-]+$`)

// shellQuote quotes one word for a POSIX shell, the way Python's shlex.quote does.
func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// Command is the pre-launch command for a prefix.
func (h Hook) Command(timeout float64, releasesOnly bool, prefix string) string {
	argv := []string{h.Exe, "prelaunch", "--timeout", strconv.FormatFloat(timeout, 'g', -1, 64)}
	if prefix != "" {
		argv = append(argv, "--prefix", prefix)
	}
	if releasesOnly {
		argv = append(argv, "--releases-only")
	}
	for i, a := range argv {
		argv[i] = shellQuote(a)
	}
	return strings.Join(argv, " ")
}

// DefaultTimeout is how long the pre-launch command waits when the config does not say.
const DefaultTimeout = 60

// Settings are the prefix's [lutris] section with the defaults filled in.
func Settings(l config.Lutris) (timeout float64, releasesOnly bool) {
	timeout = DefaultTimeout
	if l.Timeout != nil {
		timeout = *l.Timeout
	}
	return timeout, l.ReleasesOnly != nil && *l.ReleasesOnly
}

// Wanted is the command the config asks for in a prefix.
func (h Hook) Wanted(p *config.Prefix) string {
	t, r := Settings(p.Lutris)
	return h.Command(t, r, p.Name)
}

// PostCommand is the post-exit command for a prefix: it sends the settings up once the game is closed.
func (h Hook) PostCommand(timeout float64, prefix string) string {
	argv := []string{h.Exe, "postexit", "--timeout", strconv.FormatFloat(timeout, 'g', -1, 64)}
	if prefix != "" {
		argv = append(argv, "--prefix", prefix)
	}
	for i, a := range argv {
		argv[i] = shellQuote(a)
	}
	return strings.Join(argv, " ")
}

// edit is a game file being brought in line with the config.
type edit struct {
	text string
	did  []string // what was changed, for the message
	note string   // something that was left as it is, and why
}

// Ensure makes the game file match `hook` in the prefix's [lutris] section:
//
//	hook = true   the command must be there (added or corrected when missing or out of date)
//	hook = false  our command must not be there (removed if it is ours)
//	not set       nothing is touched
//
// post says whether there is also a post-exit command, which sends the settings up when the game
// closes. It never replaces a command that is not ours, and while Lutris runs it only reports,
// since Lutris may overwrite the file. A prefix without a Lutris game is not an error.
// The result is a message about what was done or left, or "" when nothing needed doing.
func (h Hook) Ensure(p *config.Prefix, post bool) (string, error) {
	want := p.Lutris.Hook
	if want == nil || len(p.Clients) == 0 {
		return "", nil
	}
	game, err := Find(h.Games, h.Home, config.ExpandUser(p.Clients[0].AddonsDir), p.Lutris.Game)
	if err != nil {
		return "", nil // no Lutris, or no game for this client: nothing to keep in step
	}
	text, err := readFile(game)
	if err != nil {
		return "", nil
	}
	e := &edit{text: text}
	h.pre(p, *want, e)
	h.post(p, *want && post, e)
	if len(e.did) == 0 {
		return e.note, nil
	}
	what := strings.Join(e.did, ", ")
	if h.IsRunning() {
		return fmt.Sprintf("lutris hook: %s needs the hook %s but Lutris is running; will fix it the next time ghwow runs without Lutris", Name(game), what), nil
	}
	if _, err := Write(game, e.text, h.now()); err != nil {
		return "", err
	}
	return fmt.Sprintf("lutris hook: %s in %s (config says hook = %t)", what, Name(game), *want), nil
}

// pre keeps the pre-launch command in step.
func (h Hook) pre(p *config.Prefix, want bool, e *edit) {
	cur, wait := Get(e.text)
	if !want {
		if Ours(cur) {
			e.text, e.did = Unset(e.text), append(e.did, "removed")
		}
		return
	}
	desired := h.Wanted(p)
	switch {
	case cur == desired && wait == "true":
	case cur != "" && !Ours(cur):
		e.note = fmt.Sprintf("lutris hook: another pre-launch command (%s); leaving it (config wants the hook)", cur)
	default:
		e.text, e.did = Set(e.text, desired), append(e.did, "installed")
	}
}

// post keeps the post-exit command in step.
func (h Hook) post(p *config.Prefix, want bool, e *edit) {
	cur := GetPost(e.text)
	if !want {
		if OursPost(cur) {
			e.text, e.did = UnsetPost(e.text), append(e.did, "post-exit removed")
		}
		return
	}
	t, _ := Settings(p.Lutris)
	desired := h.PostCommand(t, p.Name)
	switch {
	case cur == desired:
	case cur != "" && !OursPost(cur):
		if e.note == "" {
			e.note = fmt.Sprintf("lutris hook: another post-exit command (%s); leaving it", cur)
		}
	default:
		e.text, e.did = SetPost(e.text, desired), append(e.did, "post-exit installed")
	}
}
