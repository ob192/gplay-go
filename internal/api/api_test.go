package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/pb"
	"github.com/ob192/gplay-go/internal/secret"
	"github.com/ob192/gplay-go/internal/session"
	"github.com/ob192/gplay-go/internal/transport"
)

// tocPath is a real /fdfe/ path; api cannot import checkin (it is below it).
const tocPath = FDFEPath + "toc"

const (
	authTok   = "ya29.SECRET-AUTH-abcdef"
	consTok   = "SECRET-CONSISTENCY-123"
	configTok = "SECRET-CONFIG-456"
	cookie    = "SECRET-COOKIE-789"
)

func fullSession(t *testing.T) *session.Session {
	t.Helper()
	p, err := device.Default()
	if err != nil {
		t.Fatal(err)
	}
	return &session.Session{
		Email: "x@example.com", Profile: p, Locale: "en_US", TZ: "UTC",
		AuthToken: secret.New(authTok), GSFID: 0x3a8b1c2d4e5f6071,
		CheckinConsistencyToken: secret.New(consTok),
		DeviceConfigToken:       secret.New(configTok),
		DFECookie:               secret.New(cookie),
	}
}

func TestUserAgentDefaultProfile(t *testing.T) {
	p, _ := device.Default()
	want := "Android-Finsky/45.8.21-31 [0] [PR] 747433787 (api=3,versionCode=84582130,sdk=35,device=tegu," +
		"hardware=tegu,product=tegu,platformVersionRelease=15,model=Pixel 9a,buildId=BD4A.250405.003," +
		"isWideScreen=0,supportedAbis=arm64-v8a)"
	if got := UserAgent(p); got != want {
		t.Fatalf("UserAgent =\n%s\nwant\n%s", got, want)
	}
}

func TestUserAgentFallsBackWithoutVendingVersion(t *testing.T) {
	set, _ := device.Embedded()
	p, err := set.Get("rm_5i")
	if err != nil {
		t.Fatal(err)
	}
	ua := UserAgent(p)
	if !strings.HasPrefix(ua, "Android-Finsky/45.8.21-31 [0] [PR] 747433787 (") || !strings.Contains(ua, "versionCode=84582130,") {
		t.Fatalf("rm_5i should borrow the default Play Store version: %s", ua)
	}
	if !strings.Contains(ua, "model="+p.Build.Model+",") {
		t.Fatalf("rest of the agent must stay rm_5i's own: %s", ua)
	}
}

func TestHeadersFullSession(t *testing.T) {
	s := fullSession(t)
	h := Headers(s)
	want := map[string]string{
		"Authorization":                          "Bearer " + authTok,
		"X-Dfe-Device-Id":                        "3a8b1c2d4e5f6071",
		"Accept-Language":                        "en-US",
		"X-Dfe-Userlanguages":                    "en_US",
		"X-Dfe-Encoded-Targets":                  DFEEncodedTargets,
		"X-Dfe-Phenotype":                        DFEPhenotype,
		"X-Dfe-Client-Id":                        "am-android-google",
		"X-Dfe-Network-Type":                     "4",
		"X-Dfe-Request-Params":                   "timeoutMs=4000",
		"X-Limit-Ad-Tracking-Enabled":            "false",
		"X-Dfe-Device-Checkin-Consistency-Token": consTok,
		"X-Dfe-Device-Config-Token":              configTok,
		"X-Dfe-Cookie":                           cookie,
		"X-Dfe-Mccmcn":                           "38",
		"User-Agent":                             UserAgent(s.Profile),
	}
	for k, v := range want {
		if got := h.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	for _, k := range []string{"X-Dfe-Content-Filters", "X-Ad-Id"} {
		if v, ok := h[k]; !ok || len(v) != 1 || v[0] != "" {
			t.Errorf("%s must be sent empty, got %v", k, v)
		}
	}
}

func TestHeadersBeforeLogin(t *testing.T) {
	s := fullSession(t)
	s.AuthToken, s.GSFID = secret.Secret{}, 0
	s.CheckinConsistencyToken, s.DeviceConfigToken, s.DFECookie = secret.Secret{}, secret.Secret{}, secret.Secret{}
	h := Headers(s)
	for _, k := range []string{"Authorization", "X-Dfe-Device-Id", "X-Dfe-Device-Checkin-Consistency-Token", "X-Dfe-Device-Config-Token", "X-Dfe-Cookie"} {
		if _, ok := h[k]; ok {
			t.Errorf("%s must be absent before the value exists", k)
		}
	}
}

func wrapper(msg string) []byte {
	b, _ := proto.Marshal(&pb.ResponseWrapper{Commands: &pb.ServerCommands{DisplayErrorMessage: proto.String(msg)}})
	return b
}

func TestDoErrors(t *testing.T) {
	cases := []struct {
		status int
		body   []byte
		hdr    string
		want   error
		msg    string
		retry  time.Duration
	}{
		{401, nil, "", ErrUnauthorized, "", 0},
		{429, nil, "7", ErrRateLimited, "", 7 * time.Second},
		{503, nil, "", ErrServer, "", 0},
		{400, wrapper("Item not found."), "", ErrBadResponse, "Item not found.", 0},
		{200, []byte{0xff, 0xff, 0xff}, "", ErrBadResponse, "reply is not a ResponseWrapper", 0},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if tc.hdr != "" {
				w.Header().Set("Retry-After", tc.hdr)
			}
			w.WriteHeader(tc.status)
			_, _ = w.Write(tc.body)
		}))
		c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
		_, err := c.Do(context.Background(), fullSession(t), Request{Method: http.MethodGet, Path: tocPath})
		srv.Close()

		if !errors.Is(err, tc.want) {
			t.Errorf("HTTP %d: err = %v, want %v", tc.status, err, tc.want)
			continue
		}
		var ae *Error
		if !errors.As(err, &ae) || ae.Message != tc.msg || ae.RetryAfter != tc.retry || ae.Path != tocPath {
			t.Errorf("HTTP %d: %+v", tc.status, ae)
		}
		for _, secret := range []string{authTok, consTok, configTok, cookie, "SECRET"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error leaks %q: %v", secret, err)
			}
		}
	}
}

func TestDoSendsHeadersAndDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tocPath || r.Header.Get("Authorization") != "Bearer "+authTok || r.Header.Get("Content-Type") != transport.ContentTypeProtobuf {
			t.Errorf("request: %s auth=%q ct=%q", r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"))
		}
		b, _ := proto.Marshal(&pb.ResponseWrapper{Payload: &pb.Payload{TocResponse: &pb.TocResponse{Cookie: proto.String("c")}}})
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	w, err := c.Do(context.Background(), fullSession(t), Request{Method: http.MethodPost, Path: tocPath, Body: []byte{1}, ContentType: transport.ContentTypeProtobuf})
	if err != nil {
		t.Fatal(err)
	}
	if w.GetPayload().GetTocResponse().GetCookie() != "c" {
		t.Fatalf("decoded %v", w)
	}
}

func TestDoRetries(t *testing.T) {
	cases := []struct {
		name     string
		statuses []int
		hdr      string
		retries  int
		wantErr  error
		wantHits int
		waits    []time.Duration
	}{
		{"5xx then ok", []int{503, 200}, "", 3, nil, 2, []time.Duration{RetryBase}},
		{"429 honours Retry-After", []int{429, 429, 200}, "5", 3, nil, 3, []time.Duration{5 * time.Second, 5 * time.Second}},
		{"Retry-After capped", []int{429, 200}, "3600", 3, nil, 2, []time.Duration{RetryMaxWait}},
		{"gives up after cap", []int{500, 500, 500, 500, 500}, "", 3, ErrServer, 4, []time.Duration{RetryBase, 2 * RetryBase, 4 * RetryBase}},
		{"no retry on 400", []int{400, 200}, "", 3, ErrBadResponse, 1, nil},
		{"no retry on 401", []int{401, 200}, "", 3, ErrUnauthorized, 1, nil},
		{"retries off", []int{503, 200}, "", 0, ErrServer, 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				st := tc.statuses[min(hits, len(tc.statuses)-1)]
				hits++
				if tc.hdr != "" {
					w.Header().Set("Retry-After", tc.hdr)
				}
				w.WriteHeader(st)
				if st == 200 {
					b, _ := proto.Marshal(&pb.ResponseWrapper{})
					_, _ = w.Write(b)
				}
			}))
			defer srv.Close()
			var waits []time.Duration
			c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Retries: tc.retries,
				Sleep: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}
			_, err := c.Do(context.Background(), fullSession(t), Request{Method: http.MethodGet, Path: tocPath})
			if tc.wantErr == nil && err != nil || tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if hits != tc.wantHits || !slices.Equal(waits, tc.waits) {
				t.Fatalf("hits=%d waits=%v, want %d %v", hits, waits, tc.wantHits, tc.waits)
			}
		})
	}
}

func TestDoRetryStopsOnCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Retries: 3}
	if _, err := c.Do(ctx, fullSession(t), Request{Method: http.MethodGet, Path: tocPath}); err == nil {
		t.Fatal("expected an error")
	}
}
