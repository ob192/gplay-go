# gplay-go

A Go library and small CLI that download **free** Android apps from Google
Play by speaking the same API the Play Store app uses. Paid apps are refused
before any purchase request is sent.

Use a throwaway Google account. Google can lock accounts that behave like a
device it does not recognise.

- [Install](#install)
- [Command line](#command-line)
- [Library](#library)
- [Project layout](#project-layout)
- [Maintenance](#maintenance)

## Install

```bash
make build        # writes bin/gplay
```

or `go install ./cmd/gplay` from a checkout.

## Command line

### 1. Get a one-time OAuth token

The token comes from Google's embedded sign-in page:

1. Open <https://accounts.google.com/EmbeddedSetup> in a desktop browser.
2. Open the developer tools on the **Network** tab.
3. Sign in. If the Google Terms of Service appear, click **I agree** (it can
   take a moment).
4. Select the last request to `accounts.google.com`, open its **Cookies**
   tab, and find the response cookie `oauth_token`.
5. Copy its value. It starts with `oauth2_4/`.

The token works **once**. `gplay login` exchanges it for a long-lived AAS
token and stores that instead.

### 2. Log in

The token is read from `GPLAY_OAUTH_TOKEN` or from stdin, never from a flag,
so it does not end up in your shell history.

```bash
gplay login --email you@example.com
# paste the oauth2_4/... token, press Enter
```

`login` saves the AAS token to `tokens.json` (mode 0600) in the state
directory, registers the emulated device (check-in) and caches the session in
`session.json`. Later commands reuse that device and only refresh the
short-lived auth token when needed.

If Google asks for its Play Store terms, the command stops with exit code 5.
Rerun with `--accept-tos` only if the account owner agrees to those terms.

If you already have an auth token (`ya29....`), for example from a token
dispenser, skip `login`:

```bash
GPLAY_EMAIL=you@example.com GPLAY_AUTH_TOKEN='ya29....' gplay details org.example.app
```

### 3. Details

```bash
gplay details org.example.app
gplay details --json org.example.app
```

Shows the title, developer, version name and code, size, whether the app is
free, and its split names.

### 4. Download

```bash
gplay download --dir out org.example.app
gplay download --dir out --output bundle --json org.example.app
gplay download --dir out --version-code 12345 --extras org.example.app
```

Files go to `out/<package>-<versionCode>/`:

| File | What |
|---|---|
| `<package>.apk` | base APK |
| `<package>.<split>.apk` | split APKs (all must be installed together) |
| `main.<vc>.<package>.obb`, `patch.<vc>.<package>.obb` | expansion files, with `--extras` |
| `<package>.dm` | dex metadata, with `--dex-metadata` |

Every file is checked against its size, and its hash when Google gives one,
before it is renamed into place. An interrupted download resumes on the next
run; complete files are not downloaded again.

`--output bundle` also writes `out/<package>-<versionCode>.apks`, a
[SAI](https://github.com/Aefyr/SAI)-format archive holding the original
`base.apk` and `split_*.apk` bytes. Install it with SAI, or unzip it and run
`adb install-multiple *.apk`. APKs are never modified or re-signed.

Data (file lists, JSON) goes to stdout; progress and messages go to stderr.

### Flags

Every command takes these flags:

| Flag | Default | Meaning |
|---|---|---|
| `--email` | `$GPLAY_EMAIL`, else the email in the token store | account |
| `--state-dir` | `$GPLAY_STATE_DIR`, else `<user config dir>/gplay` | where `tokens.json` and `session.json` live |
| `--device` | `px_9a` | device profile (see `internal/device/data/device.properties`) |
| `--device-file` | built-in profiles | a `device.properties` file to use instead, e.g. one exported from Aurora Store |
| `--locale` | `en_US` | locale |
| `--timezone` | `UTC` | timezone |
| `--accept-tos` | off | accept the Google Play terms if asked |

`details` also takes `--json`. `download` also takes `--dir`, `--output`
(`files` or `bundle`), `--version-code`, `--extras`, `--dex-metadata`,
`--parallel` and `--json`. Run `gplay <command> -h` for the full list.

Changing `--device`, `--locale`, `--timezone` or the account registers a new
device. The cached session is reused only when all of them match.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | other error (network, disk, region-locked, incompatible device, ...) |
| 2 | bad usage |
| 3 | app not found |
| 4 | app is not free |
| 5 | authentication: no or expired token, browser sign-in needed, session rejected, terms not accepted |
| 6 | rate limited by Google |

### Troubleshooting

- **"not compatible with the device profile"**: try another `--device`. The
  app is probably limited to certain hardware or Android versions.
- **"not available in this account's region"**: changing locale and timezone
  does not change the account's region.
- **Exit code 5 with "token expired"**: get a new OAuth token and run
  `gplay login` again.

## Library

```go
import "github.com/ob192/gplay-go"

ctx := context.Background()
tokens := gplay.FileTokenStore{Path: "state/tokens.json"}

// Once, with a fresh OAuth token:
err := gplay.ExchangeOAuthToken(ctx, "you@example.com", gplay.NewSecret(oauthToken), tokens, nil)

// Every run:
sess, err := gplay.Login(ctx, gplay.LoginOptions{
	Tokens:   tokens,
	Sessions: gplay.FileSessionStore{Path: "state/session.json"},
})
client, err := gplay.NewClient(sess, gplay.ClientOptions{})

app, err := client.Details(ctx, "org.example.app")
res, err := client.Download(ctx, "org.example.app", 0, gplay.DownloadOptions{
	Dir:    "out",
	Output: gplay.OutputBundle,
})
```

Errors are matched with `errors.Is`: `gplay.ErrNotFound`, `ErrNotFree`,
`ErrTokenExpired`, `ErrTermsRequired`, `ErrAPIRateLimited` and others listed
in `go doc github.com/ob192/gplay-go`. Tokens are `gplay.Secret` values and
print redacted.

## Project layout

The package `gplay` (repository root) is the only public API. Behind it, each
directory under `internal/` is a module with one job, a small exported API,
and a fixed list of modules it may import. `architecture_test.go` holds that
list and fails the build if a module imports anything else.

```
cmd/gplay            CLI                      → gplay only
tools/canary         weekly live check        → gplay only
tools/upstreamwatch  upstream change watch    → nothing internal

gplay (root)         public facade: Login, Client, Download

internal/checkin     device check-in, TOC     → api, session, device, pb, secret, transport
internal/play        details, acquire, delivery → api, session, pb
internal/api         /fdfe/ requests, headers, retries → session, device, pb, transport
internal/auth        OAuth → AAS → auth token, token store → secret, device, securefile, transport
internal/session     logged-in state + cache  → secret, device, securefile

internal/transport   host, HTTP client, shared header values   (leaf)
internal/device      device profiles                           (leaf)
internal/secret      redacting token wrapper                   (leaf)
internal/securefile  0600 JSON files                           (leaf)
internal/pb          generated protobuf types                  (leaf)
internal/download    verified, resumable file fetch            (leaf)
internal/bundle      SAI .apks archive                         (leaf)
```

Modules talk through their exported functions and types only. `checkin` and
`play` depend on a small `API` interface they define themselves, which
`*api.Client` satisfies, so they can be tested with a fake. Each module keeps
its own protocol values in `protocol.go` next to the code that sends them.

```bash
make all          # lint, offline tests, build
make test-live    # tests against Google; needs a throwaway account in env vars
```

## Maintenance

Google changes the Play API without notice. Two weekly GitHub Actions jobs
watch for that:

- `go run ./tools/upstreamwatch` reports when an upstream file listed in
  [upstream.json](upstream.json) changed since the last sync, with the diff.
- `go run ./tools/canary` logs in, fetches details and downloads one app with
  a throwaway account (`GPLAY_EMAIL`, `GPLAY_AAS_TOKEN` secrets). It prints a
  class: `ACCOUNT` (refresh the account's token, not a code problem),
  `TRANSIENT` (rerun later), or `PROTOCOL` (Google answered unexpectedly).

On `PROTOCOL`, run `upstreamwatch`, port the upstream change into the module
that owns it (usually a `protocol.go`), update the `commit` in
`upstream.json`, and run `make all`. Changes are recorded in
[CHANGELOG.md](CHANGELOG.md).

## Licence

GPL-3.0-or-later. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
