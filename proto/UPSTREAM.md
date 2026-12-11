# Upstream source of GooglePlay.proto

Keep `GooglePlay.proto` byte-identical to this source. To update, replace the
file, change the commit and SHA-256 below, run `make generate`, then `make all`.

| Field | Value |
|---|---|
| Project | https://github.com/EFForg/rs-google-play |
| Path | `googleplay-protobuf/protos/GooglePlay.proto` |
| Commit | `eb423a3edfc653a1d533d4b7f6c9148d5bc144a8` (repository head, 2026-12-11) |
| File last changed upstream | `9bf2cc11b9f6150f33d013a5aecf4efdeb7b8c2e` (2025-11-18) |
| SHA-256 | `76b9c3ec6c01c91eaa3a71e38b1eef6160688db28cea3164a78f59a0179ac9b3` |
| Licence | GPL-3.0-or-later (SPDX header in the file) |
| Copyright | 2020-2023 Aurora OSS; 2023-2024 The Calyx Institute |

The EFF copy is Aurora's `GooglePlay.proto` plus a `DexMetadata` patch
(see the upstream `protos/README.md`).

## Newer schema upstream

`AuroraOSS/gplayapi` now keeps its schema in `lib/src/main/proto/v1/GooglePlay.proto`
plus a separate `v2/` set. At Aurora commit `d6e46f04c55088b5ec82e84b4358ca45653df84e`
its `v1` file is ahead of this one: delivery data gained fields such as
`servedVersionCode`, `md5`, `incrementalSignature` and
`alternateCompressedAppData`, and some messages were renamed or removed
(for example `DexMetadata` became `DexMetadataData`). Switching to it changes
generated type names; decide when a delivery change requires it (ADR 0009).
