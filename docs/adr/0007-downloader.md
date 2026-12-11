# ADR 0007 — Phase 7: Downloader

Status: done offline (2026-12-11); live check pending

## Context

Delivery returns one or more files. Modern apps are often a base APK plus
split APKs, which only install together.

## Decision

A downloader that takes the file list from phase 6 and writes verified files
to a directory. Optional step: bundle base + splits into a single archive.

Output modes:

- `files` (default) — each file as delivered.
- `bundle` — one archive containing base and splits.

## Why

- Keeping raw files as the default loses nothing and is easiest to verify.
- Bundling is a convenience for installing; it is a pure local step.

## Do

1. Download to a temporary name, then rename on success.
2. Verify size always; verify hash when delivery provides one.
3. Resume partial downloads with HTTP range requests.
4. Download files of one app in parallel with a small fixed limit.
5. Accept a `context.Context`; cancelling stops cleanly and leaves no
   half-renamed files.
6. Report progress through a callback, not by printing.
7. Implement `bundle`: a zip of base and splits with a small manifest.
8. Deterministic file names: package, version code, split name.

## Hints

- Reference for naming and the split/extra-file handling:
  `src/download_sources/google_play.rs` in `EFForg/apkeep`, and the download
  function in `gpapi/src/lib.rs`.
- Delivery URLs expire. If a download fails with an auth-style status,
  request delivery again once, then fail.
- Pick one existing bundle convention (APKS or XAPK) and follow its manifest
  format exactly; note the choice in the Outcome section.
- Never modify or re-sign an APK. Bundling only wraps the original bytes.

## Done when

- Offline tests against a local HTTP test server cover: success, resume,
  size mismatch, hash mismatch, cancel, expired URL.
- With `GPLAY_LIVE=1`, a split-APK app downloads, verifies, and bundles.
- Each APK inside the bundle is byte-identical to the downloaded file.

## Outcome

Done offline on 2026-12-11. `make all` passes without network, and so does staticcheck. The live check is still pending because there is no throwaway account yet.

What was built:
- `internal/download`: `Fetch(ctx, dir, items, opts)`.
  - Each file is written to `<name>.part`, then synced and renamed. A parallel limit applies (default 3).
  - Partial files resume with `Range: bytes=N-`. The existing `.part` is re-hashed first, so the final check covers the whole file. If the server ignores the range (answers 200), the download starts over. A wrong `Content-Range` start is refused.
  - Size is always checked. One extra byte is read so an oversized body is caught. The hash is checked when Play gives one: SHA-256 if present, else SHA-1.
  - On a size or hash failure the `.part` is deleted, so a bad file is never resumed.
  - On cancel the `.part` is kept for resume, and no final file appears.
  - HTTP 401, 403 or 410 gives `ErrExpired`. Other statuses give `ErrHTTP`. Errors never include the URL.
  - Files already in place are re-verified and skipped, which makes a retry cheap.
  - Server-supplied names are checked to be bare file names (`SafeName`). Anything with a separator, `..` or a NUL byte is refused.
  - Progress goes to a callback, and calls never overlap. `downloadAuthCookie` values are sent as cookies.
- `internal/bundle`: `WriteAPKS` (see the bundle format below).
- Root package: `Client.Download(ctx, pkg, versionCode, DownloadOptions)` returns a `DownloadResult` listing the directory, the files, the bundle path and whether URLs had to be fetched again.
  - On `ErrExpired` it runs acquire and delivery once more, then fetches again. Files that already finished are kept. A second expiry is returned as an error.

Naming follows apkeep (`gpapi` `download()`), inside `<Dir>/<package>-<versionCode>/`:
- `<pkg>.apk` for the base.
- `<pkg>.<split>.apk` for splits.
- OBB files keep the delivered name `main|patch.<vc>.<pkg>.obb`.
- `<pkg>.dm` for dex metadata.
- OBB and `.dm` files are opt-in (`IncludeExtras`, `IncludeDexMetadata`), as in apkeep.

Bundle format: SAI `.apks` (github.com/Aefyr/SAI, GPL-3.0, commit 55505d23), following `ApksSingleBackupTaskExecutor` and `SaiExportedAppMeta2`.
- Every zip entry is STORED, with the CRC and sizes in the local header and no data descriptor.
- `meta.sai_v2.json` comes first, with the fields `meta_version`=2, `package`, `label`, `version_name`, `version_code`, `export_timestamp` (milliseconds), `backup_components`=[{type:"apk_files", size}] and `split_apk`. Unknown `min_sdk` and `target_sdk` are omitted, as Gson omits nulls.
- The APKs follow under Android's install names, `base.apk` and `split_<name>.apk`.
- SAI's v1 meta and icon are not written, because SAI's reader needs neither.
- Why SAI rather than XAPK: SAI's format is defined in open-source code, so it can be followed exactly. XAPK has no published spec.
- Output for the same inputs and clock is byte-identical. APK bytes are copied unchanged; nothing is modified or re-signed.

Tests against local `httptest` servers:
- success (with parallel limit, cookies and progress), skipping files that are already done;
- resume, both with range support and with the range ignored;
- size mismatch (short and long), hash mismatch (SHA-256 and SHA-1);
- cancel (`.part` kept, no final file), expired URL (401, 403, 410, with no URL in errors), unsafe names;
- bundle entries, meta fields, STORED with no descriptor, byte-identical APKs, determinism;
- end to end: files plus bundle, defaults skip extras, expired URLs fetched again once, giving up on a second expiry.

`TestLiveDownloadBundle` runs only with `GPLAY_LIVE=1`. It downloads a split-APK app (`GPLAY_SPLIT_APP`), bundles it, and checks that the bundled `base.apk` is byte-identical to the downloaded one.

Open:
- Live verification.
- Whether Play's download host needs any header besides the cookies. EFF sends none.
- A file with unknown size and no hash cannot be re-verified, so a rerun downloads it again.
