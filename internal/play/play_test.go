package play

import (
	"context"
	"crypto/sha1" //nolint:gosec // test vector for Play's SHA-1 field
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/api"
	"github.com/ob192/gplay-go/internal/auth"
	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/pb"
	"github.com/ob192/gplay-go/internal/session"
)

const pkg = "org.example.notes"

// fixtures: hand-built replies shaped like Play's (no real responses yet).

func detailsFixture(micros int64) *pb.ResponseWrapper {
	return &pb.ResponseWrapper{Payload: &pb.Payload{DetailsResponse: &pb.DetailsResponse{Item: itemFixture(pkg, micros)}}}
}

func itemFixture(p string, micros int64) *pb.Item {
	return &pb.Item{
		Id: proto.String(p), Title: proto.String("Notes"),
		Offer: []*pb.Offer{{Micros: proto.Int64(micros), FormattedAmount: proto.String(map[bool]string{true: "", false: "$1.99"}[micros == 0]), OfferType: proto.Int32(1)}},
		Details: &pb.DocumentDetails{AppDetails: &pb.AppDetails{
			PackageName: proto.String(p), DeveloperName: proto.String("Example"),
			VersionCode: proto.Int64(4200), VersionString: proto.String("4.2.0"),
			InfoDownloadSize: proto.Int64(1234567), SplitId: []string{"config.arm64_v8a"},
		}},
	}
}

var (
	baseBytes  = []byte("base apk bytes")
	sha1Base   = sha1.Sum(baseBytes) //nolint:gosec // test vector
	sha256Base = sha256.Sum256(baseBytes)
)

func deliveryFixture(status int32) *pb.ResponseWrapper {
	return &pb.ResponseWrapper{Payload: &pb.Payload{DeliveryResponse: &pb.DeliveryResponse{
		Status: proto.Int32(status),
		AppDeliveryData: &pb.AndroidAppDeliveryData{
			DownloadUrl:  proto.String("https://dl.example/base?token=SECRET-URL"),
			DownloadSize: proto.Int64(1000),
			// Play mixes encodings; Aurora accepts both. URL-safe unpadded here, standard padded below.
			Sha1:   proto.String(base64.RawURLEncoding.EncodeToString(sha1Base[:])),
			Sha256: proto.String(base64.StdEncoding.EncodeToString(sha256Base[:])),
			SplitDeliveryData: []*pb.SplitDeliveryData{
				{Name: proto.String("config.arm64_v8a"), DownloadUrl: proto.String("https://dl.example/split"), DownloadSize: proto.Int64(200)},
				{Name: proto.String("no-url")},
			},
			AdditionalFile: []*pb.AppFileMetadata{
				{FileType: proto.Int32(0), VersionCode: proto.Int32(4100), DownloadUrl: proto.String("https://dl.example/main"), Size: proto.Int64(300)},
				{FileType: proto.Int32(1), DownloadUrl: proto.String("https://dl.example/patch"), Size: proto.Int64(40)},
			},
			DexMetadata:        &pb.DexMetadata{DownloadUrl: proto.String("https://dl.example/dm"), DownloadSize: proto.Int64(5)},
			DownloadAuthCookie: []*pb.HttpCookie{{Name: proto.String("MarketDA"), Value: proto.String("SECRET-COOKIE")}},
		},
	}}}
}

type call struct {
	method, path string
	query        url.Values
	body         []byte
}

type fake struct {
	mu      sync.Mutex
	calls   []call
	replies map[string]func(w http.ResponseWriter)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	buf, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, call{r.Method, r.URL.Path, r.URL.Query(), buf})
	reply := f.replies[r.URL.Path]
	f.mu.Unlock()
	if reply == nil {
		w.WriteHeader(http.StatusTeapot)
		return
	}
	reply(w)
}

func proto200(m proto.Message) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		b, _ := proto.Marshal(m)
		_, _ = w.Write(b)
	}
}

func status(code int) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { w.WriteHeader(code) }
}

func newClient(t *testing.T, replies map[string]func(http.ResponseWriter)) (*Client, *fake) {
	t.Helper()
	f := &fake{replies: replies}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	p, err := device.Default()
	if err != nil {
		t.Fatal(err)
	}
	s := &session.Session{Email: "x@example.com", Profile: p, Locale: "en_US", TZ: "UTC",
		AuthToken: auth.NewSecret("ya29.SECRET-AUTH"), GSFID: 0x1234}
	return &Client{API: &api.Client{HTTP: srv.Client(), BaseURL: srv.URL}, Session: s}, f
}

func TestDetails(t *testing.T) {
	c, f := newClient(t, map[string]func(http.ResponseWriter){consts.DetailsPath: proto200(detailsFixture(0))})
	app, err := c.Details(context.Background(), pkg)
	if err != nil {
		t.Fatal(err)
	}
	want := App{Package: pkg, Title: "Notes", Developer: "Example", VersionName: "4.2.0", VersionCode: 4200,
		Size: 1234567, Free: true, OfferType: 1, Splits: []string{"config.arm64_v8a"}}
	if app.Package != want.Package || app.Title != want.Title || app.Developer != want.Developer ||
		app.VersionName != want.VersionName || app.VersionCode != want.VersionCode || app.Size != want.Size ||
		app.Free != want.Free || app.OfferType != want.OfferType || len(app.Splits) != 1 {
		t.Fatalf("got %+v\nwant %+v", *app, want)
	}
	if got := f.calls[0]; got.method != http.MethodGet || got.query.Get("doc") != pkg {
		t.Fatalf("request %+v", got)
	}
}

func TestDetailsNotFound(t *testing.T) {
	for name, reply := range map[string]func(http.ResponseWriter){
		"http 404":      status(http.StatusNotFound),
		"empty payload": proto200(&pb.ResponseWrapper{Payload: &pb.Payload{DetailsResponse: &pb.DetailsResponse{}}}),
	} {
		c, _ := newClient(t, map[string]func(http.ResponseWriter){consts.DetailsPath: reply})
		if _, err := c.Details(context.Background(), pkg); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestBulkDetails(t *testing.T) {
	resp := &pb.ResponseWrapper{Payload: &pb.Payload{BulkDetailsResponse: &pb.BulkDetailsResponse{Entry: []*pb.BulkDetailsEntry{
		{Item: itemFixture("a.one", 0)}, {}, {Item: itemFixture("c.three", 990000)},
	}}}}
	c, f := newClient(t, map[string]func(http.ResponseWriter){consts.BulkDetailsPath: proto200(resp)})
	apps, err := c.BulkDetails(context.Background(), []string{"a.one", "b.missing", "c.three"})
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 3 || apps[0].Package != "a.one" || !apps[0].Free || apps[1] != nil || apps[2].Free {
		t.Fatalf("apps = %+v", apps)
	}
	var req pb.BulkDetailsRequest
	if err := proto.Unmarshal(f.calls[0].body, &req); err != nil || len(req.GetDocId()) != 3 || req.GetIncludeChildDocs() {
		t.Fatalf("request %v %v", &req, err)
	}
}

func TestAcquireRefusesPaidWithoutRequest(t *testing.T) {
	c, f := newClient(t, map[string]func(http.ResponseWriter){
		consts.DetailsPath:  proto200(detailsFixture(1990000)),
		consts.PurchasePath: proto200(&pb.ResponseWrapper{}),
	})
	app, err := c.Details(context.Background(), pkg)
	if err != nil {
		t.Fatal(err)
	}
	if app.Free || app.Price != "$1.99" {
		t.Fatalf("paid app read as %+v", app)
	}
	if _, err := c.Acquire(context.Background(), app, 0); !errors.Is(err, ErrNotFree) {
		t.Fatalf("err = %v, want ErrNotFree", err)
	}
	for _, cl := range f.calls {
		if cl.path == consts.PurchasePath {
			t.Fatal("a purchase request was sent for a paid app")
		}
	}
}

func TestAcquireWithoutOfferIsRefused(t *testing.T) {
	c, f := newClient(t, nil)
	if _, err := c.Acquire(context.Background(), &App{Package: pkg, VersionCode: 1}, 0); !errors.Is(err, ErrNotFree) {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatal("no request expected")
	}
}

func TestAcquire(t *testing.T) {
	resp := &pb.ResponseWrapper{Payload: &pb.Payload{BuyResponse: &pb.BuyResponse{EncodedDeliveryToken: proto.String("DTOK")}}}
	c, f := newClient(t, map[string]func(http.ResponseWriter){consts.PurchasePath: proto200(resp)})
	app := &App{Package: pkg, VersionCode: 4200, Free: true}
	tok, err := c.Acquire(context.Background(), app, 0)
	if err != nil || tok != "DTOK" {
		t.Fatalf("tok=%q err=%v", tok, err)
	}
	got := f.calls[0]
	if got.method != http.MethodPost || got.query.Get("ot") != "1" || got.query.Get("doc") != pkg || got.query.Get("vc") != "4200" || len(got.body) != 0 {
		t.Fatalf("purchase request %+v", got)
	}
}

func TestDelivery(t *testing.T) {
	c, f := newClient(t, map[string]func(http.ResponseWriter){consts.DeliveryPath: proto200(deliveryFixture(1))})
	d, err := c.Delivery(context.Background(), &App{Package: pkg, VersionCode: 4200, OfferType: 1}, 0, "DTOK")
	if err != nil {
		t.Fatal(err)
	}
	q := f.calls[0].query
	if q.Get("dtok") != "DTOK" || q.Get("vc") != "4200" || q.Get("doc") != pkg || q.Get("ot") != "1" {
		t.Fatalf("delivery query %v", q)
	}
	want := []struct {
		kind FileKind
		name string
		size int64
	}{
		{KindBase, "base.apk", 1000},
		{KindSplit, "config.arm64_v8a.apk", 200},
		{KindExtra, "main.4100." + pkg + ".obb", 300},
		{KindExtra, "patch.4200." + pkg + ".obb", 40}, // no version code: falls back to the requested one
		{KindDexMetadata, "base.dm", 5},
	}
	if len(d.Files) != len(want) {
		t.Fatalf("files = %+v", d.Files)
	}
	for i, w := range want {
		if f := d.Files[i]; f.Kind != w.kind || f.Name != w.name || f.Size != w.size || f.URL == "" {
			t.Errorf("file %d = %+v, want %+v", i, f, w)
		}
	}
	if d.Files[0].SHA1 != hex.EncodeToString(sha1Base[:]) || d.Files[0].SHA256 != hex.EncodeToString(sha256Base[:]) {
		t.Errorf("hashes = %s / %s", d.Files[0].SHA1, d.Files[0].SHA256)
	}
	if len(d.Cookies) != 1 || d.Cookies[0].Name != "MarketDA" || d.Cookies[0].Value != "SECRET-COOKIE" {
		t.Errorf("cookies = %+v", d.Cookies)
	}
	if d.VersionCode != 4200 || d.Package != pkg {
		t.Errorf("delivery = %s %d", d.Package, d.VersionCode)
	}
}

func TestDeliveryWithoutTokenOmitsDtok(t *testing.T) {
	c, f := newClient(t, map[string]func(http.ResponseWriter){consts.DeliveryPath: proto200(deliveryFixture(1))})
	if _, err := c.Delivery(context.Background(), &App{Package: pkg, VersionCode: 1}, 7, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.calls[0].query["dtok"]; ok || f.calls[0].query.Get("vc") != "7" {
		t.Fatalf("query %v", f.calls[0].query)
	}
}

func TestDeliveryErrors(t *testing.T) {
	empty := &pb.ResponseWrapper{Payload: &pb.Payload{DeliveryResponse: &pb.DeliveryResponse{Status: proto.Int32(1), AppDeliveryData: &pb.AndroidAppDeliveryData{}}}}
	cases := map[string]struct {
		reply func(http.ResponseWriter)
		want  error
	}{
		"status 2 region":       {proto200(deliveryFixture(2)), ErrRegion},
		"status 3 not owned":    {proto200(deliveryFixture(3)), ErrNotOwned},
		"status 7 removed":      {proto200(deliveryFixture(7)), ErrRemoved},
		"status 9 incompatible": {proto200(deliveryFixture(9)), ErrIncompatible},
		"status 42 unknown":     {proto200(deliveryFixture(42)), ErrUnknownStatus},
		"no files":              {proto200(empty), ErrNoFiles},
		"http 403":              {status(http.StatusForbidden), ErrNotOwned},
		"http 401":              {status(http.StatusUnauthorized), api.ErrUnauthorized},
		"http 429":              {status(http.StatusTooManyRequests), api.ErrRateLimited},
	}
	for name, tc := range cases {
		c, _ := newClient(t, map[string]func(http.ResponseWriter){consts.DeliveryPath: tc.reply})
		_, err := c.Delivery(context.Background(), &App{Package: pkg, VersionCode: 1}, 0, "SECRET-DTOK")
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
			continue
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: error leaks a secret: %v", name, err)
		}
	}
	if !strings.Contains(ErrIncompatible.Error(), "profile") {
		t.Error("the incompatible error should point at the device profile")
	}
}

func TestHashHex(t *testing.T) {
	raw := []byte{0xfb, 0xff, 0x00, 0x10}
	for _, enc := range []string{
		base64.StdEncoding.EncodeToString(raw), base64.RawStdEncoding.EncodeToString(raw),
		base64.URLEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw),
	} {
		if got := hashHex(enc); got != "fbff0010" {
			t.Errorf("hashHex(%q) = %q", enc, got)
		}
	}
	if hashHex("") != "" || hashHex("not base64!") != "" {
		t.Error("empty or malformed hash must give empty hex")
	}
}
