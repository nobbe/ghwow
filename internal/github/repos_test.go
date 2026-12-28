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

func TestSearchAndInspectCalls(t *testing.T) {
	var gotURL, gotMethod, gotAccept string
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotURL, gotMethod, gotAccept = r.URL.RequestURI(), r.Method, r.Header.Get("Accept")
		switch {
		case strings.HasPrefix(r.URL.Path, "/search/repositories"):
			io.WriteString(w, `{"items":[{"full_name":"o/a","name":"a","default_branch":"main","stargazers_count":7,"description":"d","archived":true,"pushed_at":"2026-01-01T00:00:00Z","language":"Lua","topics":["wow"]}]}`)
		case strings.HasPrefix(r.URL.Path, "/search/code"):
			io.WriteString(w, `{"items":[{"path":"A/A.toc","repository":{"full_name":"o/a"}}]}`)
		case r.URL.Path == "/repos/o/a":
			io.WriteString(w, `{"full_name":"o/a","stargazers_count":3}`)
		case strings.HasPrefix(r.URL.Path, "/repos/o/a/git/trees/"):
			io.WriteString(w, `{"tree":[{"path":"A","type":"tree"},{"path":"A/A.toc","type":"blob"}]}`)
		case strings.HasPrefix(r.URL.Path, "/repos/o/a/contents/"):
			io.WriteString(w, "## Interface: 16001\n")
		case r.URL.Path == "/user/starred/o/yes" && r.Method == http.MethodGet:
			w.WriteHeader(204)
		case r.URL.Path == "/user/starred/o/no" && r.Method == http.MethodGet:
			w.WriteHeader(404)
		case r.URL.Path == "/user/starred" && r.URL.Query().Get("page") == "1":
			io.WriteString(w, `[{"full_name":"O/Yes"}]`)
		case strings.HasPrefix(r.URL.Path, "/user/starred/"):
			w.WriteHeader(204)
		default:
			w.WriteHeader(500)
		}
	}, "")
	ctx := context.Background()
	repos, err := c.SearchRepos(ctx, "fish topic:x", 50, true)
	if err != nil || len(repos) != 1 || repos[0].Stars != 7 || !repos[0].Archived || repos[0].Topics[0] != "wow" {
		t.Fatalf("%+v %v", repos, err)
	}
	for _, want := range []string{"per_page=50", "sort=stars", "order=desc", "q=fish+topic%3Ax"} {
		if !strings.Contains(gotURL, want) {
			t.Errorf("%s lacks %s", gotURL, want)
		}
	}
	c.SearchRepos(ctx, "x", 10, false)
	if strings.Contains(gotURL, "sort=") {
		t.Errorf("ranked by match: %s", gotURL)
	}
	if hits, err := c.SearchCode(ctx, "q"); err != nil || len(hits) != 1 || hits[0].Repo != "o/a" || hits[0].Path != "A/A.toc" {
		t.Fatalf("%+v %v", hits, err)
	}
	if r, err := c.GetRepo(ctx, "o/a"); err != nil || r.Stars != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	if tree, err := c.Tree(ctx, "o/a", "feature/x"); err != nil || len(tree) != 2 || tree[1].Type != "blob" || !strings.Contains(gotURL, "feature%2Fx") {
		t.Fatalf("%+v %v %s", tree, err, gotURL)
	}
	if b, err := c.RawFile(ctx, "o/a", "A/A.toc", "main"); err != nil || !strings.Contains(string(b), "16001") || gotAccept != "application/vnd.github.raw+json" {
		t.Fatalf("%q %v %s", b, err, gotAccept)
	}
	if ok, err := c.IsStarred(ctx, "o/yes"); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if ok, err := c.IsStarred(ctx, "o/no"); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if err := c.Star(ctx, "o/a"); err != nil || gotMethod != http.MethodPut {
		t.Fatalf("%v %s", err, gotMethod)
	}
	if err := c.Unstar(ctx, "o/a"); err != nil || gotMethod != http.MethodDelete {
		t.Fatalf("%v %s", err, gotMethod)
	}
	if set, err := c.Starred(ctx, 3); err != nil || !set["o/yes"] || len(set) != 1 {
		t.Fatalf("%v %v", set, err)
	}
	// errors pass through
	bad, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, "")
	if _, err := bad.SearchRepos(ctx, "x", 1, false); err == nil {
		t.Fatal("search error")
	}
	if _, err := bad.SearchCode(ctx, "x"); err == nil {
		t.Fatal("code error")
	}
	if _, err := bad.Tree(ctx, "o/a", "main"); err == nil {
		t.Fatal("tree error")
	}
	if ok, err := bad.IsStarred(ctx, "o/a"); ok || err == nil {
		t.Fatal("starred error")
	}
	if _, err := bad.Starred(ctx, 2); err == nil {
		t.Fatal("starred list error")
	}
}

func TestRawFileHasASmallLimit(t *testing.T) {
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/big.toc") {
			w.Write(make([]byte, maxRawFile+1))
			return
		}
		io.WriteString(w, "## Interface: 16001\n")
	}, "")
	ctx := context.Background()
	if b, err := c.RawFile(ctx, "o/n", "A/A.toc", "main"); err != nil || !strings.Contains(string(b), "16001") {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := c.RawFile(ctx, "o/n", "A/big.toc", "main"); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("a file over the limit is refused: %v", err)
	}
}

func TestListFilesNamesTheFilesOfTheTopFolder(t *testing.T) {
	var gotPath, gotQuery string
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.RawQuery
		switch {
		case strings.Contains(r.URL.Path, "/empty/"):
			w.WriteHeader(404)
		case strings.Contains(r.URL.Path, "/broken/"):
			w.WriteHeader(500)
		default:
			io.WriteString(w, `[{"name":"a.json","type":"file"},{"name":"sub","type":"dir"},{"name":"b.json","type":"file"}]`)
		}
	}, "")
	got, err := c.ListFiles(context.Background(), "o/cfg", "main")
	if err != nil || strings.Join(got, ",") != "a.json,b.json" || gotPath != "/repos/o/cfg/contents/" || gotQuery != "ref=main" {
		t.Fatalf("%v %v %s %s", got, err, gotPath, gotQuery)
	}
	if got, err := c.ListFiles(context.Background(), "o/empty", ""); got != nil || err != nil {
		t.Errorf("a repository with nothing in it: %v %v", got, err)
	}
	if _, err := c.ListFiles(context.Background(), "o/broken", ""); err == nil {
		t.Error("a failure is an error")
	}
}
