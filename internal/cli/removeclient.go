package cli

import (
	"fmt"

	"ghwow/internal/client"
)

func (a *App) cmdRemoveClient(args []string) error {
	words, err := parse(a.newFlags("remove-client"), args)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usagef("remove-client takes one client as PREFIX/CLIENT, as `ghwow list` shows it")
	}
	if err := client.Remove(a.Paths.Config, a.store(), words[0]); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "removed %s from the config; no files were touched, and the addon list is kept\n", words[0])
	return nil
}
