// Package api sends protobuf requests to the Play API (/fdfe/...) with the
// headers the Play Store app sends, and decodes the ResponseWrapper envelope.
// Every header and value comes from internal/consts (upstream
// append_default_headers); this package only assembles them.
package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/auth"
	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/pb"
	"github.com/ob192/gplay-go/internal/session"
)

// maxResponse caps a decoded API reply. Details and delivery replies are
// well under this; APK bytes never pass through here.
const maxResponse = 16 << 20

// Client sends API requests.
type Client struct {
	HTTP    *http.Client // nil means auth.NewHTTPClient()
	BaseURL string       // empty means consts.BaseURL

	// Retries is how many times Do retries after a rate limit or 5xx.
	// 0 means no retries (check-in calls); NewRetrying sets DefaultRetries.
	Retries int
	// Sleep waits between retries; nil means a context-aware timer (tests replace it).
	Sleep func(ctx context.Context, d time.Duration) error
}

// Retry policy: exponential backoff from RetryBase, honouring Retry-After,
// never waiting longer than RetryMaxWait for one attempt.
const (
	DefaultRetries = 3
	RetryBase      = time.Second
	RetryMaxWait   = 30 * time.Second
)

// backoff returns the wait before retry number n (0-based).
func backoff(n int, retryAfter time.Duration) time.Duration {
	d := RetryBase << n
	if retryAfter > d {
		d = retryAfter
	}
	return min(d, RetryMaxWait)
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return auth.NewHTTPClient()
}

// URL joins the base URL and an absolute path like consts.TOCPath.
func (c *Client) URL(path string) string {
	base := c.BaseURL
	if base == "" {
		base = consts.BaseURL
	}
	return strings.TrimSuffix(base, "/") + path
}

// Request is one API call.
type Request struct {
	Method      string // GET or POST
	Path        string // e.g. consts.TOCPath
	Query       url.Values
	Body        []byte
	ContentType string // set only when non-empty, as upstream
}

// Sentinel errors; match with errors.Is. The concrete type is *Error.
var (
	// ErrUnauthorized: the session's auth token or device is no longer accepted.
	ErrUnauthorized = errors.New("api: session not accepted")
	// ErrRateLimited: too many requests; see Error.RetryAfter.
	ErrRateLimited = errors.New("api: rate limited")
	// ErrServer: Google returned a 5xx.
	ErrServer = errors.New("api: server error")
	// ErrNotFound: HTTP 404, the item does not exist (or not for this device and region).
	ErrNotFound = errors.New("api: not found")
	// ErrForbidden: HTTP 403; on delivery calls Aurora reads it as "account does not own the app".
	ErrForbidden = errors.New("api: forbidden")
	// ErrBadResponse: any other failure status, or a reply that did not decode.
	ErrBadResponse = errors.New("api: bad response")
)

// Error is a failed API call. It never contains tokens or IDs.
type Error struct {
	Kind       error
	Path       string
	Status     int
	Message    string // Google's commands.displayErrorMessage, if any
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("%v (%s, HTTP %d", e.Kind, e.Path, e.Status)
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(", retry after %s", e.RetryAfter)
	}
	return msg + ")"
}

func (e *Error) Unwrap() error { return e.Kind }

// Do sends r with the session's headers and decodes the envelope. It retries
// rate limits and server errors up to c.Retries times; other errors return at once.
func (c *Client) Do(ctx context.Context, s *session.Session, r Request) (*pb.ResponseWrapper, error) {
	for attempt := 0; ; attempt++ {
		w, err := c.do(ctx, s, r)
		var e *Error
		if err == nil || attempt >= c.Retries || !errors.As(err, &e) ||
			(!errors.Is(e.Kind, ErrRateLimited) && !errors.Is(e.Kind, ErrServer)) {
			return w, err
		}
		if serr := c.sleep(ctx, backoff(attempt, e.RetryAfter)); serr != nil {
			return nil, err
		}
	}
}

func (c *Client) do(ctx context.Context, s *session.Session, r Request) (*pb.ResponseWrapper, error) {
	u := c.URL(r.Path)
	if len(r.Query) > 0 {
		u += "?" + r.Query.Encode()
	}
	var body io.Reader = http.NoBody
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u, body)
	if err != nil {
		return nil, fmt.Errorf("api: build request %s: %w", r.Path, err)
	}
	req.Header = Headers(s)
	if r.ContentType != "" {
		req.Header.Set("Content-Type", r.ContentType)
	}

	raw, status, hdr, err := c.send(req, r.Path)
	if err != nil {
		return nil, err
	}

	var w pb.ResponseWrapper
	decodeErr := proto.Unmarshal(raw, &w)
	if status != http.StatusOK {
		e := &Error{Path: r.Path, Status: status, Kind: classify(status)}
		if decodeErr == nil {
			e.Message = w.GetCommands().GetDisplayErrorMessage()
		}
		if errors.Is(e.Kind, ErrRateLimited) {
			e.RetryAfter = retryAfter(hdr.Get("Retry-After"))
		}
		return nil, e
	}
	if decodeErr != nil {
		return nil, &Error{Path: r.Path, Status: status, Kind: ErrBadResponse, Message: "reply is not a ResponseWrapper"}
	}
	return &w, nil
}

// Raw sends a prepared request and returns the body of a 200 reply. Used by
// check-in, which is not an /fdfe/ call and has its own message type.
func (c *Client) Raw(req *http.Request, path string) ([]byte, error) {
	raw, status, hdr, err := c.send(req, path)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		e := &Error{Path: path, Status: status, Kind: classify(status)}
		if errors.Is(e.Kind, ErrRateLimited) {
			e.RetryAfter = retryAfter(hdr.Get("Retry-After"))
		}
		return nil, e
	}
	return raw, nil
}

func (c *Client) send(req *http.Request, path string) ([]byte, int, http.Header, error) {
	resp, err := c.httpClient().Do(req) //nolint:gosec // host is the configured Play API base URL
	if err != nil {
		// *url.Error repeats the URL, which can carry identifiers in its
		// query (phase 6). Keep only the cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, 0, nil, fmt.Errorf("api: %s: %w", path, ue.Err)
		}
		return nil, 0, nil, fmt.Errorf("api: %s: request failed", path)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, 0, nil, fmt.Errorf("api: %s: read reply: %w", path, err)
	}
	if len(raw) > maxResponse {
		return nil, 0, nil, &Error{Path: path, Status: resp.StatusCode, Kind: ErrBadResponse, Message: "reply too large"}
	}
	return raw, resp.StatusCode, resp.Header, nil
}

func classify(status int) error {
	switch {
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusTooManyRequests:
		return ErrRateLimited
	case status == http.StatusNotFound:
		return ErrNotFound
	case status == http.StatusForbidden:
		return ErrForbidden
	case status >= 500:
		return ErrServer
	}
	return ErrBadResponse
}

func retryAfter(h string) time.Duration {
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

// Headers returns the headers upstream sends on every /fdfe/ call.
// Optional ones appear only once the session has the value.
func Headers(s *session.Session) http.Header {
	h := http.Header{}
	if !s.AuthToken.IsZero() {
		h.Set("Authorization", "Bearer "+s.AuthToken.Reveal())
	}
	h.Set("User-Agent", UserAgent(s.Profile))
	if s.GSFID != 0 {
		h.Set("X-DFE-Device-Id", auth.GSFIDHex(s.GSFID))
	}
	h.Set("Accept-Language", strings.ReplaceAll(s.Locale, "_", "-"))
	h.Set("X-DFE-Encoded-Targets", consts.DFEEncodedTargets)
	h.Set("X-DFE-Phenotype", consts.DFEPhenotype)
	h.Set("X-DFE-Client-Id", consts.DFEClientID)
	h.Set("X-DFE-Network-Type", consts.DFENetworkType)
	h.Set("X-DFE-Content-Filters", "")
	h.Set("X-Limit-Ad-Tracking-Enabled", "false")
	h.Set("X-Ad-Id", "")
	h.Set("X-DFE-UserLanguages", s.Locale)
	h.Set("X-DFE-Request-Params", consts.DFERequestParams)
	if !s.CheckinConsistencyToken.IsZero() {
		h.Set("X-DFE-Device-Checkin-Consistency-Token", s.CheckinConsistencyToken.Reveal())
	}
	if !s.DeviceConfigToken.IsZero() {
		h.Set("X-DFE-Device-Config-Token", s.DeviceConfigToken.Reveal())
	}
	if !s.DFECookie.IsZero() {
		h.Set("X-DFE-Cookie", s.DFECookie.Reveal())
	}
	if s.Profile.SimOperator != "" {
		h.Set("X-DFE-MCCMCN", s.Profile.SimOperator)
	}
	return h
}

// UserAgent builds the Play Store user agent for a profile. Profiles without
// a Play Store version (upstream's rm_5i) borrow the default profile's, so
// the header never says "Android-Finsky/ (…versionCode=…)".
func UserAgent(p *device.Profile) string {
	versionName, versionCode := p.VendingVersionString, p.VendingVersion
	if versionName == "" || versionCode == 0 {
		if d, err := device.Default(); err == nil {
			versionName, versionCode = d.VendingVersionString, d.VendingVersion
		}
	}
	return fmt.Sprintf("%s/%s (api=%s,versionCode=%d,sdk=%d,device=%s,hardware=%s,product=%s,"+
		"platformVersionRelease=%s,model=%s,buildId=%s,isWideScreen=%s,supportedAbis=%s)",
		consts.FinskyAgent, versionName, consts.FinskyAPI, versionCode, p.Build.SDK,
		p.Build.Device, p.Build.Hardware, p.Build.Product, p.Build.Release, p.Build.Model,
		p.Build.ID, consts.FinskyIsWideScreen, strings.Join(p.Platforms, ";"))
}
