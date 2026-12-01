# Contracts: Admission, Revocation And Runtime Observation

Status: **Implementing**, 2026-12-01. Parent: [spec.md](spec.md). The operator
authorized implementation, local commits and isolated candidate builds, not
production activation. C5's additive messages are generated; the current candidate
now reports `revocation_version=1` after the deterministic C3/C4, real protocol,
UDS/XUDP and exact-filter local qualification. Combined candidate release gates
remain separate; no consumer activation or production deployment is implied.
See [implementation.md](implementation.md) for actual evidence and remaining gates.

## C1: Canonical Identity And Collision Key

The UA-1 discriminator and UA-2 grammar are authoritative. V1 accepts suffix <=512
bytes, landing <=255, <=8 keys, <=16 values/key, key <=32 and value <=64. Typed rule
alternatives are <=2048 bytes/16 atoms, <=128 typed alternatives/rule. Byte checks
precede writes; legacy names are not subject to these new limits.

The account collision key is exactly Go `strings.ToLower(rawIdentity)`, with the
build's Unicode tables, not `EqualFold`, NFC, locale casing or JavaScript's builtin
lowercasing. The declared profile is `go-strings-tolower/<unicode.Version>`.
Auth/Sidecar use a Go authority and versioned golden vectors; frontend validation
is advisory. Unknown profiles prevent attribute rendering, not existing legacy sync.
Profiles changing after a toolchain upgrade require a new inventory/vector check.
Raw identities, including principal whitespace/case, are never replaced with this key
in Stats, byte-exact user-manager operations or journal identity fields.

For VMess generation, validate reserved-shape input before cache lookup. An accepted
structured identity is stored byte-for-byte in `MemoryUser.Email`; only its map key
is lowercased. Legacy generation retains its current lowercase result. Invalid input
returns no user and changes neither cache nor validator. Use an error-returning private
generator; an existing compatibility wrapper must return nil on failure, and all callers
must handle that result before `clients.Add`. No new use of generated VMess accounts
as mutable attribute producers is implied.

## C2: Producer Replacement State Machine

This is the consumer protocol required to use Core's capability, not an implementation
of Sidecar/Auth in this repository. Its own consumer specification must adopt it before
rendering attributes. The producer is the single authorized writer of its managed slots;
concurrent manual mutations to those slots are unsupported and detected divergence stops
the edit. There is no compare-and-swap or distributed transaction in existing AddUser.

| State | Required evidence and next action |
|---|---|
| `planned` | Entire plan valid; exact slot diff and admitted old account captured; no mutation yet |
| `replacing` | Journal persisted before each remove/add; process changed slots sequentially |
| `compensating` | Definitive pre-commit failure; undo only acknowledged mutations, in reverse slot order |
| `reconciling` | Failed compensation, conflicting state, or ambiguous in-flight RPC; no success acknowledgement |
| `revocation_pending` | All changed new accounts admitted; keep them, close/observe old objects; never roll accounts back just because close/read timed out |
| `complete` | Same-instance admitted new accounts plus C4's per-user zero-live/zero-closing proof |
| `compensated` | Exact original accounts restored; original edit failed, and already closed connections are not resurrected |
| `interrupted` | Core instance changed or producer lost required evidence; fresh capability/actual-state reconciliation required |

Persist a versioned recoverable journal before mutation and at each acknowledged
transition, using the consumer's private atomic snapshot facility. It includes account
slot, exact old/new identities, original account material/reference sufficient for restore,
Core/inbound instance IDs, desired revision and per-slot transition/result. Do not log credentials or
return them through new observation fields. Serialize one edit across all changed slots
of that account; allow unrelated accounts to sync independently. A newer desired edit
waits or is coalesced before mutation, never interleaves inverse operations.

After a **definitive** pre-commit failure:

1. A confirmed slot still holding its exact original account needs no write.
2. A confirmed empty slot receives that original account.
3. A slot holding this attempt's acknowledged replacement first removes `new`, then
   restores `old` with its original credential; do not add a duplicate credential.
4. An unrelated account, unexpected credential or unknown operation outcome is a
   conflict, not permission to delete whatever exists under the email.

An account-mutation RPC deadline/lost response is not a definitive failure. `GetInboundUsers` is an
actual-state snapshot, **not a fence proving that a timed-out mutation cannot execute
later**. Retain `reconciling` and issue no forward/inverse mutation while that request
can still be in flight. An original terminal acknowledgement can settle it; otherwise
retain an explicit unknown outcome. Core restart ends the old instance but starts a
fresh reconciliation, not successful completion of the old edit. Do not add an implicit
restart or an invented exactly-once guarantee to make this protocol succeed. A future
mutation-fence/idempotency API would be a separately specified extension.

Once all changed slots are verified admitted as `new`, account replacement commits.
Close failures after that point leave `revocation_pending`; rollback now would itself
be another identity edit with its own revocation, not the pre-commit compensation.
Unchanged slots/aliases never participate. AnyTLS removal and SS2 UDP removal may
already disconnect sessions during either direction; document that irreversible effect.
Close requests preserve the precise old-user/inbound pairs: only combine tags with
the same intended old-user selection. A cross product of different users/tags must
not close an unchanged slot whose identity happens to match another changed slot.

Proposed consumer defaults: a 10-second work-attempt budget, <=2-second mutation/read
deadline, <=2 attempts for a definitively retryable operation within the budget, and
200ms read-only closing polls. An ambiguous mutation is never retried under that rule.
Exhausting a budget preserves the journal/state, exposes a failed/pending edit and defers
work to a bounded later sync. These are attribute-edit bounds, not deployment interruption
budgets; no service restart is part of an edit.

## C3: Binding And Close Linearization

Use existing per-handler object ownership. Do not introduce a global hot-path lock,
user-keyed routing cache or lock held over authentication I/O, routing, dialing, callback
execution or socket close. The required ordering, rather than an exact lock type, is:

1. Authenticate and publish the exact bound email on the already registered object.
2. Revalidate current admission **after publication**, comparing the single returned
   account's exact identity. Missing/replaced identity rejects and cancels that object.
3. Transition child-work admission only while the entry is not claimed/cancelled.
   Every started child is owned before it may dispatch and remains covered until joined.
4. Close claims published objects under the ownership mechanism, prevents further
   child admission, then cancels/closes/joins outside the registry lock.

Let `P` be binding publication, `R` acknowledged account removal and `S` the later close
snapshot; the producer orders `R < S`. If `P < S`, the object is selected by the snapshot
or already retired; if `S < P`, the post-publication check observes the earlier removal.
If removal races after a successful check, the already-published object is in the later
snapshot. A worker claimed during validation cannot enter new child work afterwards.
No callback may unregister ownership and then launch untracked dispatch work.

This proves that an old authenticated object cannot escape successful revocation; it
does not claim that traffic already admitted before removal never ran. Successful C4
confirmation is the boundary after which no old object/child remains able to forward.
Tests must join actual route work and inspect backend payload, not just an atomic email.

Apply the same protocol to TCP/UDS workers and pre-bound Hy2 streams/UDP. Hy2 AuthHTTP
publishes its QUIC user before revalidation and before auth success/UDP-service start.
VR account copies compare the current admitted identity, not pointer identity. Exact
matching is per handler; a UserManager may use a case-insensitive index internally.
No-UserManager, empty-user, fallback and reverse-bridge paths retain their current
non-attribute behavior and cannot advertise revocation support merely by returning zero.

Mux.Cool XUDP must publish an ownership placeholder **before** initialization/dialing,
keyed by inbound plus Core's lowercase identity. Existing GlobalID conflicts across
inbounds/users are rejected, not reassigned or evicted. Close claims initializing,
active and detached entries, fences initialization/reattachment and closes retained
outbound links. An initializer finishing after claim discards its result. Ownership and
closing observation persist until initialization and all owned work finish. Reuse the
existing XUDP state lock for short transitions only; preserve the carrier's child-admission
fence. Hy2 mutable relay identities remain forbidden under UA-6's relay constraint.

## C4: Per-User Closing Observation

Decision: additive **current per-user closing state**, not a retained close-operation
history. Existing `CloseConnections.pending`, counting/idempotence and live `users`
semantics do not change. A later close selecting zero is not completion evidence.

Each selected object has a closing obligation published atomically with its claim,
before it can disappear from the live set. Keep the exact user ownership while either
its close callback is outstanding or the object/owned children have not retired. Release
the obligation only after both finish. Natural retirement before claim needs no obligation;
natural retirement after claim cannot erase an outstanding callback. Overlapping closes
claim/count once, but every read sees the same remaining obligation. Cover stream workers,
QUIC objects, SS2 UDP and XUDP, including detached/initializing work.
Automatic AnyTLS/SS2 user-removal cleanup must preserve the same ownership evidence
until work retires if it would otherwise vanish from live rows early. This adds
visibility, not a new automatic close trigger or duplicate-close accounting.

SS2 control close must synchronously claim/mark closing before scheduling I/O;
wrapping the entire old CloseUserSessions call in a goroutine leaves a claim gap
and is not sufficient. Keep the obligation through blocked Interrupt, late link
cleanup, response retirement and owned children, irrespective of RPC cancellation.
Raw-UDP closing availability requires both the claim contract and closing getter;
a live-only legacy provider may still report live counts but cannot prove C4 zero.
See the [bounded-close follow-up](../026-connection-control/ss2-bounded-close-20261201.md)
for the pending source-bound red/green and owning regression gates.

Store metadata on actual active/closing objects, not an ever-growing user history or a
TTL cache. A blocked closer stays visible until it actually finishes; TTL expiry is not
success. A single Core instance owns one random 128-bit hex `instance_id`, shared by
Routing/Handler service responses, created when that Core instance is initialized (not
per RPC, handler or gRPC reconnect). It is not a credential. Restart or a newly created
Core in the same process gets a different ID.
Each handler additionally owns an `inbound_instance_id`, replaced when that handler
is recreated under the same tag. An inbound lifecycle change also interrupts the edit;
new empty registries under a reused tag are not proof that old objects finished.
Managed-slot mutation and handler replacement must have a single coordinated writer.

Live and closing snapshots on a handler must not observe a claim gap: an object appears
live, closing, or retired, never absent from both while a close is pending. An implementation
may use a short shared snapshot read or publication/version-retry across existing registries;
it must demonstrate the invariant without holding locks for network work. Do not sum
independently collected live-then-closing views that can miss a concurrent transition.

For requested users, absence means zero only when `close_state.available == true`,
no relevant truncation is reported, the expected inbound is present and instance ID
and inbound instance IDs match the edit. Unknown, mixed instances, missing services and unsupported fields
cannot satisfy confirmation. Require both no live old row and no old closing obligation;
unrelated users' blocked closers do not block this account. Recheck admission from actual
runtime state before marking an edit complete; single-writer serialization prevents a
future add of `old` from invalidating the proof within that edit.

## C5: Additive RPC Shapes

Field numbers below were checked against `03c68d16` and rechecked before generating
the candidate messages. Reproduction uses protoc `34.1`, protoc-gen-go `1.36.11`
and protoc-gen-go-grpc `1.6.1`. No `protocol.User` wire field changes.

| Location | Proposed addition |
|---|---|
| `common/protocol/user_route.proto` | `UserRouteAttribute { string key=1; repeated string values=2; }`; `UserRouteIdentity { string principal=1; string landing=2; repeated UserRouteAttribute attributes=3; UserRouteIdentityStatus status=4; }` |
| Identity status enum | `UNSPECIFIED=0`, `PLAIN=1`, `VALID=2`, `NONCANONICAL=3`, `INVALID_SYNTAX=4`, `LIMIT_EXCEEDED=5`; no successful empty default |
| `HandlerService.ConnectionUser` | `UserRouteIdentity route_identity=3` |
| `GetConnectionsRequest` | `bool include_closing_users=4` |
| New Handler messages | `ConnectionClosingUser { string user=1; uint64 objects=2; }`; `ConnectionCloseState { repeated ConnectionClosingUser users=1; bool truncated=2; bool available=3; }` |
| `InboundConnections` | `ConnectionCloseState close_state=10; string inbound_instance_id=11;` |
| `GetConnectionsResponse`, `CloseConnectionsResponse` | `string instance_id=2` in each message |
| `InboundClosed` | `string inbound_instance_id=4` |
| `RoutingService` | `GetUserMatcherInfo(GetUserMatcherInfoRequest) returns (GetUserMatcherInfoResponse)`; empty request |
| New `UserMatcherLimits` | uint32 fields: `suffix_bytes=1`, `landing_bytes=2`, `keys=3`, `values_per_key=4`, `key_bytes=5`, `value_bytes=6`, `alternative_bytes=7`, `atoms_per_alternative=8`, `typed_alternatives_per_rule=9` |
| New `GetUserMatcherInfoResponse` | `uint32 grammar_version=1; bool strict_admission=2; bool typed_and_or=3; bool legacy_domain_alias=4; UserMatcherLimits limits=5; uint32 revocation_version=6; string instance_id=7; uint64 rules_generation=8; uint32 structured_rules=9; uint32 alternatives=10; uint32 atoms=11; string identity_lower_profile=12; string route_engine=13;` |
| New `UserMatcherGroup` | `string landing=1; repeated UserRouteAttribute required=2;` (each value is required; blank landing means attribute-only) |
| New `CompiledUserMatcher` | `uint32 grammar_version=1; repeated UserMatcherGroup groups=2;` |
| `ListRuleItem`, `ListRuleResponse` | `CompiledUserMatcher user_matcher=4` on the item; `uint64 rules_generation=2` and `string instance_id=3` on the response |

`grammar_version=1` means UA-1..UA-4 strict admission/typed matching, including default
configs with zero structured rules. `revocation_version=1` is advertised only when C3/C4,
UDS/XUDP and exact untrimmed filters all hold. Consumers require both versions plus
per-target closing availability before rendering attributes. Do not advertise a partial
implementation as version 1. No new `api.services` name: use existing `RoutingService`
and `HandlerService`; a node using attributes needs both enabled.
`route_engine` is `builtin` or `script` from loaded runtime state. The new typed rule
language does not override Lua. Generated attribute policy requires `builtin`; script
mode preserves its current behavior and cannot pass that consumer activation gate.

Capability and ListRule compiled counts/groups come from **one active immutable rule
generation** with the raw rules, not a separately published flag or source-file parse.
Invalid AddRule leaves generation/counts/rules unchanged. User rows parse only their
actually bound identity with the same parser; never substitute current Auth desired data.
`PLAIN` has empty parsed fields because a raw legacy email cannot prove a rendered
principal/landing boundary. Invalid structured rows contain status, not partial facts;
raw user remains in the existing field. Principal attribution still needs consumer context.

With `include_closing_users=true`, `user_rows` must be true; otherwise InvalidArgument.
At most 128 distinct non-empty lowercase filter keys are accepted in that opt-in mode;
validate before a read. Empty filters list all: live and closing lists are each capped
at 4096 rows/inbound with their own truncation flags, sorted by raw identity. Apply user
filtering before either cap. An empty filter string does not select all; all-empty supplied
filters reject in this opt-in mode. Existing non-opt-in request semantics remain unchanged,
apart from the explicit untrimmed-user correction required for principal byte preservation.
Keep response work bounded by configured rules and actual owned objects. No observation
RPC mutates, closes, refreshes a cache, resets counters or creates user history.

An older Core yields Unimplemented for GetUserMatcherInfo or absent additive messages/
instance IDs for old Handler responses; all mean unavailable. RPC reconnect alone is not
a restart or identity proof. Proto changes, deterministic regeneration and real old/new
gRPC contract tests precede a capability declaration.

## C6: Consumer Boundaries And Rollback

2026-12-01 scope decision: this Core specification plans consumer contracts and presentation,
but **does not implement Auth storage/editor, Sidecar synchronization/aggregation or
Portal UI**. Those are dated implementation non-goals for the Core increment, not
requirements waived for activation. Their owners must adopt independent specs before
new identities are emitted; no new IDs in sibling repositories are allocated here.

| Owner | Required consumer work before activation |
|---|---|
| Sidecar | Capability/profile check; slot-aware rendering and C2 journal; C4 confirmation; `/xray-debug.user_matcher` runtime capability/counts and parsed `connections`/closing support; unavailable on old Core; exact raw Stats/snapshot aggregation and route-match CLI parity |
| Auth/Portal | Validated registry-backed attributes and collision policy; desired revision distinct from applied/pending/reconciling status; runtime capability/parsed bound identity via Sidecar, never guessed from config; existing connection UI can show closing/pending without claiming completion |
| Config | Registry/generators and conservative loop/lifecycle/trace parity; both API services; pre-stage candidate capability gate; acceptance, supported-version order and coordinated identity rollback |

The consumer transaction state is producer-owned, not reconstructed by Core from Auth
or exported by RoutingService. Keep both runtime truth and desired state labelled.
Versioned shared vectors are contract fixtures, not a copy of private domain policy.
Changing the selected landing alone keeps today's behavior unless its own consumer
policy separately opts into revocation. `996` retirement and business route classes
remain outside this specification.

Rollback order: stop new edits/rendering; with a still-supported Core replace every
affected account with its original plain identity and credential using C2; revoke all
old structured identities and satisfy C4; publish the preserved legacy rule set; only
then downgrade Core with the existing paired recovery workflow. Pending/unknown edits,
unavailable completion proof or absent rollback account material block downgrade. Do
not keep attribute-bearing carriers alive on an older Core or rewrite historical Stats.
