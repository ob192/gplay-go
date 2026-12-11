# ADR 0003 — Phase 3: Device profiles

Status: done (2026-12-11)

## Context

Play decides which build to serve (architecture, screen density, SDK level)
from the device the client claims to be. Upstream ships a large properties
file with many named device profiles.

## Decision

A `Profile` type loaded from a properties file. Embed upstream's file as the
default set; allow the caller to supply their own file. Locale and timezone
are separate options, not part of the profile.

## Why

- Profiles break and age more often than code. Keeping them as data means a
  fix needs no code change.
- A user-supplied file lets someone use a profile exported from a real device.

## Do

1. Vendor `gpapi/device.properties` from `EFForg/rs-google-play`; record the
   commit hash; add attribution to `NOTICE`.
2. Write a parser: named sections, `key = value` lines, comma-separated lists.
3. Define `Profile` with typed fields for what later phases need.
4. Provide lookup by name, a default profile, and load-from-path.
5. Embed the vendored file with `go:embed`.
6. Validate on load: fail with a clear error naming the missing key.

## Hints

- Upstream compiles the file to a binary at build time (`gpapi/build.rs`).
  We do not need that; parse the text at startup.
- For which keys matter and how they map to protobuf fields, read
  `gpapi/src/snippets/device_properties.rs` only.
- Upstream's default profile name is in the apkeep Google Play usage doc.
  Use the same default.
- Do not build the check-in or device-config messages here; that is phase 5.

## Done when

- Every profile in the vendored file parses and validates (table test).
- Loading a custom file works; a file with a missing key gives a useful error.
- All tests are offline.

## Outcome

Built (`internal/device`):

- `data/device.properties`, byte-identical to EFF commit `eb423a3` (23 profiles),
  embedded with `go:embed`. Source and SHA-256 in `data/UPSTREAM.md`; listed in `NOTICE`.
  It is GPL-3.0-or-later (Aurora OSS, The Calyx Institute), which is fine since ADR 0000's amendment.
- `parse.go`: sections plus Java-properties lines. Handles `=` or `:` separators with
  optional spaces, `#`/`!` comments, `\:` `\=` `\\` `\t` `\uXXXX` escapes, line
  continuations, a leading byte-order mark, and long lines (up to 4 MiB).
  Malformed input returns `*SyntaxError` with the line number.
- `profile.go`: `Profile` with typed `Build` and `Screen` groups, version fields,
  operator fields, and the lists (`GLExtensions`, `SharedLibraries`, `Features`,
  `Locales`, `Platforms`). `Raw` keeps every key as read, so later phases can
  reach keys without a typed field (e.g. `TotalMemoryBytes`).
- Validation: `RequiredKeys` must be present and non-empty (`*MissingKeyError`,
  naming the key); typed values must parse (`*InvalidValueError`); SDK must be
  positive; `Platforms` must have at least one entry.
- `set.go`: `Parse`, `LoadFile`, `Embedded()` (parsed once), `Default()`
  (`DefaultName = "px_9a"`, apkeep's default), `Set.Get` (wraps `ErrUnknownProfile`
  and lists valid names), `Names`, `Len`. `Get` returns a deep copy.
- `device_test.go`: every embedded profile parses and validates (table test);
  the default profile's values are pinned; custom-file loading; each required
  key's missing-key error; invalid values; syntax errors; escapes; copy independence.

Differed from plan:

- `Vending.version` and `Vending.versionString` are optional, not required.
  Upstream ships `rm_5i` with `Vending.version=0` and an empty version string,
  and upstream's code defaults both. Phase 4 and 6 must supply a fallback when
  they are zero or empty; look at what upstream sends in that case.
- Upstream reads `Features` twice (system features and device features with
  value 0). The profile holds it once; phase 5 builds both protobuf fields from it.
- `TimeZone` is kept on the profile as a fallback only; per the decision, the
  session options set locale and timezone.

Not verified:

- No profile has been sent to Google yet; that is phase 5's live test.
- Only upstream's file was parsed. A real Aurora Store export was not tried.

Done-when check: the table test covers all 23 embedded profiles; custom file and
missing-key errors are tested; `make all` passed with the network removed
(`unshare -rn`); `staticcheck` and `go vet` passed.
