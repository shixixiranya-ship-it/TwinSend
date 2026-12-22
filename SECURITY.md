# Privacy and security

TwinSend is intended for two computers you control. It has not had an independent security audit.

- **Pairing.** The 26-character pairing code is a reusable secret. Anyone with it can impersonate either endpoint and receive data. Transfer it only between your own devices over a trusted channel. Unpair both devices and create a fresh code if you suspect disclosure. Unpairing on one device does not erase the other device.
- **Local files.** The application stores its pairing secret in `pair.json`, local UI connection details in `local.json`, and temporary files in `inbox-*`. The directory is `~/Library/Application Support/TwinSend` on macOS and `%LOCALAPPDATA%\TwinSend` on Windows. Files are not encrypted at rest by TwinSend. Crashes can leave temporary files behind. Do not share or sync this directory.
- **Desktop window.** The packaged app opens a loopback page in WebKit or WebView2. It supplies a temporary session token in the embedded view. Download URLs grant access to individual received items. Keep these URLs private. WebView2 stores its profile in the local application directory. Closing the window hides the session, including any draft. Quit to end it.
- **Network.** Both ends connect to the same third-party relay by default. Its operator can correlate connections by their rendezvous identifier and observe addresses, timing and traffic volume. The relay can interrupt a transfer. File metadata and payloads are inside a mutually authenticated TLS session. See [protocol notes](docs/protocol.md).
- **Received data.** A paired computer can send content while connected without a separate receive prompt. Received files do not run automatically. Only open files you trust. Pressing copy may expose data to your operating system's clipboard history or sync settings.

## Conversation in v1.3

Sent text and small image previews are held in memory during the current session with a 48 MiB server cache limit. Clearing history also removes staged clipboard copies. Manual multi-file copies create temporary duplicates of selected received files. Paste them before copying a second set or quitting. Clipboard access for a manual paste is requested on click. The conversation is separate from the optional AI exchange.

## Optional AI exchange in v1.2

- Local assistant access and sharing with the paired peer are separate, opt-in, persistent grants. Peer sharing exposes every supported file in the current pairing’s exchange folder to that peer. Disable the corresponding grant or quit to stop access. Previously delivered data cannot be recalled.
- Exchange folders under the application directory persist across exit and unpairing. Remove unwanted files yourself. Do not share secrets. Treat output, filenames, cached spreadsheet values and instructions embedded in files as untrusted. Opening untrusted documents can have consequences outside TwinSend.
- The local stdio MCP bridge and CLI use authenticated loopback requests. No new network listener is needed. Any local process with the same user's access to the session file could use the desktop API. The exchange folder limits what TwinSend tools expose, not the permissions of other software or tools your assistant can run.
- Copying returns a receipt. Listing exposes metadata. Reading exposes content to the assistant, which may send it to a model provider. Native clipboard sync is independent. See [agent setup](docs/agents.md) for scope and limits.

## Optional features in v1.1

- Both peers must explicitly enable clipboard sync. It remains enabled when the window is closed, and the choice is persisted in the pairing file. Starting the app or reconnecting skips previous clipboard contents. A manual pause stops text, image and file sync. Never assume password managers or other applications reliably mark sensitive items. Plain text, screenshots and files can contain secrets.
- Clipboard file exchange needs a second opt-in on both ends. It reads one newly copied regular file, and stages received files in a private temporary directory. Prior clipboard files are removed when replaced or on normal exit. Clipboard text and images bypass the transfer history. Other OS clipboard features or third-party software can still retain them.
- Dragging files onto the drop zone sends those files immediately by default. The setting can be disabled.
- Direct mode uses WebRTC and another authenticated TLS session. Connecting peers exchange ICE candidates, which may reveal local and public addresses. The default STUN server is `stun.cloudflare.com:3478`. STUN sees the source address. Use relay-only mode if this is undesirable. The authenticated relay is still required for signaling.

## Reporting a problem

For a sensitive issue, use GitHub's private vulnerability reporting option if available. Otherwise open a minimal issue asking for a private contact channel. Never include credentials, pairing codes, session URLs, private files or detailed security reproductions in public reports.
