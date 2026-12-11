package checkin

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/pb"
)

func TestCheckinRequestFromDefaultProfile(t *testing.T) {
	p, err := device.Default()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	req := CheckinRequest(p, "en_US", "UTC", now)

	// Round-trip through the wire format to test what is actually sent.
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var got pb.AndroidCheckinRequest
	if err := proto.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}

	if got.GetId() != 0 || got.Id == nil || got.GetVersion() != 3 || got.GetFragment() != 0 || got.Fragment == nil {
		t.Errorf("fixed fields: id=%v version=%d fragment=%v", got.Id, got.GetVersion(), got.Fragment)
	}
	if got.GetLocale() != "en_US" || got.GetTimeZone() != "UTC" {
		t.Errorf("locale/tz = %q/%q", got.GetLocale(), got.GetTimeZone())
	}

	b := got.GetCheckin().GetBuild()
	checks := map[string][2]string{
		"id (fingerprint)":   {b.GetId(), p.Build.Fingerprint},
		"product (hardware)": {b.GetProduct(), "tegu"},
		"buildProduct":       {b.GetBuildProduct(), p.Build.Product},
		"carrier (brand)":    {b.GetCarrier(), "google"},
		"device":             {b.GetDevice(), "tegu"},
		"model":              {b.GetModel(), "Pixel 9a"},
		"manufacturer":       {b.GetManufacturer(), "Google"},
		"client":             {b.GetClient(), "android-google"},
		"bootloader":         {b.GetBootloader(), p.Build.Bootloader},
		"radio":              {b.GetRadio(), p.Build.Radio},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("build %s = %q, want %q", name, c[0], c[1])
		}
	}
	if b.GetSdkVersion() != 35 || b.GetGoogleServices() != int32(p.GSFVersion) || b.GetOtaInstalled() || b.OtaInstalled == nil {
		t.Errorf("build numbers: sdk=%d gsf=%d ota=%v", b.GetSdkVersion(), b.GetGoogleServices(), b.OtaInstalled)
	}
	if b.GetTimestamp() != now.Unix() {
		t.Errorf("timestamp = %d, want %d (seconds)", b.GetTimestamp(), now.Unix())
	}

	ck := got.GetCheckin()
	if ck.GetLastCheckinMsec() != 0 || ck.LastCheckinMsec == nil || ck.GetUserNumber() != 0 || ck.UserNumber == nil {
		t.Error("lastCheckinMsec and userNumber must be sent as 0")
	}
	if ck.GetCellOperator() != "310" || ck.GetSimOperator() != "38" || ck.GetRoaming() != "mobile-notroaming" {
		t.Errorf("operators: %q %q %q", ck.GetCellOperator(), ck.GetSimOperator(), ck.GetRoaming())
	}
}

func TestDeviceConfiguration(t *testing.T) {
	p, err := device.Default()
	if err != nil {
		t.Fatal(err)
	}
	dc := DeviceConfiguration(p)
	if dc.GetScreenDensity() != 420 || dc.GetScreenWidth() != 1080 || dc.GetScreenHeight() != 2424 || dc.GetGlEsVersion() != 196610 {
		t.Errorf("screen/gl: %v", dc)
	}
	if dc.GetTouchScreen() != 3 || dc.GetKeyboard() != 1 || dc.GetNavigation() != 1 || dc.GetScreenLayout() != 2 {
		t.Errorf("input: touch=%d kb=%d nav=%d layout=%d", dc.GetTouchScreen(), dc.GetKeyboard(), dc.GetNavigation(), dc.GetScreenLayout())
	}
	if dc.HasHardKeyboard == nil || dc.GetHasHardKeyboard() || dc.HasFiveWayNavigation == nil {
		t.Error("boolean keys present in the profile must be sent")
	}
	if len(dc.GetSystemAvailableFeature()) != len(p.Features) || len(dc.GetDeviceFeature()) != len(p.Features) {
		t.Fatalf("features: %d system, %d device, want %d", len(dc.GetSystemAvailableFeature()), len(dc.GetDeviceFeature()), len(p.Features))
	}
	for i, f := range dc.GetDeviceFeature() {
		if f.GetName() != p.Features[i] || f.Value == nil || f.GetValue() != 0 {
			t.Fatalf("device feature %d = %v", i, f)
		}
	}
	if strings.Join(dc.GetNativePlatform(), ",") != "arm64-v8a" {
		t.Errorf("platforms = %v", dc.GetNativePlatform())
	}
	if len(dc.GetSystemSupportedLocale()) != len(p.Locales) || len(dc.GetGlExtension()) != len(p.GLExtensions) ||
		len(dc.GetSystemSharedLibrary()) != len(p.SharedLibraries) {
		t.Error("list lengths differ from the profile")
	}
}

// Keys missing from a profile must stay unset, not be sent as 0 or false.
func TestDeviceConfigurationOmitsAbsentKeys(t *testing.T) {
	body := `[bare]
Build.FINGERPRINT=a/b/c:14/X/1:user/release-keys
Build.ID=X
Build.BRAND=a
Build.MANUFACTURER=A
Build.MODEL=M
Build.DEVICE=d
Build.PRODUCT=p
Build.HARDWARE=h
Build.VERSION.RELEASE=14
Build.VERSION.SDK_INT=34
Client=android-google
GSF.version=1
Screen.Density=420
Screen.Width=1080
Screen.Height=2400
GL.Version=196610
GL.Extensions=GL_A
SharedLibraries=lib
Features=feat
Locales=en
Platforms=arm64-v8a
`
	set, err := device.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := set.Get("bare")
	dc := DeviceConfiguration(p)
	if dc.TouchScreen != nil || dc.Keyboard != nil || dc.Navigation != nil || dc.ScreenLayout != nil ||
		dc.HasHardKeyboard != nil || dc.HasFiveWayNavigation != nil {
		t.Errorf("absent keys were sent: %v", dc)
	}
	b := CheckinRequest(p, "en_US", "UTC", time.Unix(0, 0)).GetCheckin()
	if b.GetBuild().Radio != nil || b.GetBuild().Bootloader != nil || b.CellOperator != nil || b.SimOperator != nil {
		t.Error("absent string keys were sent")
	}
}
