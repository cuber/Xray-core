# Deferred Verification Plan

Owner: [Core draft007](spec.md). Status: **not implemented or executed**.
These are promotion requirements, not permission to build, test new code or
deploy. Producer-specific cases are owned by
[Sidecar draft005](../../../xray-sidecar/draft/005-egress-health-export/spec.md).
All keys, gateways and thresholds here are synthetic fixtures.

## Deterministic Core Cases

| ID | Fixture/action | Required evidence |
|----|----------------|-------------------|
| E01 | Same204 carries business-a healthy, business-b unhealthy | One physical sample/RTT; only A's conditioned follower usable; unconditioned legacy follower unchanged |
| E02 | Flip only B's vector state | A's samples, generation/deadline and physical recovery counters unchanged |
| E03 | Same physical sample with metadata parsing enabled/disabled | Same physical RTT definition, sample count and existing nanosecond/whole-ms precision; no ASN duration or sentinel large RTT |
| E04 | Missing header/key, unsupported version, initializing, no source, stale entry | Opt-in fails closed with distinct reasons; a valid204 is still physically healthy; legacy track unchanged |
| E05 | Wrong source/epoch, malformed base64/JSON, duplicate entries/headers, wrong types, negative/overflow TTL | Envelope failure invalidates opted-in keys, not physical204/legacy; invalid entry in a valid envelope fails its key, not a valid sibling; no stale fallback, ambiguity or raw input/error reflection |
| E06 | Too many/large keys, header/decode expansion, unknown allowlist key, hop overflow | Admission/handler/parser limits enforced without allocating unbounded memory or querying a provider |
| E07 | Timeout, non204, redirects, partial headers, disconnect and retry exhaustion | Existing physical timeout/retry budget and sample semantics retained; no business fan-out retry |
| E08 | Metadata-valid response after earlier completed attempts | Only the accepted successful attempt publishes a vector; failed/older attempts cannot replace newer evidence |
| E09 | Disabled/default config and legacy track | Existing physical observations, recovery, force-down, relay, connection pooling, load and gRPC fields are unchanged |
| E10 | Missing probe capability, invalid/ambiguous condition, unknown probe, self/chained track, independently probed follower | Existing and new admission rules fail before start/publication; API/protobuf cannot bypass JSON validation |

## Freshness, Concurrency And Restart

Use a fake monotonic clock and controlled responses, not sleeps or wall-clock
comparison. Keep the published scheduling pass inspectable between events.

- F01: deadline expiry with **zero business traffic**, no new probe/read/request
  or gRPC call actively publishes gate failure and recomputes fallback in a
  bounded scheduler turn. Later pick and gRPC see the same new pass.
- F02: change wall clocks arbitrarily; response age and deadline remain correct.
  Subtract response-flight time; TTL0/expired-in-flight cannot become healthy.
- F03: replay the same generation repeatedly; its absolute local deadline never
  increases. Update B's vector generation while A's evidence is unchanged; A
  still expires. Failed/partial probes cannot preserve healthy metadata forever.
- F04: reorder concurrent/late responses, reconnect an old pooled connection,
  change exporter epoch, and restart Core/Sidecar independently. Retired epochs
  cannot return; startup is unknown until fresh compatible proof; stale disk
  snapshots cannot become healthy merely by being loaded at a later boot.
- F05: race expiry with a new generation, force-down, relay denial, outbound
  removal, rule replacement, shutdown and a gRPC read. Old callbacks cannot
  invalidate a replacement; no deadlock, leaked timer or second publication of
  stale health. Close all scheduler resources on context cancellation.
- F06: two/three-hop source chains decrease TTL to the minimum dependency
  lifetime. Reading, caching, re-exporting or restarting an intermediate does
  not renew an upstream's proof. A cycle or repeated source/key fails closed;
  changing a transport epoch alone is not fresh origin evidence.

## Health And Selection Composition

- H01: force-down always excludes the physical path and its followers even with
  all keys healthy; clearing it still requires valid physical/egress evidence.
  Raw physical samples and independent business states remain observable.
- H02: Hy2 relay unknown/denied/unsupported excludes that relay even if its owner
  and metadata are healthy. An accepted sibling and non-relay transport remain
  independently usable. No relay handshake/auth policy changes.
- H03: strict business subgroup loses both transports, but an unrelated final
  backup succeeds. The original business key remains unhealthy/unknown, while
  the selected backup's separate identity is reported honestly. No self-proof
  through a parent, tracking follower or broad catchall balancer is accepted.
- H04: scripted `thresholdLeastPing` maxRTT50ms/recoverRTT30ms: primary under
  limit, under-limit backup, both over-limit but usable (degraded least RTT),
  initializing, both unusable, explicit block and no usable fallback. Metadata
  failure is a hard usability gate, never an over-limit usable option.
- H05: test exact50/30ms boundaries and the existing latch rule (release only
  below30ms). Toggle metadata expiry/recovery without new RTT samples. Preserve
  existing hysteresis semantics; a gate change alone does not fabricate RTT.
- H06: nested primary/backup protocol subgroups and a final independent fallback
  use their own published selection/RTT. The parent does not flatten or recurse
  into another group's unavailable members to manufacture a healthy result.
- H07: preserve existing balancer override semantics and control-plane truth;
  promotion must explicitly resolve any opt-in-gate bypass possible through an
  override. An override must not be silently treated as healthy metadata.

## Real Integration And Compatibility Gates

1. Start a real Core with an actual gRPC UDS and a real Sidecar HTTP/DNS UDS.
   Serve one vector through an authenticated VLESS/Mux path and a Hy2 owner/
   relay path, then through a two-hop forwarder. Use controlled local health
   sources, never real customer endpoints or credentials in public fixtures.
2. Count actual HTTP requests, TCP/Mux carriers and Hy2 sessions before/after
   adding conditioned followers. Follower count must not add independent OB,
   business requests, DNS/DoH/ASN work, transports or per-follower timers.
   Keep ordinary physical retry/timeout/H2/keepalive budgets unchanged.
3. Call real `GetObservation`, `GetTrack` and routing/balancer RPCs. Assert
   physical result versus effective gate, source/key, presence/capability,
   evidence age, expiry reason, force/relay overlays and the same decision pass.
   Check Sidecar `/xray-debug` and Portal normal/unavailable/failure rendering.
4. Cover new Core/old Sidecar, old Core/new Sidecar, both old and both new.
   Explicit rollout gates must reject silently ignored new JSON fields. Missing
   metadata cannot break legacy callers, single-ob, status-only or passthrough.
5. Race tests and bounded stress cover key/byte limits, cancellation, concurrent
   reads/publication, transport failure, timer draining, FD/goroutine bounds and
   repeated component restarts. Review existing OB, track, force-down, relay,
   retry, Mux, DNS, statistics and all balancer regressions; this feature adds
   neither payload wrappers nor statistics accounting.
6. Before a future trial, prepare paired exact installed binaries/configs and
   snapshots. Canary a synthetic multi-exit endpoint, then an independent
   forwarder, then serial opt-in groups. Validate expiry-driven fallback with no
   traffic, and exercise removal of metadata/conditions followed by compatible
   paired downgrade. Never downgrade only the binary while leaving ignored
   conditional fields active. Restore the current independent-business-OB
   configuration on rollback; existing sessions are not forcibly closed.

No tests above have been run for this proposal. Existing UDS or protocol test
success is not acceptance of a metadata feature that does not exist yet.
