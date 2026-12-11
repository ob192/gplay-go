# ADR 0009 — Phase 9: Staying current

Status: done; live-checked 2026-12-11

## Context

Google changes this protocol without notice. Our plan is to notice quickly,
see what upstream changed, and apply the same change here.

## Decision

Three mechanisms:

1. **Canary** — a scheduled live run that downloads one small free app and
   fails loudly.
2. **Upstream watch** — a scheduled check of what changed in the vendored
   upstream files since the commit we recorded.
3. **Update runbook** — a written procedure for applying a change.

## Why

- Without a canary we learn about breakage from users.
- Diffing only the vendored files (proto, device properties, constants)
  catches most protocol changes with almost no noise.
- A runbook lets any model or person do the update the same way each time.

## Do

1. Canary: a CI job on a schedule, using a throwaway account from CI
   secrets. It runs login, details, download, verify. Keep it to one app and
   a low frequency.
2. Upstream watch: a script that compares the recorded upstream commit of
   each vendored file with upstream's current one and reports differences
   in the `.proto`, the device properties and the constants file.
3. Write `docs/UPDATING.md`:
   - symptom to likely cause table (auth rejected, check-in rejected,
     incompatible device, decode error);
   - steps: re-vendor file, regenerate, run offline tests, run canary;
   - where to look for early warnings (upstream issue trackers).
4. Add a `CHANGELOG.md` entry format that records the upstream commit each
   protocol fix came from.

## Hints

- The canary must not retry aggressively. One failure is a signal, not
  something to hammer through.
- Canary failures caused by the account (locked, needs sign-in) are
  different from protocol failures. Report them differently.
- `AuroraOSS/gplayapi` may be used here only as a signal: its release notes
  and issues. Fixes are still ported from the MIT sources, or worked out
  from observed behaviour if those lag.

## Done when

- The canary runs on schedule and a deliberately broken constant makes it fail.
- The upstream-watch script reports a diff when pointed at an older recorded commit.
- `docs/UPDATING.md` exists and was followed once as a dry run.

## Outcome

Done offline on 2026-12-11. `make all` passes without network, and so does staticcheck. The upstream watch was run live. The canary has not run against Google, because there is no throwaway account yet.

What was built:
- Upstream watch: `upstream.json` plus `tools/upstreamwatch`, scheduled weekly in `.github/workflows/upstream-watch.yml`.
  - It tracks 7 files:
    - vendored: the `.proto` and `device.properties` (EFF);
    - ported: `consts.rs` and `lib.rs` (EFF);
    - signal only: Aurora's v1 proto, `AuthenticatedDeliveryApi.kt` and `PlayEndpoints.kt` (GitLab).
  - For each file it compares the recorded last-changed commit with upstream's current one and prints a `diff -u`, truncated after 300 lines by default.
  - For vendored files it also checks that the local copy is byte-identical to the recorded upstream version (`DRIFT`).
  - Exit codes: 0 nothing changed, 1 changed or drifted, 2 error. `GITHUB_TOKEN` is used for the API rate limit.
- Canary: `tools/canary`, scheduled weekly in `.github/workflows/canary.yml` (Mondays, plus manual runs).
  - It does a fresh login with no session cache, so check-in is exercised, then details and a verified download of one small free app. The default app is `com.google.android.calculator`.
  - Retries are switched off (`Retries: -1`).
  - Classes: ACCOUNT (exit 10: bad or expired AAS token, browser sign-in, terms), PROTOCOL (11), TRANSIENT (12: rate limit, 5xx, network, timeout). Without secrets it reports SKIP and exits 0.
  - Output is one line, a GitHub `::error` annotation and a job-summary table, with no tokens.
  - The AAS token stays in memory and is never written to disk.
- `docs/UPDATING.md`: what to do for each canary class, a symptom-to-cause table pointing at `upstream.json` entries and code, the update steps, early-warning trackers, and the canary drill.
- `CHANGELOG.md`: an entry format with a required `Upstream: repo@commit path` line for protocol, profile and schema fixes, and a first entry recording every baseline.
- `README.md`: status updated, with links to the usage and update docs.

Checks against "Done when":
- **Upstream watch reports a diff for an older commit.** Checked live: with `device.properties` set to the older commit 9293702d, it reported CHANGED and DRIFT and printed the upstream diff (profile section renames), exit 1. The real manifest reports all `ok`, exit 0. Also covered offline with fake GitHub and GitLab APIs.
- **A deliberately broken constant makes the canary fail.** Done offline: `DFEClientID` was set to "am-android-broken". The canary's fake Google, which writes the expected protocol values out literally, rejected `/fdfe/uploadDeviceConfig`, and the canary reported `PROTOCOL at login`. The constant was then restored, checked with `cmp`, and the test passed again. A live drill and the first scheduled run need the throwaway account.
- **`docs/UPDATING.md` followed once as a dry run.** Done:
  - step 1: watch all `ok`;
  - step 2: both vendored SHA-256 values match their UPSTREAM.md, and `make generate` with the pinned tools gives byte-identical `GooglePlay.pb.go`;
  - steps 3 and 4: nothing to port;
  - step 5: offline `make all` green;
  - step 6: canary SKIP (no secrets);
  - step 7: the changelog baseline entry written.

Open:
- Add the CI secrets `GPLAY_EMAIL` and `GPLAY_AAS_TOKEN`, then run the canary workflow once by hand.
- The workflows have never run, because there is no git repository or remote yet.

### Live check (2026-12-11)

Done with a throwaway account:
- `gplay login` exchanged a fresh OAuth token for an AAS token, then completed check-in, device config upload, the auth token and TOC.
- `gplay details` and `gplay download` for `com.google.android.calculator` returned version code 85124331. The download gave three files that verified against their size and hash: the base APK, `config.arm64_v8a` and `config.xxhdpi`. Each is a valid APK with a manifest.
- `--output bundle` wrote a SAI `.apks` with stored entries, no data descriptors, and the metadata entry first.
- With `GPLAY_LIVE=1`, these tests pass: Login, AuthToken, Resolve and DownloadBundle. The two tests that need a fresh one-time OAuth token (`TestLiveAASToken`, `TestLiveCLI`) were skipped; the manual `gplay login` above exercised that path instead.
- The canary reports OK, exit 0.

This check found that the canary printed a duration of 0s on success, because a deferred assignment ran after the result had been returned. That is now fixed and the offline test covers it.
