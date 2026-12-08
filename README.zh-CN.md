# 图像对比 MCP

[English](README.md) · [下载最新版](https://github.com/ethanhubin/image-compare-mcp/releases/latest)

在支持 MCP Apps 的聊天里附上两张图，说「对比这两张图」，就能打开交互对比器。移动鼠标查看分割效果，点击 A/B 切图，图片上滚轮同步缩放，放大后拖动平移。

![分割线在优胜美地照片上来回滑动，显示同一张照片的黑白和彩色版本。](docs/images/split-comparison.gif)

演示照片由 [Ted Wakabayashi 拍摄，已进入公有领域](https://commons.wikimedia.org/wiki/File:Tunnel_view,_Yosemite.jpg)。

服务和网页打包在一个 Go 可执行文件里。使用机器无需安装 Node.js 或 Go。服务通过 stdio 通信，图片从本机读入，服务本身不开网络监听端口。

## 在 Codex 安装

1. 从 [GitHub Releases](https://github.com/ethanhubin/image-compare-mcp/releases/latest) 下载并解压对应系统、架构的包。Apple 芯片选 `darwin-arm64`，Intel Mac 选 `darwin-amd64`。多数 Intel 和 AMD 的 Windows、Linux 电脑选 `amd64`。
2. 在 Codex 桌面 **设置 → MCP 服务器** 添加本地 **STDIO** 服务，名为 `image_compare`，命令填写解压后可执行文件的绝对路径。也可以在终端注册。
3. 打开一个新的本地聊天，贴上两张图片并发送「对比这两张图」。

**macOS 或 Linux**，把可执行文件放到 `~/.local/bin/image-compare-mcp` 后运行：

```sh
codex mcp add image_compare -- "$HOME/.local/bin/image-compare-mcp"
```

**Windows PowerShell**，在解压后的文件夹运行：

```powershell
$exe = (Resolve-Path .\image-compare-mcp.exe).Path
codex mcp add image_compare -- "$exe"
```

### 批量对比

贴六张图后，可以说「按顺序两两配对，把三组放进同一张卡片对比」。也可以指定「第一张固定为 A，其余图片依次作为 B」。

工具栏显示当前组号和总组数，用「上一组」「下一组」切换。切组时加载当前组的原图，返回时恢复该组的缩放、平移和分割线位置。

MCP 客户端可调用一次 `compare_images`，传入有序的 `pairs` 数组。每项使用 `image_a_path` 和 `image_b_path`，同一图片路径可以在多组中复用。

### 读取项目目录里的图片

自动读图默认使用系统临时目录和 Codex 临时目录。需要直接引用项目文件时，在 MCP 启动参数里加 `--allow-root <目录的绝对路径>`。该参数可以重复。请在要授权的项目目录执行下面的例子：

```sh
codex mcp add image_compare -- "$HOME/.local/bin/image-compare-mcp" --allow-root "$PWD"
```

自动读图支持 PNG、JPEG、WebP 和 GIF。服务分块传输原始文件，画布按原分辨率解码。其他目录的图片可以通过对比器底部的「更换」手动选择。

## 在 DeepSeek Harness 桌面版安装

已在 macOS 上用 DSH `0.2.3-alpha.4` 和 [dsh-mcp-apps 0.3.1](https://github.com/katticot/dsh-mcp-apps) 实测。发布包里的 `integrations/dsh` 是排版插件。它把对比卡片放到聊天正文里，折叠「已调用工具」后仍能看到完整画布。

1. 下载并解压对应平台的发布包，保存在固定目录。先打开一次 DSH 桌面版初始化配置。如终端还没有 `dsh` 命令，在应用菜单里注册，再退出桌面版。
2. 在解压目录打开终端，安装 MCP Apps 渲染插件和排版插件。

   **macOS 或 Linux**

   ```sh
   dsh plugin --profile desktop add dsh-mcp-apps@0.3.1
   dsh plugin --profile desktop add "$(pwd)/integrations/dsh"
   ```

   **Windows PowerShell**

   ```powershell
   dsh plugin --profile desktop add dsh-mcp-apps@0.3.1
   dsh plugin --profile desktop add (Resolve-Path .\integrations\dsh).Path
   ```

3. 把下面的配置加入 `~/.dsh/profiles/desktop/cordis.patch.yml`。如果已有 `id: mcp-apps`，把 `image_compare` 加到现有的 `config.servers`。将命令和附件目录换成实际的绝对路径。Windows 的默认目录是 `%USERPROFILE%\.dsh`，可执行文件名为 `image-compare-mcp.exe`。

   ```yaml
   - id: mcp-apps
     config:
       servers:
         image_compare:
           transport: stdio
           command: '/实际路径/image-compare-mcp'
           args:
             - --dsh-attachments
             - '/实际路径/.dsh/attachments/v1/objects'
           allowAppToolCalls: allow
           allowAppMessages: deny
           elicitation: deny
   ```

4. 重新打开 DSH，在「插件 → MCP Servers」确认有 `image_compare`。新建会话，贴两张图并发送「对比这两张图」。

`--dsh-attachments` 同时支持 `sha256:…` 附件引用和对象目录内的附件绝对路径。要直接对比 ComfyUI 输出到项目目录的图片，在 `args` 里再加 `--allow-root` 和对应目录的绝对路径。`allowAppToolCalls` 允许对比器分块加载原图。

## 构建与诊断

使用 Go 1.24 或更新版本：

```sh
go test ./...
go build -trimpath -o image-compare-mcp .
```

界面通过 `go:embed` 嵌入可执行文件。macOS 或 Linux 上运行 `./scripts/release.sh` 可构建发布包，输出在 `dist/`，并附上 `SHA256SUMS`。

如果启动中的 Codex 保留了旧连接，重载 MCP 后创建一张新的对比卡片。需要排查时，可增加 `--diagnostics /绝对路径/events.jsonl`，日志仅记录状态、版本、图片数量和块偏移。

本项目采用 [MIT 许可证](LICENSE)。
