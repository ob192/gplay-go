package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	gplay "github.com/ob192/gplay-go"
)

type fakeBackend struct {
	exchEmail string
	exchToken string
	exchErr   error
	exchStore gplay.TokenStore

	logins   []gplay.LoginOptions
	loginErr error

	detailsPkg string
	detailsErr error

	dlPkg  string
	dlVC   int64
	dlOpts gplay.DownloadOptions
	dlErr  error
}

func (f *fakeBackend) ExchangeOAuthToken(_ context.Context, email string, oauth gplay.Secret, store gplay.TokenStore) error {
	f.exchEmail, f.exchToken, f.exchStore = email, oauth.Reveal(), store
	return f.exchErr
}

func (f *fakeBackend) Login(_ context.Context, o gplay.LoginOptions) (*gplay.Session, error) {
	f.logins = append(f.logins, o)
	if f.loginErr != nil {
		return nil, f.loginErr
	}
	p, _ := gplay.DeviceProfile("")
	return &gplay.Session{Email: o.Email, Profile: p, AuthToken: gplay.NewSecret("ya29.SECRET"), GSFID: 1}, nil
}

func (f *fakeBackend) NewClient(*gplay.Session) (appClient, error) { return f, nil }

func (f *fakeBackend) Details(_ context.Context, pkg string) (*gplay.App, error) {
	f.detailsPkg = pkg
	if f.detailsErr != nil {
		return nil, f.detailsErr
	}
	return &gplay.App{Package: pkg, Title: "Demo", Developer: "Example", VersionName: "1.0", VersionCode: 10,
		Size: 2048, Free: true, Splits: []string{"config.arm64_v8a"}}, nil
}

func (f *fakeBackend) Download(_ context.Context, pkg string, vc int64, o gplay.DownloadOptions) (*gplay.DownloadResult, error) {
	f.dlPkg, f.dlVC, f.dlOpts = pkg, vc, o
	if f.dlErr != nil {
		return nil, f.dlErr
	}
	dir := filepath.Join(o.Dir, pkg+"-10")
	res := &gplay.DownloadResult{App: &gplay.App{Package: pkg, VersionName: "1.0", VersionCode: 10}, VersionCode: 10, Dir: dir,
		Files: []string{filepath.Join(dir, pkg+".apk"), filepath.Join(dir, pkg+".config.arm64_v8a.apk")}}
	if o.Output == gplay.OutputBundle {
		res.Bundle = dir + ".apks"
	}
	if o.Progress != nil {
		o.Progress(gplay.Progress{Name: pkg + ".apk", Done: 5, Total: 5})
	}
	return res, nil
}

type result struct {
	code           int
	stdout, stderr string
}

func runCLI(t *testing.T, f *fakeBackend, vars map[string]string, stdin string, args ...string) result {
	t.Helper()
	if vars == nil {
		vars = map[string]string{}
	}
	if _, ok := vars[envStateDir]; !ok {
		vars[envStateDir] = t.TempDir()
	}
	var out, errb bytes.Buffer
	code := run(context.Background(), args, env{
		stdin: strings.NewReader(stdin), stdout: &out, stderr: &errb,
		getenv: func(k string) string { return vars[k] }, backend: f,
	})
	return result{code, out.String(), errb.String()}
}

func TestTopLevel(t *testing.T) {
	if r := runCLI(t, &fakeBackend{}, nil, ""); r.code != exitUsage || !strings.Contains(r.stderr, "Usage:") {
		t.Errorf("no args: %+v", r)
	}
	if r := runCLI(t, &fakeBackend{}, nil, "", "--help"); r.code != exitOK || !strings.Contains(r.stderr, "Exit codes") {
		t.Errorf("--help: %+v", r)
	}
	if r := runCLI(t, &fakeBackend{}, nil, "", "frobnicate"); r.code != exitUsage {
		t.Errorf("unknown command: %+v", r)
	}
}

func TestHelpDocumentsEveryFlag(t *testing.T) {
	commonFlags := []string{"email", "state-dir", "device", "device-file", "locale", "timezone", "accept-tos"}
	for cmd, extra := range map[string][]string{
		"login":    nil,
		"details":  {"json"},
		"download": {"dir", "output", "version-code", "extras", "dex-metadata", "parallel", "json"},
	} {
		r := runCLI(t, &fakeBackend{}, nil, "", cmd, "--help")
		if r.code != exitOK {
			t.Errorf("%s --help: exit %d", cmd, r.code)
		}
		for _, fl := range append(append([]string{}, commonFlags...), extra...) {
			if !strings.Contains(r.stderr, "-"+fl+"\n") && !strings.Contains(r.stderr, "-"+fl+" ") {
				t.Errorf("%s --help does not document -%s", cmd, fl)
			}
		}
	}
}

func TestLoginFromStdin(t *testing.T) {
	f := &fakeBackend{}
	state := t.TempDir()
	r := runCLI(t, f, map[string]string{envStateDir: state, envEmail: "me@example.com"}, "oauth2_4/SECRET-OAUTH\n", "login")
	if r.code != exitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if f.exchEmail != "me@example.com" || f.exchToken != "oauth2_4/SECRET-OAUTH" {
		t.Fatalf("exchange got %q %q", f.exchEmail, f.exchToken)
	}
	if fs, ok := f.exchStore.(gplay.FileTokenStore); !ok || fs.Path != filepath.Join(state, "tokens.json") {
		t.Fatalf("token store = %#v", f.exchStore)
	}
	if len(f.logins) != 1 || f.logins[0].AcceptTerms || f.logins[0].Tokens == nil {
		t.Fatalf("login options = %+v", f.logins)
	}
	if strings.Contains(r.stdout+r.stderr, "SECRET") {
		t.Fatal("the OAuth token was echoed")
	}
}

func TestLoginFromEnvAndErrors(t *testing.T) {
	f := &fakeBackend{}
	r := runCLI(t, f, map[string]string{envOAuthToken: "oauth2_4/X"}, "", "login", "--email", "a@example.com", "--accept-tos")
	if r.code != exitOK || f.exchToken != "oauth2_4/X" || !f.logins[0].AcceptTerms {
		t.Fatalf("env token: %+v %+v", r, f.logins)
	}
	if r := runCLI(t, &fakeBackend{}, nil, "x\n", "login"); r.code != exitUsage {
		t.Errorf("no email: exit %d", r.code)
	}
	if r := runCLI(t, &fakeBackend{}, map[string]string{envEmail: "a@example.com"}, "", "login"); r.code != exitUsage {
		t.Errorf("no token: exit %d", r.code)
	}
	bad := &fakeBackend{exchErr: fmt.Errorf("wrapped: %w", gplay.ErrBadCredentials)}
	r = runCLI(t, bad, map[string]string{envEmail: "a@example.com"}, "oauth2_4/X\n", "login")
	if r.code != exitAuth || !strings.Contains(r.stderr, "hint:") {
		t.Errorf("bad credentials: %+v", r)
	}
}

func TestDetailsText(t *testing.T) {
	f := &fakeBackend{}
	r := runCLI(t, f, map[string]string{envEmail: "a@example.com"}, "", "details", "org.example.demo", "--device", "sm_s25u")
	if r.code != exitOK || f.detailsPkg != "org.example.demo" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.stdout, "1.0 (10)") || !strings.Contains(r.stdout, "free") {
		t.Errorf("stdout = %s", r.stdout)
	}
	if f.logins[0].Profile == nil || f.logins[0].Profile.Name != "sm_s25u" {
		t.Errorf("profile flag not passed")
	}
}

func TestDetailsJSONAndAuthTokenEnv(t *testing.T) {
	f := &fakeBackend{}
	r := runCLI(t, f, map[string]string{envEmail: "a@example.com", envAuthToken: "ya29.SECRET-DISPENSED\n"}, "",
		"details", "--json", "--locale", "de_DE", "org.example.demo")
	if r.code != exitOK {
		t.Fatalf("%+v", r)
	}
	var got detailsJSON
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, r.stdout)
	}
	if got.Package != "org.example.demo" || got.VersionCode != 10 || !got.Free || len(got.Splits) != 1 {
		t.Errorf("json = %+v", got)
	}
	o := f.logins[0]
	if o.AuthToken.Reveal() != "ya29.SECRET-DISPENSED" || o.Tokens != nil || o.Locale != "de_DE" {
		t.Errorf("login options: tokens=%v locale=%q", o.Tokens, o.Locale)
	}
}

func TestDownload(t *testing.T) {
	f := &fakeBackend{}
	out := t.TempDir()
	r := runCLI(t, f, map[string]string{envEmail: "a@example.com"}, "",
		"download", "org.example.demo", "--dir", out, "--output", "bundle", "--version-code", "9", "--extras", "--json")
	if r.code != exitOK {
		t.Fatalf("%+v", r)
	}
	if f.dlPkg != "org.example.demo" || f.dlVC != 9 || f.dlOpts.Dir != out || f.dlOpts.Output != gplay.OutputBundle ||
		!f.dlOpts.IncludeExtras || f.dlOpts.IncludeDexMetadata || f.dlOpts.Parallel != 3 {
		t.Fatalf("download options = %+v", f.dlOpts)
	}
	var got downloadJSON
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}
	if len(got.Files) != 2 || got.Bundle == "" || got.VersionCode != 10 {
		t.Errorf("json = %+v", got)
	}
	if !strings.Contains(r.stderr, "org.example.demo.apk (5 bytes)") {
		t.Errorf("progress should go to stderr: %q", r.stderr)
	}

	r = runCLI(t, &fakeBackend{}, map[string]string{envEmail: "a@example.com"}, "", "download", "org.example.demo", "--dir", out)
	if lines := strings.Fields(r.stdout); r.code != exitOK || len(lines) != 2 {
		t.Errorf("plain output: %+v", r)
	}
}

func TestExitCodes(t *testing.T) {
	vars := func() map[string]string { return map[string]string{envEmail: "a@example.com"} }
	cases := []struct {
		f    *fakeBackend
		args []string
		want int
	}{
		{&fakeBackend{detailsErr: fmt.Errorf("x: %w", gplay.ErrNotFound)}, []string{"details", "p"}, exitNotFound},
		{&fakeBackend{dlErr: fmt.Errorf("x: %w", gplay.ErrNotFree)}, []string{"download", "p"}, exitNotFree},
		{&fakeBackend{dlErr: fmt.Errorf("x: %w", gplay.ErrAPIRateLimited)}, []string{"download", "p"}, exitRateLimited},
		{&fakeBackend{loginErr: fmt.Errorf("x: %w", gplay.ErrNoTokens)}, []string{"details", "p"}, exitAuth},
		{&fakeBackend{loginErr: gplay.ErrTermsRequired}, []string{"details", "p"}, exitAuth},
		{&fakeBackend{dlErr: errors.New("disk full")}, []string{"download", "p"}, exitOther},
		{&fakeBackend{}, []string{"download", "p", "--output", "xapk"}, exitUsage},
		{&fakeBackend{}, []string{"details"}, exitUsage},
		{&fakeBackend{}, []string{"details", "a", "b"}, exitUsage},
		{&fakeBackend{}, []string{"details", "--bogus", "a"}, exitUsage},
		{&fakeBackend{}, []string{"details", "--device", "no_such_device", "a"}, exitOther},
	}
	for _, tc := range cases {
		r := runCLI(t, tc.f, vars(), "", tc.args...)
		if r.code != tc.want {
			t.Errorf("%v: exit %d, want %d (stderr %q)", tc.args, r.code, tc.want, r.stderr)
		}
		if r.code != exitOK && r.stdout != "" {
			t.Errorf("%v: data written to stdout on failure: %q", tc.args, r.stdout)
		}
	}
}
