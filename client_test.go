package gplay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/pb"
)

func appServer(t *testing.T, micros int64) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		mu.Unlock()
		var m proto.Message
		switch r.URL.Path {
		case consts.DetailsPath:
			m = &pb.ResponseWrapper{Payload: &pb.Payload{DetailsResponse: &pb.DetailsResponse{Item: &pb.Item{
				Offer: []*pb.Offer{{Micros: proto.Int64(micros), OfferType: proto.Int32(1)}},
				Details: &pb.DocumentDetails{AppDetails: &pb.AppDetails{
					PackageName: proto.String("org.example.app"), VersionCode: proto.Int64(12),
				}},
			}}}}
		case consts.PurchasePath:
			m = &pb.ResponseWrapper{Payload: &pb.Payload{BuyResponse: &pb.BuyResponse{EncodedDeliveryToken: proto.String("T")}}}
		case consts.DeliveryPath:
			if r.URL.Query().Get("dtok") != "T" {
				t.Errorf("delivery without the purchase token")
			}
			m = &pb.ResponseWrapper{Payload: &pb.Payload{DeliveryResponse: &pb.DeliveryResponse{
				Status:          proto.Int32(1),
				AppDeliveryData: &pb.AndroidAppDeliveryData{DownloadUrl: proto.String("https://dl.example/base")},
			}}}
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		b, _ := proto.Marshal(m)
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func testSession(t *testing.T) *Session {
	t.Helper()
	p, err := DeviceProfile("")
	if err != nil {
		t.Fatal(err)
	}
	return &Session{Email: "x@example.com", Profile: p, Locale: "en_US", TZ: "UTC", AuthToken: NewSecret("ya29.x"), GSFID: 1}
}

func TestResolveFreeApp(t *testing.T) {
	srv, calls := appServer(t, 0)
	c, err := NewClient(testSession(t), ClientOptions{HTTPClient: srv.Client(), BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	app, d, err := c.Resolve(context.Background(), "org.example.app", 0)
	if err != nil {
		t.Fatal(err)
	}
	if app.VersionCode != 12 || len(d.Files) != 1 || d.Files[0].Kind != KindBase {
		t.Fatalf("app=%+v delivery=%+v", app, d)
	}
	if want := []string{consts.DetailsPath, consts.PurchasePath, consts.DeliveryPath}; !slices.Equal(*calls, want) {
		t.Fatalf("calls = %v, want %v", *calls, want)
	}
}

func TestResolvePaidAppSendsNoPurchase(t *testing.T) {
	srv, calls := appServer(t, 2990000)
	c, _ := NewClient(testSession(t), ClientOptions{HTTPClient: srv.Client(), BaseURL: srv.URL})
	if _, _, err := c.Resolve(context.Background(), "org.example.app", 0); !errors.Is(err, ErrNotFree) {
		t.Fatalf("err = %v, want ErrNotFree", err)
	}
	if !slices.Equal(*calls, []string{consts.DetailsPath}) {
		t.Fatalf("calls = %v: nothing after details for a paid app", *calls)
	}
}

func TestNewClientNeedsSession(t *testing.T) {
	if _, err := NewClient(nil, ClientOptions{}); err == nil {
		t.Error("nil session accepted")
	}
	s := testSession(t)
	s.GSFID = 0
	if _, err := NewClient(s, ClientOptions{}); err == nil {
		t.Error("session without device ID accepted")
	}
}
