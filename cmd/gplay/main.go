// Command gplay logs in to Google Play as an emulated device, shows app
// details and downloads free apps. It is a thin layer over the gplay
// package: no protocol logic lives here.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	gplay "github.com/ob192/gplay-go"
)

// Exit codes.
const (
	exitOK          = 0
	exitOther       = 1
	exitUsage       = 2
	exitNotFound    = 3
	exitNotFree     = 4
	exitAuth        = 5
	exitRateLimited = 6
)

// Environment variables. Secrets are read only from here, stdin or the
// token store, never from flags (they would land in shell history).
const (
	envEmail      = "GPLAY_EMAIL"
	envOAuthToken = "GPLAY_OAUTH_TOKEN" //nolint:gosec // variable name, not a credential
	envAuthToken  = "GPLAY_AUTH_TOKEN"  //nolint:gosec // variable name, not a credential
	envStateDir   = "GPLAY_STATE_DIR"
)

type env struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	getenv         func(string) string
	backend        backend
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], env{os.Stdin, os.Stdout, os.Stderr, os.Getenv, realBackend{}})
	stop()
	os.Exit(code)
}

const topUsage = `gplay: download free apps from Google Play as an emulated device.

Usage:
  gplay login    [flags]             exchange a one-time OAuth token and register the device
  gplay details  [flags] <package>   show app metadata
  gplay download [flags] <package>   download (and optionally bundle) an app

Run "gplay <command> -h" for the flags of a command.

Environment:
  GPLAY_EMAIL        account email (or --email)
  GPLAY_OAUTH_TOKEN  one-time OAuth token for "login" (else read from stdin)
  GPLAY_AUTH_TOKEN   use this auth token (ya29...) instead of the stored AAS token
  GPLAY_STATE_DIR    where tokens and the device session are kept (or --state-dir)

Exit codes: 0 ok, 1 other error, 2 usage, 3 not found, 4 not free,
5 authentication or terms, 6 rate limited.
`

func run(ctx context.Context, args []string, e env) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(e.stderr, topUsage)
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	var err error
	switch args[0] {
	case "login":
		err = cmdLogin(ctx, args[1:], e)
	case "details":
		err = cmdDetails(ctx, args[1:], e)
	case "download":
		err = cmdDownload(ctx, args[1:], e)
	default:
		fmt.Fprintf(e.stderr, "gplay: unknown command %q\n\n%s", args[0], topUsage)
		return exitUsage
	}
	if err == nil {
		return exitOK
	}
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	var ue usageError
	if errors.As(err, &ue) {
		if !ue.printed {
			fmt.Fprintf(e.stderr, "gplay: %v\n", err)
		}
		return exitUsage
	}
	fmt.Fprintf(e.stderr, "gplay: %v\n", err)
	if hint := hintFor(err); hint != "" {
		fmt.Fprintf(e.stderr, "hint: %s\n", hint)
	}
	return exitCode(err)
}

type usageError struct {
	msg     string
	printed bool
}

func (u usageError) Error() string { return u.msg }

func exitCode(err error) int {
	switch {
	case errors.Is(err, gplay.ErrNotFound):
		return exitNotFound
	case errors.Is(err, gplay.ErrNotFree):
		return exitNotFree
	case errors.Is(err, gplay.ErrRateLimited), errors.Is(err, gplay.ErrAPIRateLimited):
		return exitRateLimited
	case errors.Is(err, gplay.ErrBadCredentials), errors.Is(err, gplay.ErrTokenExpired),
		errors.Is(err, gplay.ErrNeedsBrowser), errors.Is(err, gplay.ErrSessionRejected),
		errors.Is(err, gplay.ErrNoTokens), errors.Is(err, gplay.ErrMissingAASToken),
		errors.Is(err, gplay.ErrTermsRequired), errors.Is(err, gplay.ErrEmailRequired):
		return exitAuth
	}
	return exitOther
}

func hintFor(err error) string {
	switch {
	case errors.Is(err, gplay.ErrNoTokens), errors.Is(err, gplay.ErrMissingAASToken):
		return `run "gplay login" first, or set GPLAY_AUTH_TOKEN`
	case errors.Is(err, gplay.ErrTokenExpired), errors.Is(err, gplay.ErrBadCredentials):
		return `get a new OAuth token and run "gplay login" again (see docs/USAGE.md)`
	case errors.Is(err, gplay.ErrNeedsBrowser):
		return "sign in to the account once in a browser, then get a new OAuth token"
	case errors.Is(err, gplay.ErrTermsRequired):
		return "if the account owner agrees to the Google Play terms, rerun with --accept-tos"
	case errors.Is(err, gplay.ErrIncompatible):
		return "try another --device profile"
	case errors.Is(err, gplay.ErrRegion):
		return "the app is not offered in this account's region"
	}
	return ""
}

// common holds the flags shared by every command.
type common struct {
	email, stateDir    string
	device, deviceFile string
	locale, timezone   string
	acceptTOS          bool
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.email, "email", "", "account email (default $"+envEmail+", or the email in the token store)")
	fs.StringVar(&c.stateDir, "state-dir", "", "directory for tokens.json and session.json (default $"+envStateDir+" or <user config dir>/gplay)")
	fs.StringVar(&c.device, "device", "", `device profile name (default "px_9a"; see --device-file)`)
	fs.StringVar(&c.deviceFile, "device-file", "", "device.properties file to read profiles from instead of the built-in set")
	fs.StringVar(&c.locale, "locale", "", `locale (default "en_US")`)
	fs.StringVar(&c.timezone, "timezone", "", `timezone (default "UTC")`)
	fs.BoolVar(&c.acceptTOS, "accept-tos", false, "accept the Google Play terms of service if Google asks (only if the account owner agrees)")
}

func (c *common) resolve(e env) error {
	if c.email == "" {
		c.email = e.getenv(envEmail)
	}
	if c.stateDir == "" {
		c.stateDir = e.getenv(envStateDir)
	}
	if c.stateDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return fmt.Errorf("no --state-dir and no user config dir: %w", err)
		}
		c.stateDir = filepath.Join(dir, "gplay")
	}
	return nil
}

func (c *common) loginOptions(e env) (gplay.LoginOptions, error) {
	o := gplay.LoginOptions{
		Email:       c.email,
		Tokens:      gplay.FileTokenStore{Path: filepath.Join(c.stateDir, "tokens.json")},
		Sessions:    gplay.FileSessionStore{Path: filepath.Join(c.stateDir, "session.json")},
		Locale:      c.locale,
		TimeZone:    c.timezone,
		AcceptTerms: c.acceptTOS,
	}
	if tok := e.getenv(envAuthToken); tok != "" {
		o.AuthToken = gplay.NewSecret(strings.TrimSpace(tok))
		o.Tokens = nil
	}
	if c.deviceFile != "" {
		set, err := gplay.LoadDeviceProfiles(c.deviceFile)
		if err != nil {
			return o, err
		}
		name := c.device
		if name == "" {
			name = "px_9a"
		}
		p, err := set.Get(name)
		if err != nil {
			return o, err
		}
		o.Profile, o.Profiles = p, set
	} else if c.device != "" {
		p, err := gplay.DeviceProfile(c.device)
		if err != nil {
			return o, err
		}
		o.Profile = p
	}
	return o, nil
}

func newFlagSet(name, usage string, e env) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	fs.Usage = func() {
		fmt.Fprintf(e.stderr, "%s\n\nFlags:\n", usage)
		fs.PrintDefaults()
	}
	return fs
}

// parse handles flags before and after positional arguments
// ("gplay details pkg --json" works like "gplay details --json pkg").
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usageError{msg: err.Error(), printed: true} // flag already printed it
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		if args[0] == "--" {
			return append(pos, args[1:]...), nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func cmdLogin(ctx context.Context, args []string, e env) error {
	var c common
	fs := newFlagSet("login", `Usage: gplay login [flags]

Exchanges a one-time OAuth token (oauth2_4/...) for a long-lived AAS token,
stores it in the state dir, then registers the device and caches the session.
The OAuth token is read from $`+envOAuthToken+` or, if unset, from stdin.
See docs/USAGE.md for how to get one.`, e)
	c.register(fs)
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usageError{msg: "login takes no arguments"}
	}
	if err := c.resolve(e); err != nil {
		return err
	}
	if c.email == "" {
		return usageError{msg: "login needs --email or $" + envEmail}
	}
	oauth := strings.TrimSpace(e.getenv(envOAuthToken))
	if oauth == "" {
		fmt.Fprintln(e.stderr, "Paste the OAuth token (oauth2_4/...) and press Enter:")
		line, err := bufio.NewReader(e.stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read OAuth token: %w", err)
		}
		oauth = strings.TrimSpace(line)
	}
	if oauth == "" {
		return usageError{msg: "no OAuth token: set $" + envOAuthToken + " or pipe it on stdin"}
	}

	o, err := c.loginOptions(e)
	if err != nil {
		return err
	}
	o.AuthToken = gplay.Secret{} // login is about the AAS token
	tokens := gplay.FileTokenStore{Path: filepath.Join(c.stateDir, "tokens.json")}
	o.Tokens = tokens
	if err := e.backend.ExchangeOAuthToken(ctx, c.email, gplay.NewSecret(oauth), tokens); err != nil {
		return err
	}
	fmt.Fprintf(e.stderr, "AAS token saved to %s\n", tokens.Path)
	// A cached session from another account or token is no longer valid.
	_ = gplay.FileSessionStore{Path: filepath.Join(c.stateDir, "session.json")}.Clear(ctx)
	s, err := e.backend.Login(ctx, o)
	if err != nil {
		return fmt.Errorf("token saved, but device registration failed: %w", err)
	}
	fmt.Fprintf(e.stderr, "Logged in: %v\n", s)
	return nil
}

func (c *common) client(ctx context.Context, e env) (appClient, error) {
	if err := c.resolve(e); err != nil {
		return nil, err
	}
	o, err := c.loginOptions(e)
	if err != nil {
		return nil, err
	}
	s, err := e.backend.Login(ctx, o)
	if err != nil {
		return nil, err
	}
	return e.backend.NewClient(s)
}

type detailsJSON struct {
	Package     string   `json:"package"`
	Title       string   `json:"title"`
	Developer   string   `json:"developer"`
	VersionName string   `json:"version_name"`
	VersionCode int64    `json:"version_code"`
	Size        int64    `json:"size"`
	Free        bool     `json:"free"`
	Price       string   `json:"price,omitempty"`
	Splits      []string `json:"splits"`
}

func cmdDetails(ctx context.Context, args []string, e env) error {
	var c common
	var asJSON bool
	fs := newFlagSet("details", "Usage: gplay details [flags] <package>\n\nPrints an app's metadata.", e)
	c.register(fs)
	fs.BoolVar(&asJSON, "json", false, "print JSON to stdout")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageError{msg: "details takes exactly one package name"}
	}
	cl, err := c.client(ctx, e)
	if err != nil {
		return err
	}
	app, err := cl.Details(ctx, pos[0])
	if err != nil {
		return err
	}
	d := detailsJSON{app.Package, app.Title, app.Developer, app.VersionName, app.VersionCode, app.Size, app.Free, app.Price, app.Splits}
	if d.Splits == nil {
		d.Splits = []string{}
	}
	if asJSON {
		return writeJSON(e.stdout, d)
	}
	price := "free"
	if !app.Free {
		price = "paid " + app.Price
	}
	fmt.Fprintf(e.stdout, "%s\n  title:     %s\n  developer: %s\n  version:   %s (%d)\n  size:      %d bytes\n  price:     %s\n  splits:    %d\n",
		d.Package, d.Title, d.Developer, d.VersionName, d.VersionCode, d.Size, price, len(d.Splits))
	return nil
}

type downloadJSON struct {
	Package     string   `json:"package"`
	VersionCode int64    `json:"version_code"`
	VersionName string   `json:"version_name"`
	Dir         string   `json:"dir"`
	Files       []string `json:"files"`
	Bundle      string   `json:"bundle,omitempty"`
}

func cmdDownload(ctx context.Context, args []string, e env) error {
	var c common
	var (
		asJSON, extras, dexMeta bool
		dir, output             string
		versionCode             int64
		parallel                int
	)
	fs := newFlagSet("download", "Usage: gplay download [flags] <package>\n\nDownloads and verifies a free app's files.", e)
	c.register(fs)
	fs.StringVar(&dir, "dir", ".", "output directory; files go to <dir>/<package>-<versionCode>/")
	fs.StringVar(&output, "output", gplay.OutputFiles, `"files" (each file as delivered) or "bundle" (also a SAI-format .apks of base + splits)`)
	fs.Int64Var(&versionCode, "version-code", 0, "version code to download (default: latest)")
	fs.BoolVar(&extras, "extras", false, "also download OBB expansion files")
	fs.BoolVar(&dexMeta, "dex-metadata", false, "also download the dex metadata (.dm) file")
	fs.IntVar(&parallel, "parallel", 3, "files to download at once")
	fs.BoolVar(&asJSON, "json", false, "print the list of written files as JSON to stdout")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageError{msg: "download takes exactly one package name"}
	}
	if output != gplay.OutputFiles && output != gplay.OutputBundle {
		return usageError{msg: fmt.Sprintf("--output must be %q or %q", gplay.OutputFiles, gplay.OutputBundle)}
	}
	if versionCode < 0 || parallel < 1 {
		return usageError{msg: "--version-code must be >= 0 and --parallel >= 1"}
	}
	cl, err := c.client(ctx, e)
	if err != nil {
		return err
	}
	res, err := cl.Download(ctx, pos[0], versionCode, gplay.DownloadOptions{
		Dir: dir, Output: output, IncludeExtras: extras, IncludeDexMetadata: dexMeta, Parallel: parallel,
		Progress: func(p gplay.Progress) {
			if p.Total > 0 && p.Done == p.Total {
				fmt.Fprintf(e.stderr, "  %s (%d bytes)\n", p.Name, p.Total)
			}
		},
	})
	if err != nil {
		return err
	}
	out := downloadJSON{res.App.Package, res.VersionCode, res.App.VersionName, res.Dir, res.Files, res.Bundle}
	if asJSON {
		return writeJSON(e.stdout, out)
	}
	for _, f := range res.Files {
		fmt.Fprintln(e.stdout, f)
	}
	if res.Bundle != "" {
		fmt.Fprintln(e.stdout, res.Bundle)
	}
	return nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
