# Control Plane And Codec Execution Evidence

Date: 2026-12-03. Local implementation evidence only; no commit, push, release
build, approved artifact, pin or deployment change is authorized or performed.

## Compatibility Follow-Up: Source Only

After the initial checks below, integration review clarified that FR-012's no-raw-email
aggregate boundary does not remove existing administrative RoutingContext.User
or ListRule user matchers. The initial implementation over-applied redaction.
The source now restores the existing User selector for TestRoute and routing
events: default/all fields and explicit `user` return User, while selectors
that omit it still omit it. New action metadata remains claims/key-free;
GetProxyIdentityInfo still contains no raw user; identity keys remain forbidden
in every inspected provider/response. No RPC field number or wire schema changed.

The new tests distinguish these boundaries and cover both TestRoute and real
gRPC subscriptions with default, explicit-user and without-user selectors.
This compatibility follow-up is source-only: no Go test, race, vet, build or
timed fuzz was run after it. Earlier PASS results are historical evidence for
the prior source, not verification of this revised source. Final targeted/race
verification awaits the main agent's scheduling. Only source formatting,
protobuf generation and static diff checks are performed in this follow-up.

Source-only follow-up SHA-256 (superseding the initial source hashes below):

```text
c862e65fa8c2a83bf88e67dc033d13fbbc97237e5a31b091441b7e4de83c1851  app/router/command/command.pb.go
e60c92a5f4fe0b979d22b457afa4aad21ccb627ac08b130370b9f7f0d095dd70  app/router/command/command_grpc.pb.go
308dd2e4bd0a24337ebfae28cb19a12d6e2324836a52da4fb22b9a44d9ac5dd9  app/router/command/config.go
af36e92f585bb78b651114353f371c267dad84dcd468a43a444d569e608e5d71  app/router/command/proxy_identity_test.go
```

## Ownership And Source

Base HEAD: `919ec6e40fb1a2584a00040fdb7cf44027f03ac7`. This was a shared dirty
worktree under explicitly authorized parallel implementation, not a clean
release source. The main agent owned the route schema/admission, dispatch,
authenticated origin, Freedom writer and `proxyidentity/action.go`.

This worker changed only:

- `app/router/command/command.proto`, its two generated Go files,
  `command.go`, `config.go`, `command_test.go`, and new
  `proxy_identity.go` / `proxy_identity_test.go`.
- New `features/routing/proxy_identity_observation.go` and
  `app/router/proxy_identity_observation.go`.
- Existing `common/protocol/proxyidentity/codec.go` and new `codec_test.go`.
- This new evidence document. The shared spec/plan/tasks were not edited.

Toolchain: Go `go1.27.0 darwin/arm64`; fixed private compiler
`../xray-config/.cache/anytls/tools/protoc/bin/protoc` (`libprotoc 33.5`);
`protoc-gen-go v1.36.11`, `protoc-gen-go-grpc 1.6.1`. Generated compiler stamps
are the real `v6.33.5`, matching `core/config.pb.go`; the previously divergent
`v7.34.1` command-file stamp was not manually preserved or edited.

## Runtime Observation Contract

Optional interface, without extending the stable Router/Route/Context:

```go
type ProxyIdentityObserver interface {
    ProxyIdentityInfo() (ProxyIdentityObservation, bool)
}
```

The router reads one published `r.rules.Load()` snapshot, the actual Core
instance from `r.ctx`, and each compiled action's atomic counters. It does not
read startup config or reconstruct capability from rule protobufs. Missing
Core context or unsupported observers return `Unimplemented` through gRPC.
Feature-off on a started supported Core is available with an empty rule list.

`GetProxyIdentityInfoResponse` is additive in the existing RoutingService:

| Field | Number | Type |
|---|---|---|
| instance_id | 1 | string |
| proxy_protocol_version | 2 | uint32 (2) |
| identity_version | 3 | uint32 (1) |
| algorithm | 4 | string (`AES-256-GCM`) |
| scope | 5 | string (`tcp-local-unix`) |
| rule_tags | 6 | repeated string, sorted |
| emitted | 7 | uint64 |
| rejected | 8 | uint64 |
| encryptions | 9 | uint64 |

Counters cover current compiled actions only. Emitted counts fully written
records; encryption reservations include seals that cannot be fully written.
The main agent's Action implementation conservatively reserves before encoding,
so encoding/entropy failures can also consume a reservation. Counters are
independently sampled atomics, not a transactional event ledger. Removing or
replacing a rule removes its counters from this view. Cross-rule/process/key
lifetime and coordinated rotation remain private operational obligations;
neither a new action nor a new Core instance resets a key's cryptographic age.

`RoutingContext` adds `proxy_identity=16`, `simulated=17`, `rule_tag=18`.
`ProxyIdentityAction` contains only `proxy_protocol_version=1`,
`identity_version=2`, `enabled=3`. Selection never seals or dials.
TestRoute responses and their published events are explicitly simulated;
ordinary routing events are not. Both marked and unmarked routes retain the
existing User selector semantics. New action metadata and aggregate responses
contain no key, hash, nonce, ciphertext or claims; the aggregate also has no raw
email. Existing routing context/matcher fields are not new identity claims.
ListRule provider/clone redaction is owned by the main agent; this worker's
tests cover both the optional UserMatchers and stable ListRule provider paths.

## Codec Review

The producer emits only PROXY v2 PROXY/UNSPEC, one `0xe0` version-one TLV,
12-byte random nonce, AES-256-GCM ciphertext and 16-byte tag. AAD is the exact
purpose plus the complete prefix and type/length/version. The total remains
at most 4096 bytes. Tuple-bearing frames are intentionally unsupported here;
the wire contract permits, but does not require, retaining legacy tuples.

The initial random-nonce helper used process-fatal `crypto/rand.Read` and could
not report entropy failure. The codec now uses standard `cipher.NewGCM` and
`io.ReadFull(crypto/rand.Reader, nonce)` to return no record on failure. Its
unexported alternate-source constructor is used only for deterministic/failure
tests. There is no public fixed-nonce or weak random source API. Key material
is copied into the standard AES implementation, not retained from caller bytes.

The decoder authenticates before decoding or exposing claims/nonce, rejects
unknown/duplicate/wrong-type/missing protobuf fields, invalid UTF-8, empty and
oversized required strings, invalid timestamps, unknown/duplicate TLVs,
unsupported versions, inconsistent lengths and trailing bytes. Errors are
constant secret-free values. Authentication failures return nil claims and a
zero nonce. Receiving freshness/replay/account binding belongs to Sidecar030.

`fixedRecordHex` and `fixedPlainHex` in `codec_test.go` were independently
produced with manual protobuf field encoding and Node.js `crypto` AES-GCM,
not the Core codec or its protobuf marshaler:

- Key: bytes `00` through `1f` in increasing order (public fixture only).
- Nonce: `000102030405060708090a0b` (public fixture only).
- Claims: `core-fixture`, `inbound-fixture`, `entry-fixture`,
  `Alice@example.test@landing;attr:mode=us`, `service:identity`,
  issued nanoseconds `1700000000000000000`.
- Record: 163 bytes, prefix `0d0a0d0a000d0a515549540a21000093`.
- Independent AAD hex:
  `787261792d70726f78792d6964656e746974792f76310d0a0d0a000d0a515549540a21000093e0009001`.

The test both decodes that external fixture and reproduces its exact bytes
with the private test nonce source. The opaque codec label is byte-preserved;
this fixture does not assert admission by the structured-user route grammar.

## Initial Executed Checks (Before Compatibility Follow-Up)

All Go work waited for the main agent's explicit slot, ran serially, and was
completed before releasing that slot. No Go session remains from this worker.

```sh
go test ./common/protocol/proxyidentity -count=1 -p=1 -parallel=1 -timeout=90s
# PASS, 0.939s
go test -race ./common/protocol/proxyidentity -count=1 -p=1 -parallel=1 -timeout=120s
# PASS, 1.434s
go test ./app/router/command -run '^(TestProxyIdentityRPC.*|TestServiceTestRoute|TestServiceSubscribeRoutingStats.*)$' -count=1 -p=1 -parallel=1 -timeout=120s
# PASS, 0.644s
go test -race ./app/router/command -run '^(TestProxyIdentityRPC.*|TestServiceTestRoute|TestServiceSubscribeRoutingStats.*)$' -count=1 -p=1 -parallel=1 -timeout=150s
# PASS, 1.760s
git diff --check -- app/router/command common/protocol/proxyidentity app/router/proxy_identity_observation.go features/routing/proxy_identity_observation.go
# PASS
```

Codec tests cover independent vector, every bit at every byte, every truncated
length, exact 4096-byte bound and one byte over, UTF-8 byte limits, authenticated
malformed/duplicate/missing/wrong-type claims, key mismatch and caller mutation,
empty/short/failed entropy sources, repeated random seals, and concurrent
multi-user seal/open. Two bounded-input fuzz targets were added; only their
seed corpora ran under the ordinary/race commands. No timed fuzz session ran.

RPC tests use real gRPC servers and actually started Core instances with local
Unix backends. They cover enabled/off/new-instance identity, missing service,
legacy/unsupported/missing-instance observer, startup-file deletion, no-dial/
no-seal simulation, the initially over-applied email omission, simulation publication,
event reprojection, both ListRule providers and inspection clones, action
counter projection, rule removal and concurrent snapshot reads/mutations.
Counter tests deliberately invoke the compiled Action's counter methods;
they are not evidence of a real authenticated inbound or partial backend write.

Retained failures before the final PASS commands:

1. The new test called `String()` on `proto.Message`; fixed to use `fmt.Sprint`.
2. The new Unix fixture used testing.T's long directory, exceeding Darwin's
   sockaddr_un bound; fixed with a short, cleanup-owned `/tmp/core030-*` path.
3. The new RPC fixture mixed route expression syntax into an account identity;
   fixed to canonical `...@landing;mode=us`, without relaxing runtime admission.
4. The initially written key canary was not exactly 32 bytes; corrected before
   an enabled fixture reached key admission.

The existing TestRoute regression now expects the additive `simulated=true`
field, including its published output. Other legacy request/response assertions
remain in place and passed.

## Initial Reproducible Generation

The following command ran twice with identical SHA-256 results:

```sh
../xray-config/.cache/anytls/tools/protoc/bin/protoc \
  --go_out=. --go_opt=paths=source_relative \
  --go-grpc_out=. --go-grpc_opt=paths=source_relative \
  app/router/command/command.proto
```

```text
970ee37c924aad43889f67fd38b071c966f7be61f7913c2d09b6ed406bbb8f18  app/router/command/command.pb.go
e60c92a5f4fe0b979d22b457afa4aad21ccb627ac08b130370b9f7f0d095dd70  app/router/command/command_grpc.pb.go
778d76aaf76029e6023b4eaf60416d19d1b404a729c43434284ad4f9d0be6cf2  common/protocol/proxyidentity/codec.go
16749ff10a95243409b279de6651cdac7eaa393ba1aab486514ec745903b1426  common/protocol/proxyidentity/codec_test.go
1e3d91d4bb3dedd701498a191fbfde81c98dac4bdd389ba4e02bd9c06e05f146  app/router/command/proxy_identity.go
ddb9291f8f0de37d1bbe658df6e498228b491bc476539fbee35810f64a4b78f1  app/router/command/proxy_identity_test.go
```

No other generated files were rewritten by this worker. Native authenticated
protocol/Freedom end-to-end tests, consumer interoperability, timed fuzz,
repository-wide regressions/vet/formatter and formal clean platform builds
remain separate gates; this document does not mark V01--V17 universally passed.
