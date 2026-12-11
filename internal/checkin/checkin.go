// Package checkin registers the claimed device with Google and prepares the
// session for API calls. Upstream's login order (gpapi login()):
//
//  1. Checkin: send the device; receive the device ID (GSF ID) and a
//     consistency token. No auth token is needed.
//  2. UploadDeviceConfig: send the device configuration; receive a config token.
//  3. (auth.Client.AuthToken with the GSF ID — done by the caller.)
//  4. TOC: receive the DFE cookie, or learn that terms must be accepted.
//  5. AcceptTOS, only when the caller opted in, then TOC again.
package checkin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ob192/gplay-go/internal/api"
	"github.com/ob192/gplay-go/internal/auth"
	"github.com/ob192/gplay-go/internal/consts"
	"github.com/ob192/gplay-go/internal/pb"
	"github.com/ob192/gplay-go/internal/session"
)

// ErrTermsRequired: the account must accept the Play Store terms first.
// Call AcceptTOS only if the account owner agreed to that.
var ErrTermsRequired = errors.New("checkin: Google Play terms of service must be accepted")

// ErrNoCookie: toc returned neither terms nor a cookie.
var ErrNoCookie = errors.New("checkin: toc returned no DFE cookie")

// Client performs the check-in calls.
type Client struct {
	API *api.Client
	Now func() time.Time // nil means time.Now
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Checkin registers s.Profile and fills s.GSFID and s.CheckinConsistencyToken.
func (c *Client) Checkin(ctx context.Context, s *session.Session) error {
	body, err := proto.Marshal(CheckinRequest(s.Profile, s.Locale, s.TZ, c.now()))
	if err != nil {
		return fmt.Errorf("checkin: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.API.URL(consts.CheckinPath), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("checkin: build request: %w", err)
	}
	// Upstream uses its auth headers here (append_auth_headers).
	req.Header.Set("App", consts.GMSPackage)
	req.Header.Set("User-Agent", fmt.Sprintf(consts.AuthUserAgentFormat, s.Profile.Build.Device, s.Profile.Build.ID))
	if s.GSFID != 0 {
		req.Header.Set("Device", auth.GSFIDHex(s.GSFID))
	}
	req.Header.Set("Content-Type", consts.ContentTypeProtobuf)

	raw, err := c.API.Raw(req, consts.CheckinPath)
	if err != nil {
		return err
	}
	var resp pb.AndroidCheckinResponse
	if err := proto.Unmarshal(raw, &resp); err != nil {
		return &api.Error{Kind: api.ErrBadResponse, Path: consts.CheckinPath, Status: http.StatusOK, Message: "reply is not an AndroidCheckinResponse"}
	}
	if resp.GetAndroidId() == 0 {
		return &api.Error{Kind: api.ErrBadResponse, Path: consts.CheckinPath, Status: http.StatusOK, Message: "no device ID in reply"}
	}
	s.GSFID = int64(resp.GetAndroidId()) //nolint:gosec // the ID uses all 64 bits; sent as hex of the bits
	s.CheckinConsistencyToken = auth.NewSecret(resp.GetDeviceCheckinConsistencyToken())
	return nil
}

// UploadDeviceConfig sends the device configuration and fills s.DeviceConfigToken.
func (c *Client) UploadDeviceConfig(ctx context.Context, s *session.Session) error {
	body, err := proto.Marshal(&pb.UploadDeviceConfigRequest{DeviceConfiguration: DeviceConfiguration(s.Profile)})
	if err != nil {
		return fmt.Errorf("checkin: encode device config: %w", err)
	}
	w, err := c.API.Do(ctx, s, api.Request{
		Method: http.MethodPost, Path: consts.UploadDeviceConfigPath,
		Body: body, ContentType: consts.ContentTypeProtobuf,
	})
	if err != nil {
		return err
	}
	tok := w.GetPayload().GetUploadDeviceConfigResponse().GetUploadDeviceConfigToken()
	if tok == "" {
		return &api.Error{Kind: api.ErrBadResponse, Path: consts.UploadDeviceConfigPath, Status: http.StatusOK, Message: "no device config token"}
	}
	s.DeviceConfigToken = auth.NewSecret(tok)
	return nil
}

// TermsError carries the token needed to accept the terms.
type TermsError struct{ Token auth.Secret }

func (e *TermsError) Error() string { return ErrTermsRequired.Error() }
func (e *TermsError) Unwrap() error { return ErrTermsRequired }

// TOC fetches the DFE cookie into s.DFECookie. If terms must be accepted it
// returns a *TermsError (errors.Is ErrTermsRequired).
func (c *Client) TOC(ctx context.Context, s *session.Session) error {
	w, err := c.API.Do(ctx, s, api.Request{Method: http.MethodGet, Path: consts.TOCPath})
	if err != nil {
		return err
	}
	toc := w.GetPayload().GetTocResponse()
	if toc == nil {
		return &api.Error{Kind: api.ErrBadResponse, Path: consts.TOCPath, Status: http.StatusOK, Message: "no toc response"}
	}
	if toc.GetTosToken() != "" || toc.GetTosContent() != "" {
		return &TermsError{Token: auth.NewSecret(toc.GetTosToken())}
	}
	if toc.GetCookie() == "" {
		return ErrNoCookie
	}
	s.DFECookie = auth.NewSecret(toc.GetCookie())
	return nil
}

// AcceptTOS accepts the Play Store terms with the token from a TermsError.
// Only call it when the account owner explicitly agreed.
func (c *Client) AcceptTOS(ctx context.Context, s *session.Session, token auth.Secret) error {
	if token.IsZero() {
		return fmt.Errorf("checkin: no terms token to accept")
	}
	// Upstream sends this form without a Content-Type header.
	form := url.Values{"tost": {token.Reveal()}, "toscme": {"false"}}
	_, err := c.API.Do(ctx, s, api.Request{Method: http.MethodPost, Path: consts.AcceptTOSPath, Body: []byte(form.Encode())})
	return err
}
