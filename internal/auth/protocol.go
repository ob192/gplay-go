package auth

// Protocol values of the token exchanges.
//
// Source: EFForg/rs-google-play gpapi/src/consts.rs, commit
// eb423a3edfc653a1d533d4b7f6c9148d5bc144a8. Values are copied, not invented;
// keep the source comment current when you change one.
const (
	// AuthPath exchanges OAuth and AAS tokens (form replies, not protobuf).
	AuthPath = "/auth"

	// VendingPackage is the Play Store app.
	VendingPackage = "com.android.vending"
	// ClientSig and CallerSig are the signing-certificate SHA-1 of those apps.
	ClientSig = "38918a453d07199354f8b19af05ec6562ced5788"
	CallerSig = "38918a453d07199354f8b19af05ec6562ced5788"

	Language    = "en"
	CountryCode = "us"

	// AASService is the service requested when exchanging an OAuth token.
	AASService = "ac2dm"
	// AASSDKVersion and AASPlayServicesVersion are fixed in the OAuth-to-AAS
	// exchange; the AAS-to-auth exchange uses the device profile instead.
	AASSDKVersion          = "28"
	AASPlayServicesVersion = "19629032"
	// AASUserAgent is sent (empty) on the OAuth-to-AAS exchange.
	AASUserAgent = ""

	// AuthService is the OAuth scope requested for the Play API token.
	AuthService = "oauth2:https://www.googleapis.com/auth/googleplay"
	// AuthTokenRequestOptions is an opaque value the Play Store sends.
	AuthTokenRequestOptions = "CAA4AVAB"
)
