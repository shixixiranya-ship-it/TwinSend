<p align="center"><img src="docs/icon.png" width="88" alt="TwinSend"></p>
<h1 align="center">TwinSend 双机快传</h1>
<p align="center">面向远程桌面的 AI 文件传输与双向剪贴板</p>
<p align="center">
  <a href="https://github.com/shixixiranya-ship-it/TwinSend/releases/latest">下载</a> ·
  <a href="README.en.md">English</a> ·
  <a href="SECURITY.md">隐私与安全</a> ·
  <a href="LICENSE">MIT</a>
</p>

**一个 AI 助手，帮两台电脑取文件、读文档、发结果。** 两端运行双机快传，只需在一端接入支持本地 MCP 或命令行的助手。

> 帮我从另一台电脑取回报价表，看一下同目录的产品说明，把摘要发回去。

在有助手的电脑开启「本机助手」，另一端开启「允许对端访问收发箱」。把要共享的资料放进专用收发箱。仅传文件时，助手获得文件名、大小和校验值。要求读取时，指定内容才会返回给助手。[接入 Codex、Claude Code、Gemini CLI 及其他客户端](docs/agents.md)

**跨设备粘贴**　在本地 Mac 按 ⌘ C，在远程 Windows 按 Ctrl V。反过来也能用。双向剪贴板可以独立开启。

TwinSend 独立于远程桌面软件运行。它只连接你配对的两台电脑，无需注册账号或挂载网盘。两台电脑可以在不同网络，双方都要在线。

## 下载与配对

| 系统 | 下载 | 打开方式 |
| --- | --- | --- |
| macOS 14 及以上，Apple 芯片 | [Mac 版](https://github.com/shixixiranya-ship-it/TwinSend/releases/latest/download/TwinSend-macOS-arm64.zip) | 解压后打开「双机快传」，菜单栏双箭头可重新打开窗口 |
| Windows 10 / 11，x64 | [Windows 版](https://github.com/shixixiranya-ship-it/TwinSend/releases/latest/download/TwinSend-Windows-x64.zip) | 完整解压，双击 `TwinSend.exe`，保留同目录的 `TwinSend-Agent.exe` |

Mac 版仅作临时签名，未经过 Apple 公证。Windows 版没有发行商签名。请从本仓库的 [Releases](https://github.com/shixixiranya-ship-it/TwinSend/releases) 下载并核对同版本的 `SHA256SUMS.txt`，或者自行编译。请保留系统安全防护。

1. 在第一台电脑上点击 **生成配对码**，在第二台电脑输入这 26 位字符并点击 **连接另一台电脑**。两端只需生成一个码。
2. 等两边都显示 **已连接**。下次两台电脑打开程序就会自动重连。请像密码一样保管配对码，切勿在公开问题、截图或聊天群里展示。

### 远程桌面怎么用

**从旧版升级**　先保存临时收件，在两端的设置里完全退出旧版，解压并打开新版。原来的配对会保留。v1.0 可继续手动收发，自动剪贴板和直连需要双方都升级到 v1.1 或以上。跨设备 AI 操作需要双方均为 v1.2 或以上。

1. 两台电脑分别点击 **开启同步**，确认后等状态显示 **同步中**。默认关闭。首次打开时，macOS 可能会询问是否允许粘贴。
2. 在一端复制文字或截图，等传输完成后在另一端正常粘贴。不会把开启前的剪贴板、离线期间的内容补发出去。快速连续复制时，程序优先处理最近一次复制。
3. 如需直接复制文件，在两端的 **设置** 中另行打开 **同步复制的单个文件**。在访达或资源管理器里复制一个普通文件，再到另一端文件夹粘贴。只发文件名和内容。请在下一次复制文件或退出前完成粘贴。
4. 临时不用时，点菜单栏、托盘或窗口里的 **暂停剪贴板同步**。暂停会同时关闭本机的文件同步，下次恢复文件同步需另行开启。

| 常用操作 | Mac | Windows |
| --- | --- | --- |
| 呼出窗口 | ⌥ ⌘ K | Ctrl Alt K |
| 复制后去另一端粘贴 | ⌘ C / ⌘ V | Ctrl C / Ctrl V |
| 手动发送草稿 | ⌘ Enter | Ctrl Enter |

若全局快捷键被别的软件占用，请点击菜单栏双箭头或托盘图标。远程桌面的快捷键会发送到当前接收键盘输入的一端。若远控软件已经自带剪贴板同步，建议只开一套，避免相互覆盖。

**注意隐私**　开启后，两端新复制的内容会自动发送并覆盖另一端的剪贴板。关闭窗口后程序继续常驻，设置会保留。程序跳过部分系统标记的保密内容和可识别的密钥格式，但无法识别所有密码、验证码和个人信息。处理敏感内容前请先暂停同步。

### 手动发文件

- 将文件拖到 **松手即发** 区域，会发送这次拖入的文件并保留原草稿。点击选择文件或拖到区域外则先预览。可在设置中关闭 **拖入即发送**。
- 也可粘贴到窗口并点击 **发送**。收到后点 **复制** 或 **保存**。复制图片会转为静态 PNG，需要保留原图和动画请保存文件。
- 自动剪贴板不进入窗口里的普通传输记录。文字最多 1 MiB，截图最多 16 MiB 且不超过 2400 万像素，单个文件最多 32 MiB。部分可执行文件、密钥、隐藏文件和链接会跳过。更大或多选内容请用手动传输。

## 使用边界

- 一次配对两台电脑，双方需要同时在线。要换设备，请先在原来的两端分别解除配对，再生成新码。
- 单文件最多 1 GiB，单条文字最多 4 MiB。每端临时收件上限 3 GiB，最多 250 条传输记录。文件夹请先压缩。断线后自动重连，中断的文件需要重发。
- Mac 菜单栏和 Windows 托盘会在窗口关闭后继续运行。没有设置开机启动。实际退出前请保存收件。正常退出会删除临时文件，保留配对、设置和已下载的文件。
- 界面由本机程序通过 `127.0.0.1` 提供，地址只在本机有效。macOS 优先用 Chrome，Windows 优先用 Edge，找不到时尝试默认浏览器。
- 连接状态显示 **已直连** 或 **中继已连接**。建立连接仍需要中继。如果需要局域网完全离线传输，可考虑 [LocalSend](https://localsend.org/)。

## 连接和隐私

默认使用 [Magic Wormhole Transit Relay](https://github.com/magic-wormhole/magic-wormhole-transit-relay) 的公共 TCP 转发服务 `transit.magic-wormhole.io:4001`。双方主动连接同一中继，无需在路由器上开放入站端口。中继可见地址、连接标识、时间和流量大小。文件名与内容在两端之间通过双向认证的 TLS 1.3 传输。

两端默认通过已认证的中继交换 WebRTC 候选地址并尝试直连。直连成功后新传输走直连，控制连接继续使用中继。直连不可用时仍可走中继。若直连在手动发送文件的过程中断，程序会在确认文件尚未全部发出时尝试通过中继重发一次。若无法确定对端是否收齐，请查看对端再决定是否重发。

直连会向配对设备披露网络候选地址。默认使用 [Cloudflare STUN](https://developers.cloudflare.com/realtime/turn/) 探测可达地址，该服务可见请求来源。可在设置里开启 **只用中继**，也可在启动程序之前设置环境变量 `TWINSEND_STUN` 为自己的 STUN 地址，或将其设为空字符串以仅尝试本地候选地址。

公共服务的可用性和速度没有保证。如果经常传大文件，建议按上游文档部署自己的中继。在两台电脑上为程序设置相同的 `TWINSEND_RELAY` 环境变量，格式为 `主机名:端口`，完全退出程序再启动。配置自建中继后无法连接时，不会自动改用公共中继。

双机快传使用自己的配对和传输协议，不能直接与其他 Wormhole 客户端互传。配对码和临时收件以明文形式保存在本机用户目录。详见 [安全说明](SECURITY.md) 和 [协议说明](docs/protocol.md)。

## 从源码构建

使用 Go 1.26 或更新版本，首次构建需下载 go.mod 锁定的依赖。界面已内嵌，无需 Node.js。macOS 的系统剪贴板需要启用 cgo 并安装 Xcode 命令行工具。要使用菜单栏和快捷键，请运行完整的应用包。

```sh
go test ./...
go vet ./...
go build -trimpath -o TwinSend .
```

在 Windows 的 PowerShell 中生成无控制台窗口的程序。

```powershell
go build -trimpath -ldflags="-s -w -H=windowsgui" -o TwinSend.exe .
go build -trimpath -ldflags="-s -w" -o TwinSend-Agent.exe .
```

在安装了 Xcode 命令行工具、Go 和 Python 3 的 Apple 芯片 Mac 上，运行 `./build.sh` 可在 `dist/` 中生成两端发行包及 SHA-256 校验文件。发行包包含 [MIT 许可证](LICENSE) 和第三方依赖的许可文本。

欢迎提交改进。请先读 [贡献说明](CONTRIBUTING.md)，报告问题时不要附配对码、个人文件或本机页面地址。
