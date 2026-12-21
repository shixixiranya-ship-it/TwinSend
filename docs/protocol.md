# TwinSend transport

This document describes the released client. The wire protocol is separate from the standard Magic Wormhole application protocol.

1. The creator generates 16 random bytes and displays unpadded Base32. The joining side removes spacing and hyphens, normalizes case and checks the canonical encoding. Both persist their role and the same code.
2. HKDF-SHA256 derives separate values for the relay rendezvous and the two endpoint identities. The two clients open outbound TCP connections to a compatible [transit relay](https://github.com/magic-wormhole/magic-wormhole-transit-relay) using distinct random side identifiers. After matching, the relay forwards bytes.
3. The creator acts as TLS server and the joiner as TLS client. Both use TLS 1.3, require a certificate from the other role and compare the complete peer certificate with the expected one. Both exchange the four bytes `TS01` within TLS.
4. Each encrypted frame has a one-byte type, a four-byte big-endian payload length and up to 65,536 bytes of data. One transfer is allowed per direction at a time. Acknowledgements and heartbeats can interleave with data.

| Type | Payload |
| --- | --- |
| H | JSON object with ID, Kind, Name and Size |
| D | Nonempty file chunk |
| E | SHA-256 digest of the complete payload |
| A | Transfer ID acknowledged by the receiver |
| P | Empty heartbeat |

Incoming bytes are written to a temporary file with a locally generated name. A file becomes available only after length and digest checks and a successful close. An acknowledgement means the receiver accepted the temporary copy. It does not mean the user saved the file permanently. On disconnect the receiver removes an incomplete file. Incomplete transfers do not resume. A manual file interrupted before its end frame can be resubmitted once through the relay.

## Optional extensions in v1.1

TLS ALPN negotiates `twinsend/2`. Without it both sides keep the original manual frame set. On the authenticated relay, V frames declare feature choices and clipboard epochs. S frames carry WebRTC offer and answer descriptions including ICE candidates. Both sides must agree to direct mode. The reliable ordered data channel runs a second mutually authenticated TLS session. It can carry payload frames after peer verification. Signaling stays on the relay.

C, B and Z are clipboard metadata, chunks and end frames. They can be interleaved with manual file frames. A zero-length Z cancels the clipboard update. A completed item requires a valid digest, matching permission epochs, a fresh serial number and an unchanged destination clipboard since the transfer began. K returns the write outcome and transfer ID. Clipboard data is not queued while offline.

## Optional AI exchange in v1.2

A V frame may include Box, an opaque random grant for the current connection and share period. Revocation removes the grant and re-enabling issues a new value. A sender only uses the extension once the peer advertises it. Older peers ignore the additional field and keep the previous features. Local MCP access is authorized separately.

Q and R carry a JSON request and response header. U and Y carry their respective binary chunks up to 64 KiB each. Headers bind the request ID, grant, operation (list, get or put), filename, length and SHA-256. A body completes at its declared length. A subsequent header replaces an abandoned partial message in its direction. Requests use the currently selected route and do not automatically retry. A direct link checks its parent relay's grants.

The receiver checks the declared size and digest before dispatch. A put stages a hidden file, checks authorization again and creates the final name with a non-replacing link. Only then does it acknowledge. A lost acknowledgement leaves the outcome uncertain. Check the destination before retrying. Transfer receipts expose metadata to the local assistant. Read previews are produced on the requesting computer. See [agent tools](agents.md) for the limits.
