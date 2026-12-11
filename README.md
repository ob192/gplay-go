# gplay-go

A Go library and small CLI that downloads free Android apps from Google Play
by speaking the same API the Play Store app uses.

All nine phases are implemented. They pass the offline tests and were
checked live against Google Play on 2026-12-11 (login, details, split and
`.apks` downloads, `GPLAY_LIVE=1` tests, canary).

- Using it: [docs/USAGE.md](docs/USAGE.md)
- When Google changes something: [docs/UPDATING.md](docs/UPDATING.md),
  [CHANGELOG.md](CHANGELOG.md), [upstream.json](upstream.json)

The decisions and the build plan follow. The code was written by a coding
model, one phase at a time.

## Read in this order

1. [docs/INSTRUCTIONS.md](docs/INSTRUCTIONS.md) — rules for the coding model. Read first, every session.
2. [docs/adr/0000-foundations.md](docs/adr/0000-foundations.md) — decisions that apply to every phase.
3. One phase ADR, in order. Do not start a phase before the previous one is done.

| Phase | ADR | Result |
|---|---|---|
| 1 | [0001-project-skeleton](docs/adr/0001-project-skeleton.md) | Empty module that builds, lints and tests |
| 2 | [0002-protobuf-types](docs/adr/0002-protobuf-types.md) | Generated Go types for Play messages |
| 3 | [0003-device-profiles](docs/adr/0003-device-profiles.md) | Device profiles loaded from a properties file |
| 4 | [0004-authentication](docs/adr/0004-authentication.md) | Tokens obtained and stored |
| 5 | [0005-checkin](docs/adr/0005-checkin.md) | Device registered, device ID obtained |
| 6 | [0006-api-client](docs/adr/0006-api-client.md) | Details, acquire and delivery calls |
| 7 | [0007-downloader](docs/adr/0007-downloader.md) | Files on disk, verified, bundled |
| 8 | [0008-cli](docs/adr/0008-cli.md) | `gplay` command |
| 9 | [0009-staying-current](docs/adr/0009-staying-current.md) | Canary and upstream-tracking routine |

## Open questions for the owner

- Go module path: decided, `github.com/ob192/gplay-go` (2026-12-11).

## Licence

GPL-3.0-or-later. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
