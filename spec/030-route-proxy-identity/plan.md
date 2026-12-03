# Implementation Plan

## Current Phase

2026-12-03: specification checked before implementation; local implementation,
native protocols, lifecycle/counters, codec/RPC and affected whole-package race
have passed. Bounded fuzz, vet and strict formatting passed. The ordinary whole
suite retained one old fixture port-collision failure; its bounded three-run
repeat and affected whole-package race passed. See [local evidence](local-20261203.md)
for exact scope and limits. Authorized local append commit and isolated clean
two-platform candidate completed; private Config056 records final source and
artifact receipts, including subsequent documentation-only append commits.
No approved artifact, pin or production change.
No unresolved product choice is hidden behind an implementation default.

## Source Findings

| Scope | Inspected behavior | Consequence |
|---|---|---|
| `app/router/router.go` | `PickRouteTags` returns only tag/rule; PickRoute retains config | Add a typed optional decision path; never select twice |
| `app/dispatcher/default.go` | Fast path bypasses Route objects | Carry the action on both paths with wrapper-owner protection |
| `features/routing/router.go` | Router/Route are stable | Do not add required interface methods |
| `proxy/freedom/freedom.go`, `proxy_header.go` | Writes only configured outbound PROXY address metadata | Extend this writer, not a generic link prefixer |
| `common/session/session.go`, inbound workers | User and tag exist; immutable inbound instance is not carried here | Bind it at acceptance, not by later tag lookup |
| `common/mux/server.go` | Client stream metadata can replace source/local | Keep origin identity independent of those tuples |
| `app/router/command/command.go` | Rules can be returned through multiple providers/clones | Scrub secret in every route/control snapshot |

## Work Sequence

1. Add strict route schema/protobuf and reusable Core-owned identity codec.
   Keep the complete wire contract/independent fixtures with its owning package.
2. Compile an immutable per-rule action with private key handling and a
   secret-free inspection representation. Validate initial/runtime targets.
3. Bind original inbound instance state at actual accept; cover stream and
   Hy2 ingress plus Mux.Cool/sing-mux child inheritance.
4. Add a value-returning optional decision path. Preserve legacy fallback,
   owner checks, single matching/webhook and no-action allocation baseline.
5. Add hop-scoped action propagation and the Freedom header write. Explicitly
   reset actions for internal dialers, loopback and forced probe dispatch.
6. Add additive RoutingService runtime inspection and strict redaction; update
   the actual CLI/test-route/routing subscription serializers that share it.
7. Run the complete acceptance matrix, then affected regression/race/fuzz/vet
   and format checks. Record skipped tests as skipped and preserve failures.
8. A formal candidate requires a separately authorized local append commit,
   clean source and the standard Config wrapper's isolated Darwin/Linux build.
   Do not write approved build locations or silently change consumer pins.

## Impact Review

Review router fast/slow/script paths, immutable rule publication and runtime
AddRule, wrapper behavior, balancer picks, loopback and forced OB, internal
`dialerProxy`, statistics, Freedom final rules and old PROXY v1/v2. Inspect both
Mux families, Hy2 relay identities, account removal and same-tag inbound
recreation. The new scope is TCP-to-local-Unix only, not new UDP support.

No action request should add crypto, a key scan or route-object allocation to
the ordinary fast path. Capture before/after allocs and benchmarks with0/1/many
opted-in rules; do not invent percentage thresholds without a baseline. Run
concurrent marked/plain requests to a shared handler and inspect actual bytes.

## Compatibility And Recovery

Unknown Core versions may ignore route fields: block deployment by explicit
capability. Receiver support and certificates precede enabling a route. A new
receiver with the feature absent must keep ordinary HTTP/DNS unchanged. Remove
the route action and restore the old forwarding path before removing receiver
configuration or downgrading Core. Production pair snapshots and bounded
activation belong to Config056, not ad hoc Core commands.

## Evidence

Document/source inspection and the initial compile-only check are complete. Record commands, toolchain,
source/artifact hashes, expected-failure fixtures and actual results here as
implementation proceeds. Specification publication is not implementation,
build qualification, stability acceptance or deployment evidence.

Document check2026-12-03: this family has6 Markdown files and8 relative links;
all targets exist, fenced JSON parses, no unresolved markers/trailing whitespace
were found. The full three-family check covered17 files/22 relative links with
zero errors; tracked `git diff --check` passed in each repository. Runtime
matrix cases remained unexecuted at that document checkpoint. Subsequent
compile-only command: `go test ./infra/conf ./app/router ./app/dispatcher
./proxy/freedom ./app/proxyman/inbound ./app/proxyman/outbound -run '^$'
-count=1 -timeout 2m` passed all six packages; no test cases were executed.
No release build or remote operation ran.
