package gplay

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestLiveResolve resolves a small free app and checks a paid one is refused.
//
//	GPLAY_LIVE=1 GPLAY_EMAIL=... GPLAY_AAS_TOKEN=... \
//	  [GPLAY_FREE_APP=org.fdroid.fdroid] [GPLAY_PAID_APP=...] go test -run Live .
func TestLiveResolve(t *testing.T) {
	if os.Getenv("GPLAY_LIVE") != "1" {
		t.Skip("set GPLAY_LIVE=1 to run tests against Google")
	}
	email, aas := os.Getenv("GPLAY_EMAIL"), os.Getenv("GPLAY_AAS_TOKEN")
	if email == "" || aas == "" {
		t.Skip("GPLAY_EMAIL and GPLAY_AAS_TOKEN are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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

	free := os.Getenv("GPLAY_FREE_APP")
	if free == "" {
		free = "com.google.android.calculator" // small, free, Google-published
	}
	app, d, err := c.Resolve(ctx, free, 0)
	if err != nil {
		t.Fatalf("resolve %s: %v", free, err)
	}
	if len(d.Files) == 0 || d.Files[0].URL == "" {
		t.Fatalf("no file URLs for %s", free)
	}
	t.Logf("%s %s (%d): %d files", app.Package, app.VersionName, app.VersionCode, len(d.Files)) // no URLs: they are secrets

	if paid := os.Getenv("GPLAY_PAID_APP"); paid != "" {
		if _, _, err := c.Resolve(ctx, paid, 0); !errors.Is(err, ErrNotFree) {
			t.Fatalf("paid app %s: err = %v, want ErrNotFree", paid, err)
		}
	}
}
