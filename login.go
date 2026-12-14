package gplay

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ob192/gplay-go/internal/api"
	"github.com/ob192/gplay-go/internal/auth"
	"github.com/ob192/gplay-go/internal/checkin"
	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/secret"
	"github.com/ob192/gplay-go/internal/session"
	"github.com/ob192/gplay-go/internal/transport"
)

// Public names for types that live in internal packages.
type (
	// Secret holds a token; it prints redacted. See NewSecret.
	Secret = secret.Secret
	// Tokens are the saved credentials of one account.
	Tokens = auth.Tokens
	// TokenStore persists Tokens.
	TokenStore = auth.TokenStore
	// FileTokenStore keeps Tokens in a 0600 JSON file.
	FileTokenStore = auth.FileStore

	// Profile is a device the client claims to be.
	Profile = device.Profile
	// ProfileSet is a collection of profiles loaded from a properties file.
	ProfileSet = device.Set

	// Session is a logged-in device; pass it to API calls.
	Session = session.Session
	// SessionStore caches a Session between runs.
	SessionStore = session.Store
	// FileSessionStore keeps a Session in a 0600 JSON file.
	FileSessionStore = session.FileStore
)

// Errors callers can match with errors.Is.
var (
	ErrBadCredentials  = auth.ErrBadCredentials   // OAuth token rejected; get a new one
	ErrTokenExpired    = auth.ErrTokenExpired     // AAS token no longer works; run the OAuth exchange again
	ErrNeedsBrowser    = auth.ErrNeedsBrowser     // the account owner must sign in in a browser once
	ErrRateLimited     = auth.ErrRateLimited      // auth step rate limited
	ErrAPIRateLimited  = api.ErrRateLimited       // API call rate limited
	ErrSessionRejected = api.ErrUnauthorized      // Google no longer accepts the session
	ErrTermsRequired   = checkin.ErrTermsRequired // set LoginOptions.AcceptTerms if the owner agreed
	ErrNoTokens        = auth.ErrNoTokens         // run ExchangeOAuthToken first
	ErrUnknownProfile  = device.ErrUnknownProfile
	ErrMissingAASToken = errors.New("gplay: no AAS token: run ExchangeOAuthToken or pass AuthToken")
	ErrEmailRequired   = errors.New("gplay: email is required")
)

var errSessionUnusable = errors.New("cached session unusable")

const (
	defaultLocale     = "en_US"
	defaultTimeZone   = "UTC"
	authRefreshMargin = 5 * time.Minute
)

// NewSecret wraps a token so it cannot be printed by accident.
func NewSecret(v string) Secret { return secret.New(v) }

// DeviceProfile returns a built-in profile by name; "" means the default.
func DeviceProfile(name string) (*Profile, error) {
	if name == "" {
		return device.Default()
	}
	set, err := device.Embedded()
	if err != nil {
		return nil, err
	}
	return set.Get(name)
}

// LoadDeviceProfiles reads profiles from a properties file.
func LoadDeviceProfiles(path string) (*ProfileSet, error) { return device.LoadFile(path) }

// ExchangeOAuthToken turns a one-time OAuth token into a long-lived AAS token
// and saves it in store. The OAuth token is consumed either way.
func ExchangeOAuthToken(ctx context.Context, email string, oauthToken Secret, store TokenStore, hc *http.Client) error {
	if store == nil {
		return errors.New("gplay: a TokenStore is required to keep the AAS token")
	}
	res, err := (&auth.Client{HTTP: hc}).AASToken(ctx, email, oauthToken)
	if err != nil {
		return err
	}
	if res.Email != "" {
		email = res.Email
	}
	return store.Save(ctx, &Tokens{Email: email, AASToken: res.AASToken})
}

// LoginOptions configures Login. Either Tokens (holding an AAS token) or
// AuthToken must be given.
type LoginOptions struct {
	// Email of the account. Defaults to the email in Tokens.
	Email string
	// Tokens supplies the AAS token and receives refreshed auth tokens.
	Tokens TokenStore
	// AuthToken skips the AAS exchange (path B, e.g. a token dispenser).
	AuthToken Secret

	// Profile to claim; nil means the built-in default (px_9a).
	Profile *Profile
	// Profiles resolves the profile name of a cached session; nil means the
	// built-in set. Set it when Profile came from LoadDeviceProfiles.
	Profiles *ProfileSet
	// Locale like "en_US" (default) and TimeZone like "UTC" (default).
	Locale, TimeZone string

	// Sessions caches the session so later runs skip check-in. Optional.
	Sessions SessionStore

	// AcceptTerms accepts the Google Play terms of service if Google asks.
	// Off by default: set it only when the account owner agreed.
	AcceptTerms bool

	// HTTPClient overrides the HTTP client (default: HTTP/1.1, no ALPN).
	HTTPClient *http.Client
	// BaseURL overrides the Google host (tests).
	BaseURL string
	// Now overrides the clock (tests).
	Now func() time.Time
}

type login struct {
	o       LoginOptions
	auth    *auth.Client
	checkin *checkin.Client
	tokens  *Tokens
}

// Login returns a session ready for API calls. With a SessionStore it reuses
// the cached device (no new check-in), refreshing the auth token when needed.
// If Google rejects the cached session, it logs in from scratch once.
func Login(ctx context.Context, o LoginOptions) (*Session, error) {
	l, err := newLogin(ctx, o)
	if err != nil {
		return nil, err
	}

	if s, err := l.resume(ctx); err == nil {
		return s, nil
	} else if !errors.Is(err, errSessionUnusable) {
		return nil, err
	}

	s, err := l.fresh(ctx)
	if err != nil {
		return nil, err
	}
	l.save(ctx, s)
	return s, nil
}

func newLogin(ctx context.Context, o LoginOptions) (*login, error) {
	if o.Locale == "" {
		o.Locale = defaultLocale
	}
	if o.TimeZone == "" {
		o.TimeZone = defaultTimeZone
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Profile == nil {
		p, err := device.Default()
		if err != nil {
			return nil, err
		}
		o.Profile = p
	}
	if o.Profiles == nil {
		set, err := device.Embedded()
		if err != nil {
			return nil, err
		}
		o.Profiles = set
	}
	hc := o.HTTPClient
	if hc == nil {
		hc = transport.NewHTTPClient()
	}
	l := &login{
		o:       o,
		auth:    &auth.Client{HTTP: hc, BaseURL: o.BaseURL},
		checkin: &checkin.Client{API: &api.Client{HTTP: hc, BaseURL: o.BaseURL}, Now: o.Now},
	}

	if o.AuthToken.IsZero() {
		if o.Tokens == nil {
			return nil, ErrMissingAASToken
		}
		t, err := o.Tokens.Load(ctx)
		if err != nil {
			return nil, err
		}
		l.tokens = t
		if l.o.Email == "" {
			l.o.Email = t.Email
		}
	}
	if l.o.Email == "" {
		return nil, ErrEmailRequired
	}
	return l, nil
}

// resume uses a cached session. It returns errSessionUnusable when there is
// nothing usable to resume, so Login falls back to a fresh login.
func (l *login) resume(ctx context.Context) (*Session, error) {
	if l.o.Sessions == nil {
		return nil, errSessionUnusable
	}
	s, err := l.o.Sessions.Load(ctx, l.o.Profiles)
	if err != nil {
		if errors.Is(err, session.ErrNoSession) {
			return nil, errSessionUnusable
		}
		return nil, err
	}
	if !s.Matches(l.o.Email, l.o.Profile.Name, l.o.Locale, l.o.TimeZone) {
		return nil, errSessionUnusable
	}

	if !l.o.AuthToken.IsZero() {
		s.AuthToken, s.AuthExpiry = l.o.AuthToken, time.Time{}
	} else if !s.AuthValid(l.o.Now(), authRefreshMargin) {
		if err := l.authorize(ctx, s); err != nil {
			if errors.Is(err, auth.ErrTokenExpired) || errors.Is(err, auth.ErrNeedsBrowser) || errors.Is(err, auth.ErrBadCredentials) {
				return nil, err // a fresh check-in will not fix the account
			}
			return nil, errSessionUnusable
		}
	}

	if err := l.toc(ctx, s); err != nil {
		if errors.Is(err, api.ErrUnauthorized) || errors.Is(err, checkin.ErrNoCookie) {
			_ = l.o.Sessions.Clear(ctx)
			return nil, errSessionUnusable
		}
		return nil, err
	}
	l.save(ctx, s)
	return s, nil
}

// fresh runs upstream's full sequence: check-in, device config, auth, toc.
func (l *login) fresh(ctx context.Context) (*Session, error) {
	s := &Session{
		Email:     l.o.Email,
		Profile:   l.o.Profile,
		Locale:    l.o.Locale,
		TZ:        l.o.TimeZone,
		CreatedAt: l.o.Now(),
	}
	if err := l.checkin.Checkin(ctx, s); err != nil {
		return nil, fmt.Errorf("gplay: check-in: %w", err)
	}
	if err := l.checkin.UploadDeviceConfig(ctx, s); err != nil {
		return nil, fmt.Errorf("gplay: upload device config: %w", err)
	}
	if !l.o.AuthToken.IsZero() {
		s.AuthToken = l.o.AuthToken
	} else if err := l.authorize(ctx, s); err != nil {
		return nil, fmt.Errorf("gplay: auth token: %w", err)
	}
	if err := l.toc(ctx, s); err != nil {
		return nil, fmt.Errorf("gplay: toc: %w", err)
	}
	return s, nil
}

// authorize exchanges the AAS token for an auth token bound to s's device.
func (l *login) authorize(ctx context.Context, s *Session) error {
	if l.tokens == nil || l.tokens.AASToken.IsZero() {
		return ErrMissingAASToken
	}
	res, err := l.auth.AuthToken(ctx, auth.AuthRequest{
		Email: l.o.Email, AASToken: l.tokens.AASToken, Profile: s.Profile, GSFID: s.GSFID,
	})
	if err != nil {
		return err
	}
	s.AuthToken, s.AuthExpiry = res.AuthToken, res.Expiry
	l.tokens.AuthToken, l.tokens.AuthExpiry = res.AuthToken, res.Expiry
	if l.o.Tokens != nil {
		_ = l.o.Tokens.Save(ctx, l.tokens) // best effort; the session also holds it
	}
	return nil
}

// toc fetches the cookie, accepting the terms first only if the caller opted in.
func (l *login) toc(ctx context.Context, s *Session) error {
	err := l.checkin.TOC(ctx, s)
	var te *checkin.TermsError
	if !errors.As(err, &te) {
		return err
	}
	if !l.o.AcceptTerms {
		return err
	}
	if err := l.checkin.AcceptTOS(ctx, s, te.Token); err != nil {
		return fmt.Errorf("accept terms: %w", err)
	}
	return l.checkin.TOC(ctx, s)
}

func (l *login) save(ctx context.Context, s *Session) {
	if l.o.Sessions != nil {
		_ = l.o.Sessions.Save(ctx, s) // best effort: a failed cache only costs a check-in next time
	}
}
