# ADR 0004 — Phase 4: Authentication

Status: done offline (2026-12-11); live check pending

## Context

Upstream supports two ways in:

- **A.** A one-time OAuth token (copied by the user from Google's embedded
  setup page) is exchanged for a long-lived AAS token. The AAS token is then
  exchanged for a short-lived auth token at each login.
- **B.** The caller already has an auth token and supplies it directly.

## Decision

Support both. The library never asks for or handles a password. Token
persistence is the caller's job, through a small `TokenStore` interface with
a file-based default.

## Why

- No password handling removes the riskiest part of the design.
- A store interface lets a service keep tokens in its own secret storage.
- Path B is cheap to support and useful for testing.

## Do

1. Put endpoint URLs and fixed parameters in `internal/consts`.
2. Implement: OAuth token to AAS token; AAS token to auth token.
3. Implement path B: accept an auth token as an option.
4. Define `TokenStore` (load, save) and a file implementation with `0600` permissions.
5. Map failures to typed errors: bad credentials, token expired, needs
   browser sign-in, rate limited.
6. Add a redacting formatter and use it everywhere tokens could be printed.

## Hints

- Reference: `gpapi/src/lib.rs`, search for the AAS-token and login
  functions; constants in `gpapi/src/consts.rs`. Read only those.
- The exchange is a form-encoded POST with a key=value text response, not protobuf.
- The request includes device-derived fields; take them from the phase 3 profile.
- Google's auth endpoint is sensitive to request shape. If Go's default
  client is rejected, look at how upstream configures its HTTP client and
  match that. Record what you find in the Outcome section. Do not guess.
- The OAuth token is single-use. A failed live test burns it; test parsing
  and request building offline first.

## Done when

- Offline tests cover request building and response parsing for both
  exchanges, including error responses.
- With `GPLAY_LIVE=1`, an AAS token yields an auth token.
- No token appears in any log line or error string (test this).

## Outcome

Built:

- `internal/consts`: base URL, `/auth` path, package names, signatures, and the
  fixed auth parameters, each copied from upstream `consts.rs` / `lib.rs` (`eb423a3`).
- `internal/auth`:
  - `Client.AASToken` (path A, step 1): POST form body to `/auth`, empty
    User-Agent, `App: com.google.android.gms`; reads `Token` (and `Email`).
  - `Client.AuthToken` (path A, step 2): POST with all parameters in the
    **query string** and an empty body, as upstream does; `User-Agent:
    GoogleAuth/1.4 (<Build.DEVICE> <Build.ID>)`; `androidId` and `Device`
    (GSF ID in hex) only when a GSF ID is given. Reads `Auth` and `Expiry`.
  - Path B needs no code here: a caller with an auth token skips both calls.
    Phase 5 exposes it as an option.
  - `NewHTTPClient`: HTTP/1.1 only, no ALPN, matching upstream's
    `native-tls-no-alpn`. A test proves it refuses HTTP/2 from a server offering it.
  - `Secret`: tokens print as `[redacted, N chars]` through every fmt verb,
    `%#v`, slog (text and JSON) and `encoding/json`. Only `Reveal()` returns the value.
  - `*Error` with sentinels `ErrBadCredentials`, `ErrTokenExpired`,
    `ErrNeedsBrowser`, `ErrRateLimited` (with `Retry-After`), `ErrUnexpectedResponse`.
    `BadAuthentication` means bad credentials on the OAuth step and an expired
    token on the AAS step. Transport errors drop the URL, which carries the token.
  - `TokenStore` interface, `Tokens` (with `Valid(now, margin)`), and `FileStore`:
    JSON, versioned, written atomically with mode 0600 in a 0700 directory;
    refuses to load a file group or others can read.
- Tests: request shape for both exchanges (method, path, headers, every
  parameter), reply parsing, each error mapping, no secrets in any error, log
  line, printed struct or JSON; context cancel; store round trip, modes and
  error cases. Live tests `TestLiveAASToken` and `TestLiveAuthToken` skip unless
  `GPLAY_LIVE=1` and the account variables are set.

Differed from plan or upstream:

- The form body is properly URL-encoded (`url.Values`). Upstream joins `k=v`
  without escaping. Google should accept both; if the live AAS exchange fails,
  try matching upstream's raw join first.
- Header names are sent in Go's canonical case (`App`, `Device`), not
  upstream's lowercase. HTTP header names are case-insensitive.
- Error codes: `BadAuthentication` and `NeedsBrowser` are confirmed by upstream
  and common reports. `CaptchaRequired` comes from Google's sign-in error
  documentation and is unverified here. Unknown codes keep their `Code` and map
  to `ErrUnexpectedResponse`.
- `Tokens`, `TokenStore` and `FileStore` live in `internal/auth`. Phase 5 should
  re-export them from the root package (type aliases) when it adds `Login`.

For phase 5:

- Upstream's order is: check-in, upload device config, then the AAS-to-auth
  exchange (with the GSF ID), then terms of service. Call `AuthToken` with the
  GSF ID from check-in.
- The AAS-to-auth exchange uses the profile's `GSF.version` as
  `google_play_services_version`. The Play Store version (`Vending.*`) is not
  used here; phase 6's headers need a fallback for profiles where it is empty (ADR 0003).

Not verified:

- No live call was made: there is no throwaway account in this environment.
  Done-when's live item is open. To run it:
  `GPLAY_LIVE=1 GPLAY_EMAIL=... GPLAY_AAS_TOKEN=... make test-live`.
- Whether Google accepts Go's TLS handshake. If the live call returns
  `BadAuthentication` for a token that works in apkeep, suspect the TLS
  fingerprint first and compare with how upstream and Aurora configure TLS.

Done-when check: offline tests cover request building and response parsing for
both exchanges, including errors; a test asserts no token or email appears in
errors, logs, printed values or JSON; `make all` passed in a network namespace
with only loopback up; `staticcheck` passed.
