# ADR 0000 — Foundations

Status: accepted (2026-12-11), amended 2026-12-11 (licence changed to GPL, see Amendment)

## Context

Google Play has no public download API. Existing clients emulate an Android
device against the Play Store's internal API (HTTPS + protobuf). We want our
own Go implementation that we control and can keep current.

Licences checked on 2026-12-11:

| Project | Licence | Use |
|---|---|---|
| EFForg/rs-google-play (`gpapi`) | MIT | Porting reference |
| EFForg/apkeep | MIT | Porting reference |
| AuroraOSS/gplayapi | GPL-3.0-or-later | Change signal only, no code |
| UlyssesZh/google-play (Go fork) | PolyForm Noncommercial | Do not use |

## Decisions

1. **Language: Go.** Single binary, good HTTP and protobuf support, simple concurrency.
2. **Library first, CLI second.** The library is the product; the CLI is a thin wrapper.
3. **Port from the EFF (MIT) and Aurora (GPL) sources.** Both are compatible with our GPL licence.
4. **Licence: GPL-3.0-or-later**, with upstream copyright notices kept for anything
   derived (the `.proto` file, the device properties file).
5. **Scope: free apps, one account, one device profile per run.**
6. **Mirror upstream's structure** (auth, check-in, device profile, details,
   acquire, delivery). An upstream fix should map to one package here.
7. **Protocol facts live in one place.** URLs, headers and version strings sit
   in a single constants file so a protocol change is a small diff.

## Why

- Decisions 3 and 4: the Play `.proto` schema every client depends on is
  GPL-3.0-or-later, so GPL is the licence that lets us use it unchanged. Running
  the library on our own servers is not distribution, so a server-side product
  does not have to publish its code; distributing the CLI binary does.
- Decisions 6 and 7 are what make "track upstream and port the fix" cheap.
- Decision 5 keeps the first version small and avoids anything that looks
  like evading Google's limits.

## Consequences

- We lag upstream by days when Google changes the protocol.
- Google's terms forbid non-official clients; accounts can be limited or
  banned. Use throwaway accounts.
- Redistributing downloaded APKs is a separate legal question and is not
  covered by this project.

## Amendment (2026-12-11): licence changed from MIT to GPL-3.0-or-later

Found in phase 2: `GooglePlay.proto` in `EFForg/rs-google-play` carries a
GPL-3.0-or-later header (Aurora OSS, The Calyx Institute); the EFF copied it from
`AuroraOSS/gplayapi`. The EFF crate's MIT label does not cover that file.
The owner chose to make this project GPL-3.0-or-later rather than write an
independent schema. Consequences:

- `AuroraOSS/gplayapi` is now an allowed code reference, not only a change signal.
- `UlyssesZh/google-play` stays excluded: its licence is noncommercial, which is
  incompatible with the GPL.
- The licence table above is unchanged as a record of what was checked.
