package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	gplay "github.com/ob192/gplay-go"
	"github.com/ob192/gplay-go/internal/pb"
)

// fakeGoogle answers the whole canary flow. Like the real service, it
// rejects requests whose protocol values are wrong. The expected values are
// written out here on purpose, not taken from the internal protocol.go files: breaking a
// constant there must make the canary fail (the canary drill).
type fakeGoogle struct {
	t *testing.T

	mu    sync.Mutex
	calls []string

	// Failure injection.
	authReply   string // body for /auth (default: a valid token)
	authStatus  int
	detailsCode int
	detailsBody []byte
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.URL.Path)
	f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	reject := func(why string) {
		f.t.Logf("fake Google rejects %s: %s", r.URL.Path, why)
		w.WriteHeader(http.StatusBadRequest)
	}
	write := func(m proto.Message) { b, _ := proto.Marshal(m); _, _ = w.Write(b) }

	if strings.HasPrefix(r.URL.Path, "/fdfe/") {
		if r.Header.Get("X-DFE-Client-Id") != "am-android-google" || r.Header.Get("X-DFE-Network-Type") != "4" ||
			!strings.HasPrefix(r.Header.Get("User-Agent"), "Android-Finsky/") {
			reject("default headers wrong")
			return
		}
	}

	switch r.URL.Path {
	case "/checkin":
		var req pb.AndroidCheckinRequest
		if proto.Unmarshal(body, &req) != nil || req.GetVersion() != 3 || r.Header.Get("App") != "com.google.android.gms" {
			reject("check-in request wrong")
			return
		}
		write(&pb.AndroidCheckinResponse{AndroidId: proto.Uint64(0xabcdef), DeviceCheckinConsistencyToken: proto.String("ct")})
	case "/fdfe/uploadDeviceConfig":
		write(&pb.ResponseWrapper{Payload: &pb.Payload{UploadDeviceConfigResponse: &pb.UploadDeviceConfigResponse{UploadDeviceConfigToken: proto.String("dc")}}})
	case "/auth":
		q := r.URL.Query()
		if f.authStatus != 0 {
			w.WriteHeader(f.authStatus)
			_, _ = io.WriteString(w, f.authReply)
			return
		}
		if q.Get("service") != "oauth2:https://www.googleapis.com/auth/googleplay" || q.Get("app") != "com.android.vending" {
			reject("auth parameters wrong")
			return
		}
		_, _ = io.WriteString(w, "Auth=ya29.canary\nExpiry=9999999999\n")
	case "/fdfe/toc":
		write(&pb.ResponseWrapper{Payload: &pb.Payload{TocResponse: &pb.TocResponse{Cookie: proto.String("cookie")}}})
	case "/fdfe/details":
		if f.detailsCode != 0 {
			w.WriteHeader(f.detailsCode)
			return
		}
		if f.detailsBody != nil {
			_, _ = w.Write(f.detailsBody)
			return
		}
		write(&pb.ResponseWrapper{Payload: &pb.Payload{DetailsResponse: &pb.DetailsResponse{Item: &pb.Item{
			Offer: []*pb.Offer{{Micros: proto.Int64(0)}},
			Details: &pb.DocumentDetails{AppDetails: &pb.AppDetails{
				PackageName: proto.String(r.URL.Query().Get("doc")), VersionCode: proto.Int64(5), VersionString: proto.String("5.0"),
			}},
		}}}})
	case "/fdfe/purchase":
		write(&pb.ResponseWrapper{Payload: &pb.Payload{BuyResponse: &pb.BuyResponse{EncodedDeliveryToken: proto.String("dt")}}})
	case "/fdfe/delivery":
		write(&pb.ResponseWrapper{Payload: &pb.Payload{DeliveryResponse: &pb.DeliveryResponse{
			Status: proto.Int32(1),
			AppDeliveryData: &pb.AndroidAppDeliveryData{
				DownloadUrl: proto.String("http://" + r.Host + "/files/base"), DownloadSize: proto.Int64(4),
				SplitDeliveryData: []*pb.SplitDeliveryData{{Name: proto.String("config.en"), DownloadUrl: proto.String("http://" + r.Host + "/files/split"), DownloadSize: proto.Int64(2)}},
			},
		}}})
	case "/files/base":
		_, _ = io.WriteString(w, "BASE")
	case "/files/split":
		_, _ = io.WriteString(w, "SP")
	default:
		http.NotFound(w, r)
	}
}

func canary(t *testing.T, f *fakeGoogle) Result {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return Run(context.Background(), config{
		Email: "canary@example.com", AASToken: gplay.NewSecret("aas_et/SECRET"),
		Dir: t.TempDir(), BaseURL: srv.URL, HTTP: srv.Client(),
	})
}

// TestCanaryOK is the test the canary drill breaks: with a wrong constant in
// an internal protocol.go file it must fail with PROTOCOL.
func TestCanaryOK(t *testing.T) {
	f := &fakeGoogle{}
	r := canary(t, f)
	if r.Class != ClassOK {
		t.Fatalf("class %s at %s: %v", r.Class, r.Step, r.Err)
	}
	if r.Files != 2 || r.Version != "5.0 (5)" || r.App != DefaultApp || r.Duration <= 0 {
		t.Fatalf("result %+v", r)
	}
	var out bytes.Buffer
	Print(&out, r)
	if !strings.HasPrefix(out.String(), "canary: OK "+DefaultApp) {
		t.Errorf("output %q", out.String())
	}
}

func TestCanaryClasses(t *testing.T) {
	cases := map[string]struct {
		f    *fakeGoogle
		want string
		step string
	}{
		"expired AAS token is the account": {&fakeGoogle{authStatus: 403, authReply: "Error=BadAuthentication\n"}, ClassAccount, "login"},
		"browser sign-in is the account":   {&fakeGoogle{authStatus: 403, authReply: "Error=NeedsBrowser\n"}, ClassAccount, "login"},
		"rate limit is transient":          {&fakeGoogle{detailsCode: 429}, ClassTransient, "details"},
		"5xx is transient":                 {&fakeGoogle{detailsCode: 503}, ClassTransient, "details"},
		"undecodable reply is protocol":    {&fakeGoogle{detailsBody: []byte{0xff, 0xff, 0xff}}, ClassProtocol, "details"},
		"400 is protocol":                  {&fakeGoogle{detailsCode: 400}, ClassProtocol, "details"},
		"known app not found is protocol":  {&fakeGoogle{detailsCode: 404}, ClassProtocol, "details"},
	}
	for name, tc := range cases {
		r := canary(t, tc.f)
		if r.Class != tc.want || r.Step != tc.step {
			t.Errorf("%s: class %s at %s (%v), want %s at %s", name, r.Class, r.Step, r.Err, tc.want, tc.step)
		}
		var out bytes.Buffer
		Print(&out, r)
		if !strings.Contains(out.String(), "::error title=gplay canary "+tc.want) {
			t.Errorf("%s: no GitHub error annotation: %q", name, out.String())
		}
		if strings.Contains(out.String(), "SECRET") || strings.Contains(out.String(), "ya29") {
			t.Errorf("%s: output leaks a token: %q", name, out.String())
		}
	}
}

func TestCanaryDoesNotRetry(t *testing.T) {
	f := &fakeGoogle{detailsCode: 503}
	canary(t, f)
	n := 0
	for _, c := range f.calls {
		if c == "/fdfe/details" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("details called %d times; the canary must not retry", n)
	}
}

func TestCanarySkipsWithoutCredentials(t *testing.T) {
	r := Run(context.Background(), config{})
	if r.Class != ClassSkip || exitCodes[r.Class] != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestClassify(t *testing.T) {
	for err, want := range map[error]string{
		nil: ClassOK,
		fmt.Errorf("x: %w", gplay.ErrTermsRequired): ClassAccount,
		context.DeadlineExceeded:                    ClassTransient,
		gplay.ErrHashMismatch:                       ClassProtocol,
		gplay.ErrSessionRejected:                    ClassProtocol,
		errors.New("something new"):                 ClassProtocol,
	} {
		if got := Classify(err); got != want {
			t.Errorf("Classify(%v) = %s, want %s", err, got, want)
		}
	}
}

func TestSummary(t *testing.T) {
	var out bytes.Buffer
	Summary(&out, Result{Class: ClassProtocol, Step: "details", App: "a.b", Err: errors.New("boom")})
	for _, want := range []string{"### gplay canary: PROTOCOL", "| Step | details |", "tools/upstreamwatch"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary lacks %q:\n%s", want, out.String())
		}
	}
}
