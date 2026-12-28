package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// browse plays the browser: it fetches the page, and answers like GitHub does after the confirmation.
func browse(base string) func(string) {
	return func(u string) {
		go func() {
			page, err := http.Get(u)
			if err != nil {
				return
			}
			body, _ := io.ReadAll(page.Body)
			page.Body.Close()
			s := string(body)
			state := s[strings.Index(s, "state=")+6:]
			state = state[:strings.Index(state, `"`)]
			http.Get(u + "callback?code=c&state=" + state)
		}()
	}
}

func TestRunRegistersAndSaysWhatIsLeft(t *testing.T) {
	srv, _ := fakeGitHub(t, 201)
	var out, errOut bytes.Buffer
	code := run([]string{"-name", "mine", "-starring"}, &out, &errOut, browse(""), Options{API: srv.URL}, 10*time.Second)
	if code != 0 || !strings.Contains(out.String(), "Iv1.abc") || !strings.Contains(out.String(), "Enable Device Flow") {
		t.Fatalf("exit %d\n%s\n%s", code, out.String(), errOut.String())
	}
	if strings.Contains(out.String(), "SECRET") || strings.Contains(out.String(), "PRIVATE") {
		t.Error("a secret was printed")
	}
}

func TestRunFailures(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-nonsense"}, &out, &errOut, nil, Options{}, time.Second); code != 2 {
		t.Errorf("a bad flag: exit %d", code)
	}
	errOut.Reset()
	if code := run(nil, &out, &errOut, nil, Options{Addr: "256.0.0.1:0"}, time.Second); code != 1 || !strings.Contains(errOut.String(), "error:") {
		t.Errorf("no port to listen on: exit %d %q", code, errOut.String())
	}
	errOut.Reset()
	if code := run([]string{"-no-open"}, &out, &errOut, func(string) { t.Error("the browser was opened") }, Options{}, 50*time.Millisecond); code != 1 || !strings.Contains(errOut.String(), "gave up") {
		t.Errorf("nobody came: exit %d %q", code, errOut.String())
	}
}

func TestOpenBrowserDoesNotWaitForTheBrowser(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no xdg-open: the call must still return
	openBrowser("http://127.0.0.1:1/")
}
