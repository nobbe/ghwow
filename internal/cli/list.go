package cli

import (
	"context"
	"fmt"
	"strings"

	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/install"
	"ghwow/internal/state"
)

func (a *App) loadRoot() (*config.Root, error) { return config.Load(a.Paths.Config) }

func (a *App) store() *state.Store { return state.New(a.Paths.State) }

func (a *App) openSession(ref config.ClientRef) (*install.Session, error) {
	return install.OpenSession(a.store(), ref.Key())
}

func (a *App) cmdList(ctx context.Context, args []string) error {
	var c common
	fs := a.newFlags("list")
	c.register(fs)
	if _, err := parse(fs, args); err != nil {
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
	via := ""
	if a.Access != nil {
		via = "  (via " + a.Access(ctx) + ")"
	}
	for _, v := range views {
		if v.Err != nil {
			fmt.Fprintln(a.Out, v.Err)
			continue
		}
		sess, err := a.openSession(v.Ref)
		if err != nil {
			return err
		}
		lab := label(v.Ref.Prefix.Name, v.Ref.Client.Name, len(views) > 1)
		fmt.Fprintf(a.Out, "%saddons dir: %s%s\n", lab, v.AddonsDir, via)
		fmt.Fprintf(a.Out, "client: %s  build %s  interface %d  (from %s)\n",
			or(v.Flavor, "?"), or(v.Info.Version, "?"), v.Interface, source(v))
		for _, ad := range v.Ref.Prefix.Addons {
			e, _ := sess.Get(ad.Repo)
			what := strings.Join(e.Folders, ", ")
			if e.Incompatible != "" {
				what = "not for this client"
			}
			fmt.Fprintf(a.Out, "  %-40s %-8s %-12s %s\n", ad.Repo, ad.Mode, install.Short(e.Version), what)
		}
		a.listLocal(v.AddonsDir, sess)
	}
	return nil
}

// listLocal says which folders of the AddOns folder are not from GitHub.
func (a *App) listLocal(addonsDir string, sess *install.Session) {
	var have []string
	for _, e := range sess.Entries() {
		have = append(have, e.Folders...)
	}
	if local := install.LocalFolders(addonsDir, have); len(local) > 0 {
		fmt.Fprintf(a.Out, "not from GitHub (ghwow leaves them alone, but keeps their settings in step): %s\n", strings.Join(local, ", "))
	}
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// source says where the client's Interface number comes from.
func source(v client.View) string {
	switch {
	case v.Ref.Client.Interface != nil:
		return "config"
	case v.Info.Source != "":
		return v.Info.Source
	}
	return "config"
}
