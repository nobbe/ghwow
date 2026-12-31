// Package cli is ghwow's command line: it reads the arguments, chooses the client(s) to work on and
// calls the packages that do the work.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/install"
	"ghwow/internal/lutris"
	"ghwow/internal/search"
	"ghwow/internal/syncer"
)

// Source is what the commands need from GitHub. *github.Client is one.
type Source interface {
	install.Source
	Compare(ctx context.Context, repo, base, head string) ([]github.Commit, error)
	syncer.Files
}

// App is one run of the program with everything it depends on handed in, so that a test can run it
// against a fake GitHub and temporary files.
type App struct {
	Out, Err io.Writer
	Paths    config.Paths
	Sel      config.Selector // from the environment; flags override it
	Source   Source
	// Access names where the GitHub token comes from, for `list`; nil leaves it out.
	Access func(ctx context.Context) string
	// Login is ghwow's own saved login, for `auth`; nil leaves `auth` out. Who asks GitHub whose
	// token is in use, for `auth status`.
	Login *github.Login
	Who   func(ctx context.Context) (github.Account, error)
	// GUI opens the window and returns when it is closed; nil in a program built without one.
	GUI func(ctx context.Context, args []string) error
	// Search and Stars are GitHub's search and starring, for `search`, `star` and `unstar`; nil
	// leaves them out.
	Search search.Source
	Stars  search.Stars
	// Procs lists the programs that run, for `watch`; nil means this system cannot be watched.
	Procs func() ([]string, error)
	// HasDisplay says whether a window can be shown (not so over ssh); nil means no.
	HasDisplay func() bool
	Version    string
	// NewVersion says which newer ghwow there is that has not been told about yet ("" if none); nil
	// leaves it out.
	NewVersion func(ctx context.Context) string
	// SelfPath is the program that runs (the one `self-update` replaces); "" leaves it out.
	SelfPath string
	// Hook keeps the Lutris game file in step with the config; nil leaves Lutris alone.
	Hook *lutris.Hook
	// Now is the clock; time.Now if nil. Notify shows a desktop message; nil shows none.
	Now    func() time.Time
	Notify func(title, body string)
	// WoWRunning says whether the game is running; nil means it is not.
	WoWRunning func() bool
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// usageError is a mistake in how the program was called: it is reported with the usage hint.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return &usageError{fmt.Sprintf(format, args...)} }

const usageText = `usage: ghwow [command] [options]

commands:
  list                    show the configured addons of each client
  watch                   bring the addons up to date when Battle.net starts and send the settings up when the
                          game closes (the window does this too while it is open)
  search WORDS            find addons on GitHub for a client (--install 1,3 adds some of what it finds)
  modules NAME            find addons that need the addon folder NAME, e.g. the modules of BigWigs
                          (--install 1,3 adds some of what it finds)
  star REPO...            star addons you like on GitHub (unstar takes the star away)
  gui                     the window (what ghwow does when started without a command, if it can show one)
  check [names]           show what is new, change nothing (the default without a window)
  update [names]          update all (or the named) addons
  verify [names]          look for files of installed addons that were changed or lost
  add REPO                add an addon and install it
  remove NAME             uninstall an addon and take it off the list
  remove-client PREFIX/CLIENT
                          take a client (a game that is gone) out of the config; no files are touched
  init --dir PATH         set up the config for a client
  auth login|status|logout
                          log in to GitHub in the browser without the gh tool (needed to star and to sync
                          through a private repository), see who is logged in, or log out
  sync [pull|push|status|setup]
                          keep each prefix's addon list in step with a private GitHub repo or a folder
  hook install|remove|status
                          the Lutris pre-launch command that runs prelaunch
  prelaunch               (run by Lutris) update the addons before the game starts
  postexit                (run by Lutris) send the settings up after the game has closed
  self-update [--check]   install the newest ghwow over this one (--check only tells whether there is one)
  version

Choose the client with --prefix NAME and --client NAME (or GHWOW_PREFIX, GHWOW_CLIENT).
Commands that change things need one client, or --all when there are several.`

// Run runs the command in args (without the program name) and returns the exit status.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		args = []string{"check"}
		if a.GUI != nil && a.HasDisplay != nil && a.HasDisplay() {
			args = []string{"gui"}
		}
	}
	cmd, rest := args[0], args[1:]
	if keepsHook(cmd) {
		a.keepHook()
	}
	unlock, err := a.lockFor(ctx, cmd, rest)
	if err != nil {
		return a.finish(err)
	}
	if unlock != nil {
		defer unlock()
	}
	switch cmd {
	case "list":
		err = a.cmdList(ctx, rest)
	case "check":
		err = a.cmdCheck(ctx, rest)
	case "update":
		err = a.cmdUpdate(ctx, rest)
	case "verify":
		err = a.cmdVerify(ctx, rest)
	case "add":
		err = a.cmdAdd(ctx, rest)
	case "remove":
		err = a.cmdRemove(ctx, rest)
	case "remove-client":
		err = a.cmdRemoveClient(rest)
	case "init":
		err = a.cmdInit(rest)
	case "auth":
		err = a.cmdAuth(ctx, rest)
	case "sync":
		err = a.cmdSync(ctx, rest)
	case "hook":
		err = a.cmdHook(rest)
	case "postexit":
		err = a.cmdPostexit(ctx, rest)
	case "prelaunch":
		err = a.cmdPrelaunch(ctx, rest)
	case "search":
		err = a.cmdSearch(ctx, rest)
	case "modules":
		err = a.cmdModules(ctx, rest)
	case "star":
		err = a.cmdStar(ctx, rest, true)
	case "unstar":
		err = a.cmdStar(ctx, rest, false)
	case "watch":
		err = a.cmdWatch(ctx, rest)
	case "gui":
		err = a.cmdGUI(ctx, rest)
	case "self-update":
		err = a.cmdSelfUpdate(ctx, rest)
	case "version", "--version", "-V":
		fmt.Fprintln(a.Out, "ghwow", a.Version)
	case "help", "--help", "-h":
		fmt.Fprintln(a.Out, usageText)
	default:
		err = usagef("unknown command %q", cmd)
	}
	return a.finish(err)
}

func (a *App) finish(err error) int {
	var ue *usageError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &ue):
		fmt.Fprintf(a.Err, "error: %s\n\n%s\n", ue.msg, usageText)
		return 2
	}
	fmt.Fprintf(a.Err, "error: %v\n", err)
	return 1
}

// common holds the flags every command that chooses clients takes.
type common struct {
	prefix, client string
	all            bool
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.prefix, "prefix", "", "work on this Wine prefix (a Lutris game's own addon list)")
	fs.StringVar(&c.client, "client", "", "work on this WoW client inside it (e.g. forever, classic_era)")
	fs.BoolVar(&c.all, "all", false, "every client the other flags allow")
}

// selector is the environment's choice, overridden by the flags.
func (a *App) selector(c common) config.Selector {
	s := a.Sel
	if c.prefix != "" {
		s.Prefix = c.prefix
	}
	if c.client != "" {
		s.Client = c.client
	}
	return s
}

// newFlags makes a flag set that reports to the app's error stream and does not exit.
func (a *App) newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("ghwow "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse reads the flags in args wherever they stand among the plain words, so that both
// `update --force Gargul` and `update Gargul --force` work. It returns the plain words.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, &usageError{err.Error()}
		}
		args = fs.Args()
		if len(args) == 0 {
			return words, nil
		}
		words = append(words, args[0])
		args = args[1:]
	}
}

// label tells the clients apart in the output when there are several.
func label(prefix, client string, several bool) string {
	if !several {
		return ""
	}
	return "[" + prefix + "/" + client + "] "
}

func joinNames(names []string) string { return strings.Join(names, ", ") }
