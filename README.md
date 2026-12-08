# Image Compare MCP

[简体中文](README.zh-CN.md) · [Downloads](https://github.com/ethanhubin/image-compare-mcp/releases/latest)

An interactive A/B image viewer for MCP Apps hosts. Attach two images and ask “Compare these two images.” Move the split line over the images, toggle A/B, scroll over an image to zoom both layers, or drag to pan after zooming.

![The split line sweeps across a Yosemite photo, revealing the black-and-white and color versions.](docs/images/split-comparison.gif)

Demo photo by [Ted Wakabayashi, public domain](https://commons.wikimedia.org/wiki/File:Tunnel_view,_Yosemite.jpg).

The stdio server and viewer ship as one Go executable. Running it needs neither Node.js nor Go. The server reads images from the local filesystem and does not open a network listener.

## Install in Codex

Download and extract the archive for your OS and CPU from [GitHub Releases](https://github.com/ethanhubin/image-compare-mcp/releases/latest). On macOS, Apple Silicon uses `darwin-arm64` and Intel uses `darwin-amd64`. On Windows and Linux, most Intel and AMD systems use `amd64`.

Register the executable by its **absolute path**. The desktop app can also register a local **STDIO** server named `image_compare` in its MCP server settings.

**macOS or Linux**, after placing the executable at `~/.local/bin/image-compare-mcp`:

```sh
codex mcp add image_compare -- "$HOME/.local/bin/image-compare-mcp"
```

**Windows PowerShell**, from the folder containing the extracted executable:

```powershell
$exe = (Resolve-Path .\image-compare-mcp.exe).Path
codex mcp add image_compare -- "$exe"
```

Open a new local Codex chat, attach two images, and ask “Compare these two images.” The chat needs a host that renders MCP Apps to display the interactive viewer. With only one accessible image, use **更换** (Replace) to select the other image locally.

### Compare multiple pairs

For example, attach six images and ask “Pair these six images in order and compare all three pairs in one card.” You can also ask to use the first image as A and compare it with each of the remaining images as B.

The toolbar shows the current group and total. Use **上一组** (Previous) and **下一组** (Next) to switch. The viewer loads the active group's originals. Returning to a group restores its zoom, pan position, and split position.

MCP clients can call `compare_images` once with an ordered `pairs` array. Each entry uses `image_a_path` and `image_b_path`. The same reference can appear in multiple pairs.

### Read local files by path

Pasted attachments normally use accessible temporary directories. To compare files in a specific project directory, add `--allow-root` to the launch command. Each argument grants read access under that explicit directory. The flag can be repeated.

```sh
codex mcp add image_compare -- "$HOME/.local/bin/image-compare-mcp" --allow-root "$PWD"
```

Use this example from the specific project directory you mean to grant. Add permissions for the project instead of a broad directory. Automatic loading supports PNG, JPEG, WebP, and GIF. The server transfers original file bytes in chunks, and the viewer decodes the image at its original resolution. Use **Replace** to select files outside the configured directories.

## Install in DeepSeek Harness Desktop

Tested on macOS with DSH `0.2.3-alpha.4` and [dsh-mcp-apps 0.3.1](https://github.com/katticot/dsh-mcp-apps). The release archive includes the layout plugin in `integrations/dsh`. It puts compare cards in the chat transcript below the work details, so the whole canvas stays visible when the tool log is collapsed.

1. Download and extract the archive for your platform into a permanent directory. Open DSH Desktop once to initialize its profile. If needed, enable the `dsh` command from the app menu, then quit Desktop.
2. Open a terminal in the extracted directory and install the MCP Apps renderer and the layout plugin.

   **macOS or Linux**

   ```sh
   dsh plugin --profile desktop add dsh-mcp-apps@0.3.1
   dsh plugin --profile desktop add "$(pwd)/integrations/dsh"
   ```

   **Windows PowerShell**

   ```powershell
   dsh plugin --profile desktop add dsh-mcp-apps@0.3.1
   dsh plugin --profile desktop add (Resolve-Path .\integrations\dsh).Path
   ```

3. Add this entry to `~/.dsh/profiles/desktop/cordis.patch.yml`. If the file already has an `id: mcp-apps` entry, add `image_compare` under its existing `config.servers` map. Use absolute paths for your executable and DSH attachment store. On Windows, the default profile is under `%USERPROFILE%\.dsh` and the executable is `image-compare-mcp.exe`.

   ```yaml
   - id: mcp-apps
     config:
       servers:
         image_compare:
           transport: stdio
           command: '/absolute/path/to/image-compare-mcp'
           args:
             - --dsh-attachments
             - '/absolute/path/to/.dsh/attachments/v1/objects'
           allowAppToolCalls: allow
           allowAppMessages: deny
           elicitation: deny
   ```

4. Reopen DSH and check that `image_compare` appears under **Plugins → MCP Servers**. Attach two images in a new chat and ask “Compare these two images.”

`--dsh-attachments` accepts both `sha256:…` attachment IDs and absolute paths to objects in that store. For images generated into a separate project folder, also add `--allow-root` and the absolute folder path to `args`. The per-server `allowAppToolCalls` setting lets the viewer read original image chunks.

## Build and test

Build from source with Go 1.24 or later:

```sh
go test ./...
go build -trimpath -o image-compare-mcp .
```

The project has no third-party Go dependencies. The HTML viewer is embedded with `go:embed`. Run `./scripts/release.sh` on macOS or Linux to build the release archives and `SHA256SUMS` into `dist/`.

The delivery test is to attach two images in a clean local Codex chat, ask for comparison, move the split line, switch A/B, and scroll to zoom. If you replace the server executable during a Codex session, reload the MCP connection and generate a new card. Existing cards can use an older UI resource.

Optional `--diagnostics /absolute/path/to/events.jsonl` records local event status, image counts, chunk offsets, and release version. It records neither image bytes nor image paths.

MIT licensed. See [LICENSE](LICENSE).
