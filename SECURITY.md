# Privacy and security

TwinSend is intended for two computers you control. It has not had an independent security audit.

- **Pairing.** The 26-character pairing code is a reusable secret. Anyone with it can impersonate either endpoint and receive data. Transfer it only between your own devices over a trusted channel. Unpair both devices and create a fresh code if you suspect disclosure. Unpairing on one device does not erase the other device.
- **Local files.** The application stores its pairing secret in `pair.json`, local UI connection details in `local.json`, and temporary files in `inbox-*`. The directory is `~/Library/Application Support/TwinSend` on macOS and `%LOCALAPPDATA%\TwinSend` on Windows. Files are not encrypted at rest by TwinSend. Crashes can leave temporary files behind. Do not share or sync this directory.
- **Browser.** Only open the UI from the app. The local launcher passes a temporary URL with a session secret to your browser. Download URLs also grant access to individual received items. Do not share these URLs. Local processes and browser extensions may be able to see them.
- **Network.** Both ends connect to the same third-party relay by default. Its operator can correlate connections by their rendezvous identifier and observe addresses, timing and traffic volume. The relay can interrupt a transfer. File metadata and payloads are inside a mutually authenticated TLS session. See [protocol notes](docs/protocol.md).
- **Received data.** A paired computer can send content while connected without a separate receive prompt. Received files do not run automatically. Only open files you trust. Pressing copy may expose data to your operating system's clipboard history or sync settings.

## Reporting a problem

For a sensitive issue, use GitHub's private vulnerability reporting option if available. Otherwise open a minimal issue asking for a private contact channel. Never include credentials, pairing codes, session URLs, private files or detailed security reproductions in public reports.
