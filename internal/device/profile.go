// Package device loads the device profiles a client claims to be.
//
// Google Play picks which build of an app to serve (CPU architecture, screen
// density, SDK level) from the claimed device. Profiles are data, kept in a
// properties file: one [section] per device. A default set is embedded
// (data/device.properties, from EFForg/rs-google-play); callers may load their
// own file, for example one exported from a real device with Aurora Store.
//
// Locale and timezone are not part of the choice of profile; the session
// options set them. A profile's TimeZone is only a fallback.
//
// Module: leaf. Depends on nothing else in this repository.
// API: Profile, Set (Embedded, LoadFile, Parse), Default, IDHex.
package device

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Build describes the Android build the device reports (android.os.Build).
type Build struct {
	Fingerprint  string // Build.FINGERPRINT
	ID           string // Build.ID
	Brand        string // Build.BRAND
	Manufacturer string // Build.MANUFACTURER
	Model        string // Build.MODEL
	Device       string // Build.DEVICE
	Product      string // Build.PRODUCT
	Hardware     string // Build.HARDWARE
	Radio        string // Build.RADIO
	Bootloader   string // Build.BOOTLOADER
	Release      string // Build.VERSION.RELEASE, e.g. "14"
	SDK          int    // Build.VERSION.SDK_INT, e.g. 34
}

// Screen describes the display and input configuration.
type Screen struct {
	Density              int  // Screen.Density (dpi)
	Width                int  // Screen.Width (px)
	Height               int  // Screen.Height (px)
	Layout               int  // ScreenLayout
	TouchScreen          int  // TouchScreen
	Keyboard             int  // Keyboard
	Navigation           int  // Navigation
	HasHardKeyboard      bool // HasHardKeyboard
	HasFiveWayNavigation bool // HasFiveWayNavigation
}

// Profile is one device a client can claim to be.
type Profile struct {
	Name             string // section name, e.g. "px_9a"
	UserReadableName string // UserReadableName, e.g. "Google Pixel 9a"

	Build  Build
	Screen Screen

	Client               string // Client, e.g. "android-google"
	GSFVersion           int    // GSF.version (Google Services Framework)
	VendingVersion       int    // Vending.version (Play Store version code); 0 if unset
	VendingVersionString string // Vending.versionString (Play Store version name); may be empty

	CellOperator string // CellOperator (MCC+MNC)
	SimOperator  string // SimOperator
	Roaming      string // Roaming
	TimeZone     string // TimeZone; fallback only, see package doc

	GLVersion       int      // GL.Version (OpenGL ES, encoded)
	GLExtensions    []string // GL.Extensions
	SharedLibraries []string // SharedLibraries
	Features        []string // Features
	Locales         []string // Locales
	Platforms       []string // Platforms (ABIs), most preferred first

	// Raw holds every key of the section exactly as read, including keys with
	// no typed field (for example TotalMemoryBytes).
	Raw map[string]string
}

// RequiredKeys must be present and non-empty in every profile. They are
// upstream's mandatory keys plus those later phases need to identify the
// device, build the check-in and pick an APK variant.
//
// Vending.version and Vending.versionString are optional: upstream ships a
// profile (rm_5i) with them empty and falls back to defaults.
var RequiredKeys = []string{
	"Build.FINGERPRINT", "Build.ID", "Build.BRAND", "Build.MANUFACTURER",
	"Build.MODEL", "Build.DEVICE", "Build.PRODUCT", "Build.HARDWARE",
	"Build.VERSION.RELEASE", "Build.VERSION.SDK_INT",
	"Client", "GSF.version",
	"Screen.Density", "Screen.Width", "Screen.Height",
	"GL.Version", "GL.Extensions", "SharedLibraries", "Features", "Locales", "Platforms",
}

// MissingKeyError reports a required key absent from a profile.
type MissingKeyError struct {
	Profile string
	Key     string
}

func (e *MissingKeyError) Error() string {
	return fmt.Sprintf("device profile %q: missing required key %q", e.Profile, e.Key)
}

// InvalidValueError reports a key whose value has the wrong type.
type InvalidValueError struct {
	Profile string
	Key     string
	Value   string
	Want    string
}

func (e *InvalidValueError) Error() string {
	return fmt.Sprintf("device profile %q: key %q: %q is not a valid %s", e.Profile, e.Key, e.Value, e.Want)
}

// ErrUnknownProfile is returned (wrapped) when a profile name is not in a set.
var ErrUnknownProfile = errors.New("unknown device profile")

// fromSection validates a section and converts it to a typed Profile.
func fromSection(s *section) (*Profile, error) {
	for _, k := range RequiredKeys {
		if strings.TrimSpace(s.kv[k]) == "" {
			return nil, &MissingKeyError{Profile: s.name, Key: k}
		}
	}

	r := reader{s: s}
	p := &Profile{
		Name:             s.name,
		UserReadableName: r.str("UserReadableName"),
		Build: Build{
			Fingerprint:  r.str("Build.FINGERPRINT"),
			ID:           r.str("Build.ID"),
			Brand:        r.str("Build.BRAND"),
			Manufacturer: r.str("Build.MANUFACTURER"),
			Model:        r.str("Build.MODEL"),
			Device:       r.str("Build.DEVICE"),
			Product:      r.str("Build.PRODUCT"),
			Hardware:     r.str("Build.HARDWARE"),
			Radio:        r.str("Build.RADIO"),
			Bootloader:   r.str("Build.BOOTLOADER"),
			Release:      r.str("Build.VERSION.RELEASE"),
			SDK:          r.int("Build.VERSION.SDK_INT"),
		},
		Screen: Screen{
			Density:              r.int("Screen.Density"),
			Width:                r.int("Screen.Width"),
			Height:               r.int("Screen.Height"),
			Layout:               r.int("ScreenLayout"),
			TouchScreen:          r.int("TouchScreen"),
			Keyboard:             r.int("Keyboard"),
			Navigation:           r.int("Navigation"),
			HasHardKeyboard:      r.bool("HasHardKeyboard"),
			HasFiveWayNavigation: r.bool("HasFiveWayNavigation"),
		},
		Client:               r.str("Client"),
		GSFVersion:           r.int("GSF.version"),
		VendingVersion:       r.int("Vending.version"),
		VendingVersionString: r.str("Vending.versionString"),
		CellOperator:         r.str("CellOperator"),
		SimOperator:          r.str("SimOperator"),
		Roaming:              r.str("Roaming"),
		TimeZone:             r.str("TimeZone"),
		GLVersion:            r.int("GL.Version"),
		GLExtensions:         r.list("GL.Extensions"),
		SharedLibraries:      r.list("SharedLibraries"),
		Features:             r.list("Features"),
		Locales:              r.list("Locales"),
		Platforms:            r.list("Platforms"),
		Raw:                  make(map[string]string, len(s.kv)),
	}
	if r.err != nil {
		return nil, r.err
	}
	if p.Build.SDK <= 0 {
		return nil, &InvalidValueError{s.name, "Build.VERSION.SDK_INT", s.kv["Build.VERSION.SDK_INT"], "positive SDK level"}
	}
	if len(p.Platforms) == 0 {
		return nil, &MissingKeyError{Profile: s.name, Key: "Platforms"}
	}
	for k, v := range s.kv {
		p.Raw[k] = v
	}
	return p, nil
}

// reader converts section values, keeping the first error.
type reader struct {
	s   *section
	err error
}

func (r *reader) str(key string) string { return strings.TrimSpace(r.s.kv[key]) }

// int reads an optional integer; absent means 0.
func (r *reader) int(key string) int {
	v := r.str(key)
	if v == "" || r.err != nil {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.err = &InvalidValueError{r.s.name, key, v, "integer"}
	}
	return n
}

// bool reads an optional boolean; absent means false.
func (r *reader) bool(key string) bool {
	v := r.str(key)
	if v == "" || r.err != nil {
		return false
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.err = &InvalidValueError{r.s.name, key, v, "boolean"}
	}
	return b
}

// list reads a comma-separated value, dropping empty items.
func (r *reader) list(key string) []string {
	v := r.str(key)
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Clone returns a deep copy, so callers can change a profile freely.
func (p *Profile) Clone() *Profile {
	c := *p
	c.GLExtensions = cloneStrings(p.GLExtensions)
	c.SharedLibraries = cloneStrings(p.SharedLibraries)
	c.Features = cloneStrings(p.Features)
	c.Locales = cloneStrings(p.Locales)
	c.Platforms = cloneStrings(p.Platforms)
	c.Raw = make(map[string]string, len(p.Raw))
	for k, v := range p.Raw {
		c.Raw[k] = v
	}
	return &c
}

func cloneStrings(s []string) []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s...)
}
