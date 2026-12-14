// Package gplay downloads free Android apps from Google Play by speaking the
// same API the Play Store app uses.
//
// This package is the public facade. It composes the internal modules and is
// the only way programs (cmd/gplay, tools/*) reach them:
//
//	login.go     Login, ExchangeOAuthToken   (auth, checkin, session, device)
//	client.go    Client: Details, Resolve... (api, play)
//	download.go  Download                    (download, bundle)
//
// The allowed imports between modules are listed and enforced in
// architecture_test.go.
package gplay

// Version is the library version, set at release time.
const Version = "0.0.0-dev"

// UserAgent returns the identifier this library sends to its own callers'
// logs and tools. It is not the user agent sent to Google; that comes from
// the device profile.
func UserAgent() string {
	return "gplay-go/" + Version
}
