package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveCLI runs login, details and download from a clean state dir.
// The OAuth token is single-use: each run needs a fresh one.
//
//	GPLAY_LIVE=1 GPLAY_EMAIL=... GPLAY_OAUTH_TOKEN=oauth2_4/... [GPLAY_SPLIT_APP=...] \
//	  go test -run Live ./cmd/gplay
func TestLiveCLI(t *testing.T) {
	if os.Getenv("GPLAY_LIVE") != "1" {
		t.Skip("set GPLAY_LIVE=1 to run tests against Google")
	}
	if os.Getenv(envEmail) == "" || os.Getenv(envOAuthToken) == "" {
		t.Skip("GPLAY_EMAIL and a fresh GPLAY_OAUTH_TOKEN are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	state, out := t.TempDir(), t.TempDir()
	vars := map[string]string{
		envEmail: os.Getenv(envEmail), envOAuthToken: os.Getenv(envOAuthToken), envStateDir: state,
	}
	getenv := func(k string) string { return vars[k] }
	cli := func(args ...string) (int, string, string) {
		var so, se strings.Builder
		code := run(ctx, args, env{strings.NewReader(""), &so, &se, getenv, realBackend{}})
		return code, so.String(), se.String()
	}
	tos := []string{}
	if os.Getenv("GPLAY_ACCEPT_TOS") == "1" {
		tos = append(tos, "--accept-tos")
	}

	if code, _, se := cli(append([]string{"login"}, tos...)...); code != exitOK {
		t.Fatalf("login: exit %d: %s", code, se)
	}
	delete(vars, envOAuthToken) // single-use; later commands use the stored AAS token

	pkg := os.Getenv("GPLAY_SPLIT_APP")
	if pkg == "" {
		pkg = "com.google.android.calculator"
	}
	code, so, se := cli("details", "--json", pkg)
	if code != exitOK {
		t.Fatalf("details: exit %d: %s", code, se)
	}
	var d detailsJSON
	if err := json.Unmarshal([]byte(so), &d); err != nil || d.VersionCode == 0 {
		t.Fatalf("details JSON: %v %s", err, so)
	}

	code, so, se = cli("download", "--json", "--output", "bundle", "--dir", out, pkg)
	if code != exitOK {
		t.Fatalf("download: exit %d: %s", code, se)
	}
	var r downloadJSON
	if err := json.Unmarshal([]byte(so), &r); err != nil || len(r.Files) == 0 || r.Bundle == "" {
		t.Fatalf("download JSON: %v %s", err, so)
	}
}
