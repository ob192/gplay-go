package auth

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/device"
)

// Values that must never appear in an error, log line or printed struct.
const (
	testEmail = "throwaway.account@example.com"
	testOAuth = "oauth2_4/SECRET-OAUTH-VALUE-0123456789"
	testAAS   = "aas_et/SECRET-AAS-VALUE-abcdefghijklmnop"
	testAuth  = "ya29.SECRET-AUTH-VALUE-zyxwvutsrqponm"
	testGSFID = int64(0x3a8b1c2d4e5f6071)
)

var secrets = []string{testEmail, testOAuth, testAAS, testAuth, "SECRET-"}

func assertNoSecrets(t *testing.T, where, s string) {
	t.Helper()
	for _, v := range secrets {
		if strings.Contains(s, v) {
			t.Errorf("%s leaks %q: %s", where, v, s)
		}
	}
}

func profile(t *testing.T) *device.Profile {
	t.Helper()
	p, err := device.Default()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// server replies with status, headers and body, and hands the request to check.
func server(t *testing.T, status int, hdr map[string]string, body string, check func(*http.Request, []byte)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if check != nil {
			check(r, b)
		}
		for k, v := range hdr {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), BaseURL: srv.URL}
}

func TestAASTokenRequestAndReply(t *testing.T) {
	c := server(t, 200, nil, "SID=x\r\nLSID=y\r\nToken="+testAAS+"\r\nEmail="+testEmail+"\r\n", func(r *http.Request, body []byte) {
		if r.Method != http.MethodPost || r.URL.Path != consts.AuthPath {
			t.Errorf("%s %s, want POST %s", r.Method, r.URL.Path, consts.AuthPath)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("AAS exchange must not use a query string: %q", r.URL.RawQuery)
		}
		if got := r.Header.Get("Content-Type"); got != consts.ContentTypeForm {
			t.Errorf("Content-Type = %q", got)
		}
		if got := r.Header.Get("App"); got != consts.GMSPackage {
			t.Errorf("App = %q", got)
		}
		if ua, ok := r.Header["User-Agent"]; ok {
			t.Errorf("User-Agent should be absent, got %q", ua)
		}
		form, err := url.ParseQuery(string(body))
		if err != nil {
			t.Fatalf("body is not a form: %v", err)
		}
		want := map[string]string{
			"Email": testEmail, "Token": testOAuth, "service": consts.AASService,
			"lang": "en", "device_country": "us", "sdk_version": consts.AASSDKVersion,
			"google_play_services_version": consts.AASPlayServicesVersion,
			"get_accountid":                "1", "ACCESS_TOKEN": "1", "add_account": "1",
			"callerPkg": consts.GMSPackage, "callerSig": consts.CallerSig, "droidguard_results": "null",
		}
		for k, v := range want {
			if form.Get(k) != v {
				t.Errorf("form %s = %q, want %q", k, form.Get(k), v)
			}
		}
		if len(form) != len(want) {
			t.Errorf("form has %d keys, want %d: %v", len(form), len(want), keys(form))
		}
	})

	res, err := c.AASToken(context.Background(), testEmail, NewSecret(testOAuth))
	if err != nil {
		t.Fatal(err)
	}
	if res.AASToken.Reveal() != testAAS || res.Email != testEmail {
		t.Fatalf("got token %v email %q", res.AASToken, res.Email)
	}
}

func TestAuthTokenRequestAndReply(t *testing.T) {
	p := profile(t)
	c := server(t, 200, nil, "SID=x\nAuth="+testAuth+"\nExpiry=1800000000\nissueAdvice=auto\n", func(r *http.Request, body []byte) {
		if r.Method != http.MethodPost || r.URL.Path != consts.AuthPath {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if len(body) != 0 || r.ContentLength != 0 {
			t.Errorf("body must be empty, got %d bytes (Content-Length %d)", len(body), r.ContentLength)
		}
		q := r.URL.Query()
		want := map[string]string{
			"Email": testEmail, "Token": testAAS, "service": consts.AuthService,
			"androidId": "3a8b1c2d4e5f6071", "sdk_version": "35",
			"google_play_services_version": "251333035",
			"device_country":               "us", "lang": "en", "callerSig": consts.CallerSig,
			"app": consts.VendingPackage, "client_sig": consts.ClientSig, "callerPkg": consts.GMSPackage,
			"oauth2_foreground": "1", "token_request_options": consts.AuthTokenRequestOptions,
			"check_email": "1", "system_partition": "1",
		}
		for k, v := range want {
			if q.Get(k) != v {
				t.Errorf("query %s = %q, want %q", k, q.Get(k), v)
			}
		}
		if len(q) != len(want) {
			t.Errorf("query has %d keys, want %d: %v", len(q), len(want), keys(q))
		}
		if got := r.Header.Get("User-Agent"); got != "GoogleAuth/1.4 (tegu BD4A.250405.003)" {
			t.Errorf("User-Agent = %q", got)
		}
		if r.Header.Get("App") != consts.GMSPackage || r.Header.Get("Device") != "3a8b1c2d4e5f6071" {
			t.Errorf("App/Device = %q/%q", r.Header.Get("App"), r.Header.Get("Device"))
		}
	})

	res, err := c.AuthToken(context.Background(), AuthRequest{Email: testEmail, AASToken: NewSecret(testAAS), Profile: p, GSFID: testGSFID})
	if err != nil {
		t.Fatal(err)
	}
	if res.AuthToken.Reveal() != testAuth {
		t.Fatalf("auth token = %v", res.AuthToken)
	}
	if !res.Expiry.Equal(time.Unix(1800000000, 0)) {
		t.Fatalf("expiry = %v", res.Expiry)
	}
}

func TestAuthTokenWithoutGSFID(t *testing.T) {
	c := server(t, 200, nil, "Auth="+testAuth+"\n", func(r *http.Request, _ []byte) {
		if r.URL.Query().Has("androidId") || r.Header.Get("Device") != "" {
			t.Error("androidId/Device must be omitted when the GSF ID is unknown")
		}
	})
	res, err := c.AuthToken(context.Background(), AuthRequest{Email: testEmail, AASToken: NewSecret(testAAS), Profile: profile(t)})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Expiry.IsZero() {
		t.Errorf("expiry should be zero when not reported, got %v", res.Expiry)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		step       Step
		status     int
		hdr        map[string]string
		body       string
		want       error
		code       string
		retryAfter time.Duration
	}{
		{"oauth rejected", StepAAS, 403, nil, "Error=BadAuthentication\n", ErrBadCredentials, "BadAuthentication", 0},
		{"aas revoked", StepAuth, 403, nil, "Error=BadAuthentication\n", ErrTokenExpired, "BadAuthentication", 0},
		{"needs browser", StepAAS, 403, nil, "Error=NeedsBrowser\nUrl=https://accounts.google.com/x\n", ErrNeedsBrowser, "NeedsBrowser", 0},
		{"captcha", StepAuth, 403, nil, "Error=CaptchaRequired\n", ErrNeedsBrowser, "CaptchaRequired", 0},
		{"rate limited", StepAuth, 429, map[string]string{"Retry-After": "30"}, "", ErrRateLimited, "", 30 * time.Second},
		{"bare 401 on aas", StepAAS, 401, nil, "", ErrBadCredentials, "", 0},
		{"bare 403 on auth", StepAuth, 403, nil, "", ErrTokenExpired, "", 0},
		{"server error", StepAuth, 500, nil, "", ErrUnexpectedResponse, "", 0},
		{"unknown code", StepAAS, 400, nil, "Error=SomethingNew\n", ErrUnexpectedResponse, "SomethingNew", 0},
		{"error with 200", StepAuth, 200, nil, "Error=BadAuthentication\n", ErrTokenExpired, "BadAuthentication", 0},
		{"200 without token", StepAuth, 200, nil, "SID=x\n", ErrUnexpectedResponse, "", 0},
		{"200 without token aas", StepAAS, 200, nil, "LSID=y\n", ErrUnexpectedResponse, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := server(t, tc.status, tc.hdr, tc.body, nil)
			var err error
			if tc.step == StepAAS {
				_, err = c.AASToken(context.Background(), testEmail, NewSecret(testOAuth))
			} else {
				_, err = c.AuthToken(context.Background(), AuthRequest{Email: testEmail, AASToken: NewSecret(testAAS), Profile: profile(t), GSFID: testGSFID})
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			var ae *Error
			if !errors.As(err, &ae) {
				t.Fatalf("err is %T, want *Error", err)
			}
			if ae.Step != tc.step || ae.Code != tc.code || ae.RetryAfter != tc.retryAfter {
				t.Errorf("got step=%s code=%q retryAfter=%v", ae.Step, ae.Code, ae.RetryAfter)
			}
			assertNoSecrets(t, "error", err.Error())
		})
	}
}

func TestTransportErrorHidesToken(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // nothing listens here now

	c := &Client{BaseURL: "http://" + addr}
	_, err = c.AuthToken(context.Background(), AuthRequest{Email: testEmail, AASToken: NewSecret(testAAS), Profile: profile(t), GSFID: testGSFID})
	if err == nil {
		t.Fatal("expected a connection error")
	}
	assertNoSecrets(t, "transport error", err.Error())

	_, err = c.AASToken(context.Background(), testEmail, NewSecret(testOAuth))
	if err == nil {
		t.Fatal("expected a connection error")
	}
	assertNoSecrets(t, "transport error", err.Error())
}

func TestContextCancel(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	t.Cleanup(func() { close(block); srv.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	_, err := c.AASToken(ctx, testEmail, NewSecret(testOAuth))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	assertNoSecrets(t, "cancel error", err.Error())
}

func TestMissingInputs(t *testing.T) {
	c := &Client{BaseURL: "http://127.0.0.1:1"}
	if _, err := c.AASToken(context.Background(), "", NewSecret(testOAuth)); err == nil {
		t.Error("want error without email")
	}
	if _, err := c.AASToken(context.Background(), testEmail, Secret{}); err == nil {
		t.Error("want error without OAuth token")
	}
	if _, err := c.AuthToken(context.Background(), AuthRequest{Email: testEmail, AASToken: NewSecret(testAAS)}); err == nil {
		t.Error("want error without profile")
	}
}

// The client must speak HTTP/1.1 even to a server offering HTTP/2 (upstream
// disables ALPN).
func TestHTTPClientIsHTTP1Only(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	hc := NewHTTPClient()
	tr := hc.Transport.(*http.Transport)
	tr.TLSClientConfig.RootCAs = srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.Proto != "HTTP/1.1" || string(body) != "HTTP/1.1" {
		t.Fatalf("negotiated %s (server saw %s), want HTTP/1.1", resp.Proto, body)
	}
	if resp.TLS == nil || resp.TLS.NegotiatedProtocol != "" {
		t.Fatalf("ALPN should not be negotiated, got %q", resp.TLS.NegotiatedProtocol)
	}
}

func TestParseReply(t *testing.T) {
	got := parseReply("SID=a\r\nToken=x=y=z\nno-equals-line\n=nokey\nEXPIRY=12\n\n")
	want := map[string]string{"sid": "a", "token": "x=y=z", "expiry": "12"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestGSFIDHex(t *testing.T) {
	cases := map[int64]string{
		0x3a8b1c2d4e5f6071: "3a8b1c2d4e5f6071",
		255:                "ff",
		-1:                 "ffffffffffffffff",
	}
	for in, want := range cases {
		if got := GSFIDHex(in); got != want {
			t.Errorf("GSFIDHex(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	if d := retryAfter("120"); d != 2*time.Minute {
		t.Errorf("seconds form: %v", d)
	}
	if d := retryAfter(time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)); d < 59*time.Minute {
		t.Errorf("date form: %v", d)
	}
	if d := retryAfter("soon"); d != 0 {
		t.Errorf("garbage: %v", d)
	}
}

func keys(v url.Values) []string {
	out := make([]string, 0, len(v))
	for k := range v {
		out = append(out, k)
	}
	return out
}
