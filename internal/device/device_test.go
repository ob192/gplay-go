package device

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEmbeddedProfilesAllValid(t *testing.T) {
	set, err := Embedded()
	if err != nil {
		t.Fatalf("embedded set does not parse: %v", err)
	}
	if set.Len() == 0 {
		t.Fatal("embedded set is empty")
	}
	if !slices.Contains(set.Names(), DefaultName) {
		t.Fatalf("default profile %q missing from embedded set %v", DefaultName, set.Names())
	}

	for _, name := range set.Names() {
		t.Run(name, func(t *testing.T) {
			p, err := set.Get(name)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case p.Name != name:
				t.Errorf("Name = %q", p.Name)
			case p.Build.SDK <= 0:
				t.Errorf("SDK = %d", p.Build.SDK)
			case len(p.Platforms) == 0:
				t.Error("no Platforms")
			case len(p.Features) == 0 || len(p.Locales) == 0 || len(p.SharedLibraries) == 0 || len(p.GLExtensions) == 0:
				t.Error("an upstream-required list is empty")
			case strings.Contains(p.Build.Fingerprint, `\`):
				t.Errorf("fingerprint still escaped: %q", p.Build.Fingerprint)
			case p.GSFVersion == 0:
				t.Error("missing GSF version")
			}
		})
	}
}

func TestDefaultProfile(t *testing.T) {
	p, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	want := Build{
		Fingerprint:  "google/tegu/tegu:15/BD4A.250405.003/13238919:user/release-keys",
		ID:           "BD4A.250405.003",
		Brand:        "google",
		Manufacturer: "Google",
		Model:        "Pixel 9a",
		Device:       "tegu",
		Product:      "tegu",
		Hardware:     "tegu",
		Radio:        "g5300t-241101-241226-B-12850354,g5300t-241101-241226-B-12850354",
		Bootloader:   "tegu-16.0-13238451",
		Release:      "15",
		SDK:          35,
	}
	if p.Build != want {
		t.Errorf("Build =\n%+v\nwant\n%+v", p.Build, want)
	}
	if p.Screen.Density != 420 || p.Screen.Width != 1080 || p.Screen.Height != 2424 || p.Screen.TouchScreen != 3 {
		t.Errorf("Screen = %+v", p.Screen)
	}
	if p.VendingVersion != 84582130 || p.VendingVersionString != "45.8.21-31 [0] [PR] 747433787" {
		t.Errorf("Vending = %d %q", p.VendingVersion, p.VendingVersionString)
	}
	if !slices.Equal(p.Platforms, []string{"arm64-v8a"}) {
		t.Errorf("Platforms = %v", p.Platforms)
	}
	if p.UserReadableName != "Google Pixel 9a" || p.Client != "android-google" || p.GLVersion != 196610 {
		t.Errorf("misc fields: %q %q %d", p.UserReadableName, p.Client, p.GLVersion)
	}
}

func TestGetReturnsIndependentCopies(t *testing.T) {
	a, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	a.Build.Model = "changed"
	a.Platforms[0] = "x86"
	a.Raw["Build.MODEL"] = "changed"

	b, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if b.Build.Model != "Pixel 9a" || b.Platforms[0] != "arm64-v8a" || b.Raw["Build.MODEL"] != "Pixel 9a" {
		t.Fatalf("mutating one copy changed the shared set: %+v", b.Build)
	}
}

// Upstream ships rm_5i with Vending.version=0 and an empty versionString.
func TestOptionalVendingVersion(t *testing.T) {
	set, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	p, err := set.Get("rm_5i")
	if err != nil {
		t.Fatal(err)
	}
	if p.VendingVersion != 0 || p.VendingVersionString != "" {
		t.Fatalf("Vending = %d %q, want zero values", p.VendingVersion, p.VendingVersionString)
	}
}

func TestUnknownProfile(t *testing.T) {
	set, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	_, err = set.Get("no_such_phone")
	if !errors.Is(err, ErrUnknownProfile) {
		t.Fatalf("err = %v, want ErrUnknownProfile", err)
	}
	if !strings.Contains(err.Error(), DefaultName) {
		t.Errorf("error should list available names: %v", err)
	}
}

// minimal returns a valid profile body; callers drop or override keys.
func minimal(overrides map[string]string, drop ...string) string {
	kv := map[string]string{
		"Build.FINGERPRINT": `acme/phone/phone\:14/AB1/1\:user/release-keys`,
		"Build.ID":          "AB1", "Build.BRAND": "acme", "Build.MANUFACTURER": "Acme",
		"Build.MODEL": "Phone", "Build.DEVICE": "phone", "Build.PRODUCT": "phone",
		"Build.HARDWARE": "phone", "Build.VERSION.RELEASE": "14", "Build.VERSION.SDK_INT": "34",
		"Client": "android-google", "GSF.version": "1",
		"Screen.Density": "420", "Screen.Width": "1080",
		"Screen.Height": "2400", "GL.Version": "196610", "GL.Extensions": "GL_EXT_a",
		"SharedLibraries": "android.test.base", "Features": "android.hardware.touchscreen",
		"Locales": "en,en_US", "Platforms": "arm64-v8a",
	}
	for k, v := range overrides {
		kv[k] = v
	}
	for _, k := range drop {
		delete(kv, k)
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + kv[k] + "\n")
	}
	return b.String()
}

func TestLoadCustomFile(t *testing.T) {
	body := "\ufeff# exported from a real device\n[my_phone]\n" +
		minimal(map[string]string{"Build.MODEL": `Phone \u0041`}, "Build.MODEL") +
		"Build.MODEL = Phone \\u0041\n" + // spaces around '=' and a \u escape
		"Platforms=arm64-v8a,\\\n    armeabi-v7a\n" + // continuation line
		"TotalMemoryBytes=8000000000\n"
	path := filepath.Join(t.TempDir(), "device.properties")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	set, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := set.Get("my_phone")
	if err != nil {
		t.Fatal(err)
	}
	if p.Build.Model != "Phone A" {
		t.Errorf("Model = %q", p.Build.Model)
	}
	if p.Build.Fingerprint != "acme/phone/phone:14/AB1/1:user/release-keys" {
		t.Errorf("Fingerprint = %q", p.Build.Fingerprint)
	}
	if !slices.Equal(p.Platforms, []string{"arm64-v8a", "armeabi-v7a"}) {
		t.Errorf("Platforms = %v", p.Platforms)
	}
	if p.Raw["TotalMemoryBytes"] != "8000000000" {
		t.Errorf("untyped key not kept in Raw: %v", p.Raw["TotalMemoryBytes"])
	}
	if p.Screen.HasHardKeyboard || p.Screen.Layout != 0 {
		t.Errorf("absent optional keys should be zero: %+v", p.Screen)
	}
}

func TestLoadFileMissing(t *testing.T) {
	_, err := LoadFile(filepath.Join(t.TempDir(), "nope.properties"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want not-exist", err)
	}
}

func TestValidationErrors(t *testing.T) {
	for _, key := range RequiredKeys {
		t.Run("missing "+key, func(t *testing.T) {
			_, err := Parse(strings.NewReader("[p]\n" + minimal(nil, key)))
			var mk *MissingKeyError
			if !errors.As(err, &mk) || mk.Key != key || mk.Profile != "p" {
				t.Fatalf("err = %v, want MissingKeyError for %q", err, key)
			}
			if !strings.Contains(err.Error(), key) {
				t.Errorf("message does not name the key: %v", err)
			}
		})
	}

	bad := []struct {
		name, key, value string
	}{
		{"non-integer SDK", "Build.VERSION.SDK_INT", "fourteen"},
		{"zero SDK", "Build.VERSION.SDK_INT", "0"},
		{"non-integer density", "Screen.Density", "high"},
		{"non-boolean keyboard", "HasHardKeyboard", "maybe"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader("[p]\n" + minimal(map[string]string{tc.key: tc.value})))
			var iv *InvalidValueError
			if !errors.As(err, &iv) || iv.Key != tc.key {
				t.Fatalf("err = %v, want InvalidValueError for %q", err, tc.key)
			}
		})
	}

	t.Run("platforms only commas", func(t *testing.T) {
		_, err := Parse(strings.NewReader("[p]\n" + minimal(map[string]string{"Platforms": ",,"})))
		var mk *MissingKeyError
		if !errors.As(err, &mk) || mk.Key != "Platforms" {
			t.Fatalf("err = %v, want MissingKeyError for Platforms", err)
		}
	})
}

func TestSyntaxErrors(t *testing.T) {
	cases := map[string]string{
		"key before section":   "Build.ID=x\n[p]\n",
		"duplicate section":    "[p]\n" + minimal(nil) + "[p]\n" + minimal(nil),
		"unterminated header":  "[p\n",
		"empty section name":   "[ ]\n",
		"line without equals":  "[p]\njust words\n",
		"empty key":            "[p]\n=value\n",
		"truncated u escape":   "[p]\nBuild.MODEL=a\\u00\n",
		"invalid u escape":     "[p]\nBuild.MODEL=\\uZZZZ\n",
		"ends in continuation": "[p]\nBuild.MODEL=a\\",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(body))
			var se *SyntaxError
			if !errors.As(err, &se) {
				t.Fatalf("err = %v, want SyntaxError", err)
			}
		})
	}

	t.Run("no sections", func(t *testing.T) {
		if _, err := Parse(strings.NewReader("# only a comment\n")); err == nil {
			t.Fatal("want error for a file with no profiles")
		}
	})
}

func TestUnescape(t *testing.T) {
	cases := map[string]string{
		`plain`:           "plain",
		`a\:b`:            "a:b",
		`a\=b`:            "a=b",
		`back\\slash`:     `back\slash`,
		`tab\there`:       "tab\there",
		`\u0041\u00e9`:    "Aé",
		`trailing\`:       "trailing",
		`\ leading`:       " leading",
		`x\qy`:            "xqy",
		`mixed\:\u0042\\`: `mixed:B\`,
	}
	for in, want := range cases {
		got, err := unescape(in)
		if err != nil || got != want {
			t.Errorf("unescape(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestSplitKeyValue(t *testing.T) {
	cases := []struct{ in, key, value string }{
		{"a=b", "a", "b"},
		{"a = b", "a", "b"},
		{"a:b", "a", "b"},
		{`a\=b=c`, "a=b", "c"},
		{"a=b=c", "a", "b=c"},
		{`fp=x\:y`, "fp", "x:y"},
		{"a=", "a", ""},
	}
	for _, tc := range cases {
		k, v, err := splitKeyValue(tc.in)
		if err != nil || k != tc.key || v != tc.value {
			t.Errorf("splitKeyValue(%q) = %q, %q, %v; want %q, %q", tc.in, k, v, err, tc.key, tc.value)
		}
	}
}
