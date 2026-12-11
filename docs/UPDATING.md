# Updating when Google changes the protocol

Google changes the Play API without notice. This project notices through two
weekly jobs and fixes things by following upstream, the same way every time.

| Job | What it tells you |
|---|---|
| `upstream-watch` (`go run ./tools/upstreamwatch`) | an upstream file in [`upstream.json`](../upstream.json) changed since we last synced, with the diff |
| `canary` (`go run ./tools/canary`) | whether login, details and a verified download still work with a throwaway account |

## 1. Read the canary result

The canary prints one line and a GitHub annotation. Act by class:

| Class (exit) | Meaning | Do |
|---|---|---|
| `ACCOUNT` (10) | the throwaway account needs attention: AAS token rejected, browser sign-in needed, terms not accepted | Not a code problem. Sign the account in once in a browser, get a new OAuth token, `gplay login`, and put the new AAS token into the `GPLAY_AAS_TOKEN` secret. |
| `TRANSIENT` (12) | rate limit, 5xx, network, timeout | Rerun later (Actions, "Run workflow"). Act only if it repeats. The canary never retries by design. |
| `PROTOCOL` (11) | Google answered, but not as the code expects | Continue below. |
| `SKIP` (0) | secrets not set | Configure `GPLAY_EMAIL` and `GPLAY_AAS_TOKEN`. |

## 2. Symptom to likely cause

The canary line names the step (`login`, `details`, `download`) and the error.

| Symptom | Likely cause | Where to look |
|---|---|---|
| `check-in:` error, or `upload device config:` 400 | check-in message or device profile no longer accepted | `proto`, `device-properties` entries; `internal/checkin/messages.go` |
| `auth token:` `BadAuthentication` right after a fresh AAS token | `/auth` parameters changed (client signature, Play Services version, service) | `constants` entry (`consts.rs`); `internal/consts`, `internal/auth/exchange.go` |
| `session not accepted` (401) right after a fresh login | auth token not accepted for the device, or a new required header | `client-logic` (`lib.rs` default headers); `internal/api/api.go` `Headers` |
| `toc returned no DFE cookie`, or terms asked for again | toc response shape changed | `proto` (`TocResponse`) |
| `bad response ... reply is not a ResponseWrapper`, decode errors | schema changed | `proto`, then compare with `aurora-proto` |
| `not compatible with the device profile` for the canary app | profile outdated (SDK level, Play Store version) | `device-properties`; try another `GPLAY_DEVICE` first |
| delivery `unknown delivery status N`, `no files` | delivery flow changed (for example a new acquire step) | `aurora-delivery`, ADR 0006 Outcome (the skipped `/fdfe/acquire`) |
| `size mismatch`, `hash mismatch`, download `403` on fresh URLs | download host wants new cookies, headers or hash encoding | `aurora-delivery`; `internal/download`, `internal/play.hashHex` |

## 3. Apply the change

1. **Find what changed upstream.**
   ```bash
   go run ./tools/upstreamwatch
   ```
   `CHANGED` lines carry a diff. `DRIFT` means a vendored file no longer
   matches its recorded upstream version; fix that first.
   `signal` entries (Aurora) are a hint only: read their diff, release notes
   and issues, but port fixes from the EFF sources (MIT code; the `.proto` and
   device profiles are GPL-3.0-or-later like this project). If EFF lags, work
   the fix out from observed behaviour and say so in the changelog.
2. **Re-vendor** a vendored file byte for byte from the new upstream commit:
   - `proto/GooglePlay.proto`: download it at the new commit, update
     `proto/UPSTREAM.md` (commit, SHA-256), then `make generate`.
   - `internal/device/data/device.properties`: same, update
     `internal/device/data/UPSTREAM.md`.
   - Check: `sha256sum` matches the value you wrote down.
3. **Port** changes to ported files by hand (`internal/consts`, `internal/*`).
   Change values only from what upstream shows; never invent one.
4. **Record the sync**: set each entry's `commit` in `upstream.json` to the
   commit the watch reported, and rerun the watch until it prints only `ok`.
5. **Offline tests**: `make all` (and without network:
   `unshare -rn sh -c 'ip link set lo up && make all'`). Update fixtures only
   where the protocol really changed.
6. **Live check**: run the canary locally with the throwaway account
   (`GPLAY_EMAIL=... GPLAY_AAS_TOKEN=... go run ./tools/canary`), or trigger
   the `canary` workflow after merging.
7. **Changelog**: add an entry in the format in [`CHANGELOG.md`](../CHANGELOG.md),
   naming the upstream commit the fix came from.

## Early warnings

Check these when the canary turns red, or monthly:

- EFF: <https://github.com/EFForg/rs-google-play/issues> and
  <https://github.com/EFForg/apkeep/issues> (users report breakage there first).
- Aurora (signal only): <https://gitlab.com/AuroraOSS/gplayapi/-/issues> and
  <https://gitlab.com/AuroraOSS/gplayapi/-/releases>, plus Aurora Store's
  release notes.

## Canary drill

To check the canary still catches breakage, break a constant and watch it fail:

```bash
cp internal/consts/consts.go /tmp/consts.go.bak
sed -i 's/"am-android-google"/"am-android-broken"/' internal/consts/consts.go
go test -count=1 -run TestCanaryOK ./tools/canary   # must FAIL with class PROTOCOL
cp /tmp/consts.go.bak internal/consts/consts.go
go test -count=1 -run TestCanaryOK ./tools/canary   # passes again
```

The fake Google in `tools/canary/main_test.go` writes the expected protocol
values out literally, so a wrong constant is rejected just as Google would
reject it. A live drill does the same with `go run ./tools/canary` and real
secrets. Do it rarely: it is one more check-in against the account.
