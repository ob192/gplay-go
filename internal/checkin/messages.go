package checkin

import (
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/pb"
)

// DeviceConfiguration builds the device configuration from a profile, as
// upstream DeviceProperties::parse does. Optional numeric keys absent from
// the profile stay unset rather than being sent as 0.
func DeviceConfiguration(p *device.Profile) *pb.DeviceConfigurationProto {
	features := make([]*pb.DeviceFeature, 0, len(p.Features))
	for _, f := range p.Features {
		features = append(features, &pb.DeviceFeature{Name: proto.String(f), Value: proto.Int32(0)})
	}
	return &pb.DeviceConfigurationProto{
		TouchScreen:            optInt(p, "TouchScreen", p.Screen.TouchScreen),
		Keyboard:               optInt(p, "Keyboard", p.Screen.Keyboard),
		Navigation:             optInt(p, "Navigation", p.Screen.Navigation),
		ScreenLayout:           optInt(p, "ScreenLayout", p.Screen.Layout),
		HasHardKeyboard:        optBool(p, "HasHardKeyboard", p.Screen.HasHardKeyboard),
		HasFiveWayNavigation:   optBool(p, "HasFiveWayNavigation", p.Screen.HasFiveWayNavigation),
		ScreenDensity:          proto.Int32(int32(p.Screen.Density)), //nolint:gosec // dpi fits
		GlEsVersion:            proto.Int32(int32(p.GLVersion)),      //nolint:gosec // encoded version fits
		SystemSharedLibrary:    p.SharedLibraries,
		SystemAvailableFeature: p.Features,
		NativePlatform:         p.Platforms,
		ScreenWidth:            proto.Int32(int32(p.Screen.Width)),  //nolint:gosec // pixels fit
		ScreenHeight:           proto.Int32(int32(p.Screen.Height)), //nolint:gosec // pixels fit
		SystemSupportedLocale:  p.Locales,
		GlExtension:            p.GLExtensions,
		DeviceFeature:          features,
	}
}

// CheckinRequest builds the check-in request (upstream checkin(), Aurora
// CheckinRequestBuilder). now is the build timestamp, sent in seconds as
// Aurora does; upstream's seconds/1000 looks like a bug.
func CheckinRequest(p *device.Profile, locale, tz string, now time.Time) *pb.AndroidCheckinRequest {
	b := p.Build
	build := &pb.AndroidBuildProto{
		Id:             optStr(b.Fingerprint), // upstream maps Build.FINGERPRINT to "id"
		Product:        optStr(b.Hardware),    // and Build.HARDWARE to "product"
		Carrier:        optStr(b.Brand),
		Radio:          optStr(b.Radio),
		Bootloader:     optStr(b.Bootloader),
		Client:         optStr(p.Client),
		Timestamp:      proto.Int64(now.Unix()),
		GoogleServices: proto.Int32(int32(p.GSFVersion)), //nolint:gosec // version fits
		Device:         optStr(b.Device),
		SdkVersion:     proto.Int32(int32(b.SDK)), //nolint:gosec // SDK level fits
		Model:          optStr(b.Model),
		Manufacturer:   optStr(b.Manufacturer),
		BuildProduct:   optStr(b.Product),
		OtaInstalled:   proto.Bool(false),
	}
	return &pb.AndroidCheckinRequest{
		Id: proto.Int64(0),
		Checkin: &pb.AndroidCheckinProto{
			Build:           build,
			LastCheckinMsec: proto.Int64(0),
			CellOperator:    optStr(p.CellOperator),
			SimOperator:     optStr(p.SimOperator),
			Roaming:         optStr(p.Roaming),
			UserNumber:      proto.Int32(0),
		},
		Locale:              proto.String(locale),
		TimeZone:            proto.String(tz),
		Version:             proto.Int32(consts.CheckinVersion),
		DeviceConfiguration: DeviceConfiguration(p),
		Fragment:            proto.Int32(0),
	}
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return proto.String(s)
}

func optInt(p *device.Profile, key string, v int) *int32 {
	if _, ok := p.Raw[key]; !ok {
		return nil
	}
	return proto.Int32(int32(v)) //nolint:gosec // small enum values
}

func optBool(p *device.Profile, key string, v bool) *bool {
	if raw, ok := p.Raw[key]; !ok || raw == "" {
		return nil
	} else if _, err := strconv.ParseBool(raw); err != nil {
		return nil
	}
	return proto.Bool(v)
}
