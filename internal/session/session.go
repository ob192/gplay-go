// Package session holds the state a logged-in client needs for every API
// call: auth token, device ID and the tokens check-in hands out. It is plain
// data; checkin fills it and api reads it.
//
// Module: depends on secret, device, securefile.
// API: Session, Store, FileStore, ErrNoSession.
package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/secret"
	"github.com/ob192/gplay-go/internal/securefile"
)

// Session is one logged-in device. Printing it (fmt, slog) never shows the
// tokens, the device ID or the email.
type Session struct {
	Email   string
	Profile *device.Profile
	Locale  string // e.g. "en_US"
	TZ      string // e.g. "UTC"

	AuthToken  secret.Secret
	AuthExpiry time.Time // zero if unknown

	GSFID                   int64         // device ID from check-in ("androidId")
	CheckinConsistencyToken secret.Secret // from check-in
	DeviceConfigToken       secret.Secret // from uploadDeviceConfig
	DFECookie               secret.Secret // from toc

	CreatedAt time.Time
}

// String summarises the session without secrets or identifiers.
func (s *Session) String() string {
	if s == nil {
		return "session(nil)"
	}
	profile := ""
	if s.Profile != nil {
		profile = s.Profile.Name
	}
	return fmt.Sprintf("session(profile=%s locale=%s tz=%s device=%t auth=%t cookie=%t)",
		profile, s.Locale, s.TZ, s.GSFID != 0, !s.AuthToken.IsZero(), !s.DFECookie.IsZero())
}

// Format makes every fmt verb, including %+v and %#v, print String().
func (s *Session) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(s.String())) }

// LogValue makes slog print String().
func (s *Session) LogValue() slog.Value { return slog.StringValue(s.String()) }

// AuthValid reports whether the auth token exists and, if its expiry is
// known, has at least margin left.
func (s *Session) AuthValid(now time.Time, margin time.Duration) bool {
	if s == nil || s.AuthToken.IsZero() {
		return false
	}
	return s.AuthExpiry.IsZero() || s.AuthExpiry.After(now.Add(margin))
}

// Matches reports whether a cached session was made for the same account,
// device profile, locale and timezone.
func (s *Session) Matches(email, profile, locale, tz string) bool {
	return s != nil && s.Email == email && s.Profile != nil && s.Profile.Name == profile &&
		s.Locale == locale && s.TZ == tz
}

// ErrNoSession is returned (wrapped) by Load when nothing is cached.
var ErrNoSession = errors.New("session: none cached")

// Store caches sessions. Load must return an error wrapping ErrNoSession
// when empty. profiles resolves the saved profile name.
type Store interface {
	Load(ctx context.Context, profiles *device.Set) (*Session, error)
	Save(ctx context.Context, s *Session) error
	Clear(ctx context.Context) error
}

// FileStore keeps one session in a JSON file (0600).
type FileStore struct{ Path string }

type fileSession struct {
	Version                 int        `json:"version"`
	Email                   string     `json:"email"`
	Profile                 string     `json:"profile"`
	Locale                  string     `json:"locale"`
	TZ                      string     `json:"timezone"`
	AuthToken               string     `json:"auth_token,omitempty"`
	AuthExpiry              *time.Time `json:"auth_expiry,omitempty"`
	GSFID                   string     `json:"gsf_id"` // hex, as sent to Google
	CheckinConsistencyToken string     `json:"checkin_consistency_token,omitempty"`
	DeviceConfigToken       string     `json:"device_config_token,omitempty"`
	DFECookie               string     `json:"dfe_cookie,omitempty"`
	CreatedAt               time.Time  `json:"created_at"`
}

const fileVersion = 1

// Load reads the session file and resolves its profile in profiles.
// A profile that no longer exists makes the cache unusable (ErrNoSession).
func (f FileStore) Load(_ context.Context, profiles *device.Set) (*Session, error) {
	var fs fileSession
	if err := securefile.ReadJSON(f.Path, &fs); err != nil {
		if errors.Is(err, securefile.ErrNotExist) {
			return nil, fmt.Errorf("%w (%s)", ErrNoSession, f.Path)
		}
		return nil, fmt.Errorf("session: %w", err)
	}
	if fs.Version != fileVersion || fs.Email == "" || fs.GSFID == "" {
		return nil, fmt.Errorf("%w: %s is from another version or incomplete", ErrNoSession, f.Path)
	}
	id, err := strconv.ParseUint(fs.GSFID, 16, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: %s has an invalid device ID", ErrNoSession, f.Path)
	}
	p, err := profiles.Get(fs.Profile)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoSession, err)
	}
	s := &Session{
		Email:                   fs.Email,
		Profile:                 p,
		Locale:                  fs.Locale,
		TZ:                      fs.TZ,
		AuthToken:               secret.New(fs.AuthToken),
		GSFID:                   int64(id), //nolint:gosec // device IDs use all 64 bits
		CheckinConsistencyToken: secret.New(fs.CheckinConsistencyToken),
		DeviceConfigToken:       secret.New(fs.DeviceConfigToken),
		DFECookie:               secret.New(fs.DFECookie),
		CreatedAt:               fs.CreatedAt,
	}
	if fs.AuthExpiry != nil {
		s.AuthExpiry = *fs.AuthExpiry
	}
	return s, nil
}

// Save writes the session atomically (0600).
func (f FileStore) Save(_ context.Context, s *Session) error {
	if s == nil || s.Email == "" || s.Profile == nil || s.GSFID == 0 {
		return fmt.Errorf("session: refusing to save an incomplete session")
	}
	fs := fileSession{
		Version:                 fileVersion,
		Email:                   s.Email,
		Profile:                 s.Profile.Name,
		Locale:                  s.Locale,
		TZ:                      s.TZ,
		AuthToken:               s.AuthToken.Reveal(),
		GSFID:                   device.IDHex(s.GSFID),
		CheckinConsistencyToken: s.CheckinConsistencyToken.Reveal(),
		DeviceConfigToken:       s.DeviceConfigToken.Reveal(),
		DFECookie:               s.DFECookie.Reveal(),
		CreatedAt:               s.CreatedAt.UTC(),
	}
	if !s.AuthExpiry.IsZero() {
		exp := s.AuthExpiry.UTC()
		fs.AuthExpiry = &exp
	}
	if err := securefile.WriteJSON(f.Path, fs); err != nil {
		return fmt.Errorf("session: save: %w", err)
	}
	return nil
}

// Clear deletes the cached session, if any.
func (f FileStore) Clear(_ context.Context) error {
	if err := securefile.Remove(f.Path); err != nil {
		return fmt.Errorf("session: clear: %w", err)
	}
	return nil
}
