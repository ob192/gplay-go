// Command upstreamwatch reports upstream changes to the files this project
// vendors or ports from (listed in upstream.json at the repository root).
//
// For each file it asks the host for the last commit that touched the path.
// If that differs from the recorded commit it prints a unified diff between
// the two versions. For vendored files it also checks that the local copy is
// byte-identical to the recorded upstream version.
//
// Exit codes: 0 nothing changed, 1 upstream changed or local drift, 2 error.
//
//	go run ./tools/upstreamwatch [-manifest upstream.json] [-root .] [-max-diff-lines 300]
//
// GITHUB_TOKEN, if set, is sent to the GitHub API to raise its rate limit.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Entry is one tracked upstream file.
type Entry struct {
	Name   string `json:"name"`
	Role   string `json:"role"` // vendored | ported | signal
	Host   string `json:"host"` // github | gitlab
	Repo   string `json:"repo"`
	Ref    string `json:"ref"`
	Path   string `json:"path"`
	Commit string `json:"commit"`
	Local  string `json:"local,omitempty"`
}

// Manifest is upstream.json.
type Manifest struct {
	Files []Entry `json:"files"`
}

// Hosts holds API base URLs (tests point them at a fake).
type Hosts struct {
	GitHubAPI, GitHubRaw, GitLabAPI string
	GitHubToken                     string
	HTTP                            *http.Client
}

// DefaultHosts are the public endpoints.
func DefaultHosts() Hosts {
	return Hosts{
		GitHubAPI: "https://api.github.com",
		GitHubRaw: "https://raw.githubusercontent.com",
		GitLabAPI: "https://gitlab.com/api/v4",
		HTTP:      &http.Client{Timeout: 30 * time.Second},
	}
}

// Result is the outcome for one entry.
type Result struct {
	Entry       Entry
	Latest      string
	Changed     bool   // upstream has a newer commit for the path
	LocalDrift  bool   // vendored file differs from the recorded upstream version
	Diff        string // unified diff recorded..latest (possibly truncated)
	DiffSkipped string // why no diff was produced, if any
	Err         error
}

func main() {
	manifest := flag.String("manifest", "upstream.json", "manifest of tracked files")
	root := flag.String("root", ".", "repository root (local paths are relative to it)")
	maxLines := flag.Int("max-diff-lines", 300, "truncate each diff after this many lines (0 = no diff)")
	flag.Parse()

	m, err := loadManifest(*manifest)
	if err != nil {
		fmt.Fprintln(os.Stderr, "upstreamwatch:", err)
		os.Exit(2)
	}
	h := DefaultHosts()
	h.GitHubToken = os.Getenv("GITHUB_TOKEN")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	results := Check(ctx, h, m, *root, *maxLines)
	os.Exit(Report(os.Stdout, results))
}

func loadManifest(path string) (*Manifest, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path from the command line
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i, e := range m.Files {
		if e.Name == "" || e.Repo == "" || e.Path == "" || e.Commit == "" || (e.Host != "github" && e.Host != "gitlab") {
			return nil, fmt.Errorf("%s: entry %d is incomplete or has an unknown host", path, i)
		}
		if e.Role == "vendored" && e.Local == "" {
			return nil, fmt.Errorf("%s: vendored entry %q needs a local path", path, e.Name)
		}
	}
	return &m, nil
}

// Check examines every entry.
func Check(ctx context.Context, h Hosts, m *Manifest, root string, maxLines int) []Result {
	out := make([]Result, 0, len(m.Files))
	for _, e := range m.Files {
		out = append(out, checkOne(ctx, h, e, root, maxLines))
	}
	return out
}

func checkOne(ctx context.Context, h Hosts, e Entry, root string, maxLines int) Result {
	r := Result{Entry: e}
	latest, err := lastCommit(ctx, h, e)
	if err != nil {
		r.Err = err
		return r
	}
	r.Latest = latest
	r.Changed = latest != e.Commit

	var recorded []byte
	if e.Role == "vendored" || (r.Changed && maxLines > 0) {
		if recorded, err = fileAt(ctx, h, e, e.Commit); err != nil {
			r.Err = fmt.Errorf("fetch recorded version: %w", err)
			return r
		}
	}
	if e.Role == "vendored" {
		local, err := os.ReadFile(filepath.Join(root, e.Local)) //nolint:gosec // path from the repository's own manifest
		if err != nil {
			r.Err = err
			return r
		}
		r.LocalDrift = sha256.Sum256(local) != sha256.Sum256(recorded)
	}
	if r.Changed && maxLines > 0 {
		current, err := fileAt(ctx, h, e, latest)
		if err != nil {
			r.Err = fmt.Errorf("fetch current version: %w", err)
			return r
		}
		r.Diff, r.DiffSkipped = unifiedDiff(ctx, e.Path, recorded, current, e.Commit[:min(12, len(e.Commit))], latest[:min(12, len(latest))], maxLines)
	}
	return r
}

// Report prints the results and returns the exit code.
func Report(w io.Writer, results []Result) int {
	code := 0
	for _, r := range results {
		e := r.Entry
		switch {
		case r.Err != nil:
			fmt.Fprintf(w, "ERROR    %-18s %s:%s: %v\n", e.Name, e.Repo, e.Path, r.Err)
			code = 2
			continue
		case r.Changed:
			fmt.Fprintf(w, "CHANGED  %-18s %s:%s %s -> %s (%s)\n", e.Name, e.Repo, e.Path, short(e.Commit), short(r.Latest), e.Role)
			if code == 0 {
				code = 1
			}
		default:
			fmt.Fprintf(w, "ok       %-18s %s:%s at %s\n", e.Name, e.Repo, e.Path, short(e.Commit))
		}
		if r.LocalDrift {
			fmt.Fprintf(w, "DRIFT    %-18s local %s differs from upstream %s\n", e.Name, e.Local, short(e.Commit))
			if code == 0 {
				code = 1
			}
		}
		if r.Diff != "" {
			fmt.Fprintln(w, r.Diff)
		} else if r.DiffSkipped != "" {
			fmt.Fprintf(w, "         (no diff: %s)\n", r.DiffSkipped)
		}
	}
	return code
}

func short(c string) string { return c[:min(12, len(c))] }

func lastCommit(ctx context.Context, h Hosts, e Entry) (string, error) {
	switch e.Host {
	case "github":
		u := fmt.Sprintf("%s/repos/%s/commits?path=%s&sha=%s&per_page=1",
			h.GitHubAPI, e.Repo, url.QueryEscape(e.Path), url.QueryEscape(e.Ref))
		var commits []struct {
			SHA string `json:"sha"`
		}
		if err := getJSON(ctx, h, u, true, &commits); err != nil {
			return "", err
		}
		if len(commits) == 0 {
			return "", errors.New("no commits for path (moved or deleted upstream?)")
		}
		return commits[0].SHA, nil
	case "gitlab":
		u := fmt.Sprintf("%s/projects/%s/repository/commits?path=%s&ref_name=%s&per_page=1",
			h.GitLabAPI, url.PathEscape(e.Repo), url.QueryEscape(e.Path), url.QueryEscape(e.Ref))
		var commits []struct {
			ID string `json:"id"`
		}
		if err := getJSON(ctx, h, u, false, &commits); err != nil {
			return "", err
		}
		if len(commits) == 0 {
			return "", errors.New("no commits for path (moved or deleted upstream?)")
		}
		return commits[0].ID, nil
	}
	return "", fmt.Errorf("unknown host %q", e.Host)
}

func fileAt(ctx context.Context, h Hosts, e Entry, commit string) ([]byte, error) {
	var u string
	switch e.Host {
	case "github":
		u = fmt.Sprintf("%s/%s/%s/%s", h.GitHubRaw, e.Repo, commit, e.Path)
	case "gitlab":
		u = fmt.Sprintf("%s/projects/%s/repository/files/%s/raw?ref=%s",
			h.GitLabAPI, url.PathEscape(e.Repo), url.PathEscape(e.Path), commit)
	}
	return get(ctx, h, u, false)
}

func getJSON(ctx context.Context, h Hosts, u string, githubAPI bool, v any) error {
	b, err := get(ctx, h, u, githubAPI)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func get(ctx context.Context, h Hosts, u string, githubAPI bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if githubAPI && h.GitHubToken != "" {
		req.Header.Set("Authorization", "Bearer "+h.GitHubToken)
	}
	req.Header.Set("User-Agent", "gplay-go-upstreamwatch")
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", u, resp.StatusCode)
	}
	return body, nil
}

// unifiedDiff runs diff -u on the two versions. It returns the diff (cut
// after maxLines) or the reason there is none.
func unifiedDiff(ctx context.Context, path string, a, b []byte, aLabel, bLabel string, maxLines int) (string, string) {
	if bytes.Equal(a, b) {
		return "", "content identical (commit touched other files or only metadata)"
	}
	diffBin, err := exec.LookPath("diff")
	if err != nil {
		return "", "the diff program is not installed"
	}
	dir, err := os.MkdirTemp("", "upstreamwatch-*")
	if err != nil {
		return "", err.Error()
	}
	defer func() { _ = os.RemoveAll(dir) }()
	fa, fb := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(fa, a, 0o600); err != nil {
		return "", err.Error()
	}
	if err := os.WriteFile(fb, b, 0o600); err != nil {
		return "", err.Error()
	}
	cmd := exec.CommandContext(ctx, diffBin, "-u", //nolint:gosec // fixed program, temp files
		"--label", path+"@"+aLabel, "--label", path+"@"+bLabel, fa, fb)
	out, err := cmd.Output()
	var ee *exec.ExitError
	if err != nil && (!errors.As(err, &ee) || ee.ExitCode() != 1) { // 1 means "files differ"
		return "", "diff failed: " + err.Error()
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) > maxLines {
		lines = append(lines[:maxLines], fmt.Sprintf("... diff truncated (%d more lines)", len(lines)-maxLines))
	}
	return strings.Join(lines, "\n"), ""
}
