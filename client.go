package gplay

import (
	"context"
	"errors"
	"net/http"

	"github.com/ob192/gplay-go/internal/api"
	"github.com/ob192/gplay-go/internal/play"
	"github.com/ob192/gplay-go/internal/transport"
)

// Public names for the app-call types.
type (
	// App is an app's metadata from Details.
	App = play.App
	// File is one file to download; its URL is temporary.
	File = play.File
	// FileKind is base, split, extra (OBB) or dex metadata.
	FileKind = play.FileKind
	// Cookie must be sent with every file download of a Delivery.
	Cookie = play.Cookie
	// Delivery lists an app version's files.
	Delivery = play.Delivery
)

// File kinds.
const (
	KindBase        = play.KindBase
	KindSplit       = play.KindSplit
	KindExtra       = play.KindExtra
	KindDexMetadata = play.KindDexMetadata
)

// App-call errors; match with errors.Is.
var (
	ErrNotFound     = play.ErrNotFound
	ErrNotFree      = play.ErrNotFree
	ErrRegion       = play.ErrRegion
	ErrIncompatible = play.ErrIncompatible
	ErrNotOwned     = play.ErrNotOwned
	ErrRemoved      = play.ErrRemoved
	ErrNoFiles      = play.ErrNoFiles
	ErrServer       = api.ErrServer
)

// ClientOptions configures NewClient.
type ClientOptions struct {
	// HTTPClient overrides the HTTP client (default: HTTP/1.1, no ALPN).
	HTTPClient *http.Client
	// BaseURL overrides the Google host (tests).
	BaseURL string
	// Retries after a rate limit or 5xx; 0 means api.DefaultRetries, -1 disables.
	Retries int
}

// Client makes app calls with a logged-in Session.
type Client struct {
	play *play.Client
	http *http.Client
}

// NewClient returns a client for s (from Login).
func NewClient(s *Session, o ClientOptions) (*Client, error) {
	if s == nil || s.AuthToken.IsZero() || s.GSFID == 0 {
		return nil, errors.New("gplay: NewClient needs a session from Login")
	}
	hc := o.HTTPClient
	if hc == nil {
		hc = transport.NewHTTPClient()
	}
	retries := o.Retries
	switch {
	case retries == 0:
		retries = api.DefaultRetries
	case retries < 0:
		retries = 0
	}
	return &Client{http: hc, play: &play.Client{
		API:     &api.Client{HTTP: hc, BaseURL: o.BaseURL, Retries: retries},
		Session: s,
	}}, nil
}

// Details returns an app's metadata, including whether it is free.
func (c *Client) Details(ctx context.Context, pkg string) (*App, error) {
	return c.play.Details(ctx, pkg)
}

// BulkDetails returns metadata for several apps; nil entries were not found.
func (c *Client) BulkDetails(ctx context.Context, pkgs []string) ([]*App, error) {
	return c.play.BulkDetails(ctx, pkgs)
}

// Acquire adds a free app to the account and returns its delivery token.
// Paid apps are refused with ErrNotFree before any request is sent.
func (c *Client) Acquire(ctx context.Context, app *App, versionCode int64) (string, error) {
	return c.play.Acquire(ctx, app, versionCode)
}

// Delivery returns the files of app at versionCode (0 means the latest)
// using a token from Acquire.
func (c *Client) Delivery(ctx context.Context, app *App, versionCode int64, token string) (*Delivery, error) {
	return c.play.Delivery(ctx, app, versionCode, token)
}

// Resolve runs Details, Acquire and Delivery for pkg: the usual way from a
// package name to download URLs. versionCode 0 means the latest.
func (c *Client) Resolve(ctx context.Context, pkg string, versionCode int64) (*App, *Delivery, error) {
	app, err := c.Details(ctx, pkg)
	if err != nil {
		return nil, nil, err
	}
	token, err := c.Acquire(ctx, app, versionCode)
	if err != nil {
		return app, nil, err
	}
	d, err := c.Delivery(ctx, app, versionCode, token)
	return app, d, err
}
