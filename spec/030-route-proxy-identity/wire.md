# Wire Contract, Version 1

Status: proposed, not implemented. This file is the sole producer/receiver wire
authority; consumers reference it rather than maintaining another encoding.

## Outer Record

Use one standard PROXY v2 record, command PROXY. Identity-only records use
AF_UNSPEC/UNSPEC, with no fabricated TCP tuple. This permits a logical TCP stream
from a QUIC-based inbound without pretending the carrier's UDP source is TCP.
Existing tuple-bearing v2 output may be retained when already configured and
valid, but it is not used as an authentication claim. Existing bare-header
consumers and the legacy return listener are not upgraded by this specification.

Reserve application TLV type `0xE0` for this implementation, containing:

```text
identity_version:u8 (=1)
nonce:12 bytes
ciphertext:N bytes
authentication_tag:16 bytes
```

Exactly one identity TLV is permitted. Total PROXY header including its 16-byte
prefix is at most4096 bytes; claim email at most3072 UTF-8 bytes, tags and
instance IDs each at most255 bytes. Encoded claims must fit the total bound;
individual maxima do not promise every maximum fits simultaneously. Reject
oversize instead of truncating. No compression, indefinite lengths or nested
identity envelopes. Unknown identity versions or duplicate identity TLVs fail.

For identity dispatch, the header writer knows the final encoded length before
sealing. GCM additional authenticated data is the fixed UTF-8 purpose
`xray-proxy-identity/v1`, the exact16-byte PROXY prefix, the address block when
present, and the identity TLV type/length/version. Version1 emits no other TLVs;
the receiver rejects them. Modification of length, tuple, type or version cannot
reuse the same authenticated identity. This does not assert an IP was originally
observed at the end-user device.

## Claims

Define a bounded protobuf message in the Core-owned identity package, with
deterministic marshaling and explicit versioned fixtures:

| Field | Meaning |
|---|---|
| `core_instance_id` | Actual accepting Core process instance |
| `inbound_instance_id` | Immutable accepting inbound instance |
| `inbound_tag` | Original server-side inbound tag |
| `email` | Byte-exact authenticated runtime account label |
| `rule_tag` | The single selected rule requesting this header |
| `issued_unix_ns` | Creation time, signed64-bit Unix nanoseconds |

Every field is required and must have its expected type/bound. The nonce is
already in the envelope; do not invent a second request identifier. Producer
identity is not a client-supplied HTTP field. Provider/task/URL selection is not
part of this general Core wire format.

## Key And Nonce

Use a securely generated32-byte key, canonical standard Base64 in configuration.
Use the Go standard `crypto/aes`, `crypto/cipher` and cryptographic randomness.
Prefer the maintained random-nonce AEAD helper available in the pinned toolchain;
normalize its nonce-prefixed output to the layout above, with independent
fixed-nonce decode fixtures. Never use wall time, user email, connection IDs,
math/rand or a restart-reset counter as the nonce.

The Go random-nonce GCM per-key message limit applies across all rules/process
generations sharing that key, not independently to each handler. Receiver and
private operations must document key lifetime and rotate before2^32 messages;
use a conservative operational limit and retain emission/restart accounting.
If lifetime cannot be established, rotate rather than assert a counter reset
made nonce reuse safe. Do not add per-user keys, ECH, an extra HMAC or a KDF for
human passwords. Secret storage/rotation belongs to private deployment inputs.

## Receiver Obligations

Authenticate once per incoming logical connection before installing immutable
identity in its request context. Maximum metadata age is30 seconds; permit at
most5 seconds future clock skew. Check the active Core and inbound instances
and the exact loaded account. Admission freshness is not a30-second HTTP
keep-alive timeout: later operations still require current runtime binding.

Maintain a bounded atomic nonce replay set for the full acceptance window;
capacity exhaustion rejects new identity connections rather than evicting
unexpired nonces. A receiver restart must reject pre-start records (using a
recorded startup-time floor and current instance checks) or recover the replay
state before accepting; clearing a map is not replay protection. In-flight
pre-restart connections may reconnect. Tests must inject time deterministically
and cover restart, skew and clock rollback without sleeping for the window.

The shared Unix receiver is an authenticated protocol multiplexer, not a
standard unauthenticated accept-PROXY listener. Ordinary HTTP/DNS never gain
identity. A recognized but invalid PROXY record is closed, not retried as HTTP;
only the outer record is interpreted. TLS termination follows record validation
and needs an actual certificate. Do not weaken the existing bare return-path
listener, accept PROXY on public TCP sockets or trust source addresses for user
authorization.

## References

- [HAProxy PROXY protocol v2](https://www.haproxy.org/download/2.9/doc/proxy-protocol.txt):
  TLV and application type range; untrusted bare-PROXY auto-detection is unsafe.
- [Go AEAD](https://pkg.go.dev/crypto/cipher#AEAD) and
  [random-nonce GCM](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce):
  authenticated additional data, nonce requirements and per-key volume limit.
