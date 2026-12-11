// Package auth exchanges Google tokens for a Play API auth token.
//
// Two ways in (ADR 0004):
//
//   - A: a one-time OAuth token (copied from accounts.google.com/EmbeddedSetup)
//     is exchanged for a long-lived AAS token (Client.AASToken). The AAS token
//     is exchanged for a short-lived auth token at each login (Client.AuthToken).
//   - B: the caller already has an auth token and skips both exchanges.
//
// Passwords are never handled. Tokens are wrapped in Secret so they cannot be
// printed by accident.
//
// Ordering is phase 5's job: upstream runs check-in first, so the auth
// exchange can include the device's GSF ID.
package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/device"
)

// maxReply caps how much of a reply is read; replies are a few hundred bytes.
const maxReply = 64 << 10

// Client performs the token exchanges.
type Client struct {
	// HTTP is the client used for requests. Nil means NewHTTPClient().
	HTTP *http.Client
	// BaseURL overrides consts.BaseURL (tests).
	BaseURL string
}

// NewHTTPClient returns a client shaped like upstream's: HTTP/1.1 only, with
// no ALPN negotiation (upstream uses reqwest "native-tls-no-alpn"). Google's
// auth endpoint is known to be sensitive to how the TLS handshake looks.
func NewHTTPClient() *http.Client {
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   false,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{}, // disables HTTP/2 and ALPN
		TLSHandshakeTimeout: 15 * time.Second,
		IdleConnTimeout:     90 * time.Second,
		MaxIdleConns:        4,
	}
	return &http.Client{Transport: tr, Timeout: 60 * time.Second}
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return NewHTTPClient()
}

func (c *Client) authURL() string {
	base := c.BaseURL
	if base == "" {
		base = consts.BaseURL
	}
	return strings.TrimSuffix(base, "/") + consts.AuthPath
}

// AASResult is the outcome of the OAuth-to-AAS exchange.
type AASResult struct {
	AASToken Secret
	// Email as Google reports it; may differ in case or dots from the input.
	Email string
}

// AASToken exchanges a one-time OAuth token for a long-lived AAS token.
// The OAuth token is consumed even if this call fails afterwards.
func (c *Client) AASToken(ctx context.Context, email string, oauthToken Secret) (*AASResult, error) {
	if email == "" || oauthToken.IsZero() {
		return nil, fmt.Errorf("auth: email and OAuth token are required")
	}
	form := aasForm(email, oauthToken)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.authURL(), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("auth: build request: %w", err)
	}
	req.Header.Set("User-Agent", consts.AASUserAgent) // empty: Go then sends no User-Agent
	req.Header.Set("Content-Type", consts.ContentTypeForm)
	req.Header.Set("App", consts.GMSPackage)

	reply, err := c.do(req, StepAAS)
	if err != nil {
		return nil, err
	}
	tok := reply["token"]
	if tok == "" {
		return nil, &Error{Step: StepAAS, Kind: ErrUnexpectedResponse, Status: http.StatusOK}
	}
	return &AASResult{AASToken: NewSecret(tok), Email: reply["email"]}, nil
}

// aasForm builds the OAuth-to-AAS form (upstream AuthRequest::default + new).
func aasForm(email string, oauthToken Secret) url.Values {
	return url.Values{
		"lang":                         {consts.Language},
		"google_play_services_version": {consts.AASPlayServicesVersion},
		"sdk_version":                  {consts.AASSDKVersion},
		"device_country":               {consts.CountryCode},
		"Email":                        {email},
		"service":                      {consts.AASService},
		"get_accountid":                {"1"},
		"ACCESS_TOKEN":                 {"1"},
		"callerPkg":                    {consts.GMSPackage},
		"add_account":                  {"1"},
		"Token":                        {oauthToken.Reveal()},
		"callerSig":                    {consts.CallerSig},
		"droidguard_results":           {"null"},
	}
}

// AuthRequest is the input to the AAS-to-auth exchange.
type AuthRequest struct {
	Email    string
	AASToken Secret
	Profile  *device.Profile
	// GSFID is the device ID from check-in (phase 5). Zero means unknown;
	// upstream always has it, so expect Google to be stricter without it.
	GSFID int64
}

// AuthResult is the outcome of the AAS-to-auth exchange.
type AuthResult struct {
	AuthToken Secret
	// Expiry is when Google says the token expires; zero if not reported.
	Expiry time.Time
}

// AuthToken exchanges an AAS token for a short-lived Play API auth token.
func (c *Client) AuthToken(ctx context.Context, r AuthRequest) (*AuthResult, error) {
	if r.Email == "" || r.AASToken.IsZero() || r.Profile == nil {
		return nil, fmt.Errorf("auth: email, AAS token and device profile are required")
	}

	u, err := url.Parse(c.authURL())
	if err != nil {
		return nil, fmt.Errorf("auth: base URL: %w", err)
	}
	u.RawQuery = authQuery(r).Encode()

	// Upstream sends the parameters in the query string with an empty body.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("auth: build request: %w", err)
	}
	for k, v := range authHeaders(r) {
		req.Header.Set(k, v)
	}

	reply, err := c.do(req, StepAuth)
	if err != nil {
		return nil, err
	}
	tok := reply["auth"]
	if tok == "" {
		return nil, &Error{Step: StepAuth, Kind: ErrUnexpectedResponse, Status: http.StatusOK}
	}
	res := &AuthResult{AuthToken: NewSecret(tok)}
	if sec, err := strconv.ParseInt(reply["expiry"], 10, 64); err == nil && sec > 0 {
		res.Expiry = time.Unix(sec, 0).UTC()
	}
	return res, nil
}

// authQuery builds the AAS-to-auth parameters (upstream
// append_default_auth_params + append_auth_params + service).
func authQuery(r AuthRequest) url.Values {
	q := url.Values{
		"sdk_version":                  {strconv.Itoa(r.Profile.Build.SDK)},
		"Email":                        {r.Email},
		"google_play_services_version": {strconv.Itoa(r.Profile.GSFVersion)},
		"device_country":               {consts.CountryCode},
		"lang":                         {consts.Language},
		"callerSig":                    {consts.CallerSig},
		"app":                          {consts.VendingPackage},
		"client_sig":                   {consts.ClientSig},
		"callerPkg":                    {consts.GMSPackage},
		"Token":                        {r.AASToken.Reveal()},
		"oauth2_foreground":            {"1"},
		"token_request_options":        {consts.AuthTokenRequestOptions},
		"check_email":                  {"1"},
		"system_partition":             {"1"},
		"service":                      {consts.AuthService},
	}
	if r.GSFID != 0 {
		q.Set("androidId", GSFIDHex(r.GSFID))
	}
	return q
}

// authHeaders builds the AAS-to-auth headers (upstream append_auth_headers).
func authHeaders(r AuthRequest) map[string]string {
	h := map[string]string{
		"App":        consts.GMSPackage,
		"User-Agent": fmt.Sprintf(consts.AuthUserAgentFormat, r.Profile.Build.Device, r.Profile.Build.ID),
	}
	if r.GSFID != 0 {
		h["Device"] = GSFIDHex(r.GSFID)
	}
	return h
}

// GSFIDHex formats a GSF ID the way upstream does (lowercase hex of the
// signed 64-bit value's bits).
func GSFIDHex(id int64) string { return strconv.FormatUint(uint64(id), 16) } //nolint:gosec // reinterpret the ID's 64 bits on purpose

// do sends the request and returns the parsed key=value reply, or an *Error.
func (c *Client) do(req *http.Request, step Step) (map[string]string, error) {
	resp, err := c.http().Do(req)
	if err != nil {
		// url.Error includes the URL, which for the auth step carries the
		// token in its query. Report only the operation and the cause.
		var ue *url.Error
		if asURLError(err, &ue) {
			return nil, fmt.Errorf("auth: %s request failed: %w", step, ue.Err)
		}
		return nil, fmt.Errorf("auth: %s request failed", step)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return nil, fmt.Errorf("auth: %s read reply: %w", step, err)
	}
	reply := parseReply(string(body))

	if code, failed := reply["error"]; failed || resp.StatusCode != http.StatusOK {
		e := &Error{Step: step, Status: resp.StatusCode, Code: code}
		e.Kind = classify(step, resp.StatusCode, code)
		if errors.Is(e.Kind, ErrRateLimited) {
			e.RetryAfter = retryAfter(resp.Header.Get("Retry-After"))
		}
		return nil, e
	}
	return reply, nil
}

func asURLError(err error, target **url.Error) bool {
	ue, ok := err.(*url.Error) //nolint:errorlint // http.Client.Do returns *url.Error directly
	if ok {
		*target = ue
	}
	return ok
}

// parseReply reads "Key=value" lines. Keys are lowercased (as upstream);
// values keep any further '='. Lines without '=' are ignored.
func parseReply(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\r")
		k, v, ok := strings.Cut(line, "=")
		if !ok || k == "" {
			continue
		}
		out[strings.ToLower(k)] = v
	}
	return out
}

func retryAfter(h string) time.Duration {
	if h == "" {
		return 0
	}
	if sec, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && sec > 0 {
		return time.Duration(sec) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}
