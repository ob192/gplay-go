# ADR 0002 — Phase 2: Protobuf types

Status: done (2026-12-11)

## Context

Every Play request and response is a protobuf message. The schema is
undocumented; upstream maintains a reverse-engineered `.proto` file.

## Decision

Vendor upstream's `.proto` file unchanged and generate Go types from it.
Commit the generated code.

## Why

- The schema is the part that changes most. Keeping the file byte-identical
  to upstream means an update is "replace file, regenerate".
- Committing generated code lets users build without `protoc` installed.

## Do

1. Copy `googleplay-protobuf/protos/GooglePlay.proto` from `EFForg/rs-google-play`
   into a `proto/` folder. Record the upstream commit hash next to it.
2. Add the upstream licence notice to `NOTICE`.
3. Generate Go code into `internal/pb` with `protoc-gen-go`.
4. Wire generation into the `generate` task.
5. Add a test that builds one request message, marshals it, unmarshals it,
   and compares.

## Hints

- The file has no `go_package` option. Pass the mapping on the `protoc`
  command line (`--go_opt=M...`) instead of editing the file.
- The file is proto2 syntax. Expect pointer fields and getters; use the getters.
- Pin the `protoc` and plugin versions in the generate task.
- Do not hand-edit generated code.

## Done when

- `generate` reproduces the committed output with no diff.
- The round-trip test passes offline.
- The vendored `.proto` is byte-identical to the recorded upstream commit.

## Blocker (2026-12-11)

`googleplay-protobuf/protos/GooglePlay.proto` in `EFForg/rs-google-play`
(commit `eb423a3edfc653a1d533d4b7f6c9148d5bc144a8`, file last changed in `9bf2cc11b9`)
starts with:

- `SPDX-FileCopyrightText: 2020-2023 Aurora OSS`
- `SPDX-FileCopyrightText: 2023-2024 The Calyx Institute`
- `SPDX-License-Identifier: GPL-3.0-or-later`

Its README says it is sourced from `AuroraOSS/gplayapi` with a small patch.
The crate around it is labelled MIT, but the file itself is GPL. Vendoring it
and generating Go code from it would conflict with ADR 0000 decisions 3 and 4.

Resolved the same day: the owner chose to make the project GPL-3.0-or-later.
ADR 0000 was amended and the phase went ahead as planned.

## Outcome

Built:

- `proto/GooglePlay.proto`, byte-identical to EFF commit `eb423a3`; source,
  SHA-256 and licence recorded in `proto/UPSTREAM.md` and `NOTICE`.
- `internal/pb/GooglePlay.pb.go` (300 Go types), generated with protoc v37.0 and
  protoc-gen-go v1.36.12. Runtime dependency `google.golang.org/protobuf v1.36.12`
  (needs Go 1.23, matching `go.mod`).
- `scripts/install-tools.sh` installs the pinned tools into `.tools/` (git-ignored)
  and checks protoc's published SHA-256. `scripts/protogen.sh` runs protoc with an
  `M` mapping, so the `.proto` stays unedited. `make generate` calls it through a
  `go:generate` line in `internal/pb/doc.go`.
- `internal/pb/pb_test.go`: a check-in request round trip (nested message,
  repeated fields, unset proto2 field), plus a hand-encoded wire-bytes test
  that pins two field numbers.
- CI job `generated`: installs the tools, regenerates, fails on any diff.

Differed from plan:

- Licence blocker, see above. The project is now GPL-3.0-or-later.
- `install-tools.sh` only has a pinned protoc digest for Linux x86-64; other
  platforms get a clear error until a digest is added.

Worth knowing for later phases:

- The schema declares no protobuf package, so messages register under bare
  global names. Linking another copy of the same schema into one binary would
  conflict. Noted in `internal/pb/doc.go`.
- Aurora's `v1` schema is newer than the EFF copy (more delivery fields, some
  renames). Not adopted now; see `proto/UPSTREAM.md`. Phase 6 should check
  whether the delivery response needs the newer fields.

Not verified:

- The CI `generated` job has not run (no git remote yet).

Done-when check: `make generate` reproduced the committed file byte for byte;
the vendored file matched upstream with `cmp`; `make all` passed with the network
removed (`unshare -rn`); `staticcheck` passed.
