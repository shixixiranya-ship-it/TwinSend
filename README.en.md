# TwinSend

[中文说明](README.md) · [Download](https://github.com/shixixiranya-ship-it/TwinSend/releases/latest) · [MIT](LICENSE)

TwinSend pairs two computers for sending text, screenshots and files across networks. The interface is in Simplified Chinese. Both computers must be online. Clipboard sync is off by default. The conversation works without AI accounts, model credits or cloud storage.

## One conversation across two desktops

Paste text and screenshots into the composer, drag in several files and click **发送**. Cmd+Enter or Ctrl+Enter also sends. Dropping directly on **添加文件** sends the dropped files immediately by default. Other drops stay in the draft. Clicking **粘贴** requests clipboard access only for that action.

Select received messages with **多选**. Copy text in chronological order or copy a group of photos as files, then paste in Finder or Explorer. Mixed selections include text as .txt files. The limits are 4 MiB of text or 512 MiB of files per copy. Paste before replacing the selection, clearing history or quitting. To paste one screenshot into a document, choose **复制图片**.

## One assistant, two computers

With v1.2 on both computers, enable **本机助手** on the computer running a local AI client and **允许对端访问收发箱** on its peer. Only the first computer needs an assistant. Put files into the paired exchange folder. Ask your agent to pull a report, review a screenshot or send a summary back. File copies return a receipt without returning the file contents to the model. Both permissions default to off.

[Agent setup and tool reference](docs/agents.md) covers MCP stdio, JSON CLI, limits and examples. Extract the entire Windows archive, launch TwinSend.exe and keep TwinSend-Agent.exe beside it for local assistant use. The MCP integration cannot browse arbitrary folders, read the system clipboard or run commands.

## Get started

1. Download the archive for each computer from [Releases](https://github.com/shixixiranya-ship-it/TwinSend/releases). Check the SHA-256 sums before extracting. macOS 14+ on Apple silicon uses an ad hoc signed app without notarization. Windows x64 uses an unsigned portable executable. You can also build from source.
2. Open both apps. Click **生成配对码** on one computer and enter the 26-character code on the other. Click **连接另一台电脑**. Treat the code as a permanent secret. The apps remember their pairing.
3. For remote desktop use, click **开启同步** on both devices and confirm. Copy text or a screenshot on one machine and paste normally on the other. On each machine, **设置 → 同步复制的单个文件** separately enables copying a single regular file between Finder and Explorer.
4. **暂停同步** stops automatic exchange and disables local file sync. Sensitive text may still be transferred when enabled. Pause before copying passwords, recovery codes or private information. Settings persist across restarts.
5. Press **F8** (Fn + F8 on some keyboards) or click the menu bar or tray icon to show or hide the window. Right-click for the menu. **置顶** keeps the window on top. Esc and the close button hide the conversation and keep the draft. Save temporary items and drafts before quitting.

The desktop window uses WebKit on macOS and the [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) on Windows. No separate browser window is needed.

The clipboard limits are 1 MiB of text, 16 MiB of PNG data with at most 24 million pixels, or one regular file of at most 32 MiB. Some sensitive and executable formats are skipped. Clipboard copies do not appear in manual transfer history. Finish pasting a file before another one replaces it.

Manual transfers allow 1 GiB per file, 4 MiB per text message, 3 GiB of incoming data and 250 history entries. Drag onto the drop zone to send immediately or click to select and review first. Use **设置 → 拖入即发送** to disable automatic drops.

Save any wanted files and quit both old apps before upgrading. Existing pairings remain valid. Both peers need v1.1 or later for automatic clipboard and direct mode. Manual transfers still work with v1.0.

## Transport and privacy

TwinSend uses two outbound connections to a [Magic Wormhole transit relay](https://github.com/magic-wormhole/magic-wormhole-transit-relay). The default is `transit.magic-wormhole.io:4001`. The relay sees network addresses, a stable rendezvous identifier, timing and traffic volume. Both ends authenticate using TLS 1.3 before sending file metadata or content. The application protocol is specific to TwinSend. Standard Wormhole clients do not interoperate with it.

The TLS channel carries WebRTC signaling. A mutually authenticated direct channel is preferred for new payloads. The relay stays connected as a fallback. Both computers need relay access to get started. ICE shares candidate addresses with the paired peer and uses Cloudflare STUN by default. Select **只用中继** to use the relay exclusively. Set the process environment variable `TWINSEND_STUN` to a custom STUN URI, or an empty string to use host candidates only. For regular bulk transfers, consider running a private relay. Set the same `TWINSEND_RELAY=host:port` in each process environment and restart both clients. An explicit address disables fallback to the default relay. Local pairing files and temporary downloads are unencrypted. Read [SECURITY.md](SECURITY.md) for details.

## Build

Use Go 1.26 or later. macOS clipboard support requires cgo and Xcode Command Line Tools. On macOS the Go binary alone is a background service. Use the packaged app for the window, menu bar and hotkey. The embedded UI requires no frontend build step.

```sh
go test ./...
go vet ./...
go build -trimpath -o TwinSend .
```

On Windows use `go build -trimpath -ldflags="-s -w -H=windowsgui" -o TwinSend.exe .` and `go build -trimpath -ldflags="-s -w" -o TwinSend-Agent.exe .`. On Apple silicon with Go, Xcode Command Line Tools and Python 3, `./build.sh` packages both platforms under `dist/`. Include [LICENSE](LICENSE) and third-party notices with redistributions.
