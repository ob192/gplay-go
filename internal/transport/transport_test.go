package transport

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestURL(t *testing.T) {
	if got := URL("", "/auth"); got != BaseURL+"/auth" {
		t.Errorf("default base: %s", got)
	}
	if got := URL("http://x/", "/auth"); got != "http://x/auth" {
		t.Errorf("custom base: %s", got)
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

func TestAuthUserAgent(t *testing.T) {
	if got := AuthUserAgent("dev", "ID1"); got != "GoogleAuth/1.4 (dev ID1)" {
		t.Error(got)
	}
}
