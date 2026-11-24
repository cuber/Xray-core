# Verification Plan: Route-Scoped PROXY Override

Status: **Draft / Deferred**, 2026-11-23. Proposed tests below do not exist unless
explicitly identified as baseline tests. No tests, builds or production probes
were run for this documentation task.

## Baseline Evidence

Source inspected at `b71f8c0b66fd7028fcb17cb293843b7f36e0c932`:

- `proxy/freedom/proxy_header_test.go:14`:
  `TestForwardingHeaderTCPToUnix`, serialized v1/v2 IPv4/IPv6 tuples.
- `proxy/freedom/proxy_header_test.go:37`:
  `TestForwardingHeaderRejectsMissingTCPMetadata`.
- `proxy/freedom/proxy_header_test.go:46`:
  `TestForwardingHeaderNonUnixPreservesBackend`, ordinary TCP and Unix-origin.
- `proxy/freedom/freedom_test.go:37`:
  `TestProcessRedirectsToUnixDestination`, Unix destination stays a stream and
  is not sent through DNS even with forced resolution/final rules.

The coordinator reported this baseline command PASS; it was not rerun here:

```sh
go test ./proxy/freedom -run 'TestForwardingHeader|TestProcessRedirectsToUnixDestination' -count=1
```

None of these tests proves route-level support, concurrent override isolation,
per-datagram PROXY behavior or a currently active production return loop.

## Proposed Matrix

Use private temporary TCP/UDS listeners and independent strict header parsers;
inspect raw bytes plus payload, not only Core logs or generated configuration.
Every case must close/join clients, servers and goroutines and prove temporary
listeners can be rebound. Use only documentation-range tuples and local ports.

| ID | Input / operation | Required oracle |
|---|---|---|
| P01 | Omitted route action, outbound 0/1/2 | Existing behavior unchanged in each case. |
| P02 | Explicit Disable, outbound v1/v2 | First backend bytes are original payload, no PROXY prefix. |
| P03 | Force v1/v2, outbound disabled or different version | Exactly the requested version and one header, followed by byte-identical payload. |
| P04 | JSON absent/0/1/2, explicit null, strings, negative/unsupported values; proto round trip | Preserve presence and three-state distinction; reject invalid explicit input. |
| P05 | Attempt a route field on the old binary | Demonstrate that parsing may succeed while ListRule/wire lacks the action; capability gate rejects deployment. |
| P06 | Two route users concurrently share one Freedom, Force versus Disable; 1000 requests across 128 workers | Every receiver has its own expected header/tuple; no action leaks; loaded handler config unchanged. |
| P07 | Concurrent AddRule/RemoveRule with existing traffic, failed invalid update | Each connection sees a complete old/new rule generation, never a partially mutated action; failed update leaves old set. |
| P08 | Accepted IPv4 and IPv6 TCP source, TCP-to-UDS redirect | Header uses accepted source and accepted local tuple, not the UDS backend's nonexistent IP tuple. |
| P09 | Missing/invalid source/local IP or port | Explicit forwarding fails before payload; no invented source or silent LOCAL/UNSPEC acceptance. |
| P10 | Ordinary TCP backend and Unix-origin stream | Preserve baseline destination/address-family semantics; distinguish v1 UNKNOWN compatibility from accurate v2 UnixStream. |
| P11 | Dial failure/retry, partial header write, receiver closes during header | No payload before header, no replay on a partial stream, no leaked connection; a new stream gets its own header. |
| P12 | H2 reused backend, several requests; new connection; two different source identities | One header per connection, never per H2 request; connection reuse cannot transfer one identity's proof to another. |
| P13 | VLESS Mux and sing-mux with multiple child streams and mixed actions | No header in carrier framing; each backend child isolated; accepted carrier tuple is not misrepresented as an arbitrary original client. |
| P14 | Loopback -> fresh route, one/two loopbacks, loop guard failure | Old route action does not survive a new pick; only the selected final writer emits one header; existing loop guard still works. |
| P15 | Freedom/SOCKS/VLESS dialerProxy chains, mixed actions | No action in unrelated proxy/TLS handshakes; unimplemented explicit Force combinations reject clearly instead of corrupting data. |
| P16 | Balancer member/fallback/override selects supported or unsupported handler | Selected target and action remain consistent; reject unsupported explicit actions without default-outbound fallback. |
| P17 | Default, forced tagged OB, ordinary routed request after an OB | Fresh Inherit scope; no prior action contamination or fabricated source to pass a probe. |
| P18 | Existing outbound-only UDP mode; proposed Force on UDP/multi-target datagrams | Legacy behavior unchanged; new explicit stream-only action rejected; no claim that one preamble is a per-datagram protocol. |
| P19 | Non-Freedom outbound, block, missing target, route failure | Unsupported explicit action fails closed; no raw prefix at dispatcher and no fallback leak. |
| P20 | Source-forwarding feature off/on, sniff on/off, fixed 64KiB up/down | Payload/user/user-domain counters match exactly; header not counted again at dispatcher; transport counter differences documented separately. |
| P21 | Real gRPC ListRule/TestRoute/ListOutbounds, default and all action states | Loaded override, selected action and outbound default are distinct; defensive-copy behavior retained. |
| P22 | Older RPC fields/server, service absent | Unavailable/unsupported distinguished from explicit Disable; no disk-config reconstruction. |
| P23 | Cancellation, timeout, half-close, concurrent failure, FD/goroutine observation | Timely exit, resource return and unrelated shared-outbound traffic unaffected. |

For P20 use completed streams and exact payload counts, not a relaxed eventual
threshold or ACK/wire-byte assumption. Do not add an extra loopback or accounting
wrapper to implement an action. Existing loopback accounting defects are
independent: preserve baseline evidence instead of labelling them fixed here.

## Future Commands, Only After Implementation Authorization

These are planned checks, not commands executed by writing this draft. New cases
must use an agreed `TestRouteProxyProtocol` prefix; verify `-list` output so a
nonmatching `-run` cannot be misreported as a pass.

```sh
# From the Core checkout, after new tests exist.
go test ./infra/conf ./app/router/... ./app/dispatcher ./proxy/freedom -list 'TestRouteProxyProtocol'
go test ./infra/conf ./app/router/... ./app/dispatcher ./proxy/freedom -run 'TestRouteProxyProtocol' -count=1
go test -race ./infra/conf ./app/router/... ./app/dispatcher ./proxy/freedom -run 'TestRouteProxyProtocol' -count=10

# Existing affected packages; protocol-chain scenarios use isolated fixtures.
go test -race ./proxy/freedom ./proxy/loopback ./common/mux/... ./app/observatory/burst ./app/dispatcher ./app/router/... ./core ./transport/internet/... -count=1
go test ./testing/scenarios -list 'Chain'
go test ./testing/scenarios -run 'Chain' -count=1
bash .github/check-gofmt.sh
go vet ./...
go test ./...
```

After a committed approved implementation, build through xray-config's normal
dual-platform `xrayctl build core` entry, not a release download or an ad hoc
replacement of approved artifacts. Candidate-native acceptance and the existing
stability gate are separate from unit/race success. Darwin and Linux must execute
real UDS tests; Windows skips only unsupported platform-specific fixtures, with
the limitation recorded explicitly. This draft requests none of those actions.

## Evidence To Retain If Promoted

Record source identity, command/exit code, matched test names, raw receiver
header count and parsed tuple, payload hashes/counts, actual RPC snapshots,
race results, resource cleanup and all skips/failures. Distinguish configured
policy, selected policy and successful wire emission. HTTP success or
`xray run -test -config <file.json>` alone is never forwarding acceptance.
