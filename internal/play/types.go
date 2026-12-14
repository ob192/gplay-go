// Package play implements the app calls on top of internal/api: details,
// bulk details, purchase (acquire) and delivery. It returns plain Go types;
// generated protobuf types never leave this package.
//
// Module: depends on api, session, pb. Talks to Google only through the API interface.
// API: Client (Details, BulkDetails, Acquire, Delivery), App, Delivery, File, errors.
package play

import (
	"errors"
	"fmt"
)

// App is what Details returns.
type App struct {
	Package     string
	Title       string
	Developer   string
	VersionName string
	VersionCode int64
	Size        int64 // download size in bytes, as Play reports it; 0 if unknown
	Free        bool  // true when the offer price is zero
	Price       string
	OfferType   int // "ot" for purchase and delivery
	Splits      []string
}

// FileKind says what a delivered file is.
type FileKind int

const (
	KindBase        FileKind = iota // base.apk
	KindSplit                       // a split APK
	KindExtra                       // an OBB expansion file
	KindDexMetadata                 // .dm file
)

func (k FileKind) String() string {
	switch k {
	case KindBase:
		return "base"
	case KindSplit:
		return "split"
	case KindExtra:
		return "extra"
	case KindDexMetadata:
		return "dex-metadata"
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

// File is one download.
type File struct {
	Kind FileKind
	Name string // file name to save as, e.g. "base.apk", "config.arm64_v8a.apk"
	URL  string // temporary; treat as a secret
	Size int64  // 0 if unknown
	// SHA1 and SHA256 are lower-case hex, empty if Play gave none.
	SHA1, SHA256 string
}

// Cookie is sent with every file download (Play's downloadAuthCookie).
type Cookie struct{ Name, Value string }

// Delivery is the result of the delivery call.
type Delivery struct {
	Package     string
	VersionCode int64
	Files       []File
	Cookies     []Cookie
}

// Errors; match with errors.Is.
var (
	ErrNotFound      = errors.New("play: app not found")
	ErrNotFree       = errors.New("play: app is not free; paid apps are not supported")
	ErrRegion        = errors.New("play: app is not available in this account's region")
	ErrIncompatible  = errors.New("play: app is not compatible with the device profile; try another profile (the code is probably fine)")
	ErrNotOwned      = errors.New("play: the account does not own this app")
	ErrRemoved       = errors.New("play: app was removed from Google Play")
	ErrNoFiles       = errors.New("play: delivery returned no files")
	ErrUnknownStatus = errors.New("play: unknown delivery status")
)

// StatusError carries the delivery status behind an error.
type StatusError struct {
	Kind    error
	Package string
	Status  int32
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%v (%s, delivery status %d)", e.Kind, e.Package, e.Status)
}
func (e *StatusError) Unwrap() error { return e.Kind }
