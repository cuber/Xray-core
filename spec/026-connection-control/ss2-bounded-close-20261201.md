# SS2 Bounded Control Close

Date: 2026-12-01/02. Status: worker-owned gates finished; Go sources frozen and
local slot released. Actual exits, retained failures and pending main-owned v3
whole-Core gate are in the [minimal ledger](../028-user-route-attributes/final-local-gates-20261202.md).
No commit, release build, pin update, SSH or deployment by this worker.
This record supplements Core011 safety and Core028 C3/C4, not historical rollout
evidence. Existing R3 2-second closer / 3-second RPC budgets are unchanged.

## Defect And Design

`AlwaysOnInboundHandler.CloseConnections` called SS2 `CloseUserSessions`
synchronously before entering `closeBounded`. SS2 synchronously called `shut`,
whose link Interrupt can block. Such a session never reached pending accounting,
and the command server also waited on every result without checking cancellation.
This was present before the RemoveUser authorization-lock fix, not caused by it.

The candidate splits SS2 closure into synchronous claim and an exclusive I/O
callback. Under the existing lifecycle epoch and session lock, claim selects the
owner, sets closed, stops expiry and detaches current transport/link state. It
does not run cancel, inactivity timer callbacks or link interrupts. All selected
sessions are claimed before their callbacks enter the handler's existing bounded
closer set. Each successful claim contributes one UDP session and one callback;
an overlapping close contributes neither again.

The callback cancels initialization, updates the timer and interrupts the old
link, then publishes closeFinished. The registry entry cannot retire until that
callback, initialization, response worker and all owned children have finished.
An initializer returning a late link interrupts it before retiring initialization.
There is no timeout-based erasure, user history cache, new global lock or change
to the public routing Context. Existing `Close`, `CloseUserSessions` and
`RemoveUser` remain synchronous for their own successful claims; they do not
join another caller's already claimed close, matching existing idempotence.

The command server rejects an already canceled context before starting providers
and selects on context cancellation while collecting results. Its buffered result
channel permits already started providers to finish after RPC return. Cancellation
does not undo claims or confirm revocation; the consumer must retain pending state
and obtain Core028 same-instance live/closing evidence.
The canceled-wait branch logs reason, user/exclusion scope and tags exactly once,
explicitly stating that already-started closes continue and results are unknown.
It does not fabricate closed/pending zeros. Normal success keeps its one existing
counted audit, and already-canceled zero-start requests produce no operation audit.
This is cold RPC formatting only, with no new hot-path abstraction.

## Provider Audit

| Provider | Disposition |
|---|---|
| SS2 MultiUserInbound | Only production implementation of UserSessions/CloseUserSessions found by repository-wide Go search; gains ClaimUserSessions, retains synchronous direct wrapper |
| Inbound userRouteQualificationProxy | Only other existing implementation, a test fixture; adds no-op claim and retains its supplied live/closing observation hooks |
| SS2 single-user / relay | No userSessions implementation before or after; no new per-user closing capability is claimed |
| TCP/UDS workers, Hy2 QUIC, XUDP | Existing independent claim/closer registries retained; no worker or transport code changed |
| Older structural live-only provider | Live reporting retained through UserSessions; raw UDP does not advertise C4 without both claim and closing interfaces; no unbounded legacy synchronous-close fallback is added |

## Oracles

- `proxy/shadowsocks_2022: TestSS2ClaimPublishesBeforeIO`: two actual authenticated
  protocol sessions, both closing and fenced before either blocked Interrupt is
  invoked; repeated claim selects none; both closures and response workers join.
- `TestSS2BoundedCloseBlockedInterrupt`: real handler constructor and lifecycle
  epoch, AEAD-authenticated sessions, real EnsureLink and blocked Reader.Interrupt.
  A 1ms handler bound returns one pending without releasing the interrupt. Both
  callback-first and work-first schedules preserve C4 until callback/response/
  child finish; bystander packets still authenticate with their original session.
- `TestSS2BoundedCloseInitializing`: pending dispatch is canceled, late returned
  link is rejected/blocked on cleanup, and C4 remains positive until cleanup ends.
- `TestSS2RemoveUserStillSynchronous`: RemoveUser remains waiting behind its own
  blocked Interrupt, while authorization is already revoked and its lock is free.
- `TestSS2BoundedCloseRealRPC`: started Core, real constructor-created Handler,
  production HandlerService registration over actual gRPC/bufconn, existing
  two-second bound / strict three-second response budget, pending=1, idempotence,
  same Core/inbound instance IDs and live/closing positive-to-zero observations.
  The constructor-created raw UDP worker is not socket-started; AEAD admission
  and protocol-owned links are driven directly. This is not wire-level UDP or
  a deployment claim; existing native UDP tests cover the separate wire path.
- `app/proxyman/command: TestCloseConnectionsContextBound` directly calls the
  server body with a blocked provider. Both explicit cancellation and deadline
  stop server waiting, and the provider still finishes after release. A client's
  automatic transport timeout alone is not the oracle. Already-canceled requests
  must not start providers.
- `app/proxyman/inbound: TestRawUDPClosingRequiresClaimAndObservation` preserves
  live counts but reports unavailable for missing claim/closing/both interfaces.

## Execution

Original four production files are preserved under
`../xray-config/.cache/spec028-remediation-20261201/ss2-bounded-close/before/`.
`before-overlay.json` maps only those files to their originals, allowing true
blocked-interrupt red tests without reverting or replacing the shared worktree.
Red execution must fail an assertion, not merely compilation or a global timeout.
All red, fixture failures and subsequent green logs remain under that evidence
root; nothing is overwritten or reclassified as a skip.

The original execution queue, with the scope correction below:

1. Run overlay red Handler/command/capability regressions, then candidate focused
   correctness, race3 and race20. Preserve all failures and adjust only genuine
   implementation/fixture defects, not bounds or assertions.
2. Run default full Core library tests, then default/tagged owning race3 over
   leaf matcher, Router/command, Dispatcher, inbound/command, SS2, AnyTLS, mux/
   singmux and Hy2 owners. Use serial package/socket execution.
3. Run owning formatter checks and full vet, then the two existing identity and
   expression fuzzers for 60 seconds each. Do not copy old R3 receipts as proof
   of the new candidate; no hot worker/Router performance implementation changed.
4. Public opt-in, if required, follows Core007 environment with the existing
   Surge SOCKS endpoint only; do not change its enabled profile/configuration.

Actual commands, source manifests, exit states, skips and durations will be
appended after execution. Main owns final commit and dual-platform builds.

Execution crossed from December 1 into December 2. Run 16 completely exited 1
with only the platform asset test failing; it remains a failed full command.
The separately authorized [Core007 isolation fix](../007-core-regression/asset-test-isolation-20261202.md)
and cancellation-audit assertions first produced the real, compiled red in log
17, then green in log 18. Log 18 also reran all SS2 bounded-close focused cases
against the new command source. Strict format passed in log 19. The final full
command 20 uses the new `source-final-v2.sha256` and retains the original actual
DAT environment; its exit is not inferred from individual package results.
That single full command did exit 0. A later tagged threshold RPC fixture
precondition failure led to an authorized test-only v3 correction; see Core007's
record. Main owns the subsequent whole-Core v3 gate. Do not reuse log 20(v2) as
that later source's whole-Core PASS.

### Scope And Interrupted Runs

The initial full owning command included the entire AnyTLS package at race3.
Its unrelated engine, outbound-chain, observer and independent-process matrices
have long real waits. Main explicitly approved changing that affected surface to
Core028 account, admission, revocation and qualification tests in default/tagged
race3. Full AnyTLS remains mandatory in default full-Core count1. Existing
independent external 600-second stability is not replaced or waived here. Neither
AnyTLS engine/session-pool source nor test assertions/timeouts were changed.

`10-owning-default-race3.jsonl` is INTERRUPTED, exit 1 after SIGINT, not a whole
command PASS and not a diagnosed AnyTLS protocol failure. Seven earlier packages
fully completed race3 before interruption: matcher, Router, Router command,
Dispatcher, inbound, Handler command and SS2. Their package-level PASS events are
retained. AnyTLS full race3 was not completed; full tagged AnyTLS race3 is not run.
Before interruption, process group 44042 contained only its Go driver 44042 and
test binary 55339, with no live child clients. Only that verified group received
INT. Afterwards the group was empty. Before/after ps evidence is retained.

There was then one orchestration error: remainder command 13 started before
command 12's AnyTLS affected run had been confirmed exited. Their brief overlap
is not accepted as final serial evidence. Command 12 exited 0, and command 13 was
safely interrupted after verifying group 73712 contained only its driver and
singmux test binary; its group was empty afterwards. Both original logs remain.
Command 14 reran the same AnyTLS affected set serially (PASS, 38.071s); command 15
starts the complete remaining owning packages only after 14 exited. Subsequent
starts explicitly require the preceding session's final exit result.

The AnyTLS affected expression is:

```text
^(TestConfigurationAndAccount|TestUser.*|TestRevocationAdmissionBarrier|TestStreamContextIsolation|TestAnyTLSUserDomainRouting|TestAnyTLSSingleSession100StreamsAndRevocation|TestAnyTLSUoTSlowConsumerRevocation|TestAnyTLSOutboundCanceledUserThenReusedPool|TestAnyTLSOutboundUDPUserDomainAccounting)$
```

It covers twelve top-level tests, repeated three times per mode. This is not a
claim that every AnyTLS engine test was repeated in tagged mode. Four preexisting
external clients under `/tmp/cc.j__561ky` started on November 25; they were not
children of these commands and were not touched or counted as this run's cleanup.

## Control Plane

CP-1/2/4: no new proto fields or configuration. Existing HandlerService pending,
per-user closing and instance IDs report actual retained ownership. CP-3: reads
remain side-effect-free; close remains the existing explicit mutation. CP-5:
network work is outside registry locks and inside pending accounting. CP-6:
incomplete raw-UDP providers are unavailable, not false zero. CP-7: real RPC plus
server-body cancellation tests above passed focused correctness and race20;
broader final gates remain separately tracked.
CP-8: existing Sidecar022/027 and Config034/052 consumers retain pending on
cancellation, then require Core028 completion evidence; no new enablement or
production deployment is implied.
