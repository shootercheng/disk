# disk — 文件扫描与交互式清理命令行工具

[English](README.md) | [常见问题 FAQ](FAQ.md)

一个轻量级、跨平台的 Go 命令行工具，用于按字节阈值递归扫描目录中的大文件与大文件夹，将结果输出到文件，并支持在命令行中交互式确认与删除。

## 功能特性

- **按阈值扫描**：递归扫描指定根目录，自动跳过符号链接（Symlink），记录大小 `>=` 阈值的文件与文件夹（输出单位自动格式化为 `B` / `KB` / `MB` / `GB`）。
- **交互式清理**：读取扫描结果文件，先处理文件再处理文件夹，逐项提示用户输入 `Y`（是）、`N`（否）或 `Q`（退出程序）。
- **删除进度标记**：成功删除（或已不存在）的记录会在结果文件中添加 `{deleted}` 前缀，支持中断后继续清理。
- **优雅退出**：清理过程中收到 `SIGINT` / `SIGTERM` 信号时，会先保存已删除记录的进度再退出。
- **多语言支持**：内置英文（`en`，默认）与中文（`zh`）语言包，可通过 `-l` 参数切换。
- **非空目录保护**：清理文件夹时会检查是否为空，避免误删非空目录。

## 环境要求

- Go `1.25.5`（仅从源码运行或编译时需要）

## 项目架构

项目遵循标准 Go 分层目录结构（`main.go` + `internal/` + `pkg/`），仅依赖 Go 标准库，无第三方外部依赖：

```mermaid
flowchart TD
    CLI["main.go<br/>参数解析 / 语言加载 / 信号监听"]
    SCAN["internal/scan<br/>递归扫描 / 体积汇总 / 单位转换"]
    CLEAN["internal/clean<br/>交互确认 / 文件与空目录删除 / 状态回写"]
    CONST["pkg/constants<br/>常量 / 标记 / 单位 / 语言键"]
    LOC["pkg/locales<br/>go:embed 内嵌 en.json & zh.json"]
    SYS["pkg/system<br/>操作系统与路径分隔符"]
    OUT[("scan.txt<br/>扫描结果与删除状态")]

    CLI -->|"m=scan"| SCAN
    CLI -->|"m=clean + ctx"| CLEAN
    CLI --> LOC
    CLI --> SYS
    SCAN --> OUT
    OUT --> CLEAN
    CLEAN -->|"回写 {deleted}"| OUT
    SCAN --> CONST
    SCAN --> LOC
    SCAN --> SYS
    CLEAN --> CONST
    CLEAN --> LOC
```

| 模块 / 文件 | 职责说明 |
| :--- | :--- |
| `main.go` | CLI 入口：解析 `-m`/`-r`/`-o`/`-t`/`-l` 参数，加载语言包，分发 `scan` / `clean` 任务，在清理模式下通过 `signal.NotifyContext` 监听 `SIGINT`、`SIGTERM` |
| `internal/scan/disk_scan.go` | 递归扫描核心：跳过符号链接，后序汇总目录大小，将达到阈值的条目写入输出文件，提供 `ConvertUnit` 单位转换 |
| `internal/clean/disk_clean.go` | 交互式清理核心：`Cleaner` 通过独立 goroutine 读取标准输入并结合 `select` 响应退出信号；先删文件再删空目录，并回写 `{deleted}` 标记 |
| `pkg/constants/constants.go` | 集中管理多语言键名、`[File]` / `[Folder]` / `{deleted}` 标记、容量常量（`KB_CAP` / `MB_CAP` / `GB_CAP`）及语言标识 |
| `pkg/locales/` | 通过 `//go:embed *.json` 将 `en.json` 和 `zh.json` 打包进二进制文件，运行时按 `-l` 自动加载，无需外部配置文件 |
| `pkg/system/system_info.go` | 封装当前操作系统类型（`runtime.GOOS`）和路径分隔符（`os.PathSeparator`） |
| `tests/` | 单元测试：`tests/scan`（扫描与单位转换）、`tests/locales`（多语言资源加载） |

## 设计思想

1. **扫描与清理两阶段解耦**
   扫描阶段只读不写目标目录，将结果持久化到中间文本文件（默认 `scan.txt`）；清理阶段基于该文件执行删除。这样既方便用户在删除前人工审查或编辑待清理清单，也避免长时间扫描过程中误操作。
2. **后序遍历与自底向上清理**
   `ScanFileByPath` 采用递归后序汇总目录体积，输出天然呈现“子文件/子目录在前、父目录在后”的顺序；清理阶段 `CleanFile` 也先遍历删除 `[File]`，再遍历删除 `[Folder]`，确保子文件清空后父目录能够顺利满足空目录删除条件。
3. **幂等与断点续删**
   每条成功删除（或已不存在）的记录会在结果文件中被加上 `{deleted}` 前缀。再次执行 `clean` 时会自动跳过已标记行；用户输入 `Q` 或触发 `Ctrl+C` 中断时，会立即将本轮进度写回文件，支持随时中断与恢复。
4. **安全优先**
   - 扫描时显式跳过符号链接（`os.ModeSymlink`），防止循环引用或误跟到其他分区/目录。
   - 删除目录前调用 `os.ReadDir` 检查目录是否为空，非空目录拒绝删除，防止递归误删未确认的文件。
   - 无参数运行时输出帮助并退出码 `1`，避免误触发默认动作。
5. **非阻塞交互与信号响应**
   `Cleaner` 将 `bufio.NewReader(os.Stdin).ReadString('\n')` 放在独立 goroutine 中，主循环使用 `select` 同时监听 `c.ctx.Done()` 与用户输入通道 `c.inputCh`，解决控制台输入阻塞导致无法及时响应 `SIGINT`/`SIGTERM` 退出信号的问题。
6. **零外部依赖与单文件分发**
   全部功能基于 Go 标准库实现，多语言 JSON 通过 `go:embed` 内嵌进可执行文件，编译后即可作为单个二进制文件跨平台分发。

## 命令行参数

| 参数 | 类型 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `scan` | 执行模式：`scan`（扫描）或 `clean`（清理） |
| `-r` | `string` | `""` | 扫描根路径（`-m=scan` 时必填） |
| `-o` | `string` | `scan.txt` | 扫描结果输出/读取文件路径（扫描模式下若传入目录，则默认使用其下的 `scan.txt`） |
| `-t` | `int64` | `1073741824` | 文件/文件夹大小阈值，单位为字节（默认 1 GB） |
| `-l` | `string` | `en` | 输出语言环境（`en` 或 `zh`） |

不带任何参数直接运行时，会输出参数帮助信息并以退出码 `1` 退出。

## 安装与运行

### 方式一：使用源码运行

```bash
# 扫描 >= 5 字节的文件与文件夹
go run . -r=/path/to/target -t=5

# 使用中文提示输出
go run . -r=/path/to/target -t=5 -l=zh

# 使用 Makefile 编译到 bin/go-disk
make build
```

### 方式二：使用 `go install` 安装

```bash
go install github.com/shootercheng/disk/v3@latest
disk -h
```

### 方式三：下载已发布的可执行文件

- **Windows (amd64)**：[v3.0.1/disk.exe](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk.exe)
- **Linux (amd64)**：[v3.0.1/disk](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk)

```bash
wget https://github.com/shootercheng/disk/releases/download/v3.0.1/disk
chmod +x ./disk
./disk -h
```

## 完整使用流程

```mermaid
flowchart LR
    A["1. 指定目录与阈值<br/>执行 -m=scan"] --> B["2. 生成结果文件<br/>scan.txt"]
    B --> C["3. 人工审查清单<br/>(可选编辑/备份)"]
    C --> D["4. 执行 -m=clean<br/>逐项 Y / N / Q"]
    D --> E{"是否中断或输入 Q?"}
    E -->|"是"| F["保存已删除的 {deleted} 进度<br/>下次可继续 clean"]
    E -->|"否"| G["全部处理完成并回写 scan.txt"]
```

### 步骤 1：执行扫描

假设待扫描目录结构如下：

```text
ROOT/
├── root_1.txt
├── root_2.txt
├── dir1/
│   ├── 1.txt
│   └── dir1-1/
│       └── 1-1.txt
├── dir2/
│   └── 2.txt
└── dir3/
    └── 3.txt
```

执行扫描命令：

```bash
disk -r=/path/to/ROOT -t=5 -o=scan.txt -l=zh
```

扫描前若 `-o` 指定的输出文件已存在，会先删除旧文件，然后以 `[File]:<路径>,<大小>` 和 `[Folder]:<路径>,<大小>` 格式写入匹配条目：

```txt
[File]:/path/to/ROOT/dir1/1.txt,7B
[File]:/path/to/ROOT/dir1/dir1-1/1-1.txt,11B
[Folder]:/path/to/ROOT/dir1/dir1-1,11B
[Folder]:/path/to/ROOT/dir1,18B
[File]:/path/to/ROOT/dir3/3.txt,8B
[Folder]:/path/to/ROOT/dir3,8B
[File]:/path/to/ROOT/root_1.txt,13B
[File]:/path/to/ROOT/root_2.txt,11B
[Folder]:/path/to/ROOT,51B
```

### 步骤 2：执行清理

基于扫描结果文件进行交互式清理：

```bash
disk -m=clean -o=scan.txt -l=zh
```

交互指令（不区分大小写）：
- `Y`：确认删除当前文件或空文件夹，并在结果文件中标记为 `{deleted}`。
- `N`：跳过当前条目。
- `Q`：保存当前的 `{deleted}` 删除进度并立即退出程序。

清理过程中按下 `Ctrl+C`（`SIGINT`）或收到 `SIGTERM` 信号时，同样会先保存当前进度再退出。

清理完成后，`scan.txt` 示例内容如下：

```txt
{deleted}[File]:/path/to/ROOT/dir1/1.txt,7B
{deleted}[File]:/path/to/ROOT/dir1/dir1-1/1-1.txt,11B
{deleted}[Folder]:/path/to/ROOT/dir1/dir1-1,11B
{deleted}[Folder]:/path/to/ROOT/dir1,18B
{deleted}[File]:/path/to/ROOT/dir3/3.txt,8B
{deleted}[Folder]:/path/to/ROOT/dir3,8B
{deleted}[File]:/path/to/ROOT/root_1.txt,13B
{deleted}[File]:/path/to/ROOT/root_2.txt,11B
[Folder]:/path/to/ROOT,51B
```

## 本地调试与开发（VS Code 示例）

仓库已内置 `.vscode/launch.json`，安装 VS Code 官方 **Go** 扩展后，可在 **运行与调试（Run and Debug）** 面板直接启动断点调试：

### `.vscode/launch.json` 示例

```json
{
    "version": "0.2.0",
    "configurations": [
        {
            "name": "debug-scan",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/main.go",
            "console": "integratedTerminal",
            "args": [
                "-m=scan",
                "-r=${workspaceFolder}/testdata",
                "-o=${workspaceFolder}/scan.txt",
                "-t=5",
                "-l=zh"
            ]
        },
        {
            "name": "debug-clean",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/main.go",
            "console": "integratedTerminal",
            "args": [
                "-m=clean",
                "-o=${workspaceFolder}/scan.txt",
                "-l=zh"
            ]
        }
    ]
}
```

### 调试注意事项

- **务必保留 `"console": "integratedTerminal"`**：`debug-clean` 需要从标准输入（`os.Stdin`）读取 `Y` / `N` / `Q` 指令，默认的调试控制台（Debug Console）无法正常接收交互输入。
- **修改本地路径**：仓库自带的 `.vscode/launch.json` 使用了作者本地路径（如 `/home/scd/Downloads/Test/` 和 `/home/scd/scan.txt`），首次调试前请替换为自己机器上的测试目录路径。
- **推荐断点位置**：
  - 扫描逻辑：`internal/scan/disk_scan.go` 的 `ScanFileByPath`、`ConvertUnit`
  - 清理与信号中断：`internal/clean/disk_clean.go` 的 `deleteFIleOrDir`、`writeDelResult`
  - 参数与语言加载：`main.go` 的 `loadLanguage`、`scanFile`、`cleanFile`
- **调试单元测试**：在 VS Code 中打开 `tests/scan/disk_scan_test.go` 或 `tests/locales/disk_locales_test.go`，直接点击测试函数上方的 `debug test` 即可单步调试。

## 常用开发命令

```bash
# 运行全部测试
go test ./...
# 或
make test

# 仅运行 tests/ 目录下的测试
go test ./tests/...

# 编译二进制到 bin/go-disk
make build

# 清理编译产物（bin/）
make clean
```

## 常见问题

请参考 [FAQ.md](FAQ.md) 获取权限不足、Linux 可执行权限等常见问题的解决方法。

## 许可证

详见 [LICENSE](LICENSE)。