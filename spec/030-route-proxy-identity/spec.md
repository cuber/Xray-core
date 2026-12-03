# Route-Scoped Encrypted Proxy Identity

- Status: locally implemented and candidate-tested, 2026-12-03; specification preceded source changes. Production qualification is separate.
- Authorization: the user approved the route-only, shared-Unix-socket, `identity`
  plus shared-key design and requested a specification before implementation.
  Local implementation/tests are authorized; commits, release builds, pins,
  pushes and deployments require their own applicable authorization.
- Inspected source: `919ec6e40fb1a2584a00040fdb7cf44027f03ac7` on the existing fork line.
- Ownership: this document defines Core configuration, dispatch, wire identity
  and read-only control-plane behavior. The receiver belongs to
  [Sidecar030](../../../xray-sidecar/spec/030-trusted-proxy-identity/spec.md);
  private integration belongs to
  [Config056](../../../xray-config/spec/056-ping0-trusted-identity/spec.md).
- New fields/methods have local implementation/verification tracked by tasks.md;
  examples are not supported by the approved production artifacts yet.

Subsequent authorization2026-12-03 permits per-spec local commits and isolated
clean-source candidate builds after tests pass. It does not permit a push,
approved-artifact replacement, production pin update or deployment. Local
implementation/candidate verification is recorded in local-20261203.md;
schemas below are not yet production-release-qualified.

## Problem And Boundary

An authenticated inbound already supplies `session.Inbound.User.Email` and its
server-side tag. Normal outbound authentication identifies the next-hop account,
not the original user. In particular, SS2022 does not transmit its configured
email as an original-user field. Copying an email into another outbound cannot
preserve the authenticated identity across that hop.

An explicitly marked routing rule may instead ask a local Freedom backend to
prepend one encrypted PROXY v2 identity record. This neither changes a proxy
protocol's handshake nor rewrites HTTP headers or TLS application data.

This is a narrow approved consumer of the route-action research in
[draft006](../../draft/006-route-proxy-protocol/spec.md). General numeric
Inherit/Disable/Force overrides, v1 route headers, arbitrary remote receivers,
UDP forwarding and chain-wide identity propagation remain deferred there.
Do not copy or promote that entire draft as this implementation contract.

## User Stories

- US-001 / P1: A service behind a local Unix stream receives the actual loaded
  user's full email and original inbound, independent of the authenticated
  inbound protocol, when the logical request hits an opted-in route.
- US-002 / P1: Concurrent ordinary requests and different users cannot acquire
  another dispatch's forwarding setting or identity, including Mux child streams.
- US-003 / P1: An operator sees the loaded route action and runtime capability
  without learning its key; legacy configurations retain their original bytes.

## Configuration

```json
{
  "type": "field",
  "ruleTag": "service:identity",
  "inboundTag": ["entry-a", "entry-b"],
  "domain": ["full:diagnostics.example.net"],
  "network": "tcp",
  "port": "80,443",
  "outboundTag": "local-service",
  "proxyProtocol": {
    "version": 2,
    "identity": {"key": "<base64-encoded random 32-byte key>"}
  }
}
```

**FR-001** Presence of this object requests identity forwarding on the selected
rule only. Absence means no new route action and preserves existing outbound
`settings.proxyProtocol` behavior. A match considered but not selected has no
effect. There is no global automatic identity mode or inferred user header.

**FR-002** The first schema accepts exactly `version:2` and non-null `identity`
with exactly one nonempty `key`. Decode canonical standard Base64 to exactly
32 bytes. Reject null, booleans, unknown nested fields, unknown versions,
malformed keys and missing identity. Never log the raw value. This object does
not implement draft006's optional numeric override syntax.

**FR-003** The action requires a nonempty rule tag, explicit TCP-only matching,
one explicit outbound tag and a Freedom backend redirected to an absolute Unix
stream path. Reject balancer targets, UDP/mixed networks, remote TCP backends,
outbound Mux, chained `dialerProxy`/legacy proxy settings and incompatible v1
defaults. An existing outbound v2 default coalesces into the same single header;
never prepend two. Recheck the effective handler at dispatch after any runtime
replacement; unsupported state drops, never falls back to a default outbound.

**FR-004** Initial and runtime rule admission are all-or-nothing. Invalid action
configuration must fail `core.New`/`run -test` or the actual AddRule operation,
without replacing the last good rules. Unknown old Core parsing is not a
capability check. Private deployment tooling must gate adoption explicitly.

## Identity And Dispatch

**FR-005** Claims come only from server-authenticated session state: full raw
email, original inbound tag and immutable inbound instance, Core instance,
selected rule tag and issuance time. Preserve email bytes, including existing
landing and attributes. Do not lowercase, truncate, derive a principal again,
look up desired configuration, trust client request headers or invent admin.
Missing/empty user, missing instances or oversized claims fail closed.

**FR-006** Bind the original inbound instance at actual acceptance and inherit
it in each child stream. Do not resolve the current handler by tag later: a
removed/recreated inbound may already own that tag. Client-provided Mux
source/local addresses must not overwrite these authentication fields. This
feature does not promise an original end-user IP through upstream proxies.

**FR-007** Select once. The existing tag fast path must return the typed action
with its tag/rule decision, without a second matching pass, duplicate webhook,
new regular-expression parse or globally disabling the no-action fast path.
Use an optional decision capability; do not add required methods to the stable
`routing.Router`, `routing.Route` or `routing.Context` interfaces. The ordinary
fallback path must preserve actions too. Wrapper ownership checks remain valid.

**FR-008** A dispatch owns an immutable action and identity snapshot. Never
mutate a shared rule, Freedom config, handler, pool, connection or user. Clear
action scope before a new route pick, loopback entry, internal dial or forced
OB path. Outer actions cannot enter another outbound's authentication handshake.
Each Mux.Cool/sing-mux child has independent scope. No identity spans users on
one carrier or pooled backend connection.

**FR-009** Freedom writes exactly one full header on the newly opened local
backend stream, after its existing destination/final checks and before payload.
Handle partial writes without replaying the whole frame. Randomness, encoding,
dial or write failure closes the stream; no raw retry or default detour. The
dispatcher must not inject bytes before a proxy handshake. Preserve existing
copy/cancellation semantics and payload-only user/domain statistics.

## Wire And Cryptography

**FR-010** Use PROXY v2 with an application-specific TLV, AES-256-GCM and a
fresh cryptographically random standard nonce, not ECH, CBC, CTR, ECB or an
additional HMAC. The exact format, additional authenticated data, bounds and
fixtures are owned by [wire.md](wire.md). Authenticate framing as well as claims.
The receiver must verify authentication before using any plaintext or address.

**FR-011** Only the metadata is encrypted; the original stream is untouched.
One header describes one logical connection, not each HTTP request or each TLS
record. No public inbound starts accepting PROXY headers as a consequence.
Key rotation/retirement requires receiver-first coordinated configuration;
automatic key generation during render or per request is forbidden.

## Control Plane

**FR-012 / CP-1--CP-8** Extend the existing RoutingService additively:

- `ListRule` reports the actual loaded action, version and enabled identity,
  with the key field absent. Apply redaction to every rule snapshot/provider,
  not merely a Portal JSON formatter. `GetRule`, inspection clones, errors and
  subscribed routing output must not accidentally serialize the key either.
- `TestRoute` reports the chosen effective action without dialing or generating
  a nonce. Real routing-event output distinguishes it from simulated selection.
- Proposed `GetProxyIdentityInfo` reports wire capability/version, algorithm,
  supported scope, configured rule tags, process instance and bounded aggregate
  emitted/rejected counts. No key, key hash, raw email, ciphertext, nonce or
  per-user labels are returned. Definition-only capability stays unavailable
  until implemented; its existence does not certify a release.
- Keep `api.services: [RoutingService, HandlerService, ...]` under tracked
  consumer configuration; do not create an unrelated new API listener/service.
- Sidecar exposes this runtime truth through `/xray-debug.proxy_identity` and
  redacted rule actions. Config056 owns Portal display and acceptance. An older
  Core is unavailable, not reconstructed from disk or assumed disabled/healthy.

## Nonfunctional Requirements

**NFR-001** Feature-absent requests add no encryption, nonce allocation, network
lookup or second route selection. Establish ordinary fast-path allocation and
latency baselines before choosing an optimization; no broad lock around routing.

**NFR-002** Bound frame/claim work as in wire.md, keep all blocking I/O outside
shared rule/handler locks, and leave no stream/worker after errors or cancellation.

## Non-Goals

No generic HTTP-header insertion, user authentication replacement, remote
original-user trust, new listener, user mutation/revocation algorithm, UDP/QUIC
payload identity, OB/egress rewrite, endpoint catalog or production policy.
HTTPS termination, receiver replay checks and ASZ admission are consumer duties,
not implicit consequences of successfully encrypting this header.

## Success And Validation

- SC-001: A real authenticated logical TCP request arrives with its exact
  runtime identity, once, and its original bytes remain identical.
- SC-002: Every unmarked rule retains its legacy behavior; marked/ordinary and
  multi-user concurrent traffic, Mux, loopback and forced dialing do not bleed.
- SC-003: Malformed policy/identity and unsupported targets fail closed;
  mutation errors preserve the last good runtime state and no key escapes RPCs.
- SC-004: Core/Sidecar independent fixtures and real HTTP/TLS receivers pass,
  along with affected regressions, race, fuzz, format and build gates.

The executable matrix is [acceptance.md](acceptance.md). Nothing has been run
or passed by publishing this document. See [plan](plan.md), [tasks](tasks.md)
and [requirements](checklists/requirements.md) for implementation progress.
