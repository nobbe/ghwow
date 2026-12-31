package client

import (
	"errors"
	"fmt"

	"ghwow/internal/config"
)

// ErrUninstalled is in the Err of a view whose game has been removed from the computer.
var ErrUninstalled = errors.New("the game is no longer installed there, so ghwow leaves the folder alone")

// View is one configured client together with what is known about it.
type View struct {
	Ref       config.ClientRef
	AddonsDir string
	Info      Info
	Interface int    // the config's override if there is one, else the detected number; 0 = unknown
	Flavor    string // = Info.Flavor
	// Err is set when the client cannot be worked on (uninstalled, or no Interface number). It is kept on the view,
	// not returned, so that a command over several clients can report this one and go on.
	Err error
}

// Resolve detects the client and applies the config's override of the Interface number.
func Resolve(ref config.ClientRef) View {
	v := View{Ref: ref, AddonsDir: ref.Client.AddonsDir, Info: Detect(ref.Client.AddonsDir)}
	v.Flavor = v.Info.Flavor
	v.Interface = v.Info.Interface
	if ref.Client.Interface != nil {
		v.Interface = *ref.Client.Interface
	}
	// an `interface = N` in the config says to work on the folder whatever is in it
	if ref.Client.Interface == nil && uninstalled(ref.Client.AddonsDir, v.Flavor) {
		v.Err = fmt.Errorf("%s: %w; if it is gone for good: ghwow remove-client %s", ref.Key(), ErrUninstalled, ref.Key())
	} else if v.Interface == 0 {
		v.Err = fmt.Errorf("%s: cannot detect the client's Interface number (not installed yet?); set `interface = N` on the client to override", ref.Key())
	}
	return v
}

// ResolveAll resolves every client the selector matches.
func ResolveAll(root *config.Root, sel config.Selector) ([]View, error) {
	refs, err := root.Clients(sel)
	if err != nil {
		return nil, err
	}
	views := make([]View, len(refs))
	for i, r := range refs {
		views[i] = Resolve(r)
	}
	return views, nil
}

// One is for the commands that work on exactly one client: it fails if several match or if the
// client has no usable Interface number.
func One(root *config.Root, sel config.Selector) (View, error) {
	ref, err := root.OneClient(sel)
	if err != nil {
		return View{}, err
	}
	v := Resolve(ref)
	return v, v.Err
}
