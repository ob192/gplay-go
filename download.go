package gplay

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ob192/gplay-go/internal/bundle"
	"github.com/ob192/gplay-go/internal/download"
)

// Output modes.
const (
	// OutputFiles keeps each file as delivered (default).
	OutputFiles = "files"
	// OutputBundle also writes one SAI-format .apks archive of base + splits.
	OutputBundle = "bundle"
)

// Download errors; match with errors.Is.
var (
	ErrURLExpired   = download.ErrExpired
	ErrSizeMismatch = download.ErrSizeMismatch
	ErrHashMismatch = download.ErrHashMismatch
)

// Progress reports bytes written for one file. Calls never overlap.
type Progress = download.Progress

// DownloadOptions configures Download.
type DownloadOptions struct {
	// Dir receives "<package>-<versionCode>/" (and the .apks in bundle mode).
	Dir string
	// Output is OutputFiles (default) or OutputBundle.
	Output string
	// IncludeExtras adds OBB expansion files; IncludeDexMetadata adds the .dm file.
	// Both are off by default, as in apkeep.
	IncludeExtras, IncludeDexMetadata bool
	// Parallel is the number of files fetched at once (default 3).
	Parallel int
	// Progress is called as bytes arrive. Optional.
	Progress func(Progress)
	// HTTPClient for the file downloads (default: HTTP/1.1, no ALPN).
	HTTPClient *http.Client
	// Now overrides the clock for the bundle timestamp (tests).
	Now func() time.Time
}

// DownloadResult says what was written.
type DownloadResult struct {
	App         *App
	VersionCode int64    // the version actually delivered
	Dir         string   // directory holding the files
	Files       []string // full paths, base APK first
	Bundle      string   // path of the .apks file in bundle mode
	Refetch     bool     // true if delivery URLs expired and were requested again
}

// Download resolves pkg (versionCode 0 means latest), downloads and verifies
// its files, and in bundle mode wraps base + splits into a .apks archive.
// Files are never modified. Paid apps are refused before any purchase call.
func (c *Client) Download(ctx context.Context, pkg string, versionCode int64, o DownloadOptions) (*DownloadResult, error) {
	if o.Dir == "" {
		return nil, errors.New("gplay: DownloadOptions.Dir is required")
	}
	switch o.Output {
	case "", OutputFiles, OutputBundle:
	default:
		return nil, fmt.Errorf("gplay: unknown output mode %q", o.Output)
	}
	if o.HTTPClient == nil {
		o.HTTPClient = c.http
	}
	if o.Now == nil {
		o.Now = time.Now
	}

	app, d, err := c.Resolve(ctx, pkg, versionCode)
	if err != nil {
		return nil, err
	}
	res := &DownloadResult{App: app, VersionCode: d.VersionCode, Dir: filepath.Join(o.Dir, dirName(app.Package, d.VersionCode))}

	items, names, err := plan(app.Package, d, o)
	if err != nil {
		return nil, err
	}
	err = download.Fetch(ctx, res.Dir, items, fetchOptions(d, o))
	if errors.Is(err, download.ErrExpired) {
		// Delivery URLs are short-lived: ask once more, then give up.
		// Files that already finished are verified and kept.
		res.Refetch = true
		token, aerr := c.Acquire(ctx, app, d.VersionCode)
		if aerr != nil {
			return nil, fmt.Errorf("gplay: re-acquire after expired URLs: %w", aerr)
		}
		if d, err = c.Delivery(ctx, app, d.VersionCode, token); err != nil {
			return nil, err
		}
		if items, names, err = plan(app.Package, d, o); err != nil {
			return nil, err
		}
		err = download.Fetch(ctx, res.Dir, items, fetchOptions(d, o))
	}
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		res.Files = append(res.Files, filepath.Join(res.Dir, it.Name))
	}

	if o.Output == OutputBundle {
		var entries []bundle.Entry
		for i, it := range items {
			if names[i] != "" {
				entries = append(entries, bundle.Entry{Name: names[i], Path: filepath.Join(res.Dir, it.Name)})
			}
		}
		res.Bundle = filepath.Join(o.Dir, dirName(app.Package, d.VersionCode)+".apks")
		err := bundle.WriteAPKS(res.Bundle, bundle.App{
			Package: app.Package, Label: app.Title, VersionName: app.VersionName, VersionCode: d.VersionCode,
		}, entries, o.Now())
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

func dirName(pkg string, vc int64) string { return pkg + "-" + strconv.FormatInt(vc, 10) }

// plan turns delivery files into download items with apkeep's file names
// (<pkg>.apk, <pkg>.<split>.apk, OBB names as delivered, <pkg>.dm). For each
// item it also returns the name the APK gets inside a bundle ("" if none).
func plan(pkg string, d *Delivery, o DownloadOptions) ([]download.Item, []string, error) {
	var items []download.Item
	var inBundle []string
	for _, f := range d.Files {
		var name, bname string
		switch f.Kind {
		case KindBase:
			name, bname = pkg+".apk", "base.apk"
		case KindSplit:
			split := strings.TrimSuffix(f.Name, ".apk")
			name, bname = pkg+"."+split+".apk", "split_"+split+".apk"
		case KindExtra:
			if !o.IncludeExtras {
				continue
			}
			name = f.Name
		case KindDexMetadata:
			if !o.IncludeDexMetadata {
				continue
			}
			name = pkg + ".dm"
		default:
			continue
		}
		if !download.SafeName(name) || (bname != "" && !download.SafeName(bname)) {
			return nil, nil, fmt.Errorf("%w: %q", download.ErrBadName, name)
		}
		items = append(items, download.Item{Name: name, URL: f.URL, Size: f.Size, SHA1: f.SHA1, SHA256: f.SHA256})
		inBundle = append(inBundle, bname)
	}
	if len(items) == 0 || inBundle[0] != "base.apk" {
		return nil, nil, fmt.Errorf("%w: no base APK", ErrNoFiles)
	}
	return items, inBundle, nil
}

func fetchOptions(d *Delivery, o DownloadOptions) download.Options {
	cookies := make([]*http.Cookie, 0, len(d.Cookies))
	for _, c := range d.Cookies {
		cookies = append(cookies, &http.Cookie{Name: c.Name, Value: c.Value}) //nolint:gosec // request cookie; Secure/HttpOnly apply to Set-Cookie only
	}
	return download.Options{HTTP: o.HTTPClient, Parallel: o.Parallel, Progress: o.Progress, Cookies: cookies}
}
