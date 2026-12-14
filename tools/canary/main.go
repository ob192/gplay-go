// Command canary checks that the Google Play protocol still works: one fresh
// login (check-in included), one details call and one verified download of
// one small free app. It never retries: one failure is the signal.
//
// It classifies a failure so the right person looks at it:
//
//	ACCOUNT    the throwaway account needs attention (token expired, locked,
//	           browser sign-in or terms needed). Not a code problem.
//	PROTOCOL   Google answered, but not the way the code expects. Follow
//	           README.md, Maintenance.
//	TRANSIENT  rate limit, 5xx, network or timeout. Rerun later before acting.
//
// Environment: GPLAY_EMAIL and GPLAY_AAS_TOKEN (or GPLAY_AUTH_TOKEN) from CI
// secrets; optional GPLAY_CANARY_APP (default com.google.android.calculator)
// and GPLAY_DEVICE. Without credentials it reports SKIP and exits 0, so forks
// without secrets stay green.
//
// Exit codes: 0 OK or SKIP, 10 ACCOUNT, 11 PROTOCOL, 12 TRANSIENT.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	gplay "github.com/ob192/gplay-go"
)

// Classes and their exit codes.
const (
	ClassOK        = "OK"
	ClassSkip      = "SKIP"
	ClassAccount   = "ACCOUNT"
	ClassProtocol  = "PROTOCOL"
	ClassTransient = "TRANSIENT"
)

var exitCodes = map[string]int{ClassOK: 0, ClassSkip: 0, ClassAccount: 10, ClassProtocol: 11, ClassTransient: 12}

// DefaultApp is small, free, published by Google and ships as split APKs.
const DefaultApp = "com.google.android.calculator"

type config struct {
	Email     string
	AASToken  gplay.Secret
	AuthToken gplay.Secret
	App       string
	Device    string
	Dir       string
	BaseURL   string       // tests
	HTTP      *http.Client // tests
}

// Result of one canary run.
type Result struct {
	Class    string
	Step     string // login | details | download
	Err      error
	App      string
	Version  string
	Files    int
	Duration time.Duration
}

func main() {
	cfg := config{
		Email:     os.Getenv("GPLAY_EMAIL"),
		AASToken:  gplay.NewSecret(strings.TrimSpace(os.Getenv("GPLAY_AAS_TOKEN"))),
		AuthToken: gplay.NewSecret(strings.TrimSpace(os.Getenv("GPLAY_AUTH_TOKEN"))),
		App:       os.Getenv("GPLAY_CANARY_APP"),
		Device:    os.Getenv("GPLAY_DEVICE"),
	}
	dir, err := os.MkdirTemp("", "gplay-canary-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "canary:", err)
		os.Exit(exitCodes[ClassTransient])
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cfg.Dir = dir

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	r := Run(ctx, cfg)
	cancel()
	Print(os.Stdout, r)
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600); err == nil { //nolint:gosec // CI-provided path
			Summary(f, r)
			_ = f.Close()
		}
	}
	_ = os.RemoveAll(dir) // os.Exit skips deferred calls
	os.Exit(exitCodes[r.Class])
}

// Run performs one canary pass.
func Run(ctx context.Context, cfg config) Result {
	start := time.Now()
	r := Result{App: cfg.App}
	if r.App == "" {
		r.App = DefaultApp
	}
	if cfg.Email == "" || (cfg.AASToken.IsZero() && cfg.AuthToken.IsZero()) {
		r.Class, r.Err = ClassSkip, errors.New("GPLAY_EMAIL and GPLAY_AAS_TOKEN (or GPLAY_AUTH_TOKEN) are not set")
		return r
	}

	fail := func(step string, err error) Result {
		r.Step, r.Err, r.Class = step, err, Classify(err)
		r.Duration = time.Since(start)
		return r
	}

	o := gplay.LoginOptions{Email: cfg.Email, HTTPClient: cfg.HTTP, BaseURL: cfg.BaseURL}
	if !cfg.AuthToken.IsZero() {
		o.AuthToken = cfg.AuthToken
	} else {
		o.Tokens = &memTokens{t: &gplay.Tokens{Email: cfg.Email, AASToken: cfg.AASToken}}
	}
	if cfg.Device != "" {
		p, err := gplay.DeviceProfile(cfg.Device)
		if err != nil {
			r.Class, r.Step, r.Err = ClassProtocol, "login", err
			return r
		}
		o.Profile = p
	}
	// No session cache: every run checks in, so check-in breakage shows up.
	s, err := gplay.Login(ctx, o)
	if err != nil {
		return fail("login", err)
	}
	c, err := gplay.NewClient(s, gplay.ClientOptions{HTTPClient: cfg.HTTP, BaseURL: cfg.BaseURL, Retries: -1})
	if err != nil {
		return fail("login", err)
	}
	app, err := c.Details(ctx, r.App)
	if err != nil {
		return fail("details", err)
	}
	r.Version = fmt.Sprintf("%s (%d)", app.VersionName, app.VersionCode)
	res, err := c.Download(ctx, r.App, 0, gplay.DownloadOptions{Dir: cfg.Dir, Parallel: 2})
	if err != nil {
		return fail("download", err)
	}
	r.Files = len(res.Files)
	r.Class = ClassOK
	r.Duration = time.Since(start)
	return r
}

// Classify maps an error to ACCOUNT, TRANSIENT or PROTOCOL.
func Classify(err error) string {
	switch {
	case err == nil:
		return ClassOK
	case errors.Is(err, gplay.ErrBadCredentials), errors.Is(err, gplay.ErrTokenExpired),
		errors.Is(err, gplay.ErrNeedsBrowser), errors.Is(err, gplay.ErrTermsRequired),
		errors.Is(err, gplay.ErrNoTokens), errors.Is(err, gplay.ErrMissingAASToken),
		errors.Is(err, gplay.ErrEmailRequired):
		return ClassAccount
	case errors.Is(err, gplay.ErrRateLimited), errors.Is(err, gplay.ErrAPIRateLimited),
		errors.Is(err, gplay.ErrServer), errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, io.ErrUnexpectedEOF), isNetErr(err):
		return ClassTransient
	}
	// Everything else means Google answered in a way the code does not
	// expect: undecodable replies, a fresh session rejected, no files,
	// unknown delivery status, size or hash mismatch, a known app "not found".
	return ClassProtocol
}

func isNetErr(err error) bool {
	var ne net.Error
	var oe *net.OpError
	var de *net.DNSError
	return errors.As(err, &ne) || errors.As(err, &oe) || errors.As(err, &de)
}

// Print writes the one-line result plus a GitHub annotation on failure.
func Print(w io.Writer, r Result) {
	switch r.Class {
	case ClassOK:
		fmt.Fprintf(w, "canary: OK %s %s, %d files in %s\n", r.App, r.Version, r.Files, r.Duration.Round(100*time.Millisecond))
	case ClassSkip:
		fmt.Fprintf(w, "canary: SKIP %v\n", r.Err)
		fmt.Fprintf(w, "::notice title=gplay canary skipped::%v\n", r.Err)
	default:
		fmt.Fprintf(w, "canary: %s step=%s app=%s: %v\n", r.Class, r.Step, r.App, r.Err)
		fmt.Fprintf(w, "::error title=gplay canary %s at %s::%s\n", r.Class, r.Step, advice(r.Class))
	}
}

// Summary writes a Markdown block for the GitHub job summary.
func Summary(w io.Writer, r Result) {
	fmt.Fprintf(w, "### gplay canary: %s\n\n| | |\n|---|---|\n| App | `%s` %s |\n| Step | %s |\n| Duration | %s |\n",
		r.Class, r.App, r.Version, orDash(r.Step), r.Duration.Round(time.Second))
	if r.Err != nil {
		fmt.Fprintf(w, "| Error | `%v` |\n", r.Err)
	}
	if a := advice(r.Class); a != "" {
		fmt.Fprintf(w, "\n%s\n", a)
	}
}

func advice(class string) string {
	switch class {
	case ClassAccount:
		return "Account problem, not a protocol change: refresh the throwaway account's AAS token (README.md) or sign it in once in a browser, then update the CI secret."
	case ClassProtocol:
		return "Protocol change suspected: run tools/upstreamwatch and port the upstream change (README.md, Maintenance)."
	case ClassTransient:
		return "Transient (rate limit, server or network): rerun later; act only if it repeats."
	}
	return ""
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// memTokens keeps the AAS token in memory: CI secrets are never written to disk.
type memTokens struct {
	mu sync.Mutex
	t  *gplay.Tokens
}

func (m *memTokens) Load(context.Context) (*gplay.Tokens, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *m.t
	return &c, nil
}

func (m *memTokens) Save(_ context.Context, t *gplay.Tokens) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *t
	m.t = &c
	return nil
}
