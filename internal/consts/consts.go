// Package consts holds every protocol fact: URLs, paths, header values and
// fixed parameters. When Google changes the protocol, the fix should land
// here first (ADR 0000, decision 7).
//
// Source: EFForg/rs-google-play, gpapi/src/consts.rs and gpapi/src/lib.rs,
// commit eb423a3edfc653a1d533d4b7f6c9148d5bc144a8. Values are copied, not
// invented; keep the source comment current when you change one.
package consts

// Endpoints.
const (
	// BaseURL is the Play API host.
	BaseURL = "https://android.clients.google.com"
	// AuthPath exchanges OAuth and AAS tokens (form replies, not protobuf).
	AuthPath = "/auth"
	// FDFEPath prefixes the protobuf API calls (phases 5 and 6).
	FDFEPath = "/fdfe/"
)

// Fixed identity of the Google apps the client claims to be.
const (
	// GMSPackage is Google Play services.
	GMSPackage = "com.google.android.gms"
	// VendingPackage is the Play Store app.
	VendingPackage = "com.android.vending"
	// ClientSig and CallerSig are the signing-certificate SHA-1 of those apps.
	ClientSig = "38918a453d07199354f8b19af05ec6562ced5788"
	CallerSig = "38918a453d07199354f8b19af05ec6562ced5788"
)

// Defaults used by the auth exchanges.
const (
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
	// AuthUserAgentFormat takes Build.DEVICE and Build.ID.
	AuthUserAgentFormat = "GoogleAuth/1.4 (%s %s)"
)

// Content types.
const (
	ContentTypeForm     = "application/x-www-form-urlencoded"
	ContentTypeProtobuf = "application/x-protobuf"
)

// Check-in and API paths (no /fdfe/ prefix for check-in).
const (
	CheckinPath            = "/checkin"
	UploadDeviceConfigPath = FDFEPath + "uploadDeviceConfig"
	TOCPath                = FDFEPath + "toc"
	AcceptTOSPath          = FDFEPath + "acceptTos"
)

// Check-in request fixed values (upstream checkin(); Aurora CheckinRequestBuilder).
const (
	CheckinVersion = 3
)

// Play Store ("Finsky") user agent:
// Android-Finsky/<Vending.versionString> (api=3,versionCode=<Vending.version>,sdk=..,
// device=..,hardware=..,product=..,platformVersionRelease=..,model=..,buildId=..,
// isWideScreen=0,supportedAbis=<Platforms joined by ;>)
const (
	FinskyAgent        = "Android-Finsky"
	FinskyAPI          = "3"
	FinskyIsWideScreen = "0"
)

// Fixed X-DFE-* header values sent on every /fdfe/ call (upstream append_default_headers).
const (
	DFEClientID       = "am-android-google"
	DFENetworkType    = "4"
	DFERequestParams  = "timeoutMs=4000"
	DFEEncodedTargets = "CAESN/qigQYC2AMBFfUbyA7SM5Ij/CvfBoIDgxHqGP8R3xzIBvoQtBKFDZ4HAY4FrwSVMasHBO0O2Q8akgYRAQECAQO7AQEpKZ0CnwECAwRrAQYBr9PPAoK7sQMBAQMCBAkIDAgBAwEDBAICBAUZEgMEBAMLAQEBBQEBAcYBARYED+cBfS8CHQEKkAEMMxcBIQoUDwYHIjd3DQ4MFk0JWGYZEREYAQOLAYEBFDMIEYMBAgICAgICOxkCD18LGQKEAcgDBIQBAgGLARkYCy8oBTJlBCUocxQn0QUBDkkGxgNZQq0BZSbeAmIDgAEBOgGtAaMCDAOQAZ4BBIEBKUtQUYYBQscDDxPSARA1oAEHAWmnAsMB2wFyywGLAxol+wImlwOOA80CtwN26A0WjwJVbQEJPAH+BRDeAfkHK/ABASEBCSAaHQemAzkaRiu2Ad8BdXeiAwEBGBUBBN4LEIABK4gB2AFLfwECAdoENq0CkQGMBsIBiQEtiwGgA1zyAUQ4uwS8AwhsvgPyAcEDF27vApsBHaICGhl3GSKxAR8MC6cBAgItmQYG9QIeywLvAeYBDArLAh8HASI4ELICDVmVBgsY/gHWARtcAsMBpALiAdsBA7QBpAJmIArpByn0AyAKBwHTARIHAX8D+AMBcRIBBbEDmwUBMacCHAciNp0BAQF0OgQLJDuSAh54kwFSP0eeAQQ4M5EBQgMEmwFXywFo0gFyWwMcapQBBugBPUW2AVgBKmy3AR6PAbMBGQxrUJECvQR+8gFoWDsYgQNwRSczBRXQAgtRswEW0ALMAREYAUEBIG6yATYCRE8OxgER8gMBvQEDRkwLc8MBTwHZAUOnAXiiBakDIbYBNNcCIUmuArIBSakBrgFHKs0EgwV/G3AD0wE6LgECtQJ4xQFwFbUCjQPkBS6vAQqEAUZF3QIM9wEhCoYCQhXsBCyZArQDugIziALWAdIBlQHwBdUErQE6qQaSA4EEIvYBHir9AQVLmgMCApsCKAwHuwgrENsBAjNYswEVmgIt7QJnN4wDEnta+wGfAcUBxgEtEFXQAQWdAUAeBcwBAQM7rAEJATJ0LENrdh73A6UBhAE+qwEeASxLZUMhDREuH0CGARbd7K0GlQo"
	DFEPhenotype      = "H4sIAAAAAAAAAB3OO3KjMAAA0KRNuWXukBkBQkAJ2MhgAZb5u2GCwQZbCH_EJ77QHmgvtDtbv-Z9_H63zXXU0NVPB1odlyGy7751Q3CitlPDvFd8lxhz3tpNmz7P92CFw73zdHU2Ie0Ad2kmR8lxhiErTFLt3RPGfJQHSDy7Clw10bg8kqf2owLokN4SecJTLoSwBnzQSd652_MOf2d1vKBNVedzg4ciPoLz2mQ8efGAgYeLou-l-PXn_7Sna1MfhHuySxt-4esulEDp8Sbq54CPPKjpANW-lkU2IZ0F92LBI-ukCKSptqeq1eXU96LD9nZfhKHdtjSWwJqUm_2r6pMHOxk01saVanmNopjX3YxQafC4iC6T55aRbC8nTI98AF_kItIQAJb5EQxnKTO7TZDWnr01HVPxelb9A2OWX6poidMWl16K54kcu_jhXw-JSBQkVcD_fPsLSZu6joIBAAA"
)

// App endpoints (EFF gpapi details/bulk_details/get_download_info/delivery;
// Aurora PlayEndpoints).
const (
	DetailsPath     = FDFEPath + "details"
	BulkDetailsPath = FDFEPath + "bulkDetails"
	PurchasePath    = FDFEPath + "purchase"
	DeliveryPath    = FDFEPath + "delivery"
)

// DefaultOfferType is the "ot" sent when an app has no offer type (upstream hard-codes 1).
const DefaultOfferType = 1

// DeliveryResponse.status values (Aurora AuthenticatedDeliveryApi.resolve).
const (
	DeliveryOK            = 1
	DeliveryRegionBlocked = 2 // Aurora: geo-restricted
	DeliveryNotOwned      = 3
	DeliveryRemoved       = 7
	DeliveryIncompatible  = 9 // Aurora: incompatible with this device
)
