package gplay

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestLiveLogin logs in against Google with a throwaway account, then logs in
// again and checks the cached session is reused (same device ID).
//
//	GPLAY_LIVE=1 GPLAY_EMAIL=... GPLAY_AAS_TOKEN=... [GPLAY_DEVICE=px_9a] \
//	  [GPLAY_ACCEPT_TOS=1] go test -run Live .
func TestLiveLogin(t *testing.T) {
	if os.Getenv("GPLAY_LIVE") != "1" {
		t.Skip("set GPLAY_LIVE=1 to run tests against Google")
	}
	email, aas := os.Getenv("GPLAY_EMAIL"), os.Getenv("GPLAY_AAS_TOKEN")
	if email == "" || aas == "" {
		t.Skip("GPLAY_EMAIL and GPLAY_AAS_TOKEN are required")
	}
	p, err := DeviceProfile(os.Getenv("GPLAY_DEVICE"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tokens := FileTokenStore{Path: filepath.Join(dir, "tokens.json")}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := tokens.Save(ctx, &Tokens{Email: email, AASToken: NewSecret(aas)}); err != nil {
		t.Fatal(err)
	}
	o := LoginOptions{
		Tokens:      tokens,
		Profile:     p,
		Sessions:    FileSessionStore{Path: filepath.Join(dir, "session.json")},
		AcceptTerms: os.Getenv("GPLAY_ACCEPT_TOS") == "1",
	}

	first, err := Login(ctx, o)
	if err != nil {
		t.Fatalf("first login: %v", err)
	}
	if first.GSFID == 0 || first.DFECookie.IsZero() {
		t.Fatalf("incomplete session: %v", first)
	}
	t.Logf("first login: %v", first) // String() never prints secrets

	second, err := Login(ctx, o)
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	if second.GSFID != first.GSFID || !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatal("second login did a new check-in instead of reusing the cached session")
	}
}
