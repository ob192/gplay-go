package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ob192/gplay-go/internal/secret"
)

func TestFileStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "tokens.json")
	store := FileStore{Path: path}
	exp := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	in := &Tokens{Email: testEmail, AASToken: secret.New(testAAS), AuthToken: secret.New(testAuth), AuthExpiry: exp}

	if err := store.Save(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	out, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.Email != testEmail || out.AASToken.Reveal() != testAAS || out.AuthToken.Reveal() != testAuth || !out.AuthExpiry.Equal(exp) {
		t.Fatalf("round trip mismatch: %+v", out)
	}

	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(path)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("file mode = %v, want 0600", fi.Mode().Perm())
		}
		di, _ := os.Stat(filepath.Dir(path))
		if di.Mode().Perm() != 0o700 {
			t.Errorf("dir mode = %v, want 0700", di.Mode().Perm())
		}
	}

	// No temporary files left behind.
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want 1", len(entries))
	}
}

func TestFileStoreWithoutAuthToken(t *testing.T) {
	store := FileStore{Path: filepath.Join(t.TempDir(), "tokens.json")}
	if err := store.Save(context.Background(), &Tokens{Email: testEmail, AASToken: secret.New(testAAS)}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(store.Path)
	if strings.Contains(string(raw), "auth_expiry") || strings.Contains(string(raw), "auth_token") {
		t.Errorf("empty optional fields should be omitted: %s", raw)
	}
	out, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !out.AuthToken.IsZero() || !out.AuthExpiry.IsZero() {
		t.Errorf("unexpected auth fields: %+v", out)
	}
}

func TestFileStoreErrors(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	_, err := FileStore{Path: filepath.Join(dir, "missing.json")}.Load(ctx)
	if !errors.Is(err, ErrNoTokens) {
		t.Errorf("missing file: err = %v, want ErrNoTokens", err)
	}

	write := func(name, body string, mode os.FileMode) FileStore {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil { // umask-proof
			t.Fatal(err)
		}
		return FileStore{Path: p}
	}

	if runtime.GOOS != "windows" {
		s := write("open.json", `{"version":1,"email":"a","aas_token":"b"}`, 0o644)
		if _, err := s.Load(ctx); err == nil || !strings.Contains(err.Error(), "0600") {
			t.Errorf("world-readable file: err = %v", err)
		}
	}

	s := write("bad.json", `{"version":1,"aas_token":"`+testAAS, 0o600)
	_, err = s.Load(ctx)
	if err == nil {
		t.Error("invalid JSON should fail")
	} else {
		assertNoSecrets(t, "invalid JSON error", err.Error())
	}

	s = write("old.json", `{"version":9,"email":"a","aas_token":"b"}`, 0o600)
	if _, err := s.Load(ctx); err == nil {
		t.Error("unknown version should fail")
	}

	s = write("empty.json", `{"version":1}`, 0o600)
	if _, err := s.Load(ctx); err == nil {
		t.Error("missing email/token should fail")
	}

	if err := (FileStore{Path: filepath.Join(dir, "x.json")}).Save(ctx, &Tokens{Email: testEmail}); err == nil {
		t.Error("saving without an AAS token should fail")
	}
}

func TestTokensValid(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		t    *Tokens
		want bool
	}{
		{"nil", nil, false},
		{"no auth token", &Tokens{}, false},
		{"no expiry known", &Tokens{AuthToken: secret.New("a")}, true},
		{"fresh", &Tokens{AuthToken: secret.New("a"), AuthExpiry: now.Add(time.Hour)}, true},
		{"inside margin", &Tokens{AuthToken: secret.New("a"), AuthExpiry: now.Add(time.Minute)}, false},
		{"expired", &Tokens{AuthToken: secret.New("a"), AuthExpiry: now.Add(-time.Minute)}, false},
	}
	for _, tc := range cases {
		if got := tc.t.Valid(now, 5*time.Minute); got != tc.want {
			t.Errorf("%s: Valid = %v, want %v", tc.name, got, tc.want)
		}
	}
}
