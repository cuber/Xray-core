# Accepted Hy2 Write Abort During Shutdown

Date: 2026-12-01. Owner: Core002 FR-004; uses Core026's existing Abort dispatch.
Candidate correction only, not a production deployment or qualification claim.

## Reproduction

A real-network attribute-change rehearsal first passed its short run, including
one loaded restart. The longer run at candidate `9253d8cdb3f552bca43e44d43ebb429247f8cdcd`
then failed its first loaded restart: SIGTERM did not finish in five seconds.
The test sent SIGQUIT to preserve stacks and failed, rather than silently retrying
or treating the forced exit as success. Installed-service fences and cleanup passed.

The main goroutine waited at tcpWorker.wait / AlwaysOnInboundHandler.Close.
Remaining Hy2 request callbacks waited for BufferedWriter.Flush's mutex while
copy tasks held that mutex inside quic.SendStream.write. Those writes were still
waiting on writeChan after worker shutdown had called the stream's ordinary Close.
This is a shutdown liveness failure, not evidence of a spontaneous panic or a
proof that changing attributes alone created it. No claim of an upstream quic-go
root cause is made from this stack alone.

Hy2 interConn.Close cancels reads and queues a send FIN; its documented Abort
cancels both stream directions, releasing a write blocked by flow control.
CloseConnections already uses abortOrClose. streamOwnership.stop did not.

## Minimal Correction

Reuse abortOrClose for accepted connections during full stream-worker shutdown.
Keep cancel-all-before-I/O, lock boundaries, listener/protocol ownership and
callback joins unchanged. Ordinary connections still receive Close. Normal
request retirement still uses its original graceful close; no wire settings,
timeouts, routing, identity, statistics or public interfaces change.

## Verification

`TestStreamHandlerShutdownAbortsBlockedWrites` models a transport whose Close
is graceful and leaves a write blocked until Abort. For both TCP and Unix worker
paths it requires handler.Close to return with the callback joined and exactly
one Abort. It uses synctest, not a wall-clock sleep or relaxed stop budget.

Before the correction both subtests failed deterministically (0.602s) with
"handler shutdown left a flow-controlled writer blocked". The initial fixture
accidentally invoked the process-global logger inside synctest on its expected
I/O error; that fixture hang was diagnosed separately and corrected to return
nil, as existing retirement fixtures do. It is not the runtime reproduction.

Required before considering this correction verified:

```sh
go test -race ./app/proxyman/inbound -count=20 -timeout=180s
go test -race ./transport/internet/hysteria -run TestAbortReleasesAWriteBlockedOnFlowControl -count=10 -timeout=120s
go test ./... -count=1 -timeout=15m
```

Also retain the ordinary-socket, concurrent shutdown, partial listener start,
shared-protocol close and instance retirement regressions. Build both platforms
through the clean-tree wrapper into an explicit isolated candidate directory,
then repeat the failed loaded-restart rehearsal on all three test regions with
the exact new revision. Preserve the original failure and candidate hashes.
The candidate must exit 0 without SIGQUIT/kill; forced shutdown is always FAIL.
Long-run results belong to the consumer's private operational record; a passing
short run alone does not close that gate or authorize a deployment.

Executed local checks before the isolated build: focused stream/abort race x20
PASS (2.169s), complete inbound race x20 PASS (70.824s), real QUIC flow-control
abort race x10 PASS (9.823s), and the upstream read-only formatting gate PASS.
The first complete inbound race attempt failed an independent listener fixture
precondition; its bounded endpoint-selection correction is owned by Core003 and
the original failure is retained. Full-repository and three-region candidate
qualification remain pending here, not inferred from these local passes.

## Control Plane

No new state or configuration is introduced. Existing HandlerService live and
closing observations continue to prove retirement; no Sidecar or Portal field
is needed for this internal shutdown fix (dated non-goal, 2026-12-01). It does
not change Core028 grammar or revocation capability versions.
