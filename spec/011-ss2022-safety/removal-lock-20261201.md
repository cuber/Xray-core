# UDP Removal Callback Lock Boundary

Date: 2026-12-01. Found while qualifying Core028 C3/C4 on the current fork
line, starting from `65cc13ba4e9f502943de8872d6ceab5cf524efd3`.
This is a local candidate fix, not a production deployment or release claim.

## Failure And Repair

`MultiUserInbound.RemoveUser` held its inbound authorization mutex while calling
each selected UDP session's `Close`. `shut` correctly released the session mutex
before interrupting the link, but that callback still ran under the outer inbound
mutex. A slow interrupt therefore blocked another user's `decodeUDPPacket` and
made unrelated UDP authentication wait for the removed user's cleanup.

The repair revokes the user and collects only that exact admitted account's
session pointers under the existing inbound mutex, then releases the mutex before
calling `Close`. It introduces no lock, user-history cache, account-repair logic
or TCP revocation policy. New authorization can no longer select the removed
account. A concurrent replacement's sessions are not selected by raw-name reuse.
Old session objects continue to own their closing callback and children until
both complete, as required by Core028 C4.

## Executed Regression

`proxy/shadowsocks_2022.TestUserRouteQualificationSS2AutomaticRemovalObligation`
uses real packet encoding/authentication, real `EnsureLink`, an owned child and
an interrupt callback held by a channel. Both callback-first and child-first
orders require the same original session pointer to remain in the actual
closing registry, with a coherent lifecycle epoch. The old credential must be
rejected; the unrelated user's original UDP session must continue authenticating.
The test uses `TryLock` while the callback is held, not a duration-based guess.

- Original source blob `1850401e72052d92f442b50981e29d9c100bac9e`: both cases
  failed the precise lock assertion, package 0.679s, exit 1; no test timeout.
- Fixed source blob `01c6a5270de542eafb091f54dfe86c00f0d2cbcc`: both cases
  passed once (0.498s) and with `-race -count=20` (1.629s), exits 0.
- Private operator logs retain the original failure and both passing runs.
  The owning full/race suites and combined candidate qualification still apply.

```sh
go test ./proxy/shadowsocks_2022 -run '^TestUserRouteQualificationSS2AutomaticRemovalObligation$' -count=1 -timeout=30s -v
go test -race ./proxy/shadowsocks_2022 -run '^TestUserRouteQualificationSS2AutomaticRemovalObligation$' -count=20 -timeout=2m
```

## Control Plane

No RPC or runtime-state field changes. Existing `UserSessions` and
`ClosingUserSessions` remain the truth observed by the coherent Core028 snapshot.
An outstanding callback/child cannot become available zero; this repair also
prevents that callback from holding the unrelated users' authorization lock.
See [Core028 inbound evidence](../028-user-route-attributes/inbound-qualification-20261201.md).
