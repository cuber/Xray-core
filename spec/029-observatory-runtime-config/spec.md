# Observatory Runtime Configuration

Status: Implemented locally, 2026-12-03; production qualification incomplete.
Promoted from Core draft009 on the user's implementation request; [evidence and remaining gates](plan.md).
Read-only control-plane contract for Enrich Portal Information. Local implementation and verification
are authorized; production deployment and push remain separate.
Examples are synthetic. This public Core contract contains no private fleet policy or credentials.

## Problem and Scope

`ObservatoryService` currently exposes outbound observations, track and force-down state. Its API
does not expose the loaded probe destinations or effective transport/budget policy. The presence of
those fields in `burst/config.proto` is not an RPC contract. Consumers must not read a JSON file and
present its contents as the running observer configuration.

Add a read-only configuration snapshot to the existing service. Do not change scheduling, connection
pools, sample calculations, retry/failure policy, track, force-down or balancer semantics. This is not
the deferred egress-aware track feature and not a stream dial/diagnostic dispatch API.

## RPC Contract

`ObservatoryService.GetProbeConfig(GetProbeConfigRequest) -> GetProbeConfigResponse` is additive.
Reuse existing service registration rather than create a second public listener.

The response owns these concepts:

- `instance_id`: the same process identity from `core.Instance.ControlInstanceID()` used by current
  Routing/Handler APIs, not a build revision or gRPC-connection status.
- `snapshot_time`, observer kind and explicit configuration availability/status.
- Loaded effective groups in stable configuration order with a per-instance group index, original
  selector prefixes and resolved current subject tags. Subject membership is a runtime read, not a
  globally atomic snapshot of router/handler/observer state.
- Per-group effective destination, connectivity destination, HTTP method, interval, total timeout,
  sampling count, keep-alive, HTTP/2 preference, optional transport `probe_outbound_tag`, effective
  bounded retry/backoff and failure threshold. Normalize units in protobuf explicitly; do not send
  raw Go `time.Duration` and let consumers guess nanoseconds vs milliseconds.
- Existing deprecated per-prefix destination overrides, if loaded, remain visible along with their
  resolved precedence. Do not silently omit them or invent one URL for every tag.
- Presence semantics distinguish unsupported/absent section from an empty group list and explicit
  false/zero. Effective defaults come from the same normalized objects the scheduler uses, not a
  duplicated table maintained in RPC code.

### CP-OB Requirements

**CP-OB-01** Snapshot immutable/defensively copied effective state held by the active observer. Never
open config files, perform DNS/HTTP probes, reset samples, publish config or take network locks in a read.

**CP-OB-02** Resolve actual per-subject policy after legacy single-group, multi-group and deprecated
override handling. Subjects sharing a transport still have their own observed tags. The default
transport is the subject itself; an explicit transport is not the actual health result owner.

**CP-OB-03** Track remains available through the existing `GetTrack`; followers are not independent
probe groups. Consumers can join exact tags, but must not claim a tracked follower performed that HTTP
request. Relay ownership is orthogonal and remains the Handler/QUIC contract.

**CP-OB-04** A custom destination may contain credentials. Return sanitized URLs only: no URL userinfo,
secret fragments or credential-bearing query values; retain useful non-secret method/path/policy
parameters. Define an allowlist of display-safe query names and test it; unknown query values are
redacted, not assumed safe. Do not leak the original URL in validation errors or logs. Redaction must
not change the actual destination used by the observer. No new raw-secret read RPC is required.

**CP-OB-05** HTTP/2 and keep-alive fields describe effective preferences, not proof of a currently
negotiated protocol or reusable live connection. Existing observation timestamps/errors remain state,
not configuration. Disconnected/unimplemented/unregistered/empty cases are explicit, not guessed defaults.

**CP-OB-06** Use the existing shared process identity. No fake generation value is needed for static
config: mark generation unavailable if the observer has no native publication generation. Never copy
the router's `rules_generation` and call it an OB config generation.

## Control Plane

This is itself the CP-1–CP-8 producer contract. Existing `ObservatoryService` registration exposes
the additive RPC on the established API endpoint. Service registration remains tracked by consumers;
an unregistered service is unavailable, not proof the node lacks OB.

Sidecar is planned to expose `observatory_config` with sanitized effective groups, origin, instance,
snapshot time and availability. Portal shows URL/policy and separate measured/track/transport facets.
Those consumer implementations are owned outside Core; their design is tracked in Sidecar
`spec/028-enrich-portal-information` and Auth `spec/007-enrich-portal-information`, not implemented here.
An older Core must produce unavailable in consumers; reading files to fill missing fields is prohibited.

No new metrics or public listener is needed (dated non-goal, 2026-12-03). Read-only snapshot size is
bounded by loaded groups/subjects; requests have a deadline and no control mutations.

### Protobuf and Consumer Presence Contract (2026-12-03)

`GetProbeConfigResponse.instance_id` is the shared process identity; `snapshot_unix_ms` is the
completion time of this read, in Unix milliseconds. `config` is always present on a successful RPC.
Its `available` bit gates all effective policy fields; false is never an empty healthy configuration.
`kind` is `burst`, `legacy`, `none` or `unknown`. An available burst with no loaded groups is a
supported disabled observer, distinct from an unavailable configuration.

`unavailable_reason` is empty on available configurations. Defined unavailable reasons are
`legacy_observer_not_supported` (the non-burst observatory has no normalized snapshot provider),
`unsupported_observer` (another implementation without that provider), `no_observer` (no observer
attached to the service), and `not_initialized` (burst manager missing). These are stable machine
codes, not error messages containing a URL. The legacy single-group **burst** configuration is
supported; it is not the unsupported non-burst `observatory` section. Core normally refuses a
registered ObservatoryService without its required observer feature at startup; `no_observer`
defensively describes a service without that dependency, not a successfully started normal config.

`generation` is an optional uint64, absent for the current static burst observer. Consumers test
presence, not `GetGeneration() == 0`; they must not substitute router generations. Each group's
`group_index` is zero-based loaded configuration order, stable only within this instance.
`selectors` preserve original prefix order; `subjects` are sorted current matches from the same
HandlerSelector used by the scheduler. `subjects_available` distinguishes unsupported membership
resolution from a successful empty match. Membership across groups is not a globally atomic read.

Every available group carries effective `destination`, `connectivity`, `http_method`,
`interval_ms`, `timeout_ms`, `sampling_count`, `keep_alive`, `http2`, `retry` and
`failure_threshold`. Durations are fractional milliseconds, not nanoseconds. Policy scalars include
effective false/zero values: disabled retries have `max_retries = 0`, not an absent retry message.
The interval is the normalized per-sample interval, not the full interval-times-sampling round.
The timeout spans one logical destination probe's attempts and backoff waits, not an entire group
round; an enabled connectivity check is a separate direct request with its own timeout. Empty
`connectivity` disables that check. Retry backoff defaults remain visible even when max retries is zero.
An empty `probe_outbound_tag` means each subject transports its own probe. `destinations_by_prefix`
reports loaded deprecated overrides (including empty ignored values); `effective_destinations`
maps each current subject to the scheduler's longest nonempty prefix override or base destination.
Track followers are not synthesized into subjects; consumers join their exact tags via `GetTrack`.
The snapshot preserves normalization as it exists, including native protobuf `nil` ping policy using
net/http's effective `GET`, while an empty non-nil policy defaults to `HEAD`. JSON requires a ping
policy block and refuses mixed legacy/multi-group declarations; native protobuf multi-group policy
takes precedence over legacy fields. This read API does not repair or change these loader differences.

Display-safe query names are case-sensitive: `ob` accepts a nonempty ASCII observation label
(`A-Z`, `a-z`, `0-9`, `.`, `_`, `-`); `passthrough`, `status_only`, `keepalive` and `di` accept
only `0`, `1`, `true` or `false`. Unknown names, ambiguous duplicate values and unsafe allowlisted
values are replaced with `[redacted]`. Encoded names are decoded before checking. Malformed
queries or control-character keys become `redacted=1`; malformed/non-HTTP URLs and control-character
paths become `[unavailable]`. Userinfo and fragments are always removed. Useful host/path components
remain, so this is not a generic secret detector for credentials embedded in arbitrary path names.
Only display copies are sanitized. The RPC performs no URL validation logging and never returns a
parser error containing the raw URL. Legacy measurement/probe logging is unchanged by this read API.

An absent/unregistered service or an old server returns gRPC `Unimplemented`; transport disconnection
remains an RPC error. Consumers render unavailable in both cases, without configuration-file fallback.
Sidecar/Portal consumer integration remains separately owned and is not proven by Core-only tests.

## Validation Before Promotion/Implementation Completion

1. Table-driven tests for empty/no observer, legacy single group, multiple disjoint prefixes,
   deprecated override precedence, normalized defaults, explicit false/zero, transport override,
   retries/failure threshold and track followers. Assert configuration matches the active scheduler.
2. Mutate/delete the disk config after startup and prove the RPC snapshot is unchanged. Verify mutation
   of returned protobuf slices cannot alter active objects. Concurrent snapshot/probing/track/force-down
   race tests must not block scheduling or change observations.
3. Sanitization cases: userinfo, fragments, unknown query keys, tokens, signatures, harmless allowlisted
   keys, duplicate/query-encoded fields and malicious/control-character URLs. No raw secret in response/error/log.
4. Real gRPC service integration, registered/unregistered observer variants, stable process identity and
   restart identity change. Old clients still read all old RPCs; new clients handle Unimplemented.
5. Existing burst retry/H2/keepalive/failure, track/force-down, threshold/weighted/leastPing and relay
   regressions stay green. Add deterministic fixtures; no public-network dependency to assert display defaults.
6. Before production use, follow the existing fork-line build, ordinary/race/vet/proto consistency,
   dual-platform candidate build and stability procedures. Documentation is not a passed gate.

## Scope Boundary

The protobuf layout and display-safe query allowlist above implement the fixed invariants.
This contract does not authorize a generic outbound data-plane RPC
or reopen deferred egress metadata tracking.
