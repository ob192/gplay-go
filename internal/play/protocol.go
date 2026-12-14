package play

import "github.com/ob192/gplay-go/internal/api"

// App endpoints (EFF gpapi details/bulk_details/get_download_info/delivery;
// Aurora PlayEndpoints).
const (
	DetailsPath     = api.FDFEPath + "details"
	BulkDetailsPath = api.FDFEPath + "bulkDetails"
	PurchasePath    = api.FDFEPath + "purchase"
	DeliveryPath    = api.FDFEPath + "delivery"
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
