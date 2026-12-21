<p align="center"><img src="docs/icon.png" width="88" alt="TwinSend"></p>
<h1 align="center">TwinSend 双机快传</h1>
<p align="center">在两台电脑之间传文字、截图和文件。两边各打开一次，配对后随时发。</p>
<p align="center">
  <a href="https://github.com/shixixiranya-ship-it/TwinSend/releases/latest">下载</a> ·
  <a href="README.en.md">English</a> ·
  <a href="SECURITY.md">隐私与安全</a> ·
  <a href="LICENSE">MIT</a>
</p>

在 Mac 上截一张图，想放进 Windows 上的文档？把图粘贴进双机快传，按 **⌘ Enter**。在 Windows 端点 **复制图片**，切回文档按 **Ctrl V** 即可。反过来也一样。

两台电脑可以在不同的网络里。程序记住一个配对，无需注册或网盘。只有你点击发送或按发送快捷键时，程序才会把内容发给另一端。它不在后台读取剪贴板。

## 下载与配对

| 系统 | 下载 | 打开方式 |
| --- | --- | --- |
| macOS 14 及以上，Apple 芯片 | [Mac 版](https://github.com/shixixiranya-ship-it/TwinSend/releases/latest/download/TwinSend-macOS-arm64.zip) | 解压后打开「双机快传」，菜单栏双箭头可重新打开窗口 |
| Windows 10 / 11，x64 | [Windows 版](https://github.com/shixixiranya-ship-it/TwinSend/releases/latest/download/TwinSend-Windows-x64.zip) | 解压后双击 `TwinSend.exe` |

Mac 版仅作临时签名，未经过 Apple 公证。Windows 版没有发行商签名。请从本仓库的 [Releases](https://github.com/shixixiranya-ship-it/TwinSend/releases) 下载并核对同版本的 `SHA256SUMS.txt`，或者自行编译。请保留系统安全防护。

1. 在第一台电脑上点击 **生成配对码**，在第二台电脑输入这 26 位字符并点击 **连接另一台电脑**。两端只需生成一个码。
2. 等两边都显示 **已连接**。下次两台电脑打开程序就会自动重连。请像密码一样保管配对码，切勿在公开问题、截图或聊天群里展示。
3. 将文件拖进窗口，或用 **⌘ V / Ctrl V** 粘贴文字和截图。可以预览和移除，再点 **发送** 或按 **⌘ Enter / Ctrl Enter**。
4. 收到后点击 **复制** 或 **保存**。复制图片会转成静态 PNG，保留原图和动画请用保存。收件先暂存在本机，退出前请保存需要的文件。

## 使用边界

- 一次配对两台电脑，双方需要同时在线。要换设备，请先在原来的两端分别解除配对，再生成新码。
- 单文件最多 1 GiB，单条文字最多 4 MiB。每端临时收件上限 3 GiB，最多 250 条传输记录。文件夹请先压缩。断线后自动重连，中断的文件需要重发。
- 关闭所有页面约 6 分钟后，如果没有正在传输的内容，程序会自动退出。浏览器冻结后台页面也可能触发计时。正常退出会清除临时收件，保留配对和已下载的文件。
- 界面由本机程序通过 `127.0.0.1` 提供，地址只在本机有效。macOS 优先用 Chrome，Windows 优先用 Edge，找不到时尝试默认浏览器。
- 传输经中继，即使两台电脑在同一 Wi-Fi 也是如此。速度受两端网络和中继影响。需要局域网离线直传时可考虑 [LocalSend](https://localsend.org/)。

## 连接和隐私

默认使用 [Magic Wormhole Transit Relay](https://github.com/magic-wormhole/magic-wormhole-transit-relay) 的公共 TCP 转发服务 `transit.magic-wormhole.io:4001`。双方主动连接同一中继，无需在路由器上开放入站端口。中继可见地址、连接标识、时间和流量大小。文件名与内容在两端之间通过双向认证的 TLS 1.3 传输。

公共服务的可用性和速度没有保证。如果经常传大文件，建议按上游文档部署自己的中继。在两台电脑上为程序设置相同的 `TWINSEND_RELAY` 环境变量，格式为 `主机名:端口`，完全退出程序再启动。配置自建中继后无法连接时，不会自动改用公共中继。

双机快传使用自己的配对和传输协议，不能直接与其他 Wormhole 客户端互传。配对码和临时收件以明文形式保存在本机用户目录。详见 [安全说明](SECURITY.md) 和 [协议说明](docs/protocol.md)。

## 从源码构建

Go 1.25 或更新版本即可构建核心程序，界面随程序内嵌，不需要 Node.js 或额外的 Go 模块。

```sh
go test ./...
go vet ./...
go build -trimpath -o TwinSend .
```

在 Windows 的 PowerShell 中生成无控制台窗口的程序。

```powershell
go build -trimpath -ldflags="-s -w -H=windowsgui" -o TwinSend.exe .
```

在安装了 Xcode 命令行工具、Go 和 Python 3 的 Apple 芯片 Mac 上，运行 `./build.sh` 可在 `dist/` 中生成两端发行包及 SHA-256 校验文件。分发编译版本请一并保留 [MIT 许可证](LICENSE)。

欢迎提交改进。请先读 [贡献说明](CONTRIBUTING.md)，报告问题时不要附配对码、个人文件或本机页面地址。
