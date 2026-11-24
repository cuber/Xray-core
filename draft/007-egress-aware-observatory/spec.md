# Egress-Aware Observatory Tracking

- ID: Core draft007, in this repository's independent draft sequence.
- Date: 2026-11-24.
- Status: **Draft / Deferred**. The operator explicitly chose "later" and the
  current solution remains **one independent OB per business outbound**, without
  changing Core. This document authorizes no implementation, configuration,
  build, deployment, commit or push. It is not an implementation specification.
- Inspected Core baseline: `b71f8c0b66fd7028fcb17cb293843b7f36e0c932`.
- Owner: Core receives optional response metadata, applies conditional track
  health and publishes observations/decisions. The producer's snapshot/cache
  policy belongs to the separately deferred
  [Sidecar draft005](../../../xray-sidecar/draft/005-egress-health-export/spec.md).
- Related contracts: [OB](../../spec/004-core-observatory/spec.md),
  [track](../../spec/014-observatory-track/spec.md),
  [force down](../../spec/015-observatory-force-down/spec.md),
  [relay](../../spec/024-hy2-relay-session/spec.md),
  [thresholdLeastPing](../../spec/027-threshold-least-ping/spec.md).
- All names and policy examples below are synthetic, not deployment inputs.

## Problem And Current Boundary

Several authenticated business identities can share one physical transport to a
gateway but leave it through different exits. A physical probe alone cannot tell
which exit is healthy. Independent business OB remains the supported current
answer; this draft explores avoiding duplicate physical requests later.

`app/observatory/burst/ping.go` currently accepts HTTP204 and returns elapsed
delay/error; it does not interpret an exit-status vector. `track.go` clones the
probe's `OutboundStatus` under each follower tag. Adding query arguments or a
header today cannot create business-specific health. No such support is claimed.

## Proposed Transport And Configuration

All participating Core OB requests still reach the target Sidecar, never a new
Core-owned business probe. One bounded request could be:

```text
http://gateway.example/generate_204_keepalive?egress=business-a&egress=business-b
```

HTTP204 means the physical request succeeded; it has **no response body**.
Optional versioned response headers carry independently keyed business states.
One unhealthy business must neither fail the physical sample nor other keys.
HEAD and GET carry the same metadata contract. Existing single-`ob`,
`status_only` and live `passthrough` behavior must remain unchanged; a new vector
mode cannot silently reinterpret those modes or enable an upstream passthrough.
Ambiguous combinations require explicit validation, not precedence guesses.

Illustrative future track shape, **not recognized by the current Core**:

```json
{
  "track": [
    {"probe": "gateway-vless", "outbounds": ["business-a-vless"], "egress": "business-a"},
    {"probe": "gateway-vless", "outbounds": ["business-b-vless"], "egress": "business-b"},
    {"probe": "gateway-vless", "outbounds": ["legacy-vless"]}
  ]
}
```

An explicit optional probe-metadata setting must declare the expected source,
version, allowlisted keys and a maximum accepted age. Final JSON/protobuf names,
presence semantics and header encoding remain promotion decisions. No numeric
protobuf fields are reserved by this draft. An `egress` condition without a
compatible metadata-enabled probe must be rejected, including via protobuf/API.
Track validation keeps existing tag uniqueness, no self/chained track, actual
probe coverage and follower-not-independently-probed rules.

## Physical And Effective Health

Keep the physical probe's success, failure/recovery samples, retry accounting and
RTT separate from the business gate. For an opt-in follower:

```text
effective healthy = physical healthy
                 AND not force-down
                 AND relay accepted (or not applicable)
                 AND fresh healthy metadata for its selected business key
```

Force-down and rejected/unknown/unsupported relay state remain authoritative.
A good metadata entry cannot resurrect them. Report physical failure, explicit
force-down, relay rejection and metadata failure separately; do not overwrite
the raw observation or its provenance with the last failing condition.

- RTT remains the existing physical RTT to Sidecar, including the current
  logical sample's retry semantics. Do not add background ASN/DoH durations,
  replace it with an exit RTT or fabricate a very large delay to express failure.
- A valid204 with unhealthy, missing or malformed metadata is still a successful
  physical sample. Metadata errors fail only opted-in followers; they do not
  cause extra physical retries or update another business's recovery counter.
  Within a valid envelope, an unavailable/invalid entry fails its own key, not
  an otherwise valid sibling. Invalid envelope version/source/structure or a
  global byte-limit violation invalidates the vector for opt-in followers only;
  it still cannot fail the physical204 or an unconditioned track.
- Missing, unknown, initializing, expired or unsupported metadata fails closed
  for the conditioned follower. No usable sample remains unavailable, not zero
  RTT. A track group without `egress` retains exactly its existing behavior.
- Core does not resolve the business target, compare ASN/IP, probe business
  services, apply a producer's startup/recovery counts or copy credentials.
  Native exit-health policy and evidence remain producer-owned.
- Keep current force-down, observation expiration, retry, keepalive, HTTP/2,
  TCP Mux and Hy2 session-pool lifetimes. No timer adds an independent OB per
  follower. Removing the feature restores legacy behavior without new defaults.

## Metadata Freshness And Ordering

The proposed envelope needs a wire version, logical source ID, exporter boot
epoch, generation, and a bounded entry per requested key: state, safe reason code,
evidence age, remainingTTL and origin/dependency identity. It contains no ASN/IP
values, credentials, URLs with secrets or raw provider errors. Encoding could be
one bounded base64url JSON header; it is not frozen. The receiver must reject
ambiguous duplicates and validate types, ranges and decoded size before use.

Freshness must be based on monotonic elapsed time, not remote wall-clock dates:

1. Producer computes remainingTTL from the original completed health evidence,
   capped by its policy and all dependencies. Reading/exporting a snapshot is
   not a new check and cannot reset a recovery counter or evidence timestamp.
2. Receiver conservatively subtracts the request's elapsed duration, caps the
   result by its explicit age budget, and records a local monotonic deadline.
   A nonpositive remainder fails closed. A delayed response cannot gain a fresh
   full TTL simply because it was just received.
3. Fence responses by the local probe-attempt/publication revision. Reject old
   responses, retired boot epochs and backwards generations. A newer epoch
   invalidates all old-epoch entries before publication; missing keys are not
   inherited. Random epoch IDs alone do not establish chronological ordering.
   Restart/response fencing needs a bounded replay window, not unbounded history.
4. Repeated exports of the same per-key evidence may shorten, never extend, its
   existing deadline. A global vector generation changing for business-b cannot
   renew business-a. Require a per-key evidence generation/dependency watermark
   in addition to the envelope generation; token/epoch changes alone are not
   evidence of a new underlying check.
5. Derived multi-hop state carries original evidence identity and a minimum
   remaining dependency lifetime. Relaying, local caching, polling or an exporter
   restart cannot restart that lifetime. Fail closed if provenance/freshness
   cannot be established; reject repeated dependency identities and hop overflow.

Use a lifecycle-owned, bounded expiry scheduler integrated with the observation
publication mechanism. On deadline expiry, invalidate the business gate and
notify dependent balancers **without traffic, a new probe, a gRPC read or a
Portal refresh**. Propagate a coherent immutable pass through nested balancers;
picks and gRPC read the same decision. An old timer cannot invalidate a newer
generation. Scheduler structure/locking requires implementation-time review of
the existing observer lifecycle, not one arbitrary goroutine/lock per request.

## Producer And Multi-Hop Boundary

Sidecar only exports pre-existing background snapshots. The OB handler does no
synchronous business request, DoH, ASN lookup, Core forced probe or selected
fallback dispatch. Startup20/recovery5 are examples of a producer-owned policy,
not Core defaults and not a new request-driven health state machine.
This does not claim the current ASN guard can represent arbitrary business
health. Its required ASN/freshness contract must remain intact; a generic HTTP
health mode or a real independent source belongs to separate Sidecar work,
without promoting or implementing this metadata proposal.

A relay gateway may export derived state from its local Core's **strict business
subgroup**, preserving actual origin/selection and freshness. Success through a
different service's final fallback cannot prove the requested business healthy.
Dependencies form an acyclic health graph separate from transport track. A
group cannot depend on the condition currently being derived for itself.
Native multiple exits require an explicit, genuine business-health source; a
physical owner UP, an ASN cache hit alone or a configured exit name is not such
proof. Missing independent proof is `unknown/no_source`, never invented healthy.
Producer mechanics belong to Sidecar draft005, not a duplicate Core authority.

## Bounds And Trust

Admission and serving must enforce exact key allowlists, source pinning, key and
header byte limits, bounded states/reason enums, TTL caps and provenance depth.
Candidate limits for later review:32 keys,64 ASCII bytes/key,4KiB decoded and
8KiB encoded vector,8 dependency hops. They are not implemented defaults.
No unbounded runtime discovery, caller-driven egress checks or full raw-error
reflection. Structurally invalid/oversized requests are rejected; bounded
unknown/unavailable keys return no healthy proof, independently of other keys.
Responses use `Cache-Control: no-store`; intermediaries cannot turn an old204
into fresh metadata. Cached physical204 is not proof of a current vector.
Metadata is trusted only on an explicitly configured authenticated gateway path
or a private local UDS. A claimed source string is not authentication.

## Control Plane

Promotion must satisfy [CP-1--CP-8](../../spec/README.md#control-plane-parity):

- **CP-1/2:** `ObservatoryService.GetObservation`/`OutboundStatus` expose original
  physical result and source metadata separately from per-follower effective
  health. `GetTrack` exposes the loaded optional condition and actual per-target
  gate, not one undifferentiated copied probe status. Include capability/presence,
  source/key, epoch/generation, evidence age, remainingTTL, freshness and safe
  reason. Routing selection continues reporting the same published decision.
- **CP-3/4:** read-only additive fields on existing services/messages; preserve
  field numbers and old meanings. No mutation RPC or new service is required by
  this proposal. Do not overload existing `Alive` without an explicit raw versus
  effective compatibility mapping and tests when the design is promoted.
- **CP-5:** snapshots are bounded by configured probes, keys and followers. No
  credentials/raw provider error, business domain history, per-request records
  or long read locks. Internal monotonic time is exported as age/remaining time,
  not a meaningless cross-process absolute deadline.
- **CP-6:** older Core/Sidecar report unavailable, not healthy inferred from a
  configuration file or absence of an error. Old Core may silently ignore new
  JSON fields; explicit binary/runtime feature gates are mandatory before opt-in.
- **CP-7:** real gRPC on a started Core must prove raw/effective isolation,
  expiry-driven publication, loaded presence and old-version behavior.
- **CP-8:** a future Sidecar `/xray-debug` view passes through the loaded gate and
  original evidence. Portal shows physical RTT, source/key, age and reason, not
  one misleading aggregate green state. These consumers are deferred as of
  2026-11-24 with Sidecar draft005; promotion requires their owned implementation
  plans, tracked `api.services` requirements and acceptance coverage.

## Validation And Promotion Boundary

The [verification matrix](tests.md) is a plan, not executed acceptance. Before
promotion resolve the wire/presence contract, source authentication, per-key
evidence revisions, epoch replay fencing, age/size limits and bounded expiry
publication design. Those details must not be silently picked while deploying.
Allocate a new Core spec ID and move these documents only after new explicit
implementation authority; do not reserve a spec number or copy them into config.

Current decision: keep independent OB on every business outbound and leave Core
unchanged. This draft changes no source, protobuf, pin, configuration, runtime,
test binary or service. UDS cleanup and unrelated dirty work remain untouched.
