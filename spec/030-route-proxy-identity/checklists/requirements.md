# Requirements Checklist

- [x] Approved scope is route-only, protocol-neutral authenticated email and AES-GCM.
- [x] Shared Unix receiver is owned separately; no new Core listener or wire handshake.
- [x] Missing-user, unsupported handler, runtime mutation and partial-write failures are explicit.
- [x] Single-pick fast path, Mux/relay/loopback/OB and statistics isolation are specified.
- [x] CP-1--CP-8, secret redaction, old-version admission and actual runtime observation are planned.
- [x] Independent fixtures, native protocols, concurrency, negative cases and release gates have IDs.
- [ ] Core source/protobuf implementation and reproducible generation are complete.
- [ ] All scoped verification and consumer interoperability have source-bound evidence.
- [ ] Authorized clean candidate and subsequent stability qualification are complete.
- [ ] Production adoption is separately authorized and recorded by the private owner.
