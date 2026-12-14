// Package transport holds what every Google call shares: the host, the
// content types, the identity headers of Google Play services, and an HTTP
// client shaped like the Play Store's.
//
// Module: leaf. Depends on nothing else in this repository.
// API: NewHTTPClient, BaseURL, ContentType*, GMSPackage, AuthUserAgent.
//
// Source: EFForg/rs-google-play gpapi/src/consts.rs and lib.rs, commit
// eb423a3edfc653a1d533d4b7f6c9148d5bc144a8. Values are copied, not invented.
package transport

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// BaseURL is the Play API and auth host.
const BaseURL = "https://android.clients.google.com"

// Content types.
const (
	ContentTypeForm     = "application/x-www-form-urlencoded"
	ContentTypeProtobuf = "application/x-protobuf"
)

// GMSPackage is Google Play services; sent as the "App" header on auth and
// check-in calls.
const GMSPackage = "com.google.android.gms"

// authUserAgentFormat takes Build.DEVICE and Build.ID.
const authUserAgentFormat = "GoogleAuth/1.4 (%s %s)"

// AuthUserAgent is the user agent of auth and check-in calls.
func AuthUserAgent(buildDevice, buildID string) string {
	return fmt.Sprintf(authUserAgentFormat, buildDevice, buildID)
}

// URL joins base (empty means BaseURL) and an absolute path.
func URL(base, path string) string {
	if base == "" {
		base = BaseURL
	}
	return strings.TrimSuffix(base, "/") + path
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
