package main

import (
	"context"

	gplay "github.com/ob192/gplay-go"
)

// backend is the slice of the public API the CLI uses. Tests swap in a fake.
type backend interface {
	ExchangeOAuthToken(ctx context.Context, email string, oauth gplay.Secret, store gplay.TokenStore) error
	Login(ctx context.Context, o gplay.LoginOptions) (*gplay.Session, error)
	NewClient(s *gplay.Session) (appClient, error)
}

type appClient interface {
	Details(ctx context.Context, pkg string) (*gplay.App, error)
	Download(ctx context.Context, pkg string, versionCode int64, o gplay.DownloadOptions) (*gplay.DownloadResult, error)
}

// realBackend calls the library.
type realBackend struct{}

func (realBackend) ExchangeOAuthToken(ctx context.Context, email string, oauth gplay.Secret, store gplay.TokenStore) error {
	return gplay.ExchangeOAuthToken(ctx, email, oauth, store, nil)
}

func (realBackend) Login(ctx context.Context, o gplay.LoginOptions) (*gplay.Session, error) {
	return gplay.Login(ctx, o)
}

func (realBackend) NewClient(s *gplay.Session) (appClient, error) {
	return gplay.NewClient(s, gplay.ClientOptions{})
}
