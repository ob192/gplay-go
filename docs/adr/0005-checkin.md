# ADR 0005 — Phase 5: Device check-in

Status: done offline (2026-12-11); live check pending

## Context

Before Play answers API calls, the client registers its claimed device and
receives a device ID. It then uploads the device's configuration. A new
account may also need the terms of service accepted once.

## Decision

A `Session` value produced by login: auth token + device ID + profile +
locale. All API calls in phase 6 take a `Session`. Sessions are cacheable
through the same store idea as tokens.

Terms-of-service acceptance is opt-in, off by default.

## Why

- Check-in on every run is slow and looks abnormal. Reuse the device ID.
- Accepting terms on someone's behalf must be an explicit choice by the caller.

## Do

1. Build the check-in request from the profile; send it; read the device ID.
2. Upload the device configuration.
3. Implement the optional terms-of-service step behind an explicit option.
4. Define `Session`; add save/load alongside the token store.
5. Assemble the public `Login` call: auth (phase 4) then check-in, or
   restore a cached session and skip both.
6. Detect an invalid cached session and fall back to a fresh login once.

## Hints

- Reference: `gpapi/src/lib.rs`, search for the check-in, upload-device-config
  and terms-of-service functions. Message building is in
  `gpapi/src/snippets/device_properties.rs`.
- These calls are protobuf, unlike phase 4.
- Order matters. Follow upstream's login sequence exactly.
- The device ID is sent as a header in a specific encoding. Copy the
  encoding from upstream; add a unit test for it.

## Done when

- Offline tests cover message building from a profile and the device ID encoding.
- With `GPLAY_LIVE=1`, `Login` returns a session, and a second run reuses
  the cached one without a new check-in.

## Outcome

Done offline on 2026-12-11. `make all` passes without network, and so does staticcheck. The live check is still pending because there is no throwaway account yet.

What was built:
- `internal/checkin`: builds the check-in request and device configuration from a `device.Profile`, plus the calls `Checkin`, `UploadDeviceConfig`, `TOC` and `AcceptTOS`.
- `internal/api`: the shared transport for `/fdfe/` calls.
  - It sends every default header upstream sends. `X-DFE-Encoded-Targets` and `X-DFE-Phenotype` are copied exactly from EFF `consts.rs`.
  - It builds the `Android-Finsky/...` user agent.
  - It decodes `ResponseWrapper` and maps failures to the sentinels `ErrUnauthorized`, `ErrRateLimited`, `ErrServer` and `ErrBadResponse`. `displayErrorMessage` is kept when present.
- `internal/session`: `Session` plus a 0600 `FileStore`. Printing a session (fmt, slog) never shows tokens, the email or the device ID.
- `internal/securefile`: the 0600 atomic JSON writer, moved out of `auth`. The token store now uses it too.
- Root package: `Login`, `LoginOptions`, `ExchangeOAuthToken`, `DeviceProfile` and `LoadDeviceProfiles`, with type aliases and error re-exports.

Decisions and deviations:
- Call order follows upstream: checkin, then uploadDeviceConfig, then auth token (with the GSF ID), then toc. The fake server in `login_test.go` checks this order.
- The check-in timestamp is in seconds, as Aurora sends it. EFF sends seconds/1000, which looks like a bug.
- Optional profile keys that are absent (input methods, radio, operators) stay unset on the wire instead of being sent as 0.
- `rm_5i` has no Vending version, so its user agent borrows the default profile's (px_9a) Play Store version. Everything else in the agent stays its own.
- Terms of service are accepted only when `LoginOptions.AcceptTerms` is set. Otherwise `Login` returns `ErrTermsRequired`. This matches apkeep's `--accept-tos`.
- Cache rules:
  - A cached session is reused only when the email, profile, locale and timezone all match.
  - If its auth token is near expiry (less than 5 minutes left), only the auth token is refreshed and the device is kept.
  - If toc answers 401, the cache is cleared and one fresh login runs. A second rejection is returned as `ErrSessionRejected`, with no loop.
  - Account problems (expired AAS token, browser sign-in needed) are returned directly, without a pointless fresh check-in.
- Session or token save failures are ignored (best effort). A lost cache only costs one extra check-in.

Tests:
- Message building from the default profile and from a minimal profile.
- Headers before and after login.
- User agent strings.
- API error mapping, including checks that no secret leaks into errors.
- Session store round trip and redaction.
- Eleven `Login` flows against a fake Google: fresh login, cache reuse with no new check-in, auth refresh, fallback once, no loop, terms refused and accepted, auth-token path, profile change, missing credentials, and OAuth exchange.
- `TestLiveLogin` runs only with `GPLAY_LIVE=1`, `GPLAY_EMAIL` and `GPLAY_AAS_TOKEN`. It checks that a second run reuses the cached device.

Open:
- Live verification.
- Whether Google still needs `X-DFE-Encoded-Targets` and `X-DFE-Phenotype` with these exact values. They are copied from EFF eb423a3; Aurora may carry newer ones.
