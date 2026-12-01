# Netem Fixture Review And Staged Verification

Status: static, uncompiled and untested. This is not a qualification result.
Base: `719f1f5fae20559ceca04fb5e0cd8c0253e22dda`; pinned quic-go:
`67b1e9edf55cb9531d71ba6e635a1103432d26ae`.
The canonical worktree, its candidates and all existing evidence remain unchanged.

## Preserved Failure

One official three-round kernel run failed the first 5% loss comparison:
default tail `44.800478ms`, recovery tail `32.945721ms`, improvement
`11.854757ms`, below the existing `12ms` floor by `0.145243ms`.
The other levels, later rounds, blackouts and pool cases passed. The run remains
FAIL permanently; later experiments do not overwrite or relabel it. Private
execution paths and original receipts remain in the integration workspace.

## Layer 1: Fixture Only

The first independently reviewable patch keeps FR-010, all four seeded random
loss levels, 200 requests per arm, all pool cases, the kernel blackout and every
existing `12ms`, `25ms`, one-third and blackout assertion unchanged.

- Set the actual echo server's `quic.Config.DisablePathMTUDiscovery`, not merely
  the input `QuicParams`. The previous fixture only did this in its header mode.
- Run each experiment arm in its own child test. Its cleanup must finish before
  the next arm replaces the shared qdisc. Assert the closed client context,
  retired client transport, stopped server accept loop, empty server connection
  set and zero active server connections, with a positive active precondition.
- Snapshot counters after warm-up and report monotonic measurement deltas at
  both ends. Handshake counters cannot satisfy a measured-loss assertion.
- Preserve ordered raw nanosecond samples, including a partial list if a request
  fails; sort a separate copy for existing distribution statistics.
- A seed identifies a packet-level random experiment, not paired request-level
  loss events. ACKs, retransmissions and copies alter packet order and count.
  Slowest-decile membership and the median-plus-10ms classification are not
  direct observations of which requests lost data.

Only one complete three-round strict experiment is predeclared for this layer:

```sh
testing/netem/run.sh -test.count=3
```

It must run alone in the existing isolated environment with no skips. Keep all
failures, all raw samples, counters, toolchain/image identities, source diff and
exit status. Do not retry until green, select successful rounds, change seeds,
increase samples after seeing a result or lower thresholds. A later scientific
experiment needs its own predeclared plan and retained result.

Also schedule the affected existing Hy2 fixture regressions and race checks;
the exact command list is in the private integration handoff. No command in this
document has been executed for this patch.

## Layer 2: Controlled Supplement, Not A Replacement

A separate optional patch may add real QUIC/Hy2 on `synctest` and the pinned
`simnet`, retaining the exact approved recovery profile: ACK5ms, initialRTT20ms,
PTO backoff limit2, explicit parrot-off, and optional 1500-byte/tail copies.
It must not remove any kernel assertion or change FR-010 in layer 1.

Path derivation: kernel lo applies `7.5ms / 2` once per transmission. Simnet's
`NodeBiDiLinkSettings.Latency` applies to the receiver downlink only, so each
endpoint receives `3.75ms`, making the same nominal `7.5ms` round trip. Observed
kernel scheduling overhead is recorded, not folded into a hand-picked fake RTT.

The supplement must cover fixed, disclosed request-level loss cohorts and retain
the numeric `12ms`, `25ms` and one-third targets. These are mechanism scenarios,
not a reproduction of independent random kernel packet loss. It must also cover:

- first PTO before any RTT sample, requiring a dropped Initial, no earlier peer
  response, a new PTO and the actual first retransmission interval;
- multiple PTOs and the limit2 interval cap, plus the complete 300ms blackout;
- exact recovered payload, consumed injection, copies and per-request PTO deltas;
- actual advertised local/remote ACK parameters from QUIC trace events;
- test-only mapping-disabled overlays which still establish healthy connections
  and fail numeric performance targets, not compilation or startup.

Static construction cannot promise these performance targets pass. If the
measured injection consumes an ACK rather than data, the scenario must fail its
causal precondition, not count as a performance result. Do not choose a loss
cohort or fake clock after observing results to manufacture a pass.

## Decision Point

First evaluate layer 1's one strict three-round result. A PASS qualifies that
fixture/revision only and does not erase the original FAIL. A FAIL stays open;
do not silently apply the supplement as a substitute. Only if retained results
show that the strict random gate is not scientifically suitable should the
owner explicitly review and authorize a dated FR-010 revision separating causal
performance from stochastic kernel measurements. No such migration is enacted
by these patches; no threshold is lowered or deleted.

## Source And Release Boundary

Both layers are tests/fixtures/specs only, with synthetic identities and reserved
addresses/domains. They add no production timer, Hy2 logic, configuration, RPC or
dependency change. Control-plane additions are a dated non-goal for this fixture
correction: the existing counters are observed, not altered.

If adopted, append a new commit on the existing fork line; never rewrite the
base. Build fresh Darwin and Linux candidates through the normal wrapper with
VCS metadata and clean-source proof. Previous binary-hash-bound integration or
remote results remain bound to their original candidate. Production-source
equivalence and any permitted reuse of evidence require explicit review; a new
test or metadata-only candidate is not automatically a new native PASS.
