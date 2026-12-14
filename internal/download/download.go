// Package download fetches delivery files to a directory: to "<name>.part"
// first, resumed with HTTP range requests, checked for size and hash, then
// renamed into place. It knows nothing about Play; callers pass URLs.
//
// Module: leaf. Depends on nothing else in this repository.
// API: Fetch, Item, Options, Progress, SafeName, errors.
package download

import (
	"context"
	"crypto/sha1" //nolint:gosec // Play publishes SHA-1 for some files; used only to compare
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Item is one file to fetch.
type Item struct {
	Name         string // file name inside the directory; no path separators
	URL          string // temporary; never printed
	Size         int64  // expected size; 0 means unknown (Content-Length is used)
	SHA1, SHA256 string // lower-case hex; empty means not given
}

// Progress reports bytes written for one file. Calls are serialised.
type Progress struct {
	Name        string
	Done, Total int64 // Total is 0 when unknown
}

// Options configures Fetch.
type Options struct {
	HTTP     *http.Client
	Parallel int            // files at once; <= 0 means DefaultParallel
	Progress func(Progress) // optional
	Cookies  []*http.Cookie // sent with every request (Play's downloadAuthCookie)
	Header   http.Header    // extra request headers, optional
}

// DefaultParallel is the number of files fetched at once.
const DefaultParallel = 3

// Errors; match with errors.Is. The concrete type is *FileError.
var (
	ErrExpired      = errors.New("download: URL expired or refused")
	ErrSizeMismatch = errors.New("download: size mismatch")
	ErrHashMismatch = errors.New("download: hash mismatch")
	ErrHTTP         = errors.New("download: unexpected HTTP status")
	ErrBadName      = errors.New("download: unsafe file name")
)

// FileError is a failure for one file. It never contains the URL.
type FileError struct {
	Name   string
	Kind   error
	Status int
	Detail string
}

func (e *FileError) Error() string {
	msg := fmt.Sprintf("%v: %s", e.Kind, e.Name)
	if e.Status != 0 {
		msg += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	if e.Detail != "" {
		msg += ": " + e.Detail
	}
	return msg
}
func (e *FileError) Unwrap() error { return e.Kind }

// SafeName reports whether name can be used as a file name inside the
// download directory (server-supplied names must not escape it).
func SafeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`+"\x00") &&
		filepath.Base(name) == name
}

// Fetch downloads items into dir in parallel. Files already complete and
// valid are kept. It returns the joined errors of the files that failed.
func Fetch(ctx context.Context, dir string, items []Item, o Options) error {
	for _, it := range items {
		if !SafeName(it.Name) {
			return &FileError{Name: fmt.Sprintf("%q", it.Name), Kind: ErrBadName}
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // APKs are not secret
		return err
	}
	if o.HTTP == nil {
		o.HTTP = http.DefaultClient
	}
	n := o.Parallel
	if n <= 0 {
		n = DefaultParallel
	}
	var progMu sync.Mutex
	report := func(p Progress) {
		if o.Progress != nil {
			progMu.Lock()
			o.Progress(p)
			progMu.Unlock()
		}
	}

	sem := make(chan struct{}, n)
	errs := make([]error, len(items))
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				errs[i] = ctx.Err()
				return
			}
			defer func() { <-sem }()
			errs[i] = fetchOne(ctx, dir, it, o, report)
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

func fetchOne(ctx context.Context, dir string, it Item, o Options, report func(Progress)) error {
	final := filepath.Join(dir, it.Name)
	part := final + ".part"

	// Already done (a previous run, or the retry after an expired URL)?
	if info, err := os.Stat(final); err == nil && info.Mode().IsRegular() {
		if verr := verifyFile(final, it); verr == nil {
			report(Progress{Name: it.Name, Done: info.Size(), Total: info.Size()})
			return nil
		}
		// Present but wrong: fetch again from scratch.
		_ = os.Remove(final)
		_ = os.Remove(part)
	}

	h := newHasher(it)
	var offset int64
	if info, err := os.Stat(part); err == nil && info.Mode().IsRegular() {
		offset = info.Size()
		if it.Size > 0 && offset > it.Size {
			_ = os.Remove(part)
			offset = 0
		} else if offset > 0 {
			if err := hashFile(part, h); err != nil {
				return err
			}
		}
	}
	if it.Size > 0 && offset == it.Size {
		return finish(part, final, it, h, offset)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, it.URL, nil)
	if err != nil {
		return &FileError{Name: it.Name, Kind: ErrHTTP, Detail: "invalid URL"}
	}
	for k, v := range o.Header {
		req.Header[k] = v
	}
	for _, c := range o.Cookies {
		req.AddCookie(c)
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := o.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL: it carries a token
		}
		return fmt.Errorf("download %s: %w", it.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()

	flags := os.O_WRONLY | os.O_CREATE
	switch {
	case resp.StatusCode == http.StatusPartialContent && offset > 0:
		if start, ok := rangeStart(resp.Header.Get("Content-Range")); !ok || start != offset {
			return &FileError{Name: it.Name, Kind: ErrHTTP, Status: resp.StatusCode, Detail: "server resumed at the wrong offset"}
		}
		flags |= os.O_APPEND
	case resp.StatusCode == http.StatusOK:
		// Fresh download, or the server ignored the range: start over.
		flags |= os.O_TRUNC
		offset = 0
		h = newHasher(it)
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0:
		// Our .part is at least as long as the file; let verification decide.
		return finish(part, final, it, h, offset)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusGone:
		return &FileError{Name: it.Name, Kind: ErrExpired, Status: resp.StatusCode}
	default:
		return &FileError{Name: it.Name, Kind: ErrHTTP, Status: resp.StatusCode}
	}

	total := it.Size
	if total == 0 && resp.ContentLength > 0 {
		total = offset + resp.ContentLength
	}
	f, err := os.OpenFile(part, flags, 0o644) //nolint:gosec // APKs are not secret
	if err != nil {
		return err
	}
	w := &progressWriter{w: io.MultiWriter(f, h), name: it.Name, done: offset, total: total, report: report}
	limit := int64(-1)
	if it.Size > 0 {
		limit = it.Size - offset + 1 // one extra byte detects an oversized body
	}
	var src io.Reader = resp.Body
	if limit >= 0 {
		src = io.LimitReader(resp.Body, limit)
	}
	_, copyErr := io.Copy(w, src)
	syncErr := f.Sync()
	closeErr := f.Close()
	if copyErr != nil {
		// Keep .part for resume (cancel, network drop).
		return fmt.Errorf("download %s: %w", it.Name, copyErr)
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	if total == 0 {
		it.Size = w.done // unknown size: accept what the server sent
	} else if it.Size == 0 {
		it.Size = total
	}
	return finish(part, final, it, h, w.done)
}

// finish checks size and hash of the complete .part and renames it.
func finish(part, final string, it Item, h *hasher, size int64) error {
	if it.Size > 0 && size != it.Size {
		_ = os.Remove(part)
		return &FileError{Name: it.Name, Kind: ErrSizeMismatch, Detail: fmt.Sprintf("got %d bytes, want %d", size, it.Size)}
	}
	if err := h.check(); err != nil {
		_ = os.Remove(part)
		return &FileError{Name: it.Name, Kind: ErrHashMismatch, Detail: err.Error()}
	}
	return os.Rename(part, final)
}

func verifyFile(path string, it Item) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if it.Size > 0 && info.Size() != it.Size {
		return ErrSizeMismatch
	}
	if it.SHA1 == "" && it.SHA256 == "" {
		if it.Size == 0 {
			return errors.New("cannot verify a file of unknown size without a hash")
		}
		return nil
	}
	h := newHasher(it)
	if err := hashFile(path, h); err != nil {
		return err
	}
	return h.check()
}

func hashFile(path string, h io.Writer) error {
	f, err := os.Open(path) //nolint:gosec // path is inside the caller's directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(h, f)
	return err
}

// hasher computes the hash Play gave: SHA-256 when present, else SHA-1.
type hasher struct {
	h    hash.Hash
	want string
	algo string
}

func newHasher(it Item) *hasher {
	switch {
	case it.SHA256 != "":
		return &hasher{h: sha256.New(), want: strings.ToLower(it.SHA256), algo: "sha256"}
	case it.SHA1 != "":
		return &hasher{h: sha1.New(), want: strings.ToLower(it.SHA1), algo: "sha1"} //nolint:gosec // comparison only
	}
	return &hasher{}
}

func (h *hasher) Write(p []byte) (int, error) {
	if h.h == nil {
		return len(p), nil
	}
	return h.h.Write(p)
}

func (h *hasher) check() error {
	if h.h == nil {
		return nil
	}
	if got := hex.EncodeToString(h.h.Sum(nil)); got != h.want {
		return fmt.Errorf("%s is %s, want %s", h.algo, got, h.want)
	}
	return nil
}

type progressWriter struct {
	w           io.Writer
	name        string
	done, total int64
	report      func(Progress)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.done += int64(n)
	p.report(Progress{Name: p.name, Done: p.done, Total: p.total})
	return n, err
}

// rangeStart parses "bytes <start>-<end>/<size>".
func rangeStart(cr string) (int64, bool) {
	rest, ok := strings.CutPrefix(cr, "bytes ")
	if !ok {
		return 0, false
	}
	startStr, _, ok := strings.Cut(rest, "-")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(startStr, 10, 64)
	return n, err == nil
}
