# ADR 0001 — Phase 1: Project skeleton

Status: done (2026-12-11)

## Context

Nothing exists yet. Later phases need a fixed layout to drop code into.

## Decision

One Go module. Public API in the root package; everything else under `internal/`.

Planned layout (create folders as phases need them, not all now):

- root package — the public `Client` type and options
- `internal/consts` — URLs, headers, version strings
- `internal/pb` — generated protobuf types
- `internal/device` — device profiles
- `internal/auth` — token exchange
- `internal/checkin` — device registration
- `internal/play` — details, acquire, delivery
- `internal/download` — file fetching and bundling
- `cmd/gplay` — CLI

## Why

- `internal/` lets us reshape packages freely while the public surface stays small.
- One package per upstream concern (ADR 0000, decision 6).

## Do

1. Init the module (path placeholder: `github.com/OWNER/gplay-go`; ask the owner).
2. Add `.gitignore`, MIT `LICENSE`, a `NOTICE` file for upstream attributions.
3. Add a `Makefile` or `Taskfile` with: build, test, lint, generate.
4. Configure `golangci-lint` with a modest rule set.
5. Add a CI workflow that runs build, lint and offline tests.
6. Add one trivial test so the pipeline is proven.

## Hints

- Target the current stable Go release; state it in `go.mod`.
- Keep dependencies minimal. Standard library `net/http` and `log/slog` are enough to start.
- Do not create empty packages for later phases.

## Done when

- `build`, `lint` and `test` pass locally with no network.
- CI config exists and mirrors those three commands.

## Outcome

Built:

- Module `github.com/OWNER/gplay-go` (placeholder kept; owner has not chosen a path yet).
- `LICENSE` (MIT at the time; replaced by GPL-3.0-or-later in phase 2, see ADR 0000 amendment), `NOTICE` (empty attribution list), `.gitignore`
  (also ignores token, session and download folders).
- `Makefile` with `build`, `test`, `test-live`, `lint`, `generate`, `tidy`, `clean`.
  It sets `GOTOOLCHAIN=local` so nothing is downloaded implicitly.
- `.golangci.yml` (v2 format): errcheck, govet, ineffassign, staticcheck, unused, misspell,
  bodyclose, noctx, errorlint, gosec; gofmt and goimports; `internal/pb` excluded for phase 2.
- `.github/workflows/ci.yml`: build, golangci-lint, offline tests with `-race`.
- Root package `gplay` with `Version` and one test.

Differed from plan:

- `go.mod` says `go 1.23`, the toolchain installed here (1.23.2), not the newest stable release.
  A newer directive would make Go try to download a toolchain. Raise it when the machine's Go is upgraded.
- `golangci-lint` is not installed locally. `make lint` falls back to `go vet` plus a gofmt check;
  `staticcheck` was also run by hand and passed.

Not verified:

- `.golangci.yml` and the CI workflow have not been executed (no golangci-lint locally, no git remote).
  The first CI run is their test. If golangci-lint rejects a linter name, remove it rather than pin an old version.
- No git repository was created.

Done-when check: `make all` (lint fallback, test, build) passed with the network namespace removed (`unshare -rn`).
