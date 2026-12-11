// Package gplay downloads free Android apps from Google Play by speaking the
// same API the Play Store app uses.
//
// The package is under construction; see docs/adr for the build plan.
package gplay

// Version is the library version, set at release time.
const Version = "0.0.0-dev"

// UserAgent returns the identifier this library sends to its own callers'
// logs and tools. It is not the user agent sent to Google; that comes from
// the device profile.
func UserAgent() string {
	return "gplay-go/" + Version
}
