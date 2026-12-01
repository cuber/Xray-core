# Promotion Review: User Route Attributes

## Promotion Outcome

On 2026-12-01 the operator approved promotion ("很好，转正吧"). The authoritative
documents moved from Core `draft/008-user-route-attributes/` to
`spec/028-user-route-attributes/`; draft008 is reserved, not reused or duplicated.
Spec028 is Approved with implementation unstarted. Earlier draft verdicts,
checklists, source hashes and verification evidence below retain their historical
meaning; they do not describe the current approval state. No runtime changes,
commit, push, build or deployment were made by this promotion.

- Date: 2026-12-01.
- Scope: integrate the attribute worktree's documentation into the current development
  line and assess whether Core draft008 is ready to become an implementation spec.
- Reviewed draft: `38fcaf9c68d240f028508368ca9099aed69c14fc`.
- Runtime source: `03c68d165de6a288205fc21b183a3b8d8c35eba0`; the integration changes
  documentation only.
- Verdict: **not ready to promote this revision unchanged**. Three correctness gaps
  in UA-6 need a contract revision. The absence of implementation or new-feature test
  results is not itself a reason to refuse an Approved implementation specification.
  Keep the document in `draft/` for now; this review does not implement the remedies.

This verdict and the original checklist below apply to `38fcaf9c`, not the follow-up
revision. The [follow-up readiness review](#follow-up-readiness-review) records the
design resolutions; original findings and baseline evidence remain historical facts.

## Integration Provenance

Both worktrees started at `03c68d16`. The source branch
`draft/008-user-route-attributes` contained five uncommitted documentation files,
not an attribute implementation. They were committed as `38fcaf9c`, then integrated
by fast-forward into `fork/2026-11-07/0888beb38a9b`, the line named by the configuration
repository's build selector. No upstream fetch, rebase, pin change or force-push occurred.

The canonical checkout's older uncommitted draft/index copies were preserved before
integration in the named stash `backup: canonical draft008 before attr integration
2026-12-01`, object `a76363097890cfa6d5ff96f592f22d42e4bcdc92`. Do not blindly apply
that older snapshot over the integrated draft. The source worktree and branch remain.

## Settled Design

The following are sufficiently specified to carry into a formal spec:

- The final-`@` / suffix-`;` discriminator preserves legacy names and reserves an
  explicit new shape; canonical admission does not silently repair it.
- `landing:` and generic `attr:` use AND inside an alternative, OR between array
  entries, with absent attributes false and legacy exact/domain/regex isolated.
- Bare key/value byte ordering, bounded suffix-relative spans, no runtime sorting
  or per-atom whole-identity scans, and an independent semantic oracle are documented.
- The admission inventory includes direct constructors, SOCKS/HTTP, SS-2022 single/
  relay, AnyTLS error propagation and VMess generation, not only `ToMemoryUser`.
- Dispatcher validation precedes Stats registration; outer `PickRoute` validation
  precedes scripts; destination DNS and stable routing context interfaces stay intact.
- Real RPC capability checks, older-Core refusal, raw Stats preservation, exact-slot
  sync and client-credential stability are recognized consumer requirements.
- Entry business policy and port retirement remain outside the public Core contract.

Benchmark selection of shared parsing versus independent scans and map versus sorted
landing indexing is deliberately deferred to measured implementation work. That is not
a design blocker if the formal plan gives the experiment a task and an acceptance gate.
Landing-only edit policy may likewise remain an explicit consumer-owned non-goal.

## Correctness Gaps Before Promotion

These findings concern the proposed UA-6 change protocol, not a claim that the new
feature is already implemented incorrectly in production.

### PR-01: Partial Replacement Cannot Be Compensated By Re-Adding Old Alone

Location: [UA-6 steps 2-3](spec.md#ua-6-attribute-change-at-runtime), V-034.

Evidence: [SS-2022 AddUser](../../proxy/shadowsocks_2022/inbound_multi.go) rejects
an already installed credential, and [AnyTLS AddUser](../../proxy/anytls/server.go)
rejects a duplicate password. The draft already relies on these facts for remove-before-add.

Counterexample: replacing inbound A succeeds, then adding the new identity on B fails.
A now owns the credential under `new`; simply re-adding `old` on A fails with the same
duplicate-credential check. The proposed compensation can leave A on `new` and B without
an admitted account. An AddUser RPC timeout is also ambiguous: the mutation may have
succeeded even though its acknowledgement was lost.

Required revision:

- Journal each `(inboundTag, accountSlot)` transition, serialize edits to that slot,
  and restore only mutations belonging to this attempted edit.
- Where `new` was installed, remove that replacement before restoring `old` with
  the original credential. Reconcile ambiguous RPC outcomes against actual admitted
  users before deciding which inverse operation is safe.
- Specify bounded, resumable compensation and a visible failed/reconciling state.
  Do not promise that a second API/network failure can never leave an admission gap.
- Do not promise to preserve all connections on a compensated inbound: AnyTLS
  RemoveUser closes sessions and SS-2022 RemoveUser closes UDP sessions already.
  Unchanged slots must remain untouched; explicitly closing all other users is not a remedy.

Validation: extend V-034 with three inbounds, failures at every transition, a lost
AddUser reply, compensation failures, a repeated sync attempt, and unchanged regional
slots. Check actual admitted credentials/identities and connection lifetimes, not just
the syncer's desired-state map. This is a Sidecar transaction contract as well as a
Core admission precondition.

### PR-02: Check-Before-Bind Still Has A Revocation Race

Location: UA-6 "Close the post-lookup / pre-bind handshake race", V-033.

Evidence: [boundDispatcher.observe / streamOwnership.claim](../../app/proxyman/inbound/worker.go)
currently publish the bound email independently of account lookup. `claim` ignores
entries whose bound email is empty. The draft proposes checking current membership
at first bind but does not specify publication ordering with the close snapshot.

A check-before-bind admits this schedule:

1. The handshake has `old`; the proposed membership check still sees `old` admitted.
2. Replacement removes `old`, adds `new`, closes and confirms all currently bound `old` objects.
3. The paused connection publishes `old` after that close snapshot and dispatches.

Required revision: specify a registration/revalidation barrier, not just an extra lookup.
One possible approach is to publish binding before a current-identity recheck and prevent
dispatch on a claimed/cancelled entry, proving that either the close snapshot observes
the binding or the post-publication check observes removal. An alternative needs the
same ordering proof. Do not hold account/worker locks while doing socket I/O, route
selection or blocking closes.

Cover every stream-worker entry path, including Hy2 objects already bound at accept
and UDS, rather than returning early merely because `entry.email` is non-nil. Hy2
AuthHTTP's registration/revalidation must have the equivalent ordering guarantee.

Validation: extend V-033 beyond a pause after initial protocol lookup. Add deterministic
barriers after membership validation but before publication, after publication but
before dispatch, and around Hy2 registration. Run closure/confirmation between those
barriers; assert no late `old` payload/carrier creation and no closure of `new` or unrelated
users. Include race checks and bounded completion without timing-only assertions.

### PR-03: A Later Zero Pending Is Not Completion Of An Earlier Close

Location: UA-6 steps 4-5 and the Control Plane section, V-019/V-021/V-022.

Evidence: [CloseConnections / Connections](../../app/proxyman/inbound/connections.go)
move claimed objects out of user rows into inbound-level `Closing`.
[streamOwnership.claim](../../app/proxyman/inbound/worker.go) skips an object already
claimed, and `closeBounded` reports only the closers started by its current invocation.
[TestCloseBoundedReportsPending](../../app/proxyman/inbound/connections_test.go)
explicitly exercises that behavior.

If call 1 returns `pending=1`, call 2 can return zero selected objects and `pending=0`
while call 1's closer is still blocked. A targeted GetConnections user row can already
be absent, because that object is reported only as inbound-level `Closing`. Combining
those two observations is therefore not the requested completion proof. An absent row
from the old API must not be upgraded into an "all old objects ended" capability.

Required revision: define a bounded, observable completion contract for the same close
operation or the same selected user/generation. Options include retained operation
completion or additive per-user closing state; select one and specify its lifetime,
filtering, retry, restart/unknown and old-server behavior. Preserve spec026's current
idempotent selection/counting semantics unless its contract is explicitly extended.
Repeating a mutating CloseConnections call is not itself a completion poll.

Validation: retain a deliberately blocked closer across multiple calls, make the live
user row disappear, keep an unrelated user's closer pending too, then release them
independently. The new read-only completion observation must distinguish both users,
cannot report success early, and must not silently succeed after Core restart.

## Additional Clarifications

- **Case-folding, not ASCII-only uniqueness.** UA-2 asks producers to deduplicate
  without regard to ASCII case, whereas Core managers and spec026 use Go
  `strings.ToLower`, which includes Unicode mapping. For example U+212A KELVIN SIGN
  and `k` collide under that mapping. Reuse an explicit versioned Go-compatible
  collision key across consumers, while preserving raw principal bytes and never
  substituting a case-folded identity in byte-exact user-manager calls. This affects
  V-002/V-024/V-034, not just landing syntax.
- **VMess generated principal bytes.** `userByEmail.GetOrGenerate` currently lowercases
  the entire input before creating `MemoryUser`. The draft requires validation before
  that repair but should also state whether accepted structured input preserves the
  principal when constructing the new user, or whether this generated-account path
  deliberately refuses structured identities. Canonical static VMess accounts and
  legacy generated behavior must not be accidentally conflated in V-031.

## Formalization Checklist

- [ ] Revise PR-01 compensation and its Sidecar failure/reconciliation contract.
- [ ] Revise PR-02's binding/close linearization and deterministic interleaving tests.
- [ ] Choose PR-03's completion observation and additive control-plane shape.
- [ ] Resolve the two case/VMess clarifications above in shared vectors.
- [ ] Finalize numeric V1 limits and performance budgets as acceptance criteria;
  leave measured implementation choices behind explicit benchmark tasks.
- [ ] Add `plan.md`, `tasks.md` and `checklists/requirements.md`; map every UA
  requirement and active verification ID to an implementation task and owner.
- [ ] Allocate consumer-owned Sidecar/Auth contracts or date explicit non-goals,
  including capability gating, sync compensation and Portal runtime-vs-desired display.
  Core owns its grammar/revocation contract; private entry policy stays outside it.
- [ ] On an authorized promotion, allocate the then-next Core spec ID (currently
  **028**), move rather than duplicate the directory, reserve draft008, and update
  cross-repository links. Existing Core spec008 remains AnyTLS and is not renamed.

## Checks Run For This Review

The following six existing baseline tests passed on `38fcaf9c` (same runtime tree as
`03c68d16`):

```sh
go test ./app/router ./app/proxyman/inbound ./app/proxyman/command ./proxy/anytls \
  -run '^(TestContractUserMatchingEdges|TestBindAtFirstDispatch|TestCloseBoundedReportsPending|TestCloseConnectionsSelectsOnlyBoundUsers|TestConnectionsContractDefault|TestAnyTLSFailedAddIsAtomic)$' \
  -count=1 -v
```

These verify current matching, binding, pending/count semantics and admission
failure behavior. They do not exercise the unimplemented attributes, compensation
or proposed revocation fixes. No full Core suite, candidate build, remote acceptance,
production activation or push was performed for this documentation-only integration.

## Follow-Up Readiness Review

The operator next requested completing the draft to promotion standards. This
follow-up revises the authoritative design, not just its status label. The documents
remain Draft; no runtime implementation, build, service change, commit or push is
included in this follow-up request.

| Finding / preparation item | Design resolution | Validation ownership |
|---|---|---|
| PR-01 partial compensation | [C2](contracts.md#c2-producer-replacement-state-machine): per-slot durable transitions, remove acknowledged new before old restore, bounded inverse work, single writer; unknown in-flight outcomes remain visible without blind replay | V-034/040/041, T011 consumer adoption |
| PR-02 binding race | [C3](contracts.md#c3-binding-and-close-linearization): publish before revalidate; close observes publication or validation observes removal; child/XUDP initialization fenced and joined | V-021/022/033/042, T007/T008 |
| PR-03 pending false positive | [C4](contracts.md#c4-per-user-closing-observation): current per-user closing obligations until callback and retirement, coherent live/closing snapshots, no operation-history cache | V-035/036/037, T009/T010 |
| Unicode / VMess | [C1](contracts.md#c1-canonical-identity-and-collision-key): exact Go lowercase profile; preserve raw structured VMess principal, legacy generator unchanged | V-038/039, T002/T004 |
| Same-tag handler replacement | Core and handler instance IDs prevent empty replacement registries from acknowledging old work | V-037, T009/T010 |
| Lua / loaded rule truth | [C5](contracts.md#c5-proposed-additive-rpc-shapes): explicit route engine and one immutable rules generation; generated typed policy requires builtin engine | V-028/043, T005/T010 |
| Bounds and performance | Fixed numeric V1 limits and <=5% legacy/unused CPU / zero extra common-path allocations; implementation choices measured, not guessed | P01-P09, T003/T006/T012 |
| Ownership / rollout | [C6](contracts.md#c6-consumer-boundaries-and-rollback): dated Core-only consumer implementation non-goals, independently owned adoption gates and supported-Core identity rollback | V-023/024/044, T011/T014 |
| Implementation readiness | [plan](plan.md), [tasks](tasks.md), [checklist](checklists/requirements.md); 42 active V cases, 9 P workloads; no implementation box checked | T001-T014 remain unstarted |

The revised design has no remaining blocking **semantic choice** from this review.
It can be promoted as an implementation specification after explicit promotion:
allocate the then-next Core spec ID, move once and update links. This is not an
Implemented status or proof that revocation is already correct in code. Consumer
implementation, runtime tests, candidate builds, external gates and rollout remain
separate work with the scope/authorization boundaries stated in the plan.

Important accepted failure boundary: existing AddUser/RemoveUser offer no exactly-once
mutation fence. On an ambiguous still-in-flight mutation, automatic completion cannot
be guaranteed; the safe outcome is visible reconciling/unknown, not an inverse write
based only on a user-list snapshot. A future fence API is explicitly outside this
feature. This is a defined failure mode, not a hidden promise that it always heals.

The follow-up validates documentation structure, links, schema slot inventory,
requirement/case/task coverage and unchanged runtime source. It does not rerun the
unimplemented V/P feature matrix or replace the six original baseline results above.

Follow-up checks performed against this document set:

- 10 documents, 118 local links and 14 anchors: no missing paths/anchors or unmatched fences.
- 42 active V cases, 9 P workloads and 14 unchecked implementation tasks: mapped;
  dependency graph has no missing task or cycle; UA-1..UA-6 all covered.
- 10 proposed additive field slots in current existing messages: unoccupied at the
  inspected source. This is a schema inventory, not protobuf generation/compilation.
- `git diff --check`: clean. All changed/untracked files are Markdown under this
  draft or its two Core indexes; runtime source remains unchanged.

The first local documentation-check attempt used an unavailable old-Ruby method;
the first coverage scan did not expand slash-shortened IDs such as V-002/003. The
checker was corrected for this environment/notation and rerun; no missing test was
declared implemented to satisfy those checks.
