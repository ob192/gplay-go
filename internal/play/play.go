package play

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/api"
	"github.com/ob192/gplay-go/internal/pb"
	"github.com/ob192/gplay-go/internal/session"
	"github.com/ob192/gplay-go/internal/transport"
)

// API is what app calls need from the Play API module; *api.Client implements it.
type API interface {
	Do(ctx context.Context, s *session.Session, r api.Request) (*pb.ResponseWrapper, error)
}

// Client makes app calls for one session.
type Client struct {
	API     API
	Session *session.Session
}

// Details fetches an app's metadata (GET /fdfe/details?doc=<pkg>).
func (c *Client) Details(ctx context.Context, pkg string) (*App, error) {
	w, err := c.API.Do(ctx, c.Session, api.Request{
		Method: http.MethodGet, Path: DetailsPath, Query: url.Values{"doc": {pkg}},
	})
	if err != nil {
		return nil, mapAPIError(err, pkg)
	}
	item := w.GetPayload().GetDetailsResponse().GetItem()
	if item.GetDetails().GetAppDetails() == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, pkg)
	}
	return appFromItem(item, pkg), nil
}

// BulkDetails fetches several apps in one call (POST /fdfe/bulkDetails).
// The result has one entry per requested package, in order; nil where
// Play returned nothing for that package.
func (c *Client) BulkDetails(ctx context.Context, pkgs []string) ([]*App, error) {
	body, err := proto.Marshal(&pb.BulkDetailsRequest{DocId: pkgs, IncludeChildDocs: proto.Bool(false)})
	if err != nil {
		return nil, fmt.Errorf("play: encode bulk details: %w", err)
	}
	w, err := c.API.Do(ctx, c.Session, api.Request{
		Method: http.MethodPost, Path: BulkDetailsPath,
		Body: body, ContentType: transport.ContentTypeProtobuf,
	})
	if err != nil {
		return nil, mapAPIError(err, strings.Join(pkgs, ","))
	}
	entries := w.GetPayload().GetBulkDetailsResponse().GetEntry()
	out := make([]*App, len(pkgs))
	for i := range pkgs {
		if i < len(entries) && entries[i].GetItem().GetDetails().GetAppDetails() != nil {
			out[i] = appFromItem(entries[i].GetItem(), pkgs[i])
		}
	}
	return out, nil
}

// Acquire adds a free app to the account and returns the delivery token
// (POST /fdfe/purchase?ot=&doc=&vc=, empty body). It refuses before any
// request if app is not free. versionCode 0 means app.VersionCode.
func (c *Client) Acquire(ctx context.Context, app *App, versionCode int64) (string, error) {
	if app == nil {
		return "", errors.New("play: Acquire needs the app's details")
	}
	if !app.Free {
		return "", fmt.Errorf("%w: %s (%s)", ErrNotFree, app.Package, app.Price)
	}
	w, err := c.API.Do(ctx, c.Session, api.Request{
		Method: http.MethodPost, Path: PurchasePath,
		Query: appQuery(app, versionCode), Body: []byte{},
	})
	if err != nil {
		return "", mapAPIError(err, app.Package)
	}
	return w.GetPayload().GetBuyResponse().GetEncodedDeliveryToken(), nil
}

// Delivery returns the download files for app (GET /fdfe/delivery). token is
// Acquire's result; an empty token is left out of the query, as Aurora does.
func (c *Client) Delivery(ctx context.Context, app *App, versionCode int64, token string) (*Delivery, error) {
	if versionCode == 0 {
		versionCode = app.VersionCode
	}
	q := appQuery(app, versionCode)
	if token != "" {
		q.Set("dtok", token)
	}
	w, err := c.API.Do(ctx, c.Session, api.Request{Method: http.MethodGet, Path: DeliveryPath, Query: q})
	if err != nil {
		return nil, mapAPIError(err, app.Package)
	}
	resp := w.GetPayload().GetDeliveryResponse()
	if resp == nil {
		return nil, &api.Error{Kind: api.ErrBadResponse, Path: DeliveryPath, Status: http.StatusOK, Message: "no delivery response"}
	}
	return deliveryFrom(resp, app.Package, versionCode)
}

func appQuery(app *App, versionCode int64) url.Values {
	if versionCode == 0 {
		versionCode = app.VersionCode
	}
	ot := app.OfferType
	if ot == 0 {
		ot = DefaultOfferType
	}
	return url.Values{
		"ot":  {strconv.Itoa(ot)},
		"doc": {app.Package},
		"vc":  {strconv.FormatInt(versionCode, 10)},
	}
}

func appFromItem(item *pb.Item, pkg string) *App {
	d := item.GetDetails().GetAppDetails()
	a := &App{
		Package:     d.GetPackageName(),
		Title:       item.GetTitle(),
		Developer:   d.GetDeveloperName(),
		VersionName: d.GetVersionString(),
		VersionCode: d.GetVersionCode(),
		Size:        d.GetInfoDownloadSize(),
		Splits:      d.GetSplitId(),
	}
	if a.Package == "" {
		a.Package = pkg
	}
	if a.Title == "" {
		a.Title = d.GetTitle()
	}
	if offers := item.GetOffer(); len(offers) > 0 {
		o := offers[0]
		a.Free = o.GetMicros() == 0
		a.Price = o.GetFormattedAmount()
		a.OfferType = int(o.GetOfferType())
	}
	// No offer at all: treated as not free, so Acquire refuses rather than guesses.
	return a
}

func deliveryFrom(resp *pb.DeliveryResponse, pkg string, versionCode int64) (*Delivery, error) {
	switch st := resp.GetStatus(); st {
	case DeliveryOK:
	case DeliveryRegionBlocked:
		return nil, &StatusError{Kind: ErrRegion, Package: pkg, Status: st}
	case DeliveryNotOwned:
		return nil, &StatusError{Kind: ErrNotOwned, Package: pkg, Status: st}
	case DeliveryRemoved:
		return nil, &StatusError{Kind: ErrRemoved, Package: pkg, Status: st}
	case DeliveryIncompatible:
		return nil, &StatusError{Kind: ErrIncompatible, Package: pkg, Status: st}
	default:
		return nil, &StatusError{Kind: ErrUnknownStatus, Package: pkg, Status: st}
	}

	data := resp.GetAppDeliveryData()
	out := &Delivery{Package: pkg, VersionCode: versionCode}
	if u := data.GetDownloadUrl(); u != "" {
		out.Files = append(out.Files, File{
			Kind: KindBase, Name: "base.apk", URL: u, Size: data.GetDownloadSize(),
			SHA1: hashHex(data.GetSha1()), SHA256: hashHex(data.GetSha256()),
		})
	}
	for _, s := range data.GetSplitDeliveryData() {
		if s.GetDownloadUrl() == "" {
			continue
		}
		out.Files = append(out.Files, File{
			Kind: KindSplit, Name: s.GetName() + ".apk", URL: s.GetDownloadUrl(), Size: s.GetDownloadSize(),
			SHA1: hashHex(s.GetSha1()), SHA256: hashHex(s.GetSha256()),
		})
	}
	for _, f := range data.GetAdditionalFile() {
		if f.GetDownloadUrl() == "" {
			continue
		}
		kind := "patch"
		if f.GetFileType() == 0 {
			kind = "main"
		}
		vc := int64(f.GetVersionCode())
		if vc == 0 {
			vc = versionCode
		}
		out.Files = append(out.Files, File{
			Kind: KindExtra, Name: fmt.Sprintf("%s.%d.%s.obb", kind, vc, pkg),
			URL: f.GetDownloadUrl(), Size: f.GetSize(), SHA1: hashHex(f.GetSha1()),
		})
	}
	if dm := data.GetDexMetadata(); dm.GetDownloadUrl() != "" {
		out.Files = append(out.Files, File{
			Kind: KindDexMetadata, Name: "base.dm", URL: dm.GetDownloadUrl(),
			Size: dm.GetDownloadSize(), SHA256: hashHex(dm.GetSha256()),
		})
	}
	for _, ck := range data.GetDownloadAuthCookie() {
		out.Cookies = append(out.Cookies, Cookie{Name: ck.GetName(), Value: ck.GetValue()})
	}
	if len(out.Files) == 0 {
		return nil, &StatusError{Kind: ErrNoFiles, Package: pkg, Status: resp.GetStatus()}
	}
	return out, nil
}

// hashHex turns Play's base64 hash (standard or URL-safe, padded or not,
// as Aurora's GzipBase64.decode accepts) into lower-case hex. A malformed
// hash yields "" so the download step skips verification instead of failing.
func hashHex(b64 string) string {
	if b64 == "" {
		return ""
	}
	s := strings.NewReplacer("-", "+", "_", "/", "\n", "", "\r", "").Replace(strings.TrimRight(b64, "="))
	raw, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(raw)
}

// mapAPIError turns transport errors into play errors where the meaning is
// clear; everything else (rate limit, server, session) is returned as is.
func mapAPIError(err error, pkg string) error {
	switch {
	case errors.Is(err, api.ErrNotFound):
		return fmt.Errorf("%w: %s: %w", ErrNotFound, pkg, err)
	case errors.Is(err, api.ErrForbidden):
		return fmt.Errorf("%w: %s: %w", ErrNotOwned, pkg, err)
	}
	return err
}
