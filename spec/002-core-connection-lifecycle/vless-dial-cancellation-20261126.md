# VLESS Dial Cancellation And Core Shutdown

Date: 2026-11-26. Baseline: `6457b52d6d48fc26c7964d8b92e1fafd39609a05`
on `fork/2026-11-07/0888beb38a9b`. Owning requirement: FR-003.

## Evidence And Attribution

Config TODO-066 contains a previous PLA shutdown stack: Core waits for an
accepted SOCKS UDS callback, which is in VLESS's outbound dial retry. The deploy
worker sends SIGQUIT after 1.5 seconds of SIGTERM grace, so this is a forced
diagnostic exit, not evidence of a spontaneous Go panic. Recent RFC/T1 events
did not retain a full Go stack; do not assert all occurrences have this cause.

The baseline `ExponentialBackoff(5,200)` calls a dialer five times, with sleeps
of 0/200/400/600/800ms, including after the final failure. A canceled dial returns
immediately but its caller repeats all attempts and sleeps for two seconds.
The accepted-worker ownership code correctly waits for that caller to return.

Deterministic regression `TestCanceledDialDoesNotDelayRequestRetirement` uses
`testing/synctest` and a dialer blocked on its actual request context. Baseline
fails with `canceled request kept retrying for 2s`. It needs no network or clock
tolerance and also checks that only the one in-flight dial is called.

Real-Core regression `TestStreamCloseCancelsPendingVLESSHandshake` runs TCP and
Unix SOCKS inlets through the actual dispatcher and VLESS/TLS dialer. A local
peer receives ClientHello but sends no response. Only then does the test close
Core, checking completion below one second and closure of the peer socket.
Temporarily restoring only the baseline VLESS retry call made both cases fail:
TCP 2.005944416s; Unix 2.006381417s. With the new call both pass (first observed
TCP 38.708us; Unix 93.5us). The TLS fixture verifies no certificate because it
never completes a handshake; it does not use removed `allowInsecure` options.

## Fix And Review Boundary

`retry.ExponentialBackoffContext(ctx,attempts,delay)` checks cancellation before
each attempt and interrupts a pending backoff with a timer select. A successful
method still returns nil, including simultaneous cancellation, preserving its
caller's resource ownership. Context cancellation/deadline are returned as
their original errors. No extra goroutine, mutex, retry or shutdown timeout is
introduced. The legacy factory and `Timed` retain their schedules and errors.

Only VLESS's ordinary failed-dial call is opted in. Other protocol retries and
VLESS's preconnection feature require their own attribution; this is not a
blanket guarantee that every third-party handler can shut down within 1.5s.
Redirect `WithoutCancel`, worker cancellation, callback joins, Mux, routing,
domain accounting and inbound user retirement are not changed.

## Verification

```sh
go test ./common/retry ./proxy/vless/outbound -count=1
go test ./app/proxyman/inbound -run TestStreamCloseCancelsPendingVLESSHandshake -count=1 -v -timeout=30s
go test -race ./common/retry ./proxy/vless/outbound ./app/proxyman/inbound -count=3 -timeout=5m
go test ./... -count=1 -timeout=1h
bash .github/check-gofmt.sh
go vet ./...
```

The retry tests cover pre-canceled contexts, cancellation inside a method or a
backoff, deadline expiry, exact unchanged uncanceled attempt schedule including
the last delay, exhausted error classification, successful-resource ownership
and independence of another request. The real-Core test covers both accepted
worker kinds and proves owned handshake socket retirement, not just elapsed
time. Existing stream, redirect, dispatch, Mux and protocol tests remain gates.

Focused tests pass; targeted `-race -count=3` passes (retry 38.203s, VLESS
1.739s, inbound 12.150s). The read-only format gate, `go vet ./...` and diff
whitespace check pass. Whole-tree, official dual-platform build and
isolated Akile gate outcomes must be recorded when actually completed. No new
binary is approved or deployed merely by adding these tests. The normal build
wrapper must build committed source into an isolated candidate directory so
the previously approved `build/` artifacts stay intact. Config's normal
`gate plan` selects the remote protocol/stability suite; installed services and
their original recovery points remain fenced.

## Control Plane

Internal bug fix only: no new observable state or configuration. Existing
connection RPC/CLI views retain the same ownership and retirement semantics;
no new Sidecar/Portal fields, services or file-derived runtime guesses.
