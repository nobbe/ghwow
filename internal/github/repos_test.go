package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRepoHelpers(t *testing.T) {
	var paths []string
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath()+"|"+r.Header.Get("Accept"))
		switch {
		case r.URL.Path == "/repos/o/n":
			io.WriteString(w, `{"default_branch":"develop"}`)
		case strings.HasSuffix(r.URL.Path, "/commits/feat/x y"):
			io.WriteString(w, `{"sha":"0123abc"}`)
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			io.WriteString(w, `{"tag_name":"v1.2","assets":[{"id":7,"name":"n-forever.zip","size":10},{"id":8,"name":"n.zip"}]}`)
		case strings.Contains(r.URL.Path, "/tarball/"):
			io.WriteString(w, "TAR")
		case strings.Contains(r.URL.Path, "/releases/assets/"):
			io.WriteString(w, "ZIP")
		default:
			w.WriteHeader(404)
		}
	}, "")
	ctx := context.Background()
	if b, err := c.DefaultBranch(ctx, "o/n"); err != nil || b != "develop" {
		t.Fatalf("%q %v", b, err)
	}
	if s, err := c.HeadSHA(ctx, "o/n", "feat/x y"); err != nil || s != "0123abc" {
		t.Fatalf("%q %v", s, err)
	}
	rel, err := c.LatestRelease(ctx, "o/n")
	if err != nil || rel.TagName != "v1.2" || len(rel.Assets) != 2 || rel.Assets[0].ID != 7 || rel.Assets[0].Size != 10 {
		t.Fatalf("%+v %v", rel, err)
	}
	if d, err := c.Tarball(ctx, "o/n", "v1.2"); err != nil || string(d) != "TAR" {
		t.Fatalf("%s %v", d, err)
	}
	if d, err := c.ReleaseAsset(ctx, "o/n", 7); err != nil || string(d) != "ZIP" {
		t.Fatalf("%s %v", d, err)
	}
	want := "/repos/o/n/commits/feat/x%20y|application/vnd.github+json"
	if paths[1] != want {
		t.Fatalf("the branch must be escaped: %q, want %q", paths[1], want)
	}
	if !strings.HasSuffix(paths[3], "|application/vnd.github+json") {
		t.Fatalf("a tarball is asked for like any API path (octet-stream gets a 415): %q", paths[3])
	}
	if !strings.HasSuffix(paths[4], "|application/octet-stream") {
		t.Fatalf("assets are asked for as octet-stream: %q", paths[4])
	}
}

func TestRepoHelpersOnBadAnswers(t *testing.T) {
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{}`) }, "")
	ctx := context.Background()
	if _, err := c.DefaultBranch(ctx, "o/n"); err == nil {
		t.Error("no default branch")
	}
	if _, err := c.HeadSHA(ctx, "o/n", "main"); err == nil {
		t.Error("no sha")
	}
	if _, err := c.LatestRelease(ctx, "o/n"); err == nil {
		t.Error("no tag")
	}
	c, _ = serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, "")
	if _, err := c.DefaultBranch(ctx, "o/n"); !IsNotFound(err) {
		t.Errorf("%v", err)
	}
	if _, err := c.HeadSHA(ctx, "o/n", "main"); !IsNotFound(err) {
		t.Errorf("%v", err)
	}
	if _, err := c.LatestRelease(ctx, "o/n"); !IsNotFound(err) {
		t.Errorf("%v", err)
	}
	if _, err := c.Tarball(ctx, "o/n", "main"); !IsNotFound(err) {
		t.Errorf("%v", err)
	}
}

func TestCompare(t *testing.T) {
	var path string
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		io.WriteString(w, `{"commits":[{"sha":"aaa","commit":{"message":"First line\n\nbody"}},{"sha":"bbb","commit":{"message":"  Second  "}}]}`)
	}, "")
	got, err := c.Compare(context.Background(), "o/n", "abc123", "def456")
	if err != nil || len(got) != 2 || got[0] != (Commit{"aaa", "First line"}) || got[1] != (Commit{"bbb", "Second"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if path != "/repos/o/n/compare/abc123...def456" {
		t.Fatalf("path %s", path)
	}
	bad, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, "")
	if _, err := bad.Compare(context.Background(), "o/n", "a", "b"); !IsNotFound(err) {
		t.Fatalf("%v", err)
	}
}

func TestGetFileAndPutFile(t *testing.T) {
	var gotPath, gotQuery, gotMethod string
	var gotBody map[string]string
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotMethod = r.URL.EscapedPath(), r.URL.RawQuery, r.Method
		switch {
		case r.Method == http.MethodPut:
			gotBody = map[string]string{}
			json.NewDecoder(r.Body).Decode(&gotBody)
			io.WriteString(w, "{}")
		case strings.HasSuffix(r.URL.Path, "/big.json"):
			if r.Header.Get("Accept") == "application/vnd.github.raw+json" {
				io.WriteString(w, "BIGDATA")
				return
			}
			io.WriteString(w, `{"type":"file","sha":"s2","encoding":"none","content":""}`)
		case strings.HasSuffix(r.URL.Path, "/dir"):
			io.WriteString(w, `{"type":"dir","sha":"s3"}`)
		case strings.HasSuffix(r.URL.Path, "/bad.json"):
			io.WriteString(w, `{"type":"file","sha":"s4","encoding":"base64","content":"!!!"}`)
		case strings.HasSuffix(r.URL.Path, "/none.json"):
			w.WriteHeader(404)
		default:
			io.WriteString(w, `{"type":"file","sha":"s1","encoding":"base64","content":"aGVs\nbG8="}`)
		}
	}, "")
	ctx := context.Background()
	f, err := c.GetFile(ctx, "o/n", "a b/x.json", "dev")
	if err != nil || string(f.Data) != "hello" || f.SHA != "s1" {
		t.Fatalf("%+v %v", f, err)
	}
	if gotPath != "/repos/o/n/contents/a%20b/x.json" || gotQuery != "ref=dev" {
		t.Fatalf("%s %s", gotPath, gotQuery)
	}
	if f, err := c.GetFile(ctx, "o/n", "big.json", ""); err != nil || string(f.Data) != "BIGDATA" || f.SHA != "s2" {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := c.GetFile(ctx, "o/n", "dir", ""); err == nil || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("%v", err)
	}
	if _, err := c.GetFile(ctx, "o/n", "bad.json", ""); err == nil {
		t.Fatal("bad base64")
	}
	if _, err := c.GetFile(ctx, "o/n", "none.json", ""); !IsNotFound(err) {
		t.Fatalf("%v", err)
	}
	if err := c.PutFile(ctx, "o/n", "x.json", "dev", []byte("hi"), "s1", "msg"); err != nil {
		t.Fatal(err)
	}
	if gotMethod != "PUT" || gotBody["content"] != "aGk=" || gotBody["sha"] != "s1" || gotBody["branch"] != "dev" || gotBody["message"] != "msg" {
		t.Fatalf("%s %v", gotMethod, gotBody)
	}
	c.PutFile(ctx, "o/n", "x.json", "", []byte("hi"), "", "m")
	if _, has := gotBody["sha"]; has || gotBody["branch"] != "" {
		t.Fatalf("a new file has no sha: %v", gotBody)
	}
}

func TestIsPrivate(t *testing.T) {
	var body string
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/gone" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, body)
	}, "")
	ctx := context.Background()
	for _, tc := range []struct {
		body string
		want bool
	}{{`{"private":true}`, true}, {`{"private":false}`, false}, {`{}`, false}} {
		body = tc.body
		if got, err := c.IsPrivate(ctx, "o/n"); err != nil || got != tc.want {
			t.Errorf("%s: %v %v", tc.body, got, err)
		}
	}
	if _, err := c.IsPrivate(ctx, "o/gone"); !IsNotFound(err) {
		t.Fatalf("%v", err)
	}
}
