package cli

import (
	"context"
	"errors"
	"fmt"

	"ghwow/internal/config"
	"ghwow/internal/github"
)

// revokeURL is where a login of a GitHub App is taken back on GitHub.
const revokeURL = "https://github.com/settings/applications"

// cmdAuth is `ghwow auth login|status|logout`: ghwow's own login, the one that needs no gh tool.
func (a *App) cmdAuth(ctx context.Context, args []string) error {
	if a.Login == nil {
		return errors.New("logging in is not available in this build")
	}
	if len(args) == 0 {
		return usagef("auth needs login, status or logout")
	}
	switch args[0] {
	case "login":
		return a.authLogin(ctx, args[1:])
	case "status":
		return a.authStatus(ctx)
	case "logout":
		return a.authLogout()
	}
	return usagef("auth: unknown command %q (login, status or logout)", args[0])
}

func (a *App) authLogin(ctx context.Context, args []string) error {
	var clientID string
	fs := a.newFlags("auth login")
	fs.StringVar(&clientID, "client-id", "", "the client id of the GitHub App to log in with (default: [sync] client_id, GHWOW_CLIENT_ID, or ghwow's own)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if clientID == "" {
		var err error
		if clientID, err = github.ClientID(config.SyncOf(a.Paths.Config)); err != nil {
			return err
		}
	}
	err := a.Login.DeviceLogin(ctx, clientID, func(d github.DeviceCode) {
		fmt.Fprintf(a.Out, "Open %s and type this code:\n\n    %s\n\nWaiting for you to approve it (Ctrl+C gives up) ...\n", d.VerificationURI, d.UserCode)
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Logged in. The token is saved in %s (readable by you only).\n", a.Login.Path)
	if a.Access != nil {
		if via := a.Access(ctx); via != string(github.FromLogin) {
			fmt.Fprintf(a.Out, "Note: ghwow uses %s first, so that is still the one in use.\n", via)
		}
	}
	return nil
}

func (a *App) authStatus(ctx context.Context) error {
	via := "no token, public data only"
	if a.Access != nil {
		via = a.Access(ctx)
	}
	fmt.Fprintf(a.Out, "token in use: %s\n", via)
	if a.Who != nil {
		switch acct, err := a.Who(ctx); {
		case err != nil:
			fmt.Fprintf(a.Out, "GitHub account: not known (%s)\n", firstLine(err))
		case acct.ScopesKnown:
			fmt.Fprintf(a.Out, "GitHub account: %s (permissions: %s)\n", acct.Login, joinOr(acct.Scopes, "none"))
		default:
			fmt.Fprintf(a.Out, "GitHub account: %s\n", acct.Login)
		}
	}
	tok, _ := a.Login.Token(ctx)
	if tok != "" {
		fmt.Fprintf(a.Out, "ghwow's own login: saved in %s\n", a.Login.Path)
	} else {
		fmt.Fprintln(a.Out, "ghwow's own login: none (run `ghwow auth login`)")
	}
	return nil
}

func (a *App) authLogout() error {
	removed, err := a.Login.Logout()
	if err != nil {
		return err
	}
	if !removed {
		fmt.Fprintln(a.Out, "There was no saved login.")
		return nil
	}
	fmt.Fprintf(a.Out, "Removed the saved login. GitHub still lists the authorization; take it back at %s if you want it gone there too.\n", revokeURL)
	return nil
}

func joinOr(list []string, none string) string {
	if len(list) == 0 {
		return none
	}
	out := list[0]
	for _, s := range list[1:] {
		out += ", " + s
	}
	return out
}
