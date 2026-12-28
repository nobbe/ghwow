package cli

import (
	"context"
	"fmt"
	"strconv"

	"ghwow/internal/install"
)

// cmdVerify compares the files of the installed addons with what their installs put there, and
// says which addons have files that were changed or lost. It changes nothing.
func (a *App) cmdVerify(_ context.Context, args []string) error {
	var c common
	fs := a.newFlags("verify")
	c.register(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	views, err := readViews(root, a.selector(c))
	if err != nil {
		return err
	}
	bad := 0
	for _, v := range views {
		if v.Err != nil {
			fmt.Fprintln(a.Out, v.Err)
			continue
		}
		fmt.Fprintf(a.Out, "%s\n", label(v.Ref.Prefix.Name, v.Ref.Client.Name, true))
		addons, err := selectAddons(v.Ref.Prefix, words)
		if err != nil {
			return err
		}
		sess, err := a.openSession(v.Ref)
		if err != nil {
			return err
		}
		bad += a.printVerified(sess.VerifyAddons(v.AddonsDir, addons))
	}
	if bad > 0 {
		return fmt.Errorf("%d addon(s) have files that were changed or lost (`ghwow update --force <addon>` fetches them again)", bad)
	}
	return nil
}

// printVerified says what the check found and returns how many addons have damage.
func (a *App) printVerified(res []install.Verified) int {
	bad, unknown := 0, 0
	for _, r := range res {
		switch {
		case r.Unknown:
			unknown++
		case r.Fine():
		default:
			bad++
			fmt.Fprintf(a.Out, "  ! %s: %d changed, %d missing\n", r.Repo, len(r.Modified), len(r.Missing))
			for _, f := range firstN(r.Missing, 3) {
				fmt.Fprintf(a.Out, "      missing  %s\n", shown(f))
			}
			for _, f := range firstN(r.Modified, 3) {
				fmt.Fprintf(a.Out, "      changed  %s\n", shown(f))
			}
		}
	}
	fmt.Fprintf(a.Out, "  %d addon(s) checked, %d with changed or missing files", len(res)-unknown, bad)
	if unknown > 0 {
		fmt.Fprintf(a.Out, "; %d have no record yet (they were installed before files were recorded: `ghwow update --force` records them)", unknown)
	}
	fmt.Fprintln(a.Out)
	return bad
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return append(s[:n:n], fmt.Sprintf("... and %d more", len(s)-n))
	}
	return s
}

// shown is a file name made safe to print: a name from an archive can hold control characters
// (an escape sequence moves the cursor or rewrites the screen), so such a name is quoted.
func shown(name string) string {
	for _, r := range name {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return strconv.Quote(name)
		}
	}
	return name
}
