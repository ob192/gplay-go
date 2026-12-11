package gplay

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/pb"
)

// playAndFiles fakes Play plus the download host. The first delivery hands
// out "gen1" URLs that answer 403 when expireFirst is set.
type playAndFiles struct {
	base, split, obb []byte
	expireFirst      bool

	mu         sync.Mutex
	deliveries int
	purchases  int
	paths      []string
}

func (p *playAndFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = append(p.paths, r.URL.Path)
	write := func(m proto.Message) { b, _ := proto.Marshal(m); _, _ = w.Write(b) }
	switch {
	case r.URL.Path == consts.DetailsPath:
		write(&pb.ResponseWrapper{Payload: &pb.Payload{DetailsResponse: &pb.DetailsResponse{Item: &pb.Item{
			Title: proto.String("Demo"),
			Offer: []*pb.Offer{{Micros: proto.Int64(0), OfferType: proto.Int32(1)}},
			Details: &pb.DocumentDetails{AppDetails: &pb.AppDetails{
				PackageName: proto.String("org.example.demo"), VersionCode: proto.Int64(77), VersionString: proto.String("7.7"),
			}},
		}}}})
	case r.URL.Path == consts.PurchasePath:
		p.purchases++
		write(&pb.ResponseWrapper{Payload: &pb.Payload{BuyResponse: &pb.BuyResponse{EncodedDeliveryToken: proto.String("T")}}})
	case r.URL.Path == consts.DeliveryPath:
		p.deliveries++
		gen := "/gen" + string(rune('0'+p.deliveries))
		host := "http://" + r.Host
		sum := sha256.Sum256(p.base)
		write(&pb.ResponseWrapper{Payload: &pb.Payload{DeliveryResponse: &pb.DeliveryResponse{
			Status: proto.Int32(1),
			AppDeliveryData: &pb.AndroidAppDeliveryData{
				DownloadUrl: proto.String(host + gen + "/base"), DownloadSize: proto.Int64(int64(len(p.base))),
				Sha256: proto.String(base64.RawURLEncoding.EncodeToString(sum[:])),
				SplitDeliveryData: []*pb.SplitDeliveryData{{
					Name: proto.String("config.arm64_v8a"), DownloadUrl: proto.String(host + gen + "/split"),
					DownloadSize: proto.Int64(int64(len(p.split))),
				}},
				AdditionalFile: []*pb.AppFileMetadata{{
					FileType: proto.Int32(0), VersionCode: proto.Int32(77),
					DownloadUrl: proto.String(host + gen + "/obb"), Size: proto.Int64(int64(len(p.obb))),
				}},
				DownloadAuthCookie: []*pb.HttpCookie{{Name: proto.String("MarketDA"), Value: proto.String("C")}},
			},
		}}})
	case strings.HasPrefix(r.URL.Path, "/gen"):
		if p.expireFirst && strings.HasPrefix(r.URL.Path, "/gen1/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if c, err := r.Cookie("MarketDA"); err != nil || c.Value != "C" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		body := map[string][]byte{"base": p.base, "split": p.split, "obb": p.obb}[r.URL.Path[6:]]
		_, _ = w.Write(body)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func downloadClient(t *testing.T, fake *playAndFiles) *Client {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	c, err := NewClient(testSession(t), ClientOptions{HTTPClient: srv.Client(), BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func newFakeFiles() *playAndFiles {
	return &playAndFiles{
		base:  bytes.Repeat([]byte("base"), 3000),
		split: bytes.Repeat([]byte("split"), 100),
		obb:   []byte("obb data"),
	}
}

func TestDownloadFilesAndBundle(t *testing.T) {
	fake := newFakeFiles()
	c := downloadClient(t, fake)
	dir := t.TempDir()
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	res, err := c.Download(context.Background(), "org.example.demo", 0, DownloadOptions{
		Dir: dir, Output: OutputBundle, IncludeExtras: true, Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(dir, "org.example.demo-77")
	if res.Dir != wantDir || res.Refetch {
		t.Fatalf("result %+v", res)
	}
	want := map[string][]byte{
		"org.example.demo.apk":                  fake.base,
		"org.example.demo.config.arm64_v8a.apk": fake.split,
		"main.77.org.example.demo.obb":          fake.obb,
	}
	if len(res.Files) != len(want) || filepath.Base(res.Files[0]) != "org.example.demo.apk" {
		t.Fatalf("files = %v", res.Files)
	}
	for name, body := range want {
		got, err := os.ReadFile(filepath.Join(wantDir, name))
		if err != nil || !bytes.Equal(got, body) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if res.Bundle != filepath.Join(dir, "org.example.demo-77.apks") {
		t.Fatalf("bundle path %s", res.Bundle)
	}
	zr, err := zip.OpenReader(res.Bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	inZip := map[string][]byte{}
	for _, f := range zr.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		_ = r.Close()
		inZip[f.Name] = b
	}
	if len(inZip) != 3 || inZip["meta.sai_v2.json"] == nil {
		t.Fatalf("bundle entries: %d", len(inZip))
	}
	if !bytes.Equal(inZip["base.apk"], fake.base) || !bytes.Equal(inZip["split_config.arm64_v8a.apk"], fake.split) {
		t.Fatal("APKs in the bundle are not byte-identical to the downloaded files")
	}
}

func TestDownloadDefaultsSkipExtras(t *testing.T) {
	fake := newFakeFiles()
	c := downloadClient(t, fake)
	res, err := c.Download(context.Background(), "org.example.demo", 0, DownloadOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 2 || res.Bundle != "" {
		t.Fatalf("files=%v bundle=%q: OBB and bundle are opt-in", res.Files, res.Bundle)
	}
}

func TestDownloadRefetchesExpiredURLsOnce(t *testing.T) {
	fake := newFakeFiles()
	fake.expireFirst = true
	c := downloadClient(t, fake)
	res, err := c.Download(context.Background(), "org.example.demo", 0, DownloadOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Refetch || fake.deliveries != 2 || fake.purchases != 2 {
		t.Fatalf("refetch=%v deliveries=%d purchases=%d", res.Refetch, fake.deliveries, fake.purchases)
	}
	got, _ := os.ReadFile(res.Files[0])
	if !bytes.Equal(got, fake.base) {
		t.Fatal("base differs after refetch")
	}
}

func TestDownloadGivesUpAfterSecondExpiry(t *testing.T) {
	fake := newFakeFiles()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/gen") {
			w.WriteHeader(http.StatusGone)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	defer srv.Close()
	c, _ := NewClient(testSession(t), ClientOptions{HTTPClient: srv.Client(), BaseURL: srv.URL})
	_, err := c.Download(context.Background(), "org.example.demo", 0, DownloadOptions{Dir: t.TempDir()})
	if !errors.Is(err, ErrURLExpired) || fake.deliveries != 2 {
		t.Fatalf("err=%v deliveries=%d, want ErrURLExpired after exactly one refetch", err, fake.deliveries)
	}
}

func TestDownloadOptionsValidated(t *testing.T) {
	c := downloadClient(t, newFakeFiles())
	if _, err := c.Download(context.Background(), "x", 0, DownloadOptions{}); err == nil {
		t.Error("missing Dir accepted")
	}
	if _, err := c.Download(context.Background(), "x", 0, DownloadOptions{Dir: t.TempDir(), Output: "xapk"}); err == nil {
		t.Error("unknown output mode accepted")
	}
}
