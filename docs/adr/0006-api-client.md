# ADR 0006 — Phase 6: API client

Status: done offline (2026-12-11); live check pending

## Context

With a session, three calls get us from a package name to download URLs:

1. **Details** — metadata and current version code.
2. **Acquire** — attach the free app to the account.
3. **Delivery** — temporary URLs for the base APK, split APKs and extra files.

## Decision

One internal transport that adds the shared headers and decodes the response
envelope. Three thin calls on top. The public API returns our own plain Go
structs, never generated protobuf types.

## Why

- Shared headers are where protocol changes land; one place to fix.
- Hiding protobuf types means a schema update does not break callers.

## Do

1. Build the transport: base URL, shared headers from session and profile,
   envelope decoding, HTTP status and API error mapping.
2. Implement Details. Return name, version name, version code, size, and
   whether the app is free.
3. Implement Acquire. Refuse early, before any request, if Details says the
   app is not free.
4. Implement Delivery for a given version code (default: latest). Return a
   list of files: kind (base, split, extra), name, URL, size, hash if given.
5. Typed errors: not found, not free, not available in region, not
   compatible with device, rate limited, session expired.
6. Retry only on rate-limit and 5xx, with backoff and a small cap. Honour
   `Retry-After`.

## Hints

- Reference: `gpapi/src/lib.rs`, search for the details, purchase and
  delivery functions, and the function that builds the common headers.
- Delivery can require cookies returned with the URLs. Carry them in the
  file descriptor for phase 7.
- "Incompatible device" usually means the profile, not the code. Say so in
  the error message.
- Save real responses (with secrets removed) as fixtures for offline tests.

## Done when

- Offline tests decode fixtures for all three calls and for each typed error.
- With `GPLAY_LIVE=1`, a known small free app returns at least one file URL.
- A paid app is refused with the "not free" error and no acquire request is sent.

## Outcome

Done offline on 2026-12-11. `make all` passes without network, and so does staticcheck. The live check is still pending because there is no throwaway account yet.

What was built:
- `internal/api` (extended):
  - HTTP 404 maps to `ErrNotFound` and 403 to `ErrForbidden`.
  - Retries cover only rate limits and 5xx. The default is 3 retries, with backoff of 1s, 2s and 4s. `Retry-After` is honoured, each wait is capped at 30s, and cancelling the context stops the retries.
  - Check-in calls keep 0 retries.
- `internal/play`: `Details`, `BulkDetails`, `Acquire` and `Delivery`. They return plain structs (`App`, `File`, `Delivery`, `Cookie`); no protobuf type leaves the package.
- Root package:
  - `NewClient(session, ClientOptions)` with `Details`, `BulkDetails`, `Acquire`, `Delivery`, and `Resolve` (details, then acquire, then delivery).
  - Type aliases, plus the errors `ErrNotFound`, `ErrNotFree`, `ErrRegion`, `ErrIncompatible`, `ErrNotOwned`, `ErrRemoved` and `ErrNoFiles`.

Protocol, as checked in the sources:
- Details is `GET /fdfe/details?doc=`. Bulk details is `POST /fdfe/bulkDetails` with `BulkDetailsRequest{docId, includeChildDocs=false}`. Both follow EFF gpapi.
- Acquire is `POST /fdfe/purchase?ot=&doc=&vc=` with an empty body, which returns `buyResponse.encodedDeliveryToken` (EFF `get_download_info`, Aurora `deliveryToken`).
  - Aurora also calls a separate `/fdfe/acquire` with an `AcquireRequest` message first. That message is not in our vendored proto (EFF eb423a3), and EFF works without it, so it was left out. Revisit if Play starts answering delivery status 3 for free apps.
- Delivery is `GET /fdfe/delivery?ot=&doc=&vc=&dtok=`. An empty token is left out of the query, as Aurora does.
- Delivery status mapping (Aurora AuthenticatedDeliveryApi at d6e46f04):
  - 1 means OK.
  - 2 means region blocked, mapped to `ErrRegion`.
  - 3 means not owned, mapped to `ErrNotOwned`.
  - 7 means removed, mapped to `ErrRemoved`.
  - 9 means incompatible device, mapped to `ErrIncompatible`. Its message points at the device profile.
  - Any other status is mapped to `ErrUnknownStatus`.
  - Status OK with no files gives `ErrNoFiles`.
  - HTTP 403 is also read as not owned.
- "Not free" means the first offer has `micros != 0`, or there is no offer at all. Both are refused before any request. `ot` comes from the offer's `offerType`, defaulting to 1 as in EFF.
- File naming:
  - `base.apk`, and `<split name>.apk` for splits (Aurora).
  - `main|patch.<vc>.<pkg>.obb` for OBB files, using the file's own version code or else the requested one (Aurora).
  - Dex metadata is saved as `base.dm`. This is my own choice so it pairs with `base.apk`; Aurora attaches it to the APK, and EFF uses `<pkg>.dm`.
- Hashes are decoded from base64 (standard or URL-safe, padded or not, as Aurora's decoder accepts) to lower-case hex. A malformed hash gives an empty string, so phase 7 skips that check instead of failing.
- `downloadAuthCookie` values are returned in `Delivery.Cookies` for phase 7.

Tests:
- Fixtures are hand-built protobuf replies served by `httptest`, because no real responses could be recorded without an account. Phase 7 or the first live run should save redacted real ones.
- Coverage includes details (fields, 404, empty payload), bulk details (order and missing entries), and a paid app refused with no purchase request sent (also checked through `Resolve`).
- Also covered: the purchase query, the full delivery file list with names, sizes, hashes and cookies, every delivery status and HTTP error, no secrets in errors, and the retry and backoff table.
- `TestLiveResolve` runs only with `GPLAY_LIVE=1`. It resolves a small free app (`GPLAY_FREE_APP`) and, if `GPLAY_PAID_APP` is set, checks that the paid app is refused.

Open:
- Live verification.
- Whether `/fdfe/acquire` is needed.
- Real fixtures.
