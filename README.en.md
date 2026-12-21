# TwinSend

[中文说明](README.md) · [Download](https://github.com/shixixiranya-ship-it/TwinSend/releases/latest) · [MIT](LICENSE)

TwinSend pairs two computers for sending text, screenshots and files across networks. The interface is in Simplified Chinese. Both computers must be online. Transfers require an explicit send action. The app does not monitor the clipboard.

## Get started

1. Download the archive for each computer from [Releases](https://github.com/shixixiranya-ship-it/TwinSend/releases). Check the SHA-256 sums before extracting. macOS 14+ on Apple silicon uses an ad hoc signed app without notarization. Windows x64 uses an unsigned portable executable. You can also build from source.
2. Open both apps. Click **生成配对码** on one computer and enter the 26-character code on the other. Click **连接另一台电脑**. Treat the code as a permanent secret. The apps remember their pairing.
3. When both show **已连接**, drop files or paste text or images. Click **发送** or press Command+Enter on macOS or Ctrl+Enter on Windows. On the other computer choose **保存** to download or **复制** to copy.
4. Save wanted items before quitting. The temporary inbox is removed on normal exit. Closing all windows for about six minutes with no active transfer also ends the session. Pairing and saved downloads remain.

Limits per side are 1 GiB per file, 4 MiB per text message, 3 GiB of incoming data and 250 history entries. Interrupted transfers must be resent.

## Transport and privacy

TwinSend uses two outbound connections to a [Magic Wormhole transit relay](https://github.com/magic-wormhole/magic-wormhole-transit-relay). The default is `transit.magic-wormhole.io:4001`. The relay sees network addresses, a stable rendezvous identifier, timing and traffic volume. Both ends authenticate using TLS 1.3 before sending file metadata or content. The application protocol is specific to TwinSend. Standard Wormhole clients do not interoperate with it.

All traffic goes through the relay, even on a LAN. For regular bulk transfers, consider running a private relay. Set the same `TWINSEND_RELAY=host:port` in each process environment and restart both clients. An explicit address disables fallback to the default relay. Local pairing files and temporary downloads are unencrypted. Read [SECURITY.md](SECURITY.md) for details.

## Build

Use Go 1.25 or later. The embedded UI requires no frontend build step.

```sh
go test ./...
go vet ./...
go build -trimpath -o TwinSend .
```

On Windows use `go build -trimpath -ldflags="-s -w -H=windowsgui" -o TwinSend.exe .` instead. On Apple silicon with Go, Xcode Command Line Tools and Python 3, `./build.sh` packages both platforms under `dist/`. Include [LICENSE](LICENSE) with redistributions.
