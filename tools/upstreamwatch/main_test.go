package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHosts serves GitHub and GitLab APIs from fixed data:
// latest[path] is the newest commit; content[commit+":"+path] the file.
type fakeHosts struct {
	latest  map[string]string
	content map[string]string
	auth    []string
}

func (f *fakeHosts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.EscapedPath()
	switch {
	case strings.HasPrefix(p, "/gh-api/repos/"):
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		sha, ok := f.latest[r.URL.Query().Get("path")]
		if !ok {
			_, _ = w.Write([]byte("[]"))
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{{"sha": sha}})
	case strings.HasPrefix(p, "/gh-raw/"):
		// /gh-raw/<owner>/<repo>/<commit>/<path...>
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/gh-raw/"), "/", 4)
		f.serveFile(w, parts[2], parts[3])
	case strings.HasPrefix(p, "/gl/projects/") && strings.Contains(p, "/repository/commits"):
		_ = json.NewEncoder(w).Encode([]map[string]string{{"id": f.latest[r.URL.Query().Get("path")]}})
	case strings.HasPrefix(p, "/gl/projects/") && strings.HasSuffix(p, "/raw"):
		i := strings.Index(p, "/repository/files/")
		path := strings.TrimSuffix(p[i+len("/repository/files/"):], "/raw")
		path = strings.ReplaceAll(path, "%2F", "/")
		f.serveFile(w, r.URL.Query().Get("ref"), path)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeHosts) serveFile(w http.ResponseWriter, commit, path string) {
	c, ok := f.content[commit+":"+path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = w.Write([]byte(c))
}

func setup(t *testing.T, f *fakeHosts) Hosts {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return Hosts{GitHubAPI: srv.URL + "/gh-api", GitHubRaw: srv.URL + "/gh-raw", GitLabAPI: srv.URL + "/gl",
		GitHubToken: "TEST-TOKEN", HTTP: srv.Client()}
}

func TestReportsDiffForOlderRecordedCommit(t *testing.T) {
	if _, err := exec.LookPath("diff"); err != nil {
		t.Skip("diff not installed")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "local.proto"), []byte("message A {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeHosts{
		latest: map[string]string{"p/G.proto": "new0000000000000", "aurora/x.kt": "same000000000000"},
		content: map[string]string{
			"old0000000000000:p/G.proto":   "message A {}\n",
			"new0000000000000:p/G.proto":   "message A {}\nmessage B {}\n",
			"same000000000000:aurora/x.kt": "x",
		},
	}
	h := setup(t, f)
	m := &Manifest{Files: []Entry{
		{Name: "proto", Role: "vendored", Host: "github", Repo: "o/r", Ref: "master", Path: "p/G.proto", Commit: "old0000000000000", Local: "local.proto"},
		{Name: "signal", Role: "signal", Host: "gitlab", Repo: "g/p", Ref: "master", Path: "aurora/x.kt", Commit: "same000000000000"},
	}}
	results := Check(context.Background(), h, m, root, 50)
	var out bytes.Buffer
	code := Report(&out, results)
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, out.String())
	}
	for _, want := range []string{"CHANGED  proto", "+message B {}", "--- p/G.proto@old000000000", "ok       signal"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "DRIFT") {
		t.Errorf("local copy equals the recorded version; no drift expected:\n%s", out.String())
	}
	if f.auth[0] != "Bearer TEST-TOKEN" {
		t.Errorf("GitHub token not sent: %q", f.auth)
	}
}

func TestUnchangedAndDrift(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "d.props"), []byte("edited locally\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeHosts{
		latest:  map[string]string{"d.props": "c1"},
		content: map[string]string{"c1:d.props": "upstream\n"},
	}
	h := setup(t, f)
	m := &Manifest{Files: []Entry{{Name: "dev", Role: "vendored", Host: "github", Repo: "o/r", Ref: "master", Path: "d.props", Commit: "c1", Local: "d.props"}}}
	var out bytes.Buffer
	if code := Report(&out, Check(context.Background(), h, m, root, 50)); code != 1 || !strings.Contains(out.String(), "DRIFT") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}

	if err := os.WriteFile(filepath.Join(root, "d.props"), []byte("upstream\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Report(&out, Check(context.Background(), h, m, root, 50)); code != 0 {
		t.Fatalf("exit %d, want 0:\n%s", code, out.String())
	}
}

func TestErrors(t *testing.T) {
	f := &fakeHosts{latest: map[string]string{}, content: map[string]string{}}
	h := setup(t, f)
	m := &Manifest{Files: []Entry{{Name: "gone", Role: "ported", Host: "github", Repo: "o/r", Ref: "master", Path: "moved.rs", Commit: "c1"}}}
	var out bytes.Buffer
	if code := Report(&out, Check(context.Background(), h, m, t.TempDir(), 50)); code != 2 || !strings.Contains(out.String(), "moved or deleted") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

func TestManifestValidation(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"bad host":        `{"files":[{"name":"a","host":"svn","repo":"r","path":"p","commit":"c"}]}`,
		"vendored no loc": `{"files":[{"name":"a","role":"vendored","host":"github","repo":"r","path":"p","commit":"c"}]}`,
		"not json":        `{`,
	} {
		p := filepath.Join(dir, "m.json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadManifest(p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The real manifest must load.
	if _, err := loadManifest("../../upstream.json"); err != nil {
		t.Fatalf("upstream.json: %v", err)
	}
}
