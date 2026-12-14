package gplay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/auth"
	"github.com/ob192/gplay-go/internal/checkin"
	"github.com/ob192/gplay-go/internal/pb"
	"github.com/ob192/gplay-go/internal/transport"
)

const (
	fakeEmail   = "throwaway@example.com"
	fakeAAS     = "aas_et/SECRET-AAS"
	fakeGSFID   = uint64(0xfedcba9876543210)
	fakeGSFHex  = "fedcba9876543210"
	fakeConsTok = "SECRET-CONSISTENCY"
	fakeCfgTok  = "SECRET-DEVICE-CONFIG"
	fakeCookie  = "SECRET-DFE-COOKIE"
)

// fakeGoogle plays /checkin, /auth and the /fdfe/ calls Login makes, and
// records the order of calls.
type fakeGoogle struct {
	t   *testing.T
	now time.Time

	mu         sync.Mutex
	calls      []string
	authIssued int
	expiresIn  time.Duration   // lifetime of issued auth tokens
	rejected   map[string]bool // auth tokens toc answers 401 for
	termsUntil bool            // toc asks for terms until acceptTos is called
	accepted   bool
	tocAlways  int // if non-zero, toc always answers this status
	tosForm    url.Values
}

func newFake(t *testing.T) (*fakeGoogle, *httptest.Server) {
	f := &fakeGoogle{t: t, now: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), expiresIn: time.Hour, rejected: map[string]bool{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.URL.Path)
	body, _ := io.ReadAll(r.Body)

	switch r.URL.Path {
	case checkin.CheckinPath:
		var req pb.AndroidCheckinRequest
		if err := proto.Unmarshal(body, &req); err != nil || req.GetVersion() != 3 || req.GetDeviceConfiguration() == nil {
			f.t.Errorf("bad check-in request: %v", err)
		}
		if r.Header.Get("Authorization") != "" {
			f.t.Error("check-in must not carry an auth token")
		}
		writeProto(w, &pb.AndroidCheckinResponse{AndroidId: proto.Uint64(fakeGSFID), DeviceCheckinConsistencyToken: proto.String(fakeConsTok)})

	case checkin.UploadDeviceConfigPath:
		var req pb.UploadDeviceConfigRequest
		if err := proto.Unmarshal(body, &req); err != nil || req.GetDeviceConfiguration() == nil {
			f.t.Errorf("bad device config request: %v", err)
		}
		if r.Header.Get("Authorization") != "" {
			f.t.Error("device config upload comes before the auth token (upstream order)")
		}
		f.expectDeviceHeaders(r, false)
		writeProto(w, &pb.ResponseWrapper{Payload: &pb.Payload{UploadDeviceConfigResponse: &pb.UploadDeviceConfigResponse{UploadDeviceConfigToken: proto.String(fakeCfgTok)}}})

	case auth.AuthPath:
		q := r.URL.Query()
		if q.Get("Token") != fakeAAS || q.Get("androidId") != fakeGSFHex || q.Get("Email") != fakeEmail {
			f.t.Errorf("auth request: androidId=%q email=%q token ok=%t", q.Get("androidId"), q.Get("Email"), q.Get("Token") == fakeAAS)
		}
		f.authIssued++
		exp := f.now.Add(f.expiresIn).Unix()
		_, _ = fmt.Fprintf(w, "Auth=ya29.SECRET-AUTH-%d\nExpiry=%d\n", f.authIssued, exp)

	case checkin.TOCPath:
		f.expectDeviceHeaders(r, true)
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if f.tocAlways != 0 {
			w.WriteHeader(f.tocAlways)
			return
		}
		if f.rejected[tok] {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		toc := &pb.TocResponse{Cookie: proto.String(fakeCookie)}
		if f.termsUntil && !f.accepted {
			toc = &pb.TocResponse{TosToken: proto.String("SECRET-TOS-TOKEN"), TosContent: proto.String("terms")}
		}
		writeProto(w, &pb.ResponseWrapper{Payload: &pb.Payload{TocResponse: toc}})

	case checkin.AcceptTOSPath:
		f.tosForm, _ = url.ParseQuery(string(body))
		f.accepted = true
		writeProto(w, &pb.ResponseWrapper{Payload: &pb.Payload{AcceptTosResponse: &pb.AcceptTosResponse{}}})

	default:
		f.t.Errorf("unexpected call %s", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeGoogle) expectDeviceHeaders(r *http.Request, authed bool) {
	if r.Header.Get("X-Dfe-Device-Id") != fakeGSFHex || r.Header.Get("X-Dfe-Device-Checkin-Consistency-Token") != fakeConsTok {
		f.t.Errorf("%s: device headers missing: id=%q", r.URL.Path, r.Header.Get("X-Dfe-Device-Id"))
	}
	if authed {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ya29.") || r.Header.Get("X-Dfe-Device-Config-Token") != fakeCfgTok {
			f.t.Errorf("%s: auth or config token missing", r.URL.Path)
		}
	}
}

func (f *fakeGoogle) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls
	f.calls = nil
	return c
}

func writeProto(w http.ResponseWriter, m proto.Message) {
	b, _ := proto.Marshal(m)
	w.Header().Set("Content-Type", transport.ContentTypeProtobuf)
	_, _ = w.Write(b)
}

// memTokens is an in-memory TokenStore.
type memTokens struct {
	mu sync.Mutex
	t  *Tokens
}

func (m *memTokens) Load(context.Context) (*Tokens, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.t == nil {
		return nil, ErrNoTokens
	}
	c := *m.t
	return &c, nil
}

func (m *memTokens) Save(_ context.Context, t *Tokens) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *t
	m.t = &c
	return nil
}

func options(t *testing.T, srv *httptest.Server, f *fakeGoogle) (LoginOptions, *memTokens) {
	tokens := &memTokens{t: &Tokens{Email: fakeEmail, AASToken: NewSecret(fakeAAS)}}
	return LoginOptions{
		Tokens:     tokens,
		Sessions:   FileSessionStore{Path: filepath.Join(t.TempDir(), "session.json")},
		HTTPClient: srv.Client(),
		BaseURL:    srv.URL,
		Now:        func() time.Time { return f.now },
	}, tokens
}

var freshSequence = []string{checkin.CheckinPath, checkin.UploadDeviceConfigPath, auth.AuthPath, checkin.TOCPath}

func TestLoginFresh(t *testing.T) {
	f, srv := newFake(t)
	o, tokens := options(t, srv, f)

	s, err := Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.takeCalls(); !slices.Equal(got, freshSequence) {
		t.Fatalf("calls = %v, want upstream order %v", got, freshSequence)
	}
	if uint64(s.GSFID) != fakeGSFID || s.DFECookie.Reveal() != fakeCookie || s.DeviceConfigToken.Reveal() != fakeCfgTok ||
		s.AuthToken.Reveal() != "ya29.SECRET-AUTH-1" || !s.AuthExpiry.Equal(f.now.Add(time.Hour)) {
		t.Fatalf("session not filled: %v", s)
	}
	if s.Email != fakeEmail || s.Profile.Name != "px_9a" || s.Locale != "en_US" || s.TZ != "UTC" {
		t.Fatalf("defaults: %v", s)
	}
	saved, _ := tokens.Load(context.Background())
	if saved.AuthToken.Reveal() != "ya29.SECRET-AUTH-1" || saved.AASToken.Reveal() != fakeAAS {
		t.Error("the token store should receive the new auth token and keep the AAS token")
	}
}

func TestLoginReusesCachedSession(t *testing.T) {
	f, srv := newFake(t)
	o, _ := options(t, srv, f)
	if _, err := Login(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f.takeCalls()

	s, err := Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.takeCalls(); !slices.Equal(got, []string{checkin.TOCPath}) {
		t.Fatalf("second login calls = %v, want only toc (no new check-in)", got)
	}
	if uint64(s.GSFID) != fakeGSFID || s.AuthToken.Reveal() != "ya29.SECRET-AUTH-1" {
		t.Fatalf("cached session not reused: %v", s)
	}
}

func TestLoginRefreshesExpiringAuthToken(t *testing.T) {
	f, srv := newFake(t)
	f.expiresIn = 2 * time.Minute // inside the 5-minute refresh margin
	o, _ := options(t, srv, f)
	if _, err := Login(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f.takeCalls()

	s, err := Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.takeCalls(); !slices.Equal(got, []string{auth.AuthPath, checkin.TOCPath}) {
		t.Fatalf("calls = %v, want auth then toc on the same device", got)
	}
	if s.AuthToken.Reveal() != "ya29.SECRET-AUTH-2" {
		t.Fatalf("auth token not refreshed: %v", s)
	}
}

func TestLoginFallsBackOnceWhenCacheRejected(t *testing.T) {
	f, srv := newFake(t)
	o, _ := options(t, srv, f)
	if _, err := Login(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f.takeCalls()
	f.rejected["ya29.SECRET-AUTH-1"] = true

	s, err := Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]string{checkin.TOCPath}, freshSequence...)
	if got := f.takeCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	if s.AuthToken.Reveal() != "ya29.SECRET-AUTH-2" {
		t.Fatalf("expected a fresh session: %v", s)
	}
}

func TestLoginDoesNotLoopWhenAlwaysRejected(t *testing.T) {
	f, srv := newFake(t)
	o, _ := options(t, srv, f)
	if _, err := Login(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f.takeCalls()
	f.tocAlways = http.StatusUnauthorized

	_, err := Login(context.Background(), o)
	if !errors.Is(err, ErrSessionRejected) {
		t.Fatalf("err = %v, want ErrSessionRejected", err)
	}
	calls := f.takeCalls()
	if n := strings.Count(strings.Join(calls, " "), checkin.TOCPath); n != 2 {
		t.Fatalf("toc called %d times (%v), want exactly 2: cached, then one fresh attempt", n, calls)
	}
}

func TestLoginTermsNotAcceptedByDefault(t *testing.T) {
	f, srv := newFake(t)
	f.termsUntil = true
	o, _ := options(t, srv, f)

	_, err := Login(context.Background(), o)
	if !errors.Is(err, ErrTermsRequired) {
		t.Fatalf("err = %v, want ErrTermsRequired", err)
	}
	if slices.Contains(f.takeCalls(), checkin.AcceptTOSPath) || f.accepted {
		t.Fatal("terms must not be accepted without AcceptTerms")
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("error leaks the terms token: %v", err)
	}
}

func TestLoginAcceptsTermsWhenAllowed(t *testing.T) {
	f, srv := newFake(t)
	f.termsUntil = true
	o, _ := options(t, srv, f)
	o.AcceptTerms = true

	s, err := Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{checkin.CheckinPath, checkin.UploadDeviceConfigPath, auth.AuthPath, checkin.TOCPath, checkin.AcceptTOSPath, checkin.TOCPath}
	if got := f.takeCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	if f.tosForm.Get("tost") != "SECRET-TOS-TOKEN" || f.tosForm.Get("toscme") != "false" {
		t.Fatalf("acceptTos form = %v", f.tosForm)
	}
	if s.DFECookie.Reveal() != fakeCookie {
		t.Fatal("cookie missing after accepting terms")
	}
}

func TestLoginWithAuthTokenSkipsExchange(t *testing.T) {
	f, srv := newFake(t)
	o, _ := options(t, srv, f)
	o.Tokens = nil
	o.Email = fakeEmail
	o.AuthToken = NewSecret("ya29.SECRET-DISPENSED")

	s, err := Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{checkin.CheckinPath, checkin.UploadDeviceConfigPath, checkin.TOCPath}
	if got := f.takeCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls = %v, want %v (no /auth)", got, want)
	}
	if s.AuthToken.Reveal() != "ya29.SECRET-DISPENSED" {
		t.Fatal("dispensed auth token not used")
	}
}

func TestLoginCacheForOtherProfileIsIgnored(t *testing.T) {
	f, srv := newFake(t)
	o, _ := options(t, srv, f)
	if _, err := Login(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f.takeCalls()

	p, err := DeviceProfile("sm_s25u")
	if err != nil {
		t.Fatal(err)
	}
	o.Profile = p
	s, err := Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.takeCalls(); !slices.Equal(got, freshSequence) {
		t.Fatalf("calls = %v, want a fresh login for a different profile", got)
	}
	if s.Profile.Name != "sm_s25u" {
		t.Fatalf("profile = %s", s.Profile.Name)
	}
}

func TestLoginMissingCredentials(t *testing.T) {
	_, srv := newFake(t)
	o := LoginOptions{HTTPClient: srv.Client(), BaseURL: srv.URL}
	if _, err := Login(context.Background(), o); !errors.Is(err, ErrMissingAASToken) {
		t.Errorf("no tokens: err = %v", err)
	}
	o.Tokens = &memTokens{}
	if _, err := Login(context.Background(), o); !errors.Is(err, ErrNoTokens) {
		t.Errorf("empty store: err = %v", err)
	}
	o.Tokens, o.AuthToken = nil, NewSecret("x")
	if _, err := Login(context.Background(), o); !errors.Is(err, ErrEmailRequired) {
		t.Errorf("auth token without email: err = %v", err)
	}
}

func TestExchangeOAuthToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path != auth.AuthPath || r.PostForm.Get("Token") != "oauth2_4/SECRET" {
			t.Errorf("unexpected exchange request")
		}
		_, _ = io.WriteString(w, "Token="+fakeAAS+"\nEmail="+fakeEmail+"\n")
	}))
	defer srv.Close()

	// ExchangeOAuthToken has no BaseURL option; point the client at the fake.
	hc := srv.Client()
	hc.Transport = rewriteHost{base: srv.URL, rt: hc.Transport}
	store := &memTokens{}
	if err := ExchangeOAuthToken(context.Background(), "Throwaway@Example.com", NewSecret("oauth2_4/SECRET"), store, hc); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Load(context.Background())
	if got.AASToken.Reveal() != fakeAAS || got.Email != fakeEmail {
		t.Fatalf("saved %v / %q", got.AASToken, got.Email)
	}
}

// rewriteHost sends every request to base, keeping the path and query.
type rewriteHost struct {
	base string
	rt   http.RoundTripper
}

func (r rewriteHost) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := url.Parse(r.base)
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host, req.Host = u.Scheme, u.Host, u.Host
	return r.rt.RoundTrip(req)
}
