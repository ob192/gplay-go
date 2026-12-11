package gplay

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestLiveDownloadBundle downloads a split-APK app, verifies it and bundles it.
//
//	GPLAY_LIVE=1 GPLAY_EMAIL=... GPLAY_AAS_TOKEN=... [GPLAY_SPLIT_APP=...] go test -run Live .
func TestLiveDownloadBundle(t *testing.T) {
	if os.Getenv("GPLAY_LIVE") != "1" {
		t.Skip("set GPLAY_LIVE=1 to run tests against Google")
	}
	email, aas := os.Getenv("GPLAY_EMAIL"), os.Getenv("GPLAY_AAS_TOKEN")
	if email == "" || aas == "" {
		t.Skip("GPLAY_EMAIL and GPLAY_AAS_TOKEN are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	dir := t.TempDir()
	tokens := FileTokenStore{Path: filepath.Join(dir, "tokens.json")}
	if err := tokens.Save(ctx, &Tokens{Email: email, AASToken: NewSecret(aas)}); err != nil {
		t.Fatal(err)
	}
	s, err := Login(ctx, LoginOptions{Tokens: tokens, AcceptTerms: os.Getenv("GPLAY_ACCEPT_TOS") == "1"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	c, err := NewClient(s, ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pkg := os.Getenv("GPLAY_SPLIT_APP")
	if pkg == "" {
		pkg = "com.google.android.calculator" // ships as base + config splits
	}
	res, err := c.Download(ctx, pkg, 0, DownloadOptions{Dir: filepath.Join(dir, "out"), Output: OutputBundle})
	if err != nil {
		t.Fatalf("download %s: %v", pkg, err)
	}
	if len(res.Files) < 2 {
		t.Fatalf("%s delivered %d files; pick a split-APK app with GPLAY_SPLIT_APP", pkg, len(res.Files))
	}
	zr, err := zip.OpenReader(res.Bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	base, _ := os.ReadFile(res.Files[0])
	for _, f := range zr.File {
		if f.Name != "base.apk" {
			continue
		}
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		_ = r.Close()
		if !bytes.Equal(b, base) {
			t.Fatal("base.apk in the bundle differs from the downloaded file")
		}
	}
	t.Logf("%s %s: %d files, bundle written", pkg, res.App.VersionName, len(res.Files))
}
