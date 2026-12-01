# User Route Attributes

- ID: Core spec028, in this repository's independent spec sequence.
- Origin: Core draft008, promoted 2026-12-01; draft008 remains reserved.
- Date: 2026-11-26; design extended and audit revisions applied 2026-11-27; generic attribute
  scope, runtime attribute change (UA-6), canonical byte order and admission inventory revised
  2026-11-30; handshake-race revocation, UDS/XUDP/Hy2-relay runtime boundaries, `spec026` RPC
  invariants, dispatcher pre-stats defense and consumer sync invariants revised 2026-12-01.
- Status: **Implementing**, 2026-12-01 (operator: "开始实现吧"). The user also approved
  local commits and isolated Darwin/Linux candidate builds after verification;
  approved artifacts, production services and consumer pins remain unchanged, with no push
  or deployment. [Algorithm](algorithm.md),
  [contracts](contracts.md), [verification](tests.md), [plan](plan.md), [tasks](tasks.md)
  and [requirements checklist](checklists/requirements.md) belong to this same specification;
  none describes an implemented capability.
- Inspected Core baseline: `9ae56d46eac35d7733e3939b449d3fda58d6edb3` (`app/router/condition.go`
  `NewUserMatcher` / `UserMatcher.Apply`, last changed in `be9f5afd`, the spec010 integration).
  Re-checked 2026-11-30 and audited 2026-12-01 at `03c68d16`: the only later commit changes
  observatory thresholds, not routing conditions, user admission or inbound protocols.
- Owner: Core owns the identity grammar as routing reads it, the `user` matcher prefixes and
  the runtime revocation invariants required by UA-6. Consumers (Sidecar, Auth/Portal,
  xray-config) are listed under [Consumers](#consumers); each specifies its part in its own
  repository when its consumer implementation is authorized.
- Related contracts: [routing and balancing](../../spec/005-core-routing-balancing/spec.md),
  [user domain traffic](../../spec/006-user-domain-traffic/spec.md),
  [sing-mux inbound multiplexing](../../spec/013-sing-mux-inbound/spec.md),
  [Hy2 relay sessions](../../spec/024-hy2-relay-session/spec.md),
  [connection control](../../spec/026-connection-control/spec.md).
- All names and examples below are synthetic, not deployment inputs.
- Mainline integration and promotion review: [2026-12-01 review](promotion-review-20261201.md).
  The documentation is integrated. The follow-up revision resolves PR-01 through PR-03
  at the design level; current implementation progress is in [implementation.md](implementation.md). The promotion
  assigns spec028 without changing the already allocated AnyTLS spec008.

## Problem And Current Boundary

A user's routing identity is one flat string, the user `email` of the inbound account. The
producer (Sidecar) renders it as `<principal>@<landing>`, for example
`alice@example.com@landing-a`. The principal is a Portal account name, which need not
contain `@`; the landing is the chosen logical exit, not necessarily a physical node.
Core's current routing reads only this string:

- `user: ["domain:landing-a"]` compares the text after the **last** `@`, lower-cased, by exact map
  lookup (`app/router/condition.go`). Core never parses the principal.
- `user: ["regexp:…"]` matches the whole string; plain entries compare the whole string.
- Logical choices such as `region-a` can be separate derived accounts with their own credentials,
  chosen by the client, not attributes of one account.

The operator wants further per-user, server-side routing facts beside the landing. The flat
identity is the only per-user fact routing sees, so the facts must travel in it.

Core supports these facts **generically**. An attribute is any key with one or more values;
Core knows no key names, enums or business meaning. This specification's scope is three parts:

1. the attribute identity: grammar, canonical form and admission (UA-1, UA-2);
2. attribute routing: typed `landing:`/`attr:` matching and configuration order (UA-3, UA-4, UA-5);
3. a user's attribute change at runtime and its connection-revocation invariants (UA-6).

`mode` (a policy mode) and `bypass` (domain classes that leave the selected landing, for example
"this user's finance and Google traffic") are the first consumer keys and appear in examples. They
are special cases of the generic mechanism, not Core features.

Rejected encodings (discussion of 2026-11-26):

| Encoding | Why not |
|---|---|
| RFC 5233 `+detail` in the principal | Principals already contain `+` (`alice+x@example.com`); ambiguous |
| Extra dotted labels in the landing (`finance.landing-a`) | Landing names contain dots; ambiguous |
| Base64/JSON, bit masks | Unreadable in logs, stats and dashboards; need a code registry; parsing cost is not the problem |
| Structured per-user field (`protocol.User` tags) | Keeps the identity stable, but changes the user proto, the user-adding API and every inbound's account config; kept as the alternative if identity stability becomes a requirement |
| Derived account per policy flag | Not needed for server-side flags. Distinct client-selectable modes on the same port may need stable derived credentials; mutable policy flags must not enter key derivation. That deployment policy is consumer-owned. |

## User Scenarios And Success Criteria

| Scenario | Priority | Independent acceptance |
|---|---|---|
| US-001: canonical identities and typed routing | P1 | Given legacy and structured accounts, when static/API admission and ordered rules run, exact labelled backends match the independent grammar oracle; malformed new input rejects without mutation or extra DNS/Stats side effects |
| US-002: a runtime attribute edit | P1 | Given live TCP/UDS/Mux/Hy2/UDP objects, when changed slots are replaced and revoked, same-credential reconnects bind the new identity; completion requires no old live/closing objects; partial failures compensate or report unknown/pending without touching unchanged slots |
| US-003: runtime truth and compatibility | P2 | Given started new and old gRPC servers, when clients inspect capability/rules/bound users/closing state, one loaded generation is reported and missing support is unavailable; no file-derived capability or desired-as-effective identity |

| ID | Acceptance criterion |
|---|---|
| SC-001 | All active V cases and independent grammar/AND/OR oracle pass; zero panic, partial admission or stale rule publication |
| SC-002 | Invalid reserved-shape input creates zero per-user Stats/OnlineMap keys and forwards no payload, including forced/default/script paths |
| SC-003 | Deterministic removal/bind/child/close interleavings cannot pass C4 confirmation while an old object can forward or a closer is pending; conflicting/ambiguous/restarted edits never report complete |
| SC-004 | P01-P09 pass their operation/allocation/whole-path budgets; no persistent user-keyed routing cache or extra hot global lock; all measured choices and regressions retained |
| SC-005 | Actual gRPC default/active/old-instance cases pass, additive presence is explicit, no credentials in new fields and bounds hold |
| SC-006 | Before any deployment, supported-platform builds, relevant full/race regressions and separately authorized Akile stability/chain/rollback acceptance pass at the same pinned source |

## UA-1 Identity Grammar

```text
identity   = principal "@" suffix
suffix     = landing *( ";" attribute )
landing    = 1*255( a-z / 0-9 / "." / "-" )
attribute  = key "=" value *( "," value )
key        = 1*32( a-z / 0-9 / "-" )
value      = 1*64( a-z / 0-9 / "." / "-" )
principal  = any string; opaque to Core
```

- `;` separates attributes, `=` joins a key to its values, `,` separates one key's values. Several
  attributes: `alice@example.com@landing-a;bypass=finance,google;mode=us`.
- The suffix starts after the last `@`. Attribute characters exclude `@`, so a principal that
  contains `@` or `;` never confuses a valid suffix. Attribute-bearing identities
  must use this canonical grammar; Core does not lowercase or reorder them.
- Landing names, keys and values never contain `@`, `;`, `=` or `,`.
- The `landing` segment is mandatory and non-empty whenever attributes are rendered. A producer
  rendering attributes for a user on the `auto` landing when `default_route` is unset must still
  emit an explicit landing token (such as `@auto;…`), never `alice@example.com;mode=us` (which
  turns `example.com` into the landing) and never `alice;mode=us` (which lacks `@`).
- An identity without attributes is exactly today's string: users without attributes keep their
  identity, stats names and matching unchanged.
- Version 1 has key-value lists only; a bare flag (`;finance`) is not part of the grammar.

### Format Discriminator

An identity enters the new strict format **if and only if** it has a final `@`
and the text after that `@` contains `;`. Recognize the shape before validating
its contents. This deliberately reserves that suffix shape; it does not identify
whether the producer intended valid attributes.

| Input | Interpretation |
|---|---|
| `bob@Example.com` | Legacy identity; upper-case suffix remains legal |
| `alice@Landing-A;mode=us` | New shape, rejected for non-canonical landing case |
| `alice@landing-a;` | New shape, rejected for an empty trailing attribute |
| `alice;note@example.com` | Legacy; a semicolon before the final `@` does not activate the new format |
| `alice;mode=us` | Legacy username; no `@`, so not a structured identity |
| `alice@landing-a;mode=us` | New shape, canonical if all other grammar/bounds checks pass |

Do not infer a malformed structured identity from capital letters or delimiters
in the principal. Producers additionally validate their intended structured
output, including the mandatory `@<landing>;` separator, rather than relying on Core to detect
every producer error. Inventory existing accounts using the reserved suffix
shape before activation; an old literal collision needs explicit migration.

## UA-2 Canonical Form And Admission

The producer emits one canonical string per attribute set, because the identity is also the
stats name (`user>>>identity>>>traffic>>>…`) and the domain-traffic key (spec006):

- attributes ordered by key, each key once; one key's values ordered and unique;
- the order compares **tokens byte-wise**: the key token, then within a key the value token (Go
  string comparison of the bare tokens). Never sort rendered `key=values` segments or
  `attr:key=value` atoms as whole strings. `-` (0x2D) and digits (0x30-0x39) sort below `=`
  (0x3D), so the segments `a-b=…` and `a0=…` sort before `a=…`, while canonical key order puts
  `a` first (`a` < `a-b` < `a0`). Producers in every language (Go, TypeScript) follow this
  order, not a locale collation;
- only landing, keys and values lower-case; principal and the raw identity remain byte-preserved;
- no attribute with an empty value list; no `;` when there are no attributes.

The generator/Sidecar canonicalizes valid source data **before** submission; Core
strictly validates the submitted new representation and never repairs it. Uppercase
suffix operands, unsorted/repeated keys or values and non-canonical whitespace are
errors, not alternative spellings Core accepts. Principal bytes remain opaque and
case-preserved. Legacy users outside the UA-1 discriminator, including `admin`,
`bob@Example.com`, empty `""` emails and unrendered email/usernames, retain their previous
behavior and are not required to invent a landing or attributes. The new grammar/bounds
never apply to them.

Validation must cover more than `config.yaml`: many runtime identities are built
from Auth data by Sidecar, not rendered into the static Core file. The same strict
validator applies to all account-admission paths and to API-only route changes:

| Boundary | Non-canonical new input |
|---|---|
| Static inbound account identity, configured SOCKS/HTTP authenticated username, or new typed routing expression | `run -test` and startup fail before activation; explain inbound/rule location and reason |
| Runtime AddUser / AlterInbound user-add | `InvalidArgument`, no new user admitted; existing user/service unchanged |
| Runtime AddRule / reload | Reject the entire candidate update; retain previous compiled rules snapshot |
| Sidecar full/delta user-sync plan | Validate the complete local plan before deleting old identities; report/retry rejected desired state, not falsely mark it synchronized |
| Defensive dispatch/route/API evaluation of an invalid new identity that bypassed admission | Reject before registering `Stats`/`OnlineMap` keys or dispatching payload (`routing.ErrRouteDropped` in routing/API); no partial attributes, landing-only rescue or silent default routing |

An invalid runtime update does **not** stop the running Core. The strict validation
is about the route identity field (`email`) and new typed matcher expressions, not
passwords, auth strings, UUIDs or the opaque principal. Do not auto-rewrite stored
Stats keys. Admission failures must not disclose credentials in diagnostics.

`common/protocol.User.ToMemoryUser()` is the shared validation point for ordinary
account conversion and dynamic AddUser, but is **not** the only admission path.
SOCKS/HTTP construct their routing identity from a successfully authenticated
configured username (`proxy/socks/protocol.go`, `proxy/http/server.go`). Validate
those account-map keys during config loading/handler construction too, including
direct protobuf handler construction, not only JSON rendering. Preserve existing
password checks; never accept a client's unconfigured username as routing facts.
SOCKS also constructs an HTTP handler (`proxy/socks/server.go` `NewServer`): propagate
its validation failure rather than discard the returned error. No-auth/empty identities
retain their behavior.

Inventory of identity sources outside `ToMemoryUser` (audited 2026-12-01 at `03c68d16`):

| Source | Kind | Admission |
|---|---|---|
| Hy2 VR (`proxy/hysteria/account/config.go`, `Validator.Get`) | copy of an admitted user's email | none needed |
| SS-2022 single-user inbound (`config.Email`, `proxy/shadowsocks_2022/inbound.go`) | optional configured identity (empty allowed) | validate non-empty `config.Email` in its constructor |
| SS-2022 relay inbound (`RelayDestination.Email`, built by `infra/conf/shadowsocks.go`, used in `inbound_relay.go`) | configured identity (or generated no-`@` `unnamed-destination-…`), not a copy | validate per destination in constructor |
| SOCKS / HTTP account maps (`proxy/socks/server.go`, `proxy/http/server.go`) | configured login names | validate keys in `NewServer`; propagate SOCKS's nested `http.NewServer` error |
| AnyTLS static users (`proxy/anytls/config.go` `Validate`, `proxy/anytls/server.go` `New`) | uses `ToMemoryUser`, but `server.go` `New` discards its error | propagate the `ToMemoryUser` error in `server.go` `New` as well as `Validate`, so direct protobuf construction cannot report a rejected identity as a missing email |
| VMess dynamic generator (`proxy/vmess/inbound/inbound.go` `GetOrGenerateUser`) | constructs `MemoryUser{Email: strings.ToLower(email)}` directly without `ToMemoryUser` | validate before lookup/admission; for accepted structured input preserve its entire raw identity and lowercase only the lookup key; invalid input returns no user/no mutation, with an error-returning private helper; legacy generation remains unchanged |
| MASQUE (`proxy/masque/server.go`) | uses `ToMemoryUser` | covered |
| tun, dokodemo, SOCKS/HTTP no-auth defaults, SS-2022 `unnamed-user-…` | empty email or generated no-`@` name | unchanged |

Runtime defensive rejection in `DefaultDispatcher` (before `getLink`/`WrapLink` creates per-user
`Stats` counters or `OnlineMap` entries) and at the outer `Router.PickRoute` entry (before
`r.script` or rule walking) remains the backstop.

SOCKS, HTTP and MASQUE authenticate with the identity itself as login name
(MASQUE looks it up lower-cased and forbids `:`). Attributes there would become
client credentials, so every attribute change would require a client configuration
change. Producers do not render mutable attributes for name-authenticated users;
Core only validates such names.

User managers differ in email case sensitivity across protocols:

- **Case-insensitive email keys**: SS-2022 (`MultiUserInbound`), VLESS, Trojan, VMess,
  classic Shadowsocks and MASQUE store or compare lower-cased email keys, and spec026
  (`Connections` / `CloseConnections`) matches emails case-insensitively.
- **Byte-exact email keys**: AnyTLS (`s.users[email]` in `proxy/anytls/server.go`), Hy2
  (`Validator.GetByEmail` / `DelByEmail` in `proxy/hysteria/account/config.go`, where a
  case mismatch in `DelByEmail` silently deletes nothing) and WireGuard (`GetUser` in
  `proxy/wireguard/server.go`) compare `Email` with exact `==`.

Therefore: (1) producers enforce uniqueness across account slots sharing an inbound
using the same **Go `strings.ToLower` key**, including its Unicode mapping, as Core's
case-insensitive managers and spec026. This is not ASCII-only folding, locale casing,
Unicode normalization or full Unicode case folding. The capability reports its
`identity_lower_profile` with the build's `unicode.Version`; producers use the same
Go authority/shared vectors, not an unchecked JavaScript lowercasing substitute.
The same principal on distinct inbounds is not a collision. (2) Producers pass
the **exact byte-identical** admitted `Email` (preserving principal case and leading/trailing
principal bytes) to `RemoveUser`, `GetInboundUsers`, `GetConnections` and `CloseConnections`.

V1 acceptance bounds: suffix 512 bytes, landing 255, at most 8 distinct sorted keys,
at most 16 distinct sorted values per key;
keys 32 bytes, values 64. Repeated keys/values reject rather than deduplicate.
The fact-array capacity `maxFacts = maxKeys * maxValuesPerKey = 128` is derived,
not another independently configurable business limit; retain checked writes.
Bound raw input before processing; the producer refuses an invalid/oversized
identity before user sync.
Do not impose these new bounds on legacy raw usernames or silently truncate input.
The parsing algorithm and malformed-input boundary are in [algorithm.md](algorithm.md).

## UA-3 Structured Matching

The new typed language uses deterministic delimiters, **not regular expressions**:

```text
alternative = atom *( ";" atom )
atom        = "landing:" landing / "attr:" key "=" value
```

- One string in `user` is an AND group; different strings remain OR alternatives.
  The complete `user` condition is still ANDed with the request's `domain`, inbound
  and other rule fields. Routing rules retain their existing first-match order.
- `landing:<name>` matches the logical name after the final `@`, before the first
  `;`. New operands and attribute-bearing identities must already be lower-case;
  comparison is exact, not a hostname-suffix or wildcard test. On an old
  no-attribute identity, `landing:` uses exactly the legacy `domain:` comparison:
  Go `strings.ToLower` of the suffix, which is Unicode case mapping (U+212A KELVIN
  SIGN lowers to `k`). The alias and the new prefix therefore never disagree.
  It permits logical choices such as `region-a` or `auto`; it does not require a fleet node.
- `attr:<key>=<value>` tests canonical exact set membership. Repeating a key with
  different values in a group requires **both**, not either.
- Example: `landing:landing-a;attr:bypass=google;attr:mode=us` requires all three.
  `attr:bypass=finance;attr:bypass=google` requires both bypass values.
  OR uses two array entries. A matcher atom has one value; commas are valid only
  in the identity's value list, not shorthand for OR in a predicate.
- `mode` names a policy mode; `landing` names the selected logical exit. Do not
  reuse `route` for the mode: existing consumer `route_id`, `routesync` and route
  catalogs already refer to the landing. These existing API/code names do not
  change in this specification. A business registry may make `mode` single-valued and
  `bypass` multi-valued; Core remains a generic set matcher, without country enums,
  business cardinality or financial classifications.
- A missing attribute makes its predicate **false**, not an error and not an
  implicit default. Core never inserts `mode=hk` or `mode=us`. Defaults belong to
  the producer/policy registry and generated fallback rules. V1 has no negation;
  generated rules must deliberately cover users without optional attributes.
- New expressions are serialized without whitespace, with lower-case operands,
  an optional landing atom first, then unique attribute atoms sorted by bare token
  byte order (`key`, then `value`, matching UA-2). Source authoring can be friendlier:
  the generator validates meaning and emits that one form. Core checks it, without
  normalizing it. Reject empty atoms, unknown/mixed operators, conflicting landing atoms,
  invalid characters/limits and malformed assignments at config/API load (`RoutingRule.BuildCondition`);
  never drop just the bad atom.
- V1 compiler limits: 2048 bytes and 16 atoms per new alternative, 128 typed
  alternatives per rule. Check raw bounds; do not remove duplicate atoms to make
  invalid input fit. OR-array ordering is not constrained; outer rule ordering
  remains significant. These limits do not cap old exact
  username lists; bound changes require benchmark and compatibility evidence.
- No parentheses, `&&`, `||`, negation, wildcard or regexp inside a typed group.
  No domain-policy syntax or destination DNS resolution is introduced here.

Compatibility dispatch is explicit. Existing plain entries remain byte-exact
full-identity matches and `regexp:` stays an opaque legacy path, including its
semicolons and existing invalid-pattern behavior. **Never split all `user` strings
on `;`.** Only the reserved new `landing:`/`attr:` forms enter the group parser.
Old `domain:` is a compatibility alias for a single landing predicate; generators
write `landing:` and never extend `domain:` into a compound language. Before
activation inventory legacy literals using a newly reserved prefix and legacy
suffixes using reserved attribute delimiters; collisions require an explicit
migration, never an inferred reinterpretation. Existing no-attribute domain/regex/
exact test vectors, including case and non-ASCII legacy cases, must stay valid.

Core's built-in loopback loop check (`app/router/loops.go`, spec018) treats any non-`inbound_tag`
condition field on `RoutingRule` (`user_email` included) as a condition that may hold; typed
`landing:`/`attr:` entries remain in `user_email` and preserve spec018's soundness without change.

New generation and new groups use no regexp, and do not fall back to regexp on a
parse failure. Removing existing standalone regexp support is a separate migration,
not authorized by this specification. Its cost is excluded from the new algorithm's bounds.

Compilation, request-scoped reuse candidates, bounded lookup, honest complexity bounds
and allocation/CPU gates are specified in [algorithm.md](algorithm.md). This replaces
the earlier per-matcher nested-map sketch; no O(1) worst-case hash claim is made.

## UA-4 Compatibility And Failure Modes

| Core | Identity without attributes | Identity with attributes |
|---|---|---|
| with UA | legacy matching unchanged; new typed matching available | canonical identity admitted; non-canonical identity rejected at admission |
| without UA | legacy matching unchanged; new prefixes are ordinary exact usernames | **`domain:` fails** (the whole suffix is compared); new `landing:`/`attr:` and AND groups are ordinary exact strings and do not provide the intended matching |

Hence:

- every Core that receives identities with attributes must support UA before the producer
  renders them;
- a configuration using new prefixes/groups must be refused for an unsupported Core;
  old `run -test` can accept them as literal names and is not a capability check;
- rollback stops new rendering and moves every affected entry back to plain identities
  with the UA-6 change sequence (its close step included) before Core goes back.
  Account changes alone do not retire existing authenticated carriers.

Changing attributes changes the raw identity and raw Stats name. Live objects keep the
identity they authenticated with; UA-6 defines how a change takes effect.

## UA-5 Configuration Method

Decisions happen on the entry node, the only node that sees the user's identity. A downstream node
sees the relay's own identity, so an attribute cannot steer it; if a downstream choice is needed,
the entry node selects a different downstream identity.

1. **Registry.** Declare keys, values, cardinality, target and precedence once.
   Domain classes derive from reviewed, versioned operator rule sources, not a
   second ad hoc list hidden in the matcher. DAT generation and business defaults
   belong to configuration consumers. A bypass does not intrinsically mean
   Freedom/direct on the entry node.
2. **Per user.** Portal sets `bypass = [finance, google]` for the user.
3. **Identity.** The producer renders `alice@example.com@landing-a;bypass=finance,google;mode=us`.
4. **Rules.** One rule per registered value, generated from the registry, placed **before** the
   landing rules, ANDed with the entry inbound and the value's domains:

```json
{
  "routing": {
    "rules": [
      {"inboundTag": ["entry-in"], "user": ["attr:bypass=finance"],
       "domain": ["ext:example.dat:FINANCE"], "balancerTag": "bypass-balancer"},
      {"inboundTag": ["entry-in"],
       "user": ["landing:landing-a;attr:bypass=google;attr:mode=us"],
       "domain": ["geosite:google"], "balancerTag": "selected-bypass-balancer"},
      {"inboundTag": ["entry-in"], "user": ["attr:bypass=google"],
       "domain": ["geosite:google"], "balancerTag": "bypass-balancer"},
      {"inboundTag": ["entry-in"], "user": ["landing:landing-a"],
       "domain": ["ext:example.dat:AI"], "balancerTag": "landing-a-balancer"},
      {"inboundTag": ["entry-in"], "balancerTag": "default-balancer"}
    ]
  }
}
```

   These are grammar examples, not final production policy. The selected compound
   override is deliberately before the general Google bypass; reversing them would
   shadow it. The generator must test the intended overlap and precedence.
   Generic bypass rules need no per-user copy. Landing-specific exceptions grow
   with explicit policy combinations, not with the account count.
5. **Order and overlap.** The first matching rule wins. A domain in two lists (for example a
   Google-hosted AI service in both `geosite:google` and the AI list) follows whichever rule comes
   first; the registry states the intended precedence and the generator orders rules by it.
6. **Verification.** For a test user with attributes: a finance domain logs
   `[entry-in -> bypass-balancer]`, an AI domain still logs the landing balancer, and the identity
   appears with its attributes in `GetConnections`. A user without attributes is unchanged.
7. **Rollout and rollback.** Core capability first, validate/publish generated rules,
   then producer identities. Wait for user-sync acknowledgement and apply the UA-6
   revocation sequence; roll back in reverse with a retained supported version. Do not
   infer safety from the successful parse of a configuration by an old Core.

The former deployment section and verification IDs V-025/V-026 were moved on
2026-11-27 to xray-config: entry policy/compatibility stays in draft012, while
single-port migration is deferred separately in draft013. V-025 now maps to
Config013 R01 (via reserved Config012 C01); V-026 maps to Config012 C02. This specification retains only
generic identity/matcher, runtime revocation, control-plane and compatibility requirements; it does
not prescribe an operator's listeners, domain classes or exit topology.

## UA-6 Attribute Change At Runtime

Attributes are mutable per user (Portal edits). A different attribute set renders a
different canonical identity, so an attribute change is an identity change. Live
objects keep the identity they authenticated with. In particular, ordinary Hy2 caches
its authenticated `MemoryUser` for new streams, Mux.Cool carriers carry no per-stream
user recheck, and SS-2022 `RemoveUser` keeps TCP connections by design (spec026).

**Decision (operator, 2026-11-30):** an attribute change closes **all** of the user's
live objects bound to the old identity, TCP included, and the client reconnects with
the new identity. No connection keeps the old attributes until it ends on its own.

The producer runs this per-account sequence on each entry Core. The detailed
state machine, failure budgets, binding proof and RPC shapes in [contracts.md](contracts.md)
are normative parts of UA-6, not optional implementation suggestions:

1. **Validate and diff per slot.** Check the whole desired plan before touching any
   old account. Compare each managed `(inboundTag, accountSlot)` individually: if an
   identity is unchanged (including `autoAliasRouting` regional slots), leave its
   account and connections untouched. Serialize edits to the same managed account;
   record Core/inbound instance IDs, exact old/new identities, original account
   material and each slot's acknowledged/ambiguous transition in a recoverable
   producer journal before the first mutation. No node-wide user deletion.
2. **Replace.** For each changed account, call `RemoveUser(old)` with the **exact admitted
   `old` bytes**, then `AddUser(new)` with the same credential, on every inbound carrying
   that account. Do not batch-remove an entire fleet user list before adding replacements.
   - The old identity must leave first: SS-2022 rejects a duplicate key
     (`proxy/shadowsocks_2022/inbound_multi.go`) and AnyTLS a duplicate password
     (`proxy/anytls/server.go`). There is no atomic rename.
   - Authentication attempts in this gap fail, and the client retries them.
   - SS-2022 `RemoveUser` already closes the old identity's UDP sessions, and AnyTLS
     `RemoveUser` closes its live sessions.
3. **Compensate.** If replacement fails before all changed slots are admitted, stop
   forward mutation. Reconcile actual `GetInboundUsers` on the same Core/inbound
   instance; a read is not a fence for an ambiguous in-flight mutation. Until its
   outcome is settled, retain `reconciling` without further writes. On a confirmed
   slot owning this attempt's acknowledged `new`, remove `new`
   **before** restoring `old` with its original credential; on a confirmed empty
   slot restore `old`; a slot already owning the exact old account needs no write.
   Never remove an unrelated/conflicting identity or blindly replay a timed-out add.
   Restore changed slots in reverse order and report failure, even when compensation
   succeeds. A second API/network failure leaves a visible `reconciling` state with
   bounded retries, not a false success or an impossible guarantee of zero gap.
   AnyTLS sessions and SS2 UDP sessions already closed by `RemoveUser` cannot be
   resurrected. Unchanged slots remain untouched. New edits wait for reconciliation.
4. **Close.** Once every changed slot is admitted as `new`, keep that state and call
   spec026 `CloseConnections(users: [old], tags: [changed inbounds])` with exact raw
   old identities. Group only identical old-identity/changed-tag pairs; do not union
   different per-inbound identities into a user/tag cross product. A close timeout
   does not roll back a successful account replacement;
   it leaves the edit `revocation_pending`. The existing `pending` field describes
   only the current call, not completion of earlier calls. The close covers:
   - bound stream entries on **both TCP (`tcpWorker`) and Unix domain socket (`dsWorker`)**
     listeners: SS-2022, VLESS, Trojan, AnyTLS, and Mux.Cool and sing-mux carriers together
     with their streams;
   - Mux.Cool `XUDP` sessions owned by `(inboundTag, lower(old))` so a reconnecting carrier
     cannot reattach an old outbound route via `GlobalID`;
   - Hy2 QUIC connections authenticated as `old`;
   - a relayed Hy2 user's streams and UDP sessions (when relay identities are explicitly
     re-negotiated; see relay constraint below), leaving the owner connection open;
   - SS-2022 UDP sessions.

   Closing only after the new identity is admitted keeps the reconnect out of the gap.
5. **Confirm.** Call `GetConnections(users: [old], user_rows: true,
   include_closing_users: true, tags: [changed inbounds])`. On the same `instance_id`
   and per-target `inbound_instance_id` used for replacement/close, every target must
   report `close_state.available`, no truncation, no live row for `old` and no
   non-zero `close_state.users` row for it.
   The new per-user closing state remains until both the close callback and owned
   object/child retirement finish. A missing unsupported field, another Core instance,
   missing inbound or timed-out read means unknown/pending, never success. Do not use
   repeated zero-selection closes or aggregate inbound `closing == 0` as a substitute.
   Poll read-only under a 10-second attempt budget; retain/reconcile pending work
   after that budget. Acknowledgement is per Core; there is no fleet-wide transaction.

Core requirements for this sequence (audited 2026-12-01 against `03c68d16`):

- **Close the post-lookup / pre-bind handshake race.** In current Core, protocols look up
  the `*protocol.MemoryUser` early in handshake decoding (for example VLESS
  `DecodeRequestHeader` in `proxy/vless/encoding/encoding.go` calls `validator.Get(id)`
  before reading addons, command and target address from the network; Hy2 `AuthHTTP` in
  `transport/internet/hysteria/hub.go` calls `validator.Get(auth)` outside the lock that
  registers `quicStats.SetUser`), while `boundDispatcher.observe` (`app/proxyman/inbound/worker.go`)
  binds `entry.email` only at the **first `Dispatch`**. A connection that looked up `old`
  just before `RemoveUser(old)` and remained `Unbound` during `CloseConnections([old])`
  would otherwise escape both `CloseConnections` and Step 5 `Confirm`, then bind `old` and
  stay open (including as a Mux.Cool carrier).
  - Core fix: publish the authenticated identity in its existing ownership registry
    **before** revalidating exact current identity membership. A check before
    publication alone is forbidden. If publication precedes the close snapshot,
    that snapshot owns/cancels the entry; otherwise post-publication validation sees
    the earlier removal and refuses dispatch. Claimed/cancelled entries cannot admit
    new child work; ownership stays visible until started work is joined. Entry
    admission and close use short local state transitions, never locks held across
    route selection, network I/O or callbacks. Revalidation compares a single current
    `GetUser` result's exact `Email`; it does not trust a lowercased key alone.
  - Hy2 fix: publish `SetUser` then revalidate the current admitted account before
    returning `StatusAuthOK` or starting UDP service, with the equivalent claim/
    cancellation ordering. Already-bound Hy2 streams/UDP sessions also participate;
    `entry.email != nil` is not a reason to skip the revocation barrier. VR copies
    compare admitted identity, not pointer equality. [contracts.md](contracts.md)
    enumerates both schedules and child/XUDP publication obligations.
- **Include Unix-socket stream workers (`dsWorker`).** In `03c68d16`, `dsWorker`
  (`app/proxyman/inbound/worker.go`) passes raw `w.dispatcher` instead of `boundDispatcher`
  and `AlwaysOnInboundHandler.streamWorkers()` (`app/proxyman/inbound/connections.go`)
  collects only `*tcpWorker`. Core must wrap `dsWorker` dispatches with `boundDispatcher`
  and include `dsWorker` in `Connections()` and `CloseConnections()`, so UDS entry listeners
  (such as Unix PROXY-forwarded inbounds) obey the same spec026 visibility and UA-6 close
  guarantees.
- **Exact selection without whitespace trimming.** `emailSet` in
  `app/proxyman/command/connections.go` currently calls `strings.TrimSpace` on requested
  `users`/`exclude_users`, whereas `UA-1` keeps principal bytes opaque. Core must not trim
  leading/trailing bytes from non-empty user filter entries in `GetConnections` /
  `CloseConnections`. Matching keeps Go `strings.ToLower` semantics, backed by
  UA-2's matching uniqueness profile; neither the new identity nor unrelated users
  (including a shared Hy2 relay owner) are ever closed.
- **Mux.Cool `XUDP` ownership and eviction.** Global `XUDPManager` (`common/mux/server.go`)
  currently keeps detached `XUDP` sessions up to 60 seconds keyed only by 8-byte `GlobalID`,
  allowing a new carrier to reattach without checking inbound or user identity (keeping the
  old outbound link and bypassing updated attribute routing). Core must bind each `XUDP`
  entry to `(inboundTag, strings.ToLower(userEmail))`, refuse `GlobalID` reattachment across
  different inbounds or user identities, and close/delete matching `XUDP` sessions during
  `CloseConnections`. Initializing as well as detached sessions carry ownership before
  network dispatch; close claims them without an initializer publishing a replacement
  after the snapshot. Existing XUDP locking only protects short state publication;
  all dispatch/close I/O is outside it. No cross-user eviction to resolve an ID conflict.
- **Hy2 relay boundary (spec024).** Mutable user attributes are rendered on direct client
  entry inbounds, **not** on trunk Hy2 relay identities. In `transport/internet/hysteria/hub.go`,
  `MemoryAccount.MayRelay` checks exact email strings at connection negotiation and
  `QuicConnDetail.Relay` records the negotiated string once, whereas `relayedUser(index)`
  re-queries `validator.Get(auth)` by credential. Replacing a relayed user's email under the
  same `auth` without updating the owner's `Relay` list would break new owner handshakes
  (`RelayStatusDenied`) while causing existing owner connections to serve the new email
  without `MayRelay(new.Email)` re-authorization and to report stale `QuicConnDetail.Relay`
  names (violating CP-2). Core and config gates therefore forbid attribute-bearing identities
  in Hy2 `relay` lists unless a separate spec revision updates owner grants and relay detail
  reporting atomically.
- **Fresh identity on reconnect.** A reconnect authenticates against the current account
  set and binds the new identity: Hy2 looks the account up at authentication, and stream
  workers bind at first dispatch. Tests assert the new attributes on reconnected objects, not
  only that the old ones closed.
- **No automatic trigger.** `RemoveUser` keeps its spec026 semantics for other flows; the
  close is an explicit producer step.
- **Capability.** The producer enables attribute rendering on an entry only when that
  Core advertises both UA matching and the UA-6 connection-revocation capability (spec026
  `CloseConnections` plus UDS/bind-barrier/XUDP revocation and per-user closing observation).
  Capability version 1 is advertised only when all these requirements hold; individual
  RPCs existing is insufficient. Unsupported inbound implementations report closing
  observation unavailable and cannot be attribute-rendering targets.
- **Stats.** Old raw Stats and domain-traffic keys stop growing and new ones start;
  principal aggregation is consumer-owned (V-023).

Remaining protocol non-goals (unchanged from spec026):

- **SS-2022 relay UDP and classic non-2022 UDP workers.** `inbound_relay.go` UDP sessions
  carry static configured hop identities, not mutable user attributes; classic non-2022
  Shadowsocks `udpWorker` is not an entry user-sync protocol.

A landing-only change is also an identity change. Whether it adopts the same close step
is the consumer's decision; this specification does not change today's landing-change behavior.

## Control Plane

- CP-1/CP-2/CP-4: proposed read-only `RoutingService.GetUserMatcherInfo` reports
  grammar/revocation versions, strict admission, limits, lowercase profile, Core instance
  and loaded compiled-rule counts. `ListRule` keeps raw entries and adds typed groups
  from the same immutable generation. [C5](contracts.md#c5-proposed-additive-rpc-shapes)
  fixes proposed additive field numbers and presence semantics. No new API service;
  attribute nodes need existing `RoutingService` and `HandlerService`.
- CP-2/CP-5: add an optional parsed identity to runtime user rows in spec026
  `GetConnections`: principal, landing, bounded attributes and parse status
  (`plain`, `valid`, `noncanonical`, `invalid_syntax`, `limit_exceeded`). These last
  statuses are for diagnostics/defensive evaluation, not normally admitted users.
  New opt-in `include_closing_users` adds separate per-user outstanding closing state,
  not an interpretation of `pending` from another call. Core and inbound instance IDs
  guard restart/handler replacement. Live/closing snapshots have no transition gap.
  Filtering precedes independent 4096-row caps; truncated/unsupported snapshots cannot
  prove completion. [C4](contracts.md#c4-per-user-closing-observation) defines lifecycle
  retention and zero proof without unbounded close-operation history.
  Capability reports strict canonical admission explicitly. Use the same Core parser
  and the connection's bound user, not Auth's newer desired account. Original
  identity remains available; no password/key is added. RPC parsing is outside the
  traffic fast path and cannot share a mutable routing-decision frame.
  Legacy `PLAIN` rows do not decompose a possibly ambiguous email into a Portal
  principal/landing. Consumer rendering context remains necessary for attribution.
- CP-6: unsupported RPC is `Unimplemented`; missing additive user fields mean
  unavailable, not an empty valid attribute set. A raw string alone proves no
  matcher capability. Sidecar checks capability and rechecks after reconnect;
  reconnect is not itself a restart or capability-version proof. The pre-stage
  config gate also verifies the approved candidate's advertised capability.
- CP-7: test a started instance with real gRPC, default/no-feature and active
  feature configurations, hot add/remove failure and an older server. Capability
  presence, loaded rules and current user identity are separate assertions.
- CP-8: Sidecar `/xray-debug.user_matcher` shows runtime support/limits/counts;
  connection users expose parsed identity and validity, or unavailable. Portal
  displays capability/effective identity separately from edited desired attributes.
  The 2026-12-01 Core-only scope explicitly defers their implementation, not the
  activation gates. [C6](contracts.md#c6-consumer-boundaries-and-rollback) assigns
  consumer-owned specs and tests before rendering attributes; no private policy or
  sibling specification is duplicated or allocated here.

## Consumers

- **Auth/Portal**: per-user attribute storage, an editor limited to a registry of allowed keys and
  values, validation of the UA-1 character sets, non-empty landing requirement and bounds,
  case-insensitive principal collision prevention, and delivery to the producer through the
  existing sync API.
- **Sidecar** (producer):
  - Renders canonical identities only on direct-entry route-rendering nodes with verified
    Core UA + UA-6 capability; never renders mutable attributes onto name-authenticated
    (SOCKS/HTTP/MASQUE) or Hy2 `relay` identities.
  - Emits an explicit non-empty `landing` (such as `@auto;…`) whenever attributes are present,
    even if `DefaultRoute` is empty.
  - Fixes reverse mapping and account matching (`routesync.go` / `usersync.go`):
    `PortalEmailOf` currently strips a suffix only after two `@` characters, and
    `MatchesPortalEmail` currently uses `strings.HasPrefix(xrayEmail, portalEmail+"@")`,
    which falsely matches `alice@gmail.com@landing-a` against a plain username `alice`.
    Use known rendering context, exact slot tracking and shared vectors to distinguish a
    plain email, plain username, rendered primary identity, admin and `autoAliasRouting`
    regional alias identities; never guess from `@` count or naive prefix matching.
  - Diffs `(inboundTag, accountSlot)` precisely in both `fullSync` and `deltaSync`: an
    attribute edit replaces and closes **only** the changed primary slot via the UA-6
    5-step per-user sequence (with journaled Step 3 compensation or visible unresolved
    outcomes on partial failure),
    leaving unchanged regional alias accounts (`jp`/`sg`/`tr`/`tw`/`kr`) and their live
    connections untouched, and eliminating `fullSync`'s fleet-wide remove-all-then-add-all
    authentication gap.
  - Preserves raw user Stats/domain buckets/snapshots. Defines principal-level display
    and query aggregation across old/new attribute variants without replaying or
    recounting raw history; uncontrolled attribute Prometheus labels are not enabled.
  - Updates `cmd/xray-route-match` alongside the Core grammar.
- **xray-config**: the attribute registry (each value's domain matchers and target), the generated
  rules and their order, the capability gate, acceptance and rollout order
  ([Configuration Method](#ua-5-configuration-method)). Update every consumer tool that inspects
  `routing.rules[].user` so none assumes `domain:` is the only typed prefix:
  - `scripts/xrayctl_lib/route_trace.py` (static trace);
  - `scripts/xrayctl_lib/route_loops.py` (fleet loop checker F2: must recognize `landing:` and
    `attr:` groups as possibly/definitely matching rather than treating them as literal exact
    usernames, preserving its "never miss a loop" invariant);
  - `scripts/xrayctl_lib/lifecycle.py` and `scripts/xrayctl_lib/route_rename.py` (route
    retirement and rename matchers);
  - acceptance and Portal's current grouping by the entire `@` suffix.
  Entry classification and explicit target forwarding belong to xray-config
  draft012. Client-mode/port consolidation belongs to its deferred draft013,
  not this public Core contract.

## Verification Plan

[tests.md](tests.md) preserves V-001 through V-008 and extends them with group
semantics, token byte-order vectors, independent-oracle/fuzz tests, operation-count
complexity assertions, allocation and full-router benchmarks, hot-update races,
handshake-window and UDS/XUDP revocation, protocol carriers, real gRPC, consumer
parity and rollback. A fast parser microbenchmark alone cannot qualify the feature.
[algorithm.md](algorithm.md) defines what the performance claims include, exclude
and must measure.

## Decisions

- D1 (2026-11-26): keep the flat identity (encoding in the string) rather than a structured user
  field or a derived account.
- D2 (2026-11-26): attributes follow the landing segment, introduced by `;` (operator: `;` over
  `#`), in the operator's form `…@<landing>;bypass=finance,google`.
- D3 (2026-11-26): three separators: `;` between attributes, `=` key to values, `,` between values
  (operator's question on several attributes).
- D4 (2026-11-26): Core treats the principal as opaque; the final `@` locates the suffix.
  Strict new-format validation applies only when that suffix contains `;`.
- D5 (2026-11-27): `landing:` replaces newly generated `domain:` user selectors;
  retain old single `domain:` compatibility. Destination `domain` is unchanged.
- D6 (2026-11-26): semicolon means AND within one typed user alternative; the array remains OR.
- D7 (2026-11-26): new matching uses deterministic parsing and exact membership, not regex.
  Standalone legacy regexp is isolated compatibility, not a new-rule generation path.
- D8 (revised after audit): compile once and benchmark repeated bounded parsing
  against a shared decision-local view, including DNS retry passes and principal
  length. Avoid repeated work where measurements justify it; do not mandate a
  `Rule`/`ConditionChan` signature change in advance. Publish the selected cost
  bound honestly; no per-atom full-identity scan.
- D9 (revised after audit): use bounded spans and binary attribute lookup, with no
  nested rule-by-attribute search or quadratic pairwise simplification. Preserve
  existing legacy `domain:` map lookups. Benchmark map versus sorted indexing for
  new landing buckets before choosing that index. The initial
  non-canonical runtime sorting/union proposal is superseded by D11: linear strict
  identity validation, no runtime sorting, then `A log F` membership queries.
- D10 (2026-11-26, superseded for document status by D17): keep the then-current design
  in draft; implementation and deployment need separate authority.
- D11 (2026-11-27 clarification): generator/Sidecar emits canonical new identities
  and typed expressions; Core rejects non-canonical input at startup or runtime
  admission/update, never repairs it. Keep old plain identities compatible. A
  failed dynamic update preserves the live service and previous valid state.
- D12 (2026-11-27 audit): reserve exactly the final-`@` suffix containing `;` for
  strict identities; use `mode`, not `route`, for policy modes; validate configured
  SOCKS/HTTP authenticated usernames as well as `ToMemoryUser` conversions.
- D13 (2026-11-27 ownership, revised scope): Core predicates see missing facts as
  absent; business defaults and entry/target forwarding belong to xray-config
  draft012. Single-port migration is separately deferred in Config draft013 and
  is not a prerequisite for draft012. V-025/V-026 stay reserved here.
- D14 (2026-11-30 operator decision): canonical attribute/atom ordering compares bare `key` and
  `value` tokens byte-wise (`a` < `a-b` < `a0`), never whole `key=values` segments; runtime
  attribute edits close **all** live objects bound to the old identity via the UA-6 5-step
  `Validate -> Replace -> Compensate -> Close -> Confirm` sequence so clients reconnect under the
  new identity immediately.
- D15 (2026-12-01 source audit): close the post-lookup/pre-bind handshake race in
  `boundDispatcher` and Hy2 `AuthHTTP`; extend spec026 tracking/closing to `dsWorker` (UDS);
  bind and evict Mux.Cool `XUDP` sessions by `(inboundTag, lower(email))`; forbid mutable
  attributes on Hy2 `relay` targets; require `user_rows: true`, per-user closing completion
  on the same Core/inbound instance and untrimmed exact user filters in UA-6 `spec026`
  calls (the original repeat-`pending == 0` proposal is superseded by D16); run defensive reserved-shape checks before
  `DefaultDispatcher` registers `Stats`/`OnlineMap` keys and before `Router.PickRoute` enters
  `r.script`; and require slot-accurate diffing in Sidecar so regional aliases are untouched.

- D16 (2026-12-01 promotion preparation): C2 resolves partial replacement by acknowledged
  inverse operations and a persistent unknown/reconciling state; actual-user reads are not
  in-flight mutation fences. C3 requires publish-before-revalidate plus child ownership.
  C4/C5 choose bounded current per-user closing state and Core/inbound instance IDs,
  preserving the old `pending` meaning. V1 numeric limits are fixed as acceptance bounds;
  Go Unicode lowercase profile and structured VMess raw-byte preservation are explicit.
- D17 (2026-12-01): operator approved promotion ("很好，转正吧"). Move draft008 to
  Core spec028 with Approved status; reserve draft008 and retain all UA/V/P identifiers,
  historical evidence and task state. Implementation, consumer adoption and deployment
  have not started as part of this documentation action.

## Remaining Gates, Not Unresolved Semantics

- Shared request parsing and new landing indexing are measured implementation choices,
  selected by T006/P01/P05/P08/P09 without weakening correctness or legacy compatibility.
- The acceptance budget is zero additional common-path allocations and <=5% legacy/
  configured-but-unused whole-path CPU regression with repeatable confidence evidence;
  inconclusive/noisy measurements require more samples, not a declared pass.
- Core promotion does not start Auth/Sidecar/Config implementation. Their own specs and
  C2/C4 consumer adoption remain prerequisites for emitting any new identities (C6).
- Landing-only revocation, business enums/defaults, legacy-regexp removal, user mutation
  exactly-once/fence APIs and port retirement are explicit non-goals, not silent follow-on work.
- Recheck proposed proto numbers against the actual implementation base before generation.
  All task/validation evidence is pending; approval is not a feature-completion claim.
