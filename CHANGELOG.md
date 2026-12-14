# Changelog

Newest first. Every protocol fix names where it came from, so the next update
can find its baseline.

## Entry format

```
## <version or date> — <short title>

- <what changed, in user terms>
  - Kind: protocol | profile | schema | feature | fix
  - Upstream: <repo>@<commit> <path>    (or: observed behaviour, <date>, <how>)
  - Symptom: <canary class and line, if a canary caught it>
  - upstream.json: <entries whose commit was bumped>
```

`Upstream` is required for protocol, profile and schema entries. Use the
commit that `tools/upstreamwatch` reported and that you set in `upstream.json`.

## Unreleased — module restructure

- Internal packages reorganised into modules with fixed dependencies,
  enforced by `architecture_test.go`. `internal/consts` is gone: each module
  keeps its protocol values in its own `protocol.go`; shared ones live in
  `internal/transport`. `Secret` moved to `internal/secret`. `checkin` and
  `play` call the API through an interface they define. No public API or
  protocol change.
  - Kind: fix
- Docs: the README holds usage; `docs/` is no longer tracked.
  - Kind: feature

## Unreleased — initial implementation

- First version: login (AAS and auth tokens), device check-in, details,
  acquire, delivery, verified and resumable downloads, SAI `.apks` bundles,
  the `gplay` CLI, the canary and the upstream watch.
  - Kind: feature
  - Upstream:
    - EFForg/rs-google-play@9bf2cc11b9f6150f33d013a5aecf4efdeb7b8c2e `googleplay-protobuf/protos/GooglePlay.proto` (vendored)
    - EFForg/rs-google-play@c52081b23c23e0f2b98697d840ade97434aba15e `gpapi/device.properties` (vendored)
    - EFForg/rs-google-play@a699d3f69b4d20a70a8657caf5ca0aaabb35fa02 `gpapi/src/consts.rs` (ported)
    - EFForg/rs-google-play@6cf98f6feda62d71d4ef236dd90c31a9e9862531 `gpapi/src/lib.rs` (ported)
    - AuroraOSS/gplayapi@d6e46f04c55088b5ec82e84b4358ca45653df84e delivery status codes, file naming and hash decoding (ported behaviour; GPL)
  - upstream.json: all entries recorded at the commits above
