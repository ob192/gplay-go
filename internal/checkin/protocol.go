package checkin

import "github.com/ob192/gplay-go/internal/api"

// Check-in protocol values (no /fdfe/ prefix for check-in itself).
//
// Source: EFForg/rs-google-play gpapi/src/consts.rs and lib.rs (checkin,
// login), commit eb423a3edfc653a1d533d4b7f6c9148d5bc144a8; Aurora
// CheckinRequestBuilder. Values are copied, not invented.
const (
	CheckinPath            = "/checkin"
	UploadDeviceConfigPath = api.FDFEPath + "uploadDeviceConfig"
	TOCPath                = api.FDFEPath + "toc"
	AcceptTOSPath          = api.FDFEPath + "acceptTos"

	// CheckinVersion is the fixed AndroidCheckinRequest.version.
	CheckinVersion = 3
)
