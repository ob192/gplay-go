package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ob192/gplay-go/internal/secret"
	"github.com/ob192/gplay-go/internal/securefile"
)

// Tokens is what a login needs to resume without the browser step.
type Tokens struct {
	Email      string
	AASToken   secret.Secret
	AuthToken  secret.Secret // optional; short-lived
	AuthExpiry time.Time     // zero if unknown
}

// ErrNoTokens is returned by Load when nothing has been saved yet.
var ErrNoTokens = errors.New("auth: no saved tokens")

// TokenStore persists tokens. Implementations decide where (a file, a secret
// manager, a database). They must not log token values.
type TokenStore interface {
	// Load returns saved tokens, or an error wrapping ErrNoTokens.
	Load(ctx context.Context) (*Tokens, error)
	// Save replaces the saved tokens.
	Save(ctx context.Context, t *Tokens) error
}

// FileStore keeps tokens in a JSON file readable only by its owner (0600),
// inside a directory only its owner can enter (0700 when created here).
type FileStore struct {
	Path string
}

// fileTokens is the on-disk form; the only place tokens are revealed for storage.
type fileTokens struct {
	Version    int        `json:"version"`
	Email      string     `json:"email"`
	AASToken   string     `json:"aas_token"`
	AuthToken  string     `json:"auth_token,omitempty"`
	AuthExpiry *time.Time `json:"auth_expiry,omitempty"`
}

const fileVersion = 1

// Load reads the token file. It refuses a file that group or others can read.
func (s FileStore) Load(_ context.Context) (*Tokens, error) {
	var ft fileTokens
	if err := securefile.ReadJSON(s.Path, &ft); err != nil {
		if errors.Is(err, securefile.ErrNotExist) {
			return nil, fmt.Errorf("%w (%s)", ErrNoTokens, s.Path)
		}
		return nil, fmt.Errorf("auth: token file: %w", err)
	}
	if ft.Version != fileVersion {
		return nil, fmt.Errorf("auth: token file %s has version %d, want %d", s.Path, ft.Version, fileVersion)
	}
	if ft.Email == "" || ft.AASToken == "" {
		return nil, fmt.Errorf("auth: token file %s is missing email or AAS token", s.Path)
	}
	t := &Tokens{
		Email:     ft.Email,
		AASToken:  secret.New(ft.AASToken),
		AuthToken: secret.New(ft.AuthToken),
	}
	if ft.AuthExpiry != nil {
		t.AuthExpiry = *ft.AuthExpiry
	}
	return t, nil
}

// Save writes the token file atomically with mode 0600.
func (s FileStore) Save(_ context.Context, t *Tokens) error {
	if t == nil || t.Email == "" || t.AASToken.IsZero() {
		return fmt.Errorf("auth: refusing to save tokens without email and AAS token")
	}
	ft := fileTokens{
		Version:   fileVersion,
		Email:     t.Email,
		AASToken:  t.AASToken.Reveal(),
		AuthToken: t.AuthToken.Reveal(),
	}
	if !t.AuthExpiry.IsZero() {
		exp := t.AuthExpiry.UTC()
		ft.AuthExpiry = &exp
	}
	if err := securefile.WriteJSON(s.Path, ft); err != nil {
		return fmt.Errorf("auth: save token file: %w", err)
	}
	return nil
}

// Valid reports whether the auth token exists and, if its expiry is known,
// has at least margin left.
func (t *Tokens) Valid(now time.Time, margin time.Duration) bool {
	if t == nil || t.AuthToken.IsZero() {
		return false
	}
	return t.AuthExpiry.IsZero() || t.AuthExpiry.After(now.Add(margin))
}
