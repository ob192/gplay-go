package download

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // test vector
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func payload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

func sha256Hex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func sha1Hex(b []byte) string   { s := sha1.Sum(b); return hex.EncodeToString(s[:]) } //nolint:gosec // test

// fileServer serves named payloads with Range support (http.ServeContent)
// and records requests.
type fileServer struct {
	mu       sync.Mutex
	files    map[string][]byte
	ranges   []string
	cookies  []string
	hits     atomic.Int32
	inFlight atomic.Int32
	maxIn    atomic.Int32
	status   int // if non-zero, every request answers this status
	noRange  bool
}

func (s *fileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.hits.Add(1)
	n := s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	for {
		m := s.maxIn.Load()
		if n <= m || s.maxIn.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(5 * time.Millisecond) // let parallel requests overlap
	s.mu.Lock()
	s.ranges = append(s.ranges, r.Header.Get("Range"))
	s.cookies = append(s.cookies, r.Header.Get("Cookie"))
	body, ok := s.files[strings.TrimPrefix(r.URL.Path, "/")]
	s.mu.Unlock()
	if s.status != 0 {
		w.WriteHeader(s.status)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	if s.noRange {
		r.Header.Del("Range")
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func setup(t *testing.T, files map[string][]byte) (*fileServer, *httptest.Server, string) {
	t.Helper()
	fs := &fileServer{files: files}
	srv := httptest.NewServer(fs)
	t.Cleanup(srv.Close)
	return fs, srv, t.TempDir()
}

func TestFetchSuccess(t *testing.T) {
	a, b, c := payload(5000), payload(70000), payload(123)
	fs, srv, dir := setup(t, map[string][]byte{"a": a, "b": b, "c": c})
	items := []Item{
		{Name: "a.apk", URL: srv.URL + "/a", Size: int64(len(a)), SHA256: sha256Hex(a)},
		{Name: "b.apk", URL: srv.URL + "/b", Size: int64(len(b)), SHA1: sha1Hex(b)},
		{Name: "c.obb", URL: srv.URL + "/c"}, // unknown size, no hash
	}
	var last sync.Map
	err := Fetch(context.Background(), dir, items, Options{
		HTTP: srv.Client(), Parallel: 2,
		Cookies:  []*http.Cookie{{Name: "MarketDA", Value: "SECRET"}},
		Progress: func(p Progress) { last.Store(p.Name, p) },
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]byte{"a.apk": a, "b.apk": b, "c.obb": c} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: content differs (%v)", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, name+".part")); !os.IsNotExist(err) {
			t.Errorf("%s.part left behind", name)
		}
		p, _ := last.Load(name)
		if pr, ok := p.(Progress); !ok || pr.Done != int64(len(want)) || pr.Total != int64(len(want)) {
			t.Errorf("%s: last progress %+v", name, p)
		}
	}
	for _, ck := range fs.cookies {
		if ck != "MarketDA=SECRET" {
			t.Errorf("cookie header = %q", ck)
		}
	}
	if m := fs.maxIn.Load(); m > 2 || m < 1 {
		t.Errorf("max parallel requests = %d, limit 2", m)
	}

	// A second run keeps the verified files and sends no request.
	before := fs.hits.Load()
	if err := Fetch(context.Background(), dir, items[:2], Options{HTTP: srv.Client()}); err != nil {
		t.Fatal(err)
	}
	if fs.hits.Load() != before {
		t.Error("complete, valid files were downloaded again")
	}
}

func TestFetchResume(t *testing.T) {
	body := payload(40000)
	for _, ignoreRange := range []bool{false, true} {
		fs, srv, dir := setup(t, map[string][]byte{"f": body})
		fs.noRange = ignoreRange
		if err := os.WriteFile(filepath.Join(dir, "f.apk.part"), body[:15000], 0o600); err != nil {
			t.Fatal(err)
		}
		it := Item{Name: "f.apk", URL: srv.URL + "/f", Size: int64(len(body)), SHA256: sha256Hex(body)}
		if err := Fetch(context.Background(), dir, []Item{it}, Options{HTTP: srv.Client()}); err != nil {
			t.Fatalf("ignoreRange=%v: %v", ignoreRange, err)
		}
		got, _ := os.ReadFile(filepath.Join(dir, "f.apk"))
		if !bytes.Equal(got, body) {
			t.Fatalf("ignoreRange=%v: resumed file differs", ignoreRange)
		}
		if fs.ranges[0] != "bytes=15000-" {
			t.Fatalf("Range header = %q", fs.ranges[0])
		}
	}
}

func TestFetchSizeMismatch(t *testing.T) {
	body := payload(1000)
	for name, size := range map[string]int64{"shorter": 1001, "longer": 999} {
		_, srv, dir := setup(t, map[string][]byte{"f": body})
		err := Fetch(context.Background(), dir, []Item{{Name: "f.apk", URL: srv.URL + "/f", Size: size}}, Options{HTTP: srv.Client()})
		if !errors.Is(err, ErrSizeMismatch) {
			t.Errorf("%s: err = %v, want ErrSizeMismatch", name, err)
		}
		assertNothing(t, dir, "f.apk")
	}
}

func TestFetchHashMismatch(t *testing.T) {
	body := payload(1000)
	for name, it := range map[string]Item{
		"sha256": {Name: "f.apk", Size: 1000, SHA256: sha256Hex([]byte("other"))},
		"sha1":   {Name: "f.apk", Size: 1000, SHA1: sha1Hex([]byte("other"))},
	} {
		_, srv, dir := setup(t, map[string][]byte{"f": body})
		it.URL = srv.URL + "/f"
		err := Fetch(context.Background(), dir, []Item{it}, Options{HTTP: srv.Client()})
		if !errors.Is(err, ErrHashMismatch) {
			t.Errorf("%s: err = %v, want ErrHashMismatch", name, err)
		}
		assertNothing(t, dir, "f.apk")
	}
}

func TestFetchExpired(t *testing.T) {
	for _, st := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusGone} {
		fs, srv, dir := setup(t, nil)
		fs.status = st
		err := Fetch(context.Background(), dir, []Item{{Name: "f.apk", URL: srv.URL + "/f?token=SECRET-URL", Size: 10}}, Options{HTTP: srv.Client()})
		var fe *FileError
		if !errors.Is(err, ErrExpired) || !errors.As(err, &fe) || fe.Status != st {
			t.Errorf("HTTP %d: err = %v", st, err)
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("error leaks the URL: %v", err)
		}
	}
	fs, srv, dir := setup(t, nil)
	fs.status = http.StatusInternalServerError
	if err := Fetch(context.Background(), dir, []Item{{Name: "f", URL: srv.URL + "/f"}}, Options{HTTP: srv.Client()}); !errors.Is(err, ErrHTTP) {
		t.Errorf("HTTP 500: err = %v", err)
	}
}

func TestFetchCancelKeepsPartNoFinal(t *testing.T) {
	body := payload(100000)
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		_, _ = w.Write(body[:30000])
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done() // stall until the client gives up
	}))
	defer srv.Close()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; time.Sleep(20 * time.Millisecond); cancel() }()
	err := Fetch(ctx, dir, []Item{{Name: "f.apk", URL: srv.URL + "/f", Size: int64(len(body))}}, Options{HTTP: srv.Client()})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "f.apk")); !os.IsNotExist(err) {
		t.Fatal("final file exists after cancel")
	}
	info, err := os.Stat(filepath.Join(dir, "f.apk.part"))
	if err != nil || info.Size() == 0 || info.Size() >= int64(len(body)) {
		t.Fatalf("expected a partial .part kept for resume, got %v %v", info, err)
	}
}

func TestFetchRejectsUnsafeNames(t *testing.T) {
	for _, name := range []string{"", ".", "..", "../x.apk", "a/b.apk", `a\b.apk`, "/abs.apk"} {
		err := Fetch(context.Background(), t.TempDir(), []Item{{Name: name, URL: "http://127.0.0.1:1/"}}, Options{})
		if !errors.Is(err, ErrBadName) {
			t.Errorf("%q: err = %v", name, err)
		}
	}
}

func assertNothing(t *testing.T, dir, name string) {
	t.Helper()
	for _, n := range []string{name, name + ".part"} {
		if _, err := os.Stat(filepath.Join(dir, n)); !os.IsNotExist(err) {
			t.Errorf("%s should not exist after a failed check", n)
		}
	}
}
