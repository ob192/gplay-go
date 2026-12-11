package pb

import (
	"bytes"
	"testing"

	"google.golang.org/protobuf/proto"
)

func TestCheckinRequestRoundTrip(t *testing.T) {
	want := &AndroidCheckinRequest{
		Locale:   proto.String("en_US"),
		TimeZone: proto.String("UTC"),
		Version:  proto.Int32(3),
		Fragment: proto.Int32(0),
		OtaCert:  []string{"--no-output--"},
		DeviceConfiguration: &DeviceConfigurationProto{
			TouchScreen:    proto.Int32(3),
			ScreenDensity:  proto.Int32(420),
			GlEsVersion:    proto.Int32(196610),
			NativePlatform: []string{"arm64-v8a", "armeabi-v7a"},
		},
	}

	raw, err := proto.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	got := &AndroidCheckinRequest{}
	if err := proto.Unmarshal(raw, got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if !proto.Equal(want, got) {
		t.Fatalf("round trip mismatch:\nwant %v\ngot  %v", want, got)
	}
	if got.GetDeviceConfiguration().GetScreenDensity() != 420 {
		t.Fatalf("nested field lost: %v", got.GetDeviceConfiguration())
	}
	if got.GetId() != 0 || got.Id != nil {
		t.Fatalf("unset proto2 field should read as default and stay nil, got %v", got.Id)
	}
}

// Pins field numbers and wire types against hand-encoded bytes, so a schema
// change that renumbers these fields fails here rather than at Google.
func TestCheckinRequestWireFormat(t *testing.T) {
	msg := &AndroidCheckinRequest{
		Locale:  proto.String("en_US"), // field 6, length-delimited
		Version: proto.Int32(3),        // field 14, varint
	}
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := []byte{0x32, 0x05, 'e', 'n', '_', 'U', 'S', 0x70, 0x03}
	if !bytes.Equal(raw, want) {
		t.Fatalf("wire bytes = % x, want % x", raw, want)
	}
}
