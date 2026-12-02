# Implementation Plan

## Current Phase

2026-12-03: Core local implementation and scoped verification complete. Production qualification is
not complete. Initial authorization covered implementation/testing only. A subsequent explicit user
authorization permits one local append-only spec029 commit and the standard wrapper's isolated
Darwin/Linux candidate build after the source is clean. Pushes, fork-line changes, consumer pins,
approved artifacts and remote deployment remain excluded.
No other repository was edited by this Core task. Consumer implementations remain separately owned.

Next: consumers may use the frozen schema and the [CP presence contract](spec.md#protobuf-and-consumer-presence-contract-2026-12-03).
Before production adoption, resolve the existing global protobuf header gate and separately authorize
stability procedures. The isolated build plan below does not infer production readiness.

## Implementation Review

- `burst.Observer.ProbeConfig` reads the active manager's normalized HealthPing settings, not the
  startup protobuf or disk. Retry normalization uses the scheduler's `ProbePolicy.Normalize`; empty
  HTTP method reports net/http's effective GET. Existing nil-policy/empty-policy differences remain.
- Group order/selectors, legacy burst resolution, multi-group native precedence and actual current
  HandlerSelector membership are preserved. Empty membership has `subjects_available=true`;
  unsupported resolution is false. Deprecated nonempty longest-prefix overrides use `destinationFor`.
- Snapshot maps, slices and retry messages are detached. No clients, probes, result/cache writes,
  notifications, scheduler changes or sample locks are introduced by reads. Track followers are
  joined through the existing GetTrack rather than fabricated as probe subjects. Transport override
  does not change the health owner.
- URL display strips userinfo/fragments and redacts unknown, duplicate or unsafe query values.
  Parsing failures produce fixed markers, not raw-URL errors or new logs. Host/path remain useful;
  arbitrary credentials deliberately embedded in paths are outside this sanitizer's contract.
  The actual local HTTP probe still sends its original URL and credentials, verified independently.
- The additive RPC shares `ControlInstanceID` and service registration. Snapshot completion time has
  explicit Unix-ms units. Static generation is absent. Unsupported non-burst legacy reports
  `legacy_observer_not_supported`, not invented burst defaults. Missing dependency, unregistered
  service, older server, cancellation and disabled burst cases are distinguished.

## Source Identity

Base HEAD: `d738d4f4a1e54a1669e5ef89f07e602497d9dfe0`; dirty spec029 source and tests, not a committed
release or a claim that HEAD alone contains this implementation. Environment: `go1.27.0 darwin/arm64`.
All verification below ran from the Core repository root before the local commit. No production build
wrapper ran during that phase. The following isolated build is separately authorized and executes only
after this source/document snapshot has been committed and the tree is clean.

SHA-256 of the tested handwritten implementation/schema/tests:

```text
c876e513659b24caf2d39bcb137c519d4b0de2360483863a78992b5aa432e5f8  app/observatory/probe_config.go
6bf7df52c6c8230c3b1b30f1cb7b8eb4f5a035d44131607758195344b128f2b3  app/observatory/burst/probe_config.go
a31024d4771e293d00755da69e786f51da7acd45883b9bcd909c9bdc02571217  app/observatory/command/command.go
cb13b722cba2fbc6687fe2a5ae625f25fcc675414703597a935812f355059818  app/observatory/config.proto
cf334b79eaff555c8d237f5e49b563d61491a460f98eac4c005927ad84717dad  app/observatory/command/command.proto
12b03b2c8727ab9d42d0e7250366e37f0774629ca296929e2a3d910311f101e1  app/observatory/probe_config_test.go
e0e424c40e399f74a2b94ebb89cb19d3400acf58ce7c058ca2b9b5bf618ee433  app/observatory/burst/probe_config_test.go
aa29f31b6c9c0df446528507f5459706265fae98bff1578de442c5d0e80f04a9  app/observatory/command/probe_config_test.go
d12f55c41039a0289db745be72063d295ebfa81c1eac44df45fbe016e718f34c  app/observatory/command/probe_config_internal_test.go
```

## Executed Verification

The ordinary and race scopes are identical:

```sh
go test ./app/observatory/... ./app/router/... ./app/proxyman/... \
  ./proxy/hysteria/... ./common/retry/... ./infra/conf/... ./core/... \
  ./main/commands/all/api/... -count=1 -timeout 5m -json
go test -race ./app/observatory/... ./app/router/... ./app/proxyman/... \
  ./proxy/hysteria/... ./common/retry/... ./infra/conf/... ./core/... \
  ./main/commands/all/api/... -count=1 -timeout 8m -json
go test -race ./app/observatory/... \
  -run 'Test(DisplayProbeURL|ProbeConfig|GetProbeConfig)' -count=20 -timeout 2m -json
go test ./app/observatory -run '^$' -fuzz '^FuzzDisplayProbeURL$' -fuzztime=5s -parallel=2
go test -race ./core -run '^TestXrayDial$' -count=1 -timeout 60s -json
go vet ./...
bash .github/check-gofmt.sh
git diff --check
```

| Check | Actual result | Local raw output |
|---|---|---|
| Ordinary affected scope | Exit 0; 17 test packages, 1067 tests/subtests passed; one skipped test, one no-test package | `/tmp/core029-ordinary-20261203.jsonl` |
| Race, same scope | Exit 0; 17 test packages, 1067 tests/subtests passed; same skips; no race reports | `/tmp/core029-race-20261203.jsonl` |
| Focused race, 20 repetitions | Exit 0; 3 packages, 980 tests/subtests passed; no skips | `/tmp/core029-focused-race-20261203.jsonl` |
| Sanitizer fuzz | Exit 0; 6 seed cases, 8597 executions, 17 new interesting inputs; no failure | `/tmp/core029-fuzz-20261203.log` |
| Additional isolated Core dial race | Exit 0; TestXrayDial passed in 41.58s, package 43.116s | `/tmp/core029-core-dial-race-20261203.jsonl` |
| Full repository vet | Exit 0, no diagnostics | `/tmp/core029-vet-20261203.log` |
| Fork gofmt plus upstream gofumpt gate | Exit 0 | Tool output; only the three reported spec029 files were formatted |
| Whitespace | Exit 0 | `git diff --check` |
| Task protobuf regeneration | Exit 0, all 3 generated files byte-identical on a second run | SHA-256 below |
| Global non-gRPC protobuf header check | **FAIL**, 6 existing mismatches among 85 files; unchanged from HEAD | See below; not waived |

Counts include subtests (and ordinary fuzz seed tests), not distinct top-level tests. The skipped test
is `app/proxyman/command.TestUserRouteOlderCoreReconnect`: `XRAY_USERROUTE_OLD_CORE` was not provided.
The no-test package is `app/proxyman`. This existing Core028 binary-compatibility test was not run or
treated as passed. Spec029's real gRPC old-method paths and simulated older-server Unimplemented test
did execute; they are not a test of an external frozen old client/server executable.

New tests exercise supported empty/default/legacy single burst and multiple groups, native precedence,
false/zero/fractional units, normalization and retry bounds, deprecated overrides, current add/remove
membership, detached results, track/force-down/measurement concurrency and reads while HTTP and the
sample lock are blocked. Real started Core instances serve the RPC, survive modification/deletion of
their startup disk config and retain identity; a new instance has a distinct identity. Existing
retry/H2/keepalive/failure/track/force-down, leastPing/weighted/threshold and Hy2 relay tests are included.
All newly added network fixtures are loopback-only; no public endpoint is contacted to check defaults.

Initial expanded test failures were fixture errors (missing required API tag, a stub lacking GetHandler,
and JSON declarations that the existing loader rejects). They were fixed and the final complete
commands above passed. Runtime behavior was not changed to accept those fixtures. An attempted
subdirectory vformat invocation failed because it requires a root go.mod; a direct gofumpt CLI attempt
required an absent transitive go.sum entry. No dependency was added: the repository's existing vformat
entry formatted the three identified task files, then its full read-only gate passed.

## Protobuf Evidence and Unresolved Global Gate

Compiler: the fixed `../xray-config/.cache/anytls/tools/protoc/bin/protoc`, libprotoc 33.5 (generated
stamp `v6.33.5`); generators `protoc-gen-go v1.36.11`, `protoc-gen-go-grpc v1.6.1`.

```sh
../xray-config/.cache/anytls/tools/protoc/bin/protoc \
  --go_out=. --go_opt=paths=source_relative \
  app/observatory/config.proto app/observatory/command/command.proto
../xray-config/.cache/anytls/tools/protoc/bin/protoc \
  --go-grpc_out=. --go-grpc_opt=paths=source_relative app/observatory/command/command.proto
shasum -a 256 app/observatory/config.pb.go app/observatory/command/command.pb.go \
  app/observatory/command/command_grpc.pb.go
```

All three hashes were identical before and after repeat generation; generated headers were not edited:

```text
c5f1bb168ffb635b1508ea68a9ca72f887ce85fafcc209173a32b69d65af9763  app/observatory/config.pb.go
28a2e5418abe44340f5ee520db1d0f7a93a591957e44a61717d9c568af009c7c  app/observatory/command/command.pb.go
e7df34f0beae57c27e2ec5e60dd25d20670a84bd3cc10592b9695a51223be942  app/observatory/command/command_grpc.pb.go
```

The CI-equivalent first-four-header-line comparison against `core/config.pb.go` checked all 85
non-gRPC generated files. These six files retain compiler stamp `v7.34.1` instead of `v6.33.5`:

- `app/router/command/command.pb.go`
- `app/proxyman/config.pb.go`
- `app/proxyman/command/command.pb.go`
- `app/dns/config.pb.go`
- `app/dns/command/command.pb.go`
- `common/protocol/user_route.pb.go`

Each was compared byte-for-byte with `git show HEAD:<path>` and is unchanged. They are outside
spec029's editing scope, not a regression caused or repaired here. The global gate remains failed.
The task's non-gRPC headers match `core/config.pb.go`; regeneration identity is a scoped PASS only.

## Authorized Isolated Build Handoff

This section is a pre-build record, not a claimed build PASS. To preserve clean VCS metadata after
the one local commit, do not edit the Core tree again to append build outcomes. The private receipt at
`../xray-config/.cache/spec054-enrich-portal-20261203/core/core-build-receipt.md` records the actual
commit, gate exits, platforms, version/VCS metadata, SHA-256 and approved-artifact comparison.

Default approved Core hashes captured before staging/commit/build, relative to xray-config:

```text
c4a88ccc9e9451dbb1e190a66ce88348e49a37e2b59a72f94197d68b14871af8  build/xray-darwin
63c5080bf1ac28862bf1cfa6ce0b933185a8b5968f9244ce0d16b057c3858274  build/xray-linux-amd64
```

The current checkout has no configured hooksPath and no executable commit hook; its installed
pre-push hook invokes xray-config's public-check. Keep the hook intact, run the task commit's
public-check read-only, and require a clean Core tree and the read-only format gate before building.
Never bypass a failing hook or repair unrelated historical sources to make this build proceed.

The standard `../xray-config/xray-core/build.sh` checks source cleanliness, the existing fork line and
its cuber tracking ref, same-generation quic-go ancestry and `.github/check-gofmt.sh`. It does **not**
invoke the CI protobuf-header comparison. Therefore the six unchanged mismatches above do not block
this wrapper; the independent CI header gate remains failed. No wrapper or gate was weakened.

The wrapper must receive an absolute `XRAY_BUILD_DIR` selecting the private isolated directory
`.cache/spec054-enrich-portal-20261203/core` under xray-config. It must not write default `build/`.
Verify only that candidate directory with `verify_core_artifacts(artifact_dir=...)`, then independently
match both VCS revisions/times to the local commit, require `vcs.modified=false`, check Darwin/arm64
and Linux/amd64 formats and record both SHA-256 values. Recheck the default hashes and source tree.
No new commit/amend after building; results stay in the isolated receipt rather than making binaries
dirty or requiring an unrequested second Core commit.

## Remaining Qualification

- Resolve the six existing global proto header mismatches through an independently scoped change.
- Supply the frozen pre-feature executable before claiming `TestUserRouteOlderCoreReconnect` passed.
- The isolated clean fork-line Darwin/Linux candidate build is authorized as a post-commit step;
  consult the isolated receipt for its actual result. At this committed document snapshot it is not
  yet run. Stability/stress gates remain **NOT RUN** and unauthorized. Approved artifacts, pins and
  production processes must remain unchanged.
- Sidecar `/xray-debug`, Portal presentation and real consumer unavailable rendering: Core specifies
  the contract and tests RPC states, but does not claim downstream integration tests passed.
