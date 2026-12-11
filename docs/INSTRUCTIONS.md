# Instructions for the coding model

You write all the code. These documents tell you what to build and why.
They do not contain code on purpose.

## How to work

- Do one phase per session. Read ADR 0000, then that phase's ADR, then start.
- Each phase ADR has: Context, Decision, Why, Do, Hints, Done when.
  "Done when" is the acceptance test. Do not move on until it passes.
- At the end of a phase, append a short "Outcome" section to that ADR:
  what you built, what differed from the plan, what you could not verify.
- If a hint turns out wrong, trust what you observe, fix the ADR, and say so.
- If a decision in an ADR blocks you, stop and ask. Do not silently change it.

## Reference sources

This project is GPL-3.0-or-later (ADR 0000, amendment). Use these for
code-level reference:

- `EFForg/rs-google-play` (MIT; its `.proto` file is GPL) — the Play protocol
  (crate `gpapi`) and the `.proto` file.
- `EFForg/apkeep` (MIT) — how a CLI drives that library.
- `AuroraOSS/gplayapi` on GitLab (GPL-3.0-or-later) — the most current
  reference; check it first when the EFF code looks out of date.

Rules:

- Do not read whole repositories. Each phase names the file to look at.
  In large files, search for the named function and read only that.
- Port behaviour, not text. Write idiomatic Go; do not transliterate Rust.
- Take URLs, header names and constants from the reference. Never invent them.
- Keep upstream copyright and SPDX headers on any file you copy, and list
  it in `NOTICE` with its source commit.
- `UlyssesZh/google-play` and other forks of the old Go client are
  noncommercial-licensed, which is incompatible with the GPL. Do not open them.

## Safety rules

- Secrets (email, tokens, device IDs) never go into logs, errors, test
  fixtures or commits. Redact in debug output.
- Tests that hit Google run only when `GPLAY_LIVE=1` is set. Default test runs
  are offline and use recorded or hand-built fixtures.
- Live tests use a throwaway account supplied through environment variables.
- Out of scope, do not build: paid apps, licence or DRM circumvention,
  captcha solving, account pools, proxy rotation.
