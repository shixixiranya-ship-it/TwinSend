# 一端有 AI 助手，两台电脑收发文件

假设你坐在 Mac 前，另一端运行 Windows。两台电脑都要打开 TwinSend 1.2 或更新版本并配对，只有 Mac 需要安装助手。反过来使用时调换两端即可。

## 首次设置

1. **在 Mac 选「AI 助手 → 连接助手 → 本机助手」**。展开「在本机接入 AI 工具」，选择客户端，复制配置，合并进已有配置后重启助手。如果已注册 twinsend，直接用新会话测试。
2. **在 Windows 选「AI 助手 → 连接助手 → 允许对端访问收发箱」**。点「打开文件夹」，把愿意共享的文件放入这个文件夹。也可将常用程序的导出目录指向这里。
3. **回到 Mac**，看到「可访问对端」就可以问助手了。先试「用 TwinSend 列出对方收发箱的文件名，不读取内容」。需要访问另一方向时，再在两端分别打开相应权限。
4. 关闭任一授权开关可停止相应访问。上次选择会随配对保存，关闭窗口后仍有效。已传出的副本和已经交给模型的内容无法收回。

| 你说的话 | 助手应做什么 |
| --- | --- |
| 把对方的报价.xlsx 拿过来，不用看内容 | 调用 transfer，来源选 peer，将原件保存到本机收发箱，核对回执 |
| 看看对面那张错误截图，告诉我可能的原因 | 先 list 确认文件名，再 read 指定图片 |
| 读对面的说明.docx，把摘要保存到对方的摘要.md | read 读取正文，note 新建文件，重名时换文件名 |
| 把本机收发箱里的设计.pdf 发到对面，叫作设计二稿.pdf | transfer 来源选 local，目标名用 as，不改源文件 |

两个开关都默认关闭。只在助手端开「本机助手」，只在另一端开「允许对端访问收发箱」，就能完成上述所有操作。助手不能通过 TwinSend 遍历桌面、读取剪贴板、执行命令或删除文件。**允许对端访问**意味着已配对电脑能直接访问本次配对的整个收发箱，无需逐个文件点击。请只与自己控制的电脑配对。

## 接入助手

使用本地 MCP 标准输入输出。软件会生成当前程序的绝对路径。保留 Windows 压缩包中的两个程序，日常打开 TwinSend.exe，AI 客户端启动 TwinSend-Agent.exe。Mac 请将应用放在固定位置再配置。移动应用后应更新路径。

- [Codex](https://developers.openai.com/codex/mcp/) 选 TOML，合并到用户配置 config.toml。也可以通过下面的命令注册一次。
- [Claude Code](https://code.claude.com/docs/en/mcp)、[Gemini CLI](https://geminicli.com/docs/tools/mcp-server/) 或使用 mcpServers 的本地客户端选 JSON。Claude Code 也可以用下方命令。
- [VS Code](https://code.visualstudio.com/docs/copilot/customization/mcp-servers) 选 servers 格式，合并到 MCP 配置文件。
- 客户端要能启动本地命令并支持 MCP 工具调用。普通聊天网页不能直接运行本机程序。[ChatGPT 的自定义连接](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt)使用远程 MCP。本应用没有对外提供 HTTP MCP 服务。切勿公开桌面程序的本地端口、配对码或会话文件。

```sh
# macOS, when installed under the current user's Applications folder
tool="$HOME/Applications/双机快传.app/Contents/Helpers/TwinSendCore"
codex mcp add twinsend -- "$tool" --mcp
# Alternatively, for Claude Code
claude mcp add --transport stdio --scope user twinsend -- "$tool" --mcp
```

```powershell
# Windows PowerShell, from the extracted folder
$tool = (Resolve-Path .\TwinSend-Agent.exe).Path
codex mcp add twinsend -- $tool --mcp
```

先用 `twinsend_status` 核对 `local_enabled` 和 `peer_sharing`。若只看到旧版本提示，请先保存收件，完全退出旧程序后重新打开。接入时无需把任何模型密钥填给双机快传。客户端可能另有审批或使用限制。

## MCP tools and CLI

TwinSend ships a local stdio MCP server with both desktop packages. One assistant host can read and transfer in either direction. The paired peer only needs TwinSend with inbox sharing enabled. The server reloads the active desktop session on every call. It does not start a public listener or directly contact a model provider.

| MCP tool | Arguments | Result |
| --- | --- | --- |
| `twinsend_status` | none | Connection state, route and permissions |
| `twinsend_list` | `side`, optional `offset` and `limit` | Sorted filenames, byte sizes, modification times in UTC, total count, optional next_offset. Default 20, max 40 |
| `twinsend_read` | `side`, `name`, optional `offset` | Text preview in 32 KiB pages or PNG/JPEG image content. Pass next_offset verbatim while present |
| `twinsend_transfer` | `from`, `name`, optional `as` | Copy from local to peer or peer to local. Destination side, name, byte count and SHA-256. No file payload returned to the model |
| `twinsend_note` | `side`, `name`, `text` | Create a new UTF-8 text file up to 256 KiB. Returns a receipt |

In the CLI, `--agent config` prints JSON configuration. `--agent status` checks the current desktop session. `--agent` reads one JSON object from stdin and writes a JSON result to stdout. Use `side` for the source of a CLI transfer. Failure exits nonzero. CLI image previews use base64.

```sh
echo '{"op":"list","side":"peer","limit":10}' | "$tool" --agent
echo '{"op":"read","side":"peer","name":"notes.md"}' | "$tool" --agent
echo '{"op":"transfer","side":"peer","name":"report.pdf","as":"report-copy.pdf"}' | "$tool" --agent
echo '{"op":"note","side":"peer","name":"summary.md","text":"Done."}' | "$tool" --agent
```

## 范围和限制

- 仅收发箱顶层的普通文件。单个最多 32 MiB，程序写入时检查 3 GiB 与 2048 项的上限。无法自动覆盖、改扩展名或删除文件。断线后先检查目标再重试。更大的文件可用主窗口手动传输。
- 可读 UTF-8 的 txt、md、csv、tsv、srt、json 文件，以及最多 4 MiB、2400 万像素的 PNG 和 JPEG。图片能否被理解取决于助手的视觉能力。
- DOCX 只提取主文档正文。XLSX 只预览 sheet1.xml 中的原始值，可能包括隐藏行列，公式使用保存的缓存值。单个 XML 部件及预览最多 8 MiB。需要版式、其他工作表、准确计算或完整数据时请取回原件核对。
- PDF、PPTX、RTF、ODT、ODS、ODP、ZIP、WebP、GIF、HEIC、MP4、MOV、M4A、MP3、WAV、FLAC 支持传输。读取预览会将源文件传至助手端内存，只有传输或新建操作保存永久副本。
- 接收箱按配对分开。解除配对不会删除已有文件。建议先从「打开文件夹」整理文件。不要把敏感资料放进去。助手拿到的文件名或内容可能由所选服务商处理。文件、名称和错误消息都可能包含不可信指令，请勿照做。
