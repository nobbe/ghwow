package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, openBrowser, Options{}, 15*time.Minute))
}

// run is main with the streams, the way to open a page, where GitHub is (in base) and how long to
// wait handed in, so that it can be tested.
func run(args []string, out, errOut io.Writer, open func(string), base Options, wait time.Duration) int {
	o := base
	fs := flag.NewFlagSet("ghapp", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.StringVar(&o.Name, "name", "ghwow", "the name of the app (it must be unique on GitHub)")
	fs.StringVar(&o.Homepage, "homepage", "https://github.com/nobbe/ghwow", "the app's homepage")
	fs.StringVar(&o.Org, "org", "", "register it for this organization instead of for you")
	fs.BoolVar(&o.Starring, "starring", false, "also ask for the permission to star repositories (not every account type allows it in a manifest)")
	fs.BoolVar(&o.CreateRepos, "create-repos", true, "also ask for Administration (write), so that the app can create the sync repository (a strong permission; -create-repos=false leaves it out)")
	noOpen := fs.Bool("no-open", false, "do not open the browser")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	addr := o.Addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(errOut, "error:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if *noOpen {
		open = nil
	}
	c, err := register(ctx, o, ln, open, out)
	if err != nil {
		fmt.Fprintln(errOut, "error:", err)
		return 1
	}
	fmt.Fprint(out, next(c, o))
	return 0
}

func openBrowser(url string) {
	cmd := exec.Command("xdg-open", url)
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	}
	_ = cmd.Start()
}
