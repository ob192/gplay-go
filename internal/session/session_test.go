package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ob192/gplay-go/internal/auth"
	"github.com/ob192/gplay-go/internal/device"
)

func sample(t *testing.T) *Session {
	t.Helper()
	p, err := device.Default()
	if err != nil {
		t.Fatal(err)
	}
	return &Session{
		Email: "secret.person@example.com", Profile: p, Locale: "en_US", TZ: "UTC",
		AuthToken: auth.NewSecret("ya29.SECRET-A"), AuthExpiry: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		GSFID:                   -0x1234567890abcdf, // negative: uses the top bit
		CheckinConsistencyToken: auth.NewSecret("SECRET-B"),
		DeviceConfigToken:       auth.NewSecret("SECRET-C"),
		DFECookie:               auth.NewSecret("SECRET-D"),
		CreatedAt:               time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
	}
}

func TestFileStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	in := sample(t)
	st := FileStore{Path: filepath.Join(t.TempDir(), "session.json")}
	if err := st.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	set, _ := device.Embedded()
	out, err := st.Load(ctx, set)
	if err != nil {
		t.Fatal(err)
	}
	if out.Email != in.Email || out.Profile.Name != in.Profile.Name || out.Locale != in.Locale || out.TZ != in.TZ ||
		out.GSFID != in.GSFID || out.AuthToken.Reveal() != in.AuthToken.Reveal() || !out.AuthExpiry.Equal(in.AuthExpiry) ||
		out.CheckinConsistencyToken.Reveal() != "SECRET-B" || out.DeviceConfigToken.Reveal() != "SECRET-C" ||
		out.DFECookie.Reveal() != "SECRET-D" || !out.CreatedAt.Equal(in.CreatedAt) {
		t.Fatalf("round trip mismatch:\n%#v", out)
	}

	if err := st.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(ctx, set); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after Clear: %v", err)
	}
	if err := st.Clear(ctx); err != nil {
		t.Fatalf("Clear on missing file: %v", err)
	}
}

func TestLoadWithUnknownProfile(t *testing.T) {
	ctx := context.Background()
	st := FileStore{Path: filepath.Join(t.TempDir(), "session.json")}
	if err := st.Save(ctx, sample(t)); err != nil {
		t.Fatal(err)
	}
	other, err := device.Parse(strings.NewReader("[only]\n" + strings.Join([]string{
		"Build.FINGERPRINT=a", "Build.ID=a", "Build.BRAND=a", "Build.MANUFACTURER=a", "Build.MODEL=a",
		"Build.DEVICE=a", "Build.PRODUCT=a", "Build.HARDWARE=a", "Build.VERSION.RELEASE=1",
		"Build.VERSION.SDK_INT=30", "Client=a", "GSF.version=1", "Screen.Density=1", "Screen.Width=1",
		"Screen.Height=1", "GL.Version=1", "GL.Extensions=a", "SharedLibraries=a", "Features=a",
		"Locales=a", "Platforms=a",
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(ctx, other); !errors.Is(err, ErrNoSession) {
		t.Fatalf("unknown profile: err = %v, want ErrNoSession", err)
	}
}

func TestSaveRefusesIncomplete(t *testing.T) {
	st := FileStore{Path: filepath.Join(t.TempDir(), "s.json")}
	s := sample(t)
	s.GSFID = 0
	if err := st.Save(context.Background(), s); err == nil {
		t.Fatal("saving without a device ID should fail")
	}
}

func TestSessionNeverPrintsSecrets(t *testing.T) {
	s := sample(t)
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "s", s)
	outputs := []string{buf.String()}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
		outputs = append(outputs, fmt.Sprintf(verb, s))
	}
	for _, out := range outputs {
		for _, bad := range []string{"SECRET", "secret.person", "1234567890abcdf", "fedcba"} {
			if strings.Contains(out, bad) {
				t.Errorf("output leaks %q: %s", bad, out)
			}
		}
		if !strings.Contains(out, "px_9a") {
			t.Errorf("output should still name the profile: %s", out)
		}
	}
}

func TestMatchesAndAuthValid(t *testing.T) {
	s := sample(t)
	if !s.Matches(s.Email, "px_9a", "en_US", "UTC") {
		t.Error("should match itself")
	}
	for _, args := range [][4]string{
		{"other@example.com", "px_9a", "en_US", "UTC"},
		{s.Email, "sm_s25u", "en_US", "UTC"},
		{s.Email, "px_9a", "de_DE", "UTC"},
		{s.Email, "px_9a", "en_US", "Europe/Kyiv"},
	} {
		if s.Matches(args[0], args[1], args[2], args[3]) {
			t.Errorf("should not match %v", args)
		}
	}
	now := s.AuthExpiry.Add(-time.Hour)
	if !s.AuthValid(now, time.Minute) || s.AuthValid(s.AuthExpiry.Add(-30*time.Second), time.Minute) {
		t.Error("AuthValid margin logic")
	}
	var nilSession *Session
	if nilSession.AuthValid(now, 0) || nilSession.Matches("", "", "", "") {
		t.Error("nil session must be invalid")
	}
}
