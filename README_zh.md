# disk — 文件扫描、AI 建议与交互式清理命令行工具

[English](README.md) | [常见问题 FAQ](FAQ.md) | [贡献指南](CONTRIBUTING.md)

[![代码扫描开放告警数](badges/code-scanning.svg)](https://github.com/shootercheng/disk/security/code-scanning)

**关联仓库：** [disk-web](https://github.com/shootercheng/disk-web) - 用于在 Web 界面中查看和清理 disk 生成的 `scan.txt` 与可选 `advice.json`。

一个轻量级、跨平台的 Go 命令行工具集（`disk` 与 `disk-tools`），用于按字节阈值递归扫描目录中的大文件与大文件夹，可选并发调用 AI 生成带敏感路径保护的清理建议，支持安全交互式确认与断点续删，并提供符合 OpenAI Tool Calling / MCP 规范的工具 Schema 与执行入口。


## 功能特性

* **按阈值扫描**：递归扫描指定根目录，自动跳过符号链接（Symlink），记录大小 `>=` 阈值的文件与文件夹（输出单位自动格式化为 `B` / `KB` / `MB` / `GB`）。
* **AI 清理建议（可选）**：支持通过 OpenAI 兼容的 `/chat/completions` 接口按批次并发请求并支持失败重试，生成包含条目 `id`、操作建议（`delete` / `keep` / `review`）、风险等级（`low` / `medium` / `high`）和简短理由的 JSON 建议文件（默认 `advice.json`），采用原子写入方式保存。
* **敏感路径硬保护**：内置路径保护规则，在请求 LLM 前直接拦截系统与敏感路径（覆盖 `/.ssh/`、`/.gnupg/`、`/.git/`、`/etc/`、`/usr/`、`/bin/`、`/sbin/`、`/system/`、`/library/keychains/`、`/windows/system32/`、`/windows/syswow64/`），直接标记为 `keep` / `high` 而无需发送给模型。
* **交互式清理**：读取扫描结果文件（可选加载 AI 建议 JSON），先处理文件再处理文件夹，逐项提示用户输入 `Y`（是）、`N`（否）或 `Q`（退出程序）。
* **删除进度标记**：成功删除（或已不存在）的记录会在结果文件中添加 `{deleted}` 前缀，支持中断后继续清理。
* **优雅退出与 EOF 处理**：清理与 AI 建议生成过程中均监听 `SIGINT` / `SIGTERM` 信号；标准输入通道在结束时安全关闭并回写进度。
* **OpenAI / MCP 工具 CLI（`disk-tools`）**：独立二进制工具，支持输出 `disk_scan` 与 `disk_delete` 的 JSON Schema（`-m=info`）及直接执行工具调用（`-m=call`），支持 `-allow-root` 目录限制且 `dry_run` 默认为 `true`。

`disk_scan` 默认阈值为 1 GiB，采用 30 秒协作式超时。最多返回 1,000 个匹配项；`truncated` 表示还有更多匹配项，总字节数仍对应完整扫描。取消时返回错误，而非部分成功结果；正在执行的文件系统操作可能超过超时时间。

* **多语言支持**：内置英文（`en`，默认）与中文（`zh`）语言包，可通过 `-l` 参数切换（同时决定 AI 建议理由的输出语言）。
* **非空目录保护**：清理文件夹时会检查是否为空，避免误删非空目录。

## 环境要求

* Go `1.25.5`（仅从源码运行或编译时需要）
* 可选：OpenAI 兼容的 API 服务地址与密钥（仅在执行 `-m=advisor` 时需要）

## 项目架构

项目遵循标准 Go 多入口目录结构（`cmd/` + `internal/` + `pkg/`），仅依赖 Go 标准库，无第三方外部依赖：

```mermaid
flowchart TD
    DISK["cmd/disk<br/>参数解析 / 语言加载 / 环境变量 / 信号监听"]
    TOOLS_CLI["cmd/disk-tools<br/>OpenAI 工具 Schema 与调用入口"]
    SCAN["internal/scan<br/>递归扫描 / ScanEntries / 单位转换"]
    ADV["internal/advisor<br/>扫描解析 / ID 绑定 / 并发 LLM 请求 / 路径保护"]
    CLEAN["internal/clean<br/>交互确认 / AI 建议展示 / 文件与空目录删除"]
    TOOLS["internal/tools<br/>ToolDef / OpenAITool / MCPTool / allow-root 执行器"]
    CONST["pkg/constants<br/>常量 / 标记 / 单位 / 语言键"]
    LOC["pkg/locales<br/>go:embed 内嵌 en.json & zh.json"]
    SYS["pkg/system<br/>操作系统与路径分隔符"]
    OUT[("scan.txt<br/>扫描结果与删除状态")]
    ADVICE[("advice.json<br/>AI 清理建议")]
    LLM["OpenAI 兼容 API<br/>/chat/completions"]

    DISK -->|"m=scan"| SCAN
    DISK -->|"m=advisor + ctx"| ADV
    DISK -->|"m=clean + ctx"| CLEAN
    DISK --> LOC
    DISK --> SYS
    TOOLS_CLI --> TOOLS
    TOOLS --> SCAN
    TOOLS --> ADV
    SCAN --> OUT
    OUT --> ADV
    ADV <--> LLM
    ADV -->|"原子写入"| ADVICE
    OUT --> CLEAN
    ADVICE -.->|"可选 -a"| CLEAN
    CLEAN -->|"回写 {deleted}"| OUT
    SCAN --> CONST
    SCAN --> LOC
    SCAN --> SYS
    ADV --> CONST
    ADV --> LOC
    CLEAN --> CONST
    CLEAN --> LOC
```

| 模块 / 文件 | 职责说明 |
| :--- | :--- |
| `cmd/disk/main.go` | 主 CLI 入口：解析 `-m`/`-r`/`-o`/`-t`/`-j`/`-u`/`-l`/`-a` 参数，加载语言包，分发 `scan` / `advisor` / `clean` 任务，读取 `LLM_*` 环境变量，并通过 `signal.NotifyContext` 监听 `SIGINT`、`SIGTERM` |
| `cmd/disk-tools/main.go` | 工具 CLI 入口：输出 OpenAI 工具定义 JSON（`-m=info`），或执行 `disk_scan` / `disk_delete` 调用（`-m=call`），支持 `-allow-root` 限制操作目录 |
| `internal/scan/disk_scan.go` | 递归扫描核心：跳过符号链接，后序汇总目录大小，将达到阈值的条目写入输出文件，提供 `ConvertUnit` 单位转换与 `ScanEntries` 结构化结果接口 |
| `internal/scan/parallel.go` | 有界并行扫描器，与串行扫描器一样跳过符号链接 |
| `internal/advisor/advisor.go` | AI 清理建议核心：解析 `scan.txt` 中未删除条目并绑定 `id`，在请求前通过 `IsProtectedPath` 本地拦截敏感路径为 `keep`/`high`，并发分批请求并重试 `/chat/completions` 接口，按 `id` 回填原路径，并提供 `advice.json` 原子写入与加载 |
| `internal/clean/disk_clean.go` | 交互式清理核心：`Cleaner` 通过独立 goroutine 读取标准输入并结合 `select` 响应退出信号或通道关闭（`EOF`）；支持 `SetAdviceMap`；先删文件再删空目录，回写 `{deleted}` 标记，并通过返回布尔值交由上层控制退出 |
| `internal/tools/tools.go` | 统一维护工具 JSON Schema（`ToolDef`、`OpenAITool`、`MCPTool`）及 `Executor`，实现 `disk_scan` 与 `disk_delete`（含 `AllowRoot` 校验、敏感路径保护、非空目录检查与默认 `dry_run=true`） |
| `pkg/constants/constants.go` | 集中管理多语言键名、`[File]` / `[Folder]` / `{deleted}` 标记、容量常量（`KB_CAP` / `MB_CAP` / `GB_CAP`）及语言标识 |
| `pkg/locales/` | 通过 `//go:embed *.json` 将 `en.json` 和 `zh.json` 打包进二进制文件，运行时按 `-l` 自动加载，无需外部配置文件 |
| `pkg/system/system_info.go` | 封装当前操作系统类型（`runtime.GOOS`）和路径分隔符（`os.PathSeparator`） |
| `tests/` | 单元测试：`tests/scan`（扫描与单位转换）、`tests/locales`（多语言加载）、`tests/advisor`（解析、ID 绑定与路径保护）、`tests/clean`（清理与交互/自动执行）、`tests/tools`（工具定义与执行器安全校验） |
| `skills/` | 内置 CLI 使用技能文档（`skills/disk-cli-usage`、`skills/disk-cli-usage-zh`） |

## 设计思想

1. **三阶段解耦（扫描 → AI 建议 → 清理）** 扫描阶段只读不写目标目录，将结果持久化到中间文本文件（默认 `scan.txt`）；可选的 AI 建议阶段基于未删除条目生成独立的 JSON 建议文件（默认 `advice.json`）；清理阶段读取 `scan.txt`（可选加载 `advice.json`）执行人工确认删除。
2. **后序遍历与自底向上清理** `ScanFileByPath` 采用递归后序汇总目录体积，输出天然呈现“子文件/子目录在前、父目录在后”的顺序；清理阶段 `CleanFile` 也先遍历删除 `[File]`，再遍历删除 `[Folder]`，确保子文件清空后父目录能够顺利满足空目录删除条件。
3. **ID 绑定、并发请求与重试** `Advisor.Advise` 在请求 LLM 前为每条待分析记录分配递增 `id`，并在响应返回后按 `id` 回填真实路径，避免模型改写路径导致无法匹配；多个批次通过 `LLM_REQUEST_CONCURRENY` 控制并发度，单批失败按 `LLM_REQUEST_RETRY` 自动重试。
4. **幂等与断点续删** 每条成功删除（或已不存在）的记录会在结果文件中被加上 `{deleted}` 前缀。再次执行 `clean` 或 `advisor` 时会自动跳过已标记行；用户输入 `Q`、标准输入结束（`EOF`）或触发 `Ctrl+C` 中断时，清理模式会立即将本轮进度写回文件，支持随时中断与恢复。
5. **安全优先**
   * 扫描时显式跳过符号链接（`os.ModeSymlink`），防止循环引用或误跟到其他分区/目录。
   * 删除目录前调用 `os.ReadDir` 检查目录是否为空，非空目录拒绝删除，防止递归误删未确认的文件。
   * `internal/advisor` 在发送 LLM 请求前通过 `IsProtectedPath` 拦截系统与敏感路径并直接返回 `keep` / `high`；`internal/tools` 中对敏感路径返回 `skipped_protected`。
   * `disk-tools` 的 `disk_delete` 默认 `dry_run=true`，并支持通过 `-allow-root` 限定操作根目录。
   * 无参数运行时输出帮助并退出码 `1`；`scan` 与 `clean` 阶段的参数校验错误统一输出到 `stderr` 并以退出码 `1` 退出。
6. **非阻塞交互与规范退出** `Cleaner` 将标准输入读取放在独立 goroutine 中并在退出时 `close(c.inputCh)`，主循环使用 `select` 同时监听 `c.ctx.Done()` 与用户输入通道 `c.inputCh`，避免控制台输入阻塞或 EOF 死循环。`deleteFIleOrDir` 通过返回布尔值结束循环，不在 `internal` 包内直接调用 `os.Exit`。
7. **零外部依赖与单文件分发** 全部功能（含 HTTP 客户端与 JSON 解析）基于 Go 标准库实现，多语言 JSON 通过 `go:embed` 内嵌进可执行文件，编译后即可作为独立二进制文件跨平台分发。

## 命令行参数

### `disk`（`cmd/disk`）

| 参数 | 类型 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `scan` | 执行模式：`scan`（扫描）、`advisor`（生成 AI 建议）或 `clean`（清理） |
| `-r` | `string` | `""` | 扫描根路径（`-m=scan` 时必填） |
| `-o` | `string` | `scan.txt` | 扫描结果输出/读取文件路径（扫描模式下若传入目录，则默认使用其下的 `scan.txt`） |
| `-t` | `int64` | `1073741824` | 文件/文件夹大小阈值，单位为字节（默认 1 GB） |
| `-j` | `int` | `1` | 并行扫描的最大 worker 数；`1` 时使用原有扫描器 |
| `-u` | `string` | `logical` | 扫描阈值和结果使用的大小。`logical` 按文件长度计算，`physical` 按实际占用空间计算 |
| `-l` | `string` | `en` | 输出语言环境（`en` 或 `zh`） |
| `-a` | `string` | `""` | AI 建议 JSON 文件路径（`advisor` 模式下留空时默认写入 `advice.json`；`clean` 模式下指定该参数会在每次确认前展示对应 AI 建议） |

不带任何参数直接运行时，会输出参数帮助信息并以退出码 `1` 退出。`-m` 参数值无法识别时，也会以退出码 `1` 退出。

### `disk-tools`（`cmd/disk-tools`）

| 参数 | 类型 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `info` | 执行模式：`info`（输出 OpenAI 工具 Schema JSON）或 `call`（调用工具） |
| `-tool` | `string` | `""` | `-m=call` 时要调用的工具名（`disk_scan` 或 `disk_delete`） |
| `-args` | `string` | `"{}"` | `-m=call` 时传入的 JSON 参数 |
| `-allow-root` | `string` | `""` | 可选的根目录限制，仅允许操作该目录及其子路径 |

## AI 建议环境变量

仅在 `disk -m=advisor` 模式下生效：

| 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `LLM_BASE_URL` | `https://api.openai.com/v1` | OpenAI 兼容的 API 基础地址（实际请求 `<LLM_BASE_URL>/chat/completions`） |
| `LLM_API_KEY` | `""` | Bearer API 密钥，通过 `Authorization` 请求头发送（留空时不附加请求头，适用于免鉴权的本地服务） |
| `LLM_MODEL` | `gpt-4o-mini` | 请求使用的模型名称 |
| `LLM_REQUEST_BATCH` | `50` | 每次 API 请求打包的待处理条目数量 |
| `LLM_REQUEST_CONCURRENCY` | `5` | 并发请求 LLM 批次的最大数量 |
| `LLM_REQUEST_RETRY` | `3` | 每个批次的最大请求次数（含首次请求）。若有批次在用尽所有尝试后仍未成功，程序会报告失败批次数并以状态码 1 退出，已有的建议文件保持不变。 |

## 安装与运行

### 方式一：使用源码运行或编译

```bash
# 使用 Makefile 编译 bin/go-disk 与 bin/go-disk-tools
make build

# 扫描 >= 5 字节的文件与文件夹
go run ./cmd/disk -r=/path/to/target -t=5

# 使用最多 8 个并行 worker 扫描
go run ./cmd/disk -r=/path/to/target -t=5 -j=8

# 使用中文提示输出
go run ./cmd/disk -r=/path/to/target -t=5 -l=zh

# 输出 OpenAI 工具 Schema JSON
go run ./cmd/disk-tools -m=info
```

### 方式二：使用 `go install` 安装

```bash
go install github.com/shootercheng/disk/v3/cmd/disk@latest
go install github.com/shootercheng/disk/v3/cmd/disk-tools@latest
disk -h
```

### 方式三：下载已发布的可执行文件

* **Windows (amd64)**：[v3.0.1/disk.exe](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk.exe)
* **Linux (amd64)**：[v3.0.1/disk](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk)

```bash
wget https://github.com/shootercheng/disk/releases/download/v3.0.1/disk
chmod +x ./disk
./disk -h
```

## 完整使用流程

```mermaid
flowchart LR
    A["1. 指定目录与阈值<br/>执行 -m=scan"] --> B["2. 生成结果文件<br/>scan.txt"]
    B --> C["3. (可选) 生成 AI 建议<br/>执行 -m=advisor"]
    C --> D["4. 审查清单与 advice.json"]
    D --> E["5. 执行 -m=clean<br/>(可选 -a=advice.json)<br/>逐项 Y / N / Q"]
    E --> F{"是否中断或输入 Q?"}
    F -->|"是"| G["保存已删除的 {deleted} 进度<br/>下次可继续 clean"]
    F -->|"否"| H["全部处理完成并回写 scan.txt"]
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

要查找实际占用至少 1 GiB 磁盘空间的文件和文件夹，可以使用物理占用模式。稀疏文件的逻辑长度可能超过阈值，但实际占用空间可能低于阈值。

```bash
disk -r=/path/to/ROOT -u=physical -t=1073741824 -o=physical.txt -l=zh
```

Unix 下按已分配块数乘以 512 字节计算，无法获取系统 stat 记录时回退到文件长度。Windows 下调用 `GetCompressedFileSizeW`，可反映压缩文件和稀疏文件的实际占用。

### 步骤 2：生成 AI 清理建议（可选）

配置 OpenAI 兼容 API 的环境变量后，针对 `scan.txt` 中尚未标记 `{deleted}` 的条目运行 `advisor` 模式（受保护路径会直接本地标记为 `keep` / `high`，不会发送至 LLM）：

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
export LLM_REQUEST_BATCH=50
export LLM_REQUEST_CONCURRENCY=5
export LLM_REQUEST_RETRY=3

disk -m=advisor -o=scan.txt -a=advice.json -l=zh
```

AI 建议模式不再输出每次请求的调试计时信息，重试提示仍保留在标准输出。

生成的 `advice.json` 示例内容如下（包含绑定条目的 `id` 字段）：

```json
[
  {
    "path": "/path/to/ROOT/dir1/1.txt",
    "action": "delete",
    "risk": "low",
    "reason": "临时文件",
    "id": "1"
  },
  {
    "path": "/path/to/ROOT/dir1",
    "action": "review",
    "risk": "medium",
    "reason": "不确定用途",
    "id": "2"
  }
]
```

> `advice.json` 已加入 `.gitignore`，避免误提交本地扫描路径与元数据。

### 步骤 3：执行清理

基于扫描结果文件进行交互式清理（传入 `-a=advice.json` 可在逐项确认前展示 AI 建议）：

```bash
# 普通交互式清理
disk -m=clean -o=scan.txt -l=zh

# 结合 AI 建议的交互式清理
disk -m=clean -o=scan.txt -a=advice.json -l=zh
```

当条目命中 `advice.json` 中的路径时，终端会先打印提示：

```text
[AI: delete | 风险等级: low | 理由: 临时文件]
```

交互指令（不区分大小写）：

* `Y`：确认删除当前文件或空文件夹，并在结果文件中标记为 `{deleted}`。
* `N`：跳过当前条目。
* `Q`：保存当前的 `{deleted}` 删除进度并立即退出程序。

清理过程中按下 `Ctrl+C`（`SIGINT`）或收到 `SIGTERM` 信号时，同样会先保存当前进度再退出。管道输入测试示例见 `CLEAN_PIPE_TEST.md`。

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

## 工具调用集成（`disk-tools`）

通过 `bin/go-disk-tools` 可向 Agent 或自动化流程暴露标准工具定义并执行调用：

```bash
# 1. 输出 OpenAI Chat Completions 格式的工具 Schema
./bin/go-disk-tools -m=info

# 2. 在限定根目录内调用 disk_scan
./bin/go-disk-tools -m=call -tool=disk_scan -allow-root=/path/to/ROOT -args='{"root_path":"/path/to/ROOT","threshold_bytes":5}'

# 3. 模拟删除（dry_run 默认为 true）
./bin/go-disk-tools -m=call -tool=disk_delete -allow-root=/path/to/ROOT -args='{"paths":["/path/to/ROOT/dir1/1.txt"]}'

# 4. 实际执行删除（显式设置 dry_run=false）
./bin/go-disk-tools -m=call -tool=disk_delete -allow-root=/path/to/ROOT -args='{"paths":["/path/to/ROOT/dir1/1.txt"],"dry_run":false}'
```

`disk_delete` 对每条路径返回的状态包括：`deleted`、`would_delete`、`skipped_protected`、`skipped_outside_root`、`skipped_non_empty`、`not_found`、`error`。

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
            "program": "${workspaceFolder}/cmd/disk/main.go",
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
            "name": "debug-advisor",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/cmd/disk/main.go",
            "console": "integratedTerminal",
            "env": {
                "LLM_BASE_URL": "https://api.openai.com/v1",
                "LLM_API_KEY": "your-api-key",
                "LLM_MODEL": "gpt-4o-mini",
                "LLM_REQUEST_BATCH": "50",
                "LLM_REQUEST_CONCURRENCY": "5",
                "LLM_REQUEST_RETRY": "3"
            },
            "args": [
                "-m=advisor",
                "-o=${workspaceFolder}/scan.txt",
                "-a=${workspaceFolder}/advice.json",
                "-l=zh"
            ]
        },
        {
            "name": "debug-clean",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/cmd/disk/main.go",
            "console": "integratedTerminal",
            "args": [
                "-m=clean",
                "-o=${workspaceFolder}/scan.txt",
                "-a=${workspaceFolder}/advice.json",
                "-l=zh"
            ]
        }
    ]
}
```

### 调试注意事项

* **务必保留 `"console": "integratedTerminal"`**：`debug-clean` 需要从标准输入（`os.Stdin`）读取 `Y` / `N` / `Q` 指令，默认的调试控制台（Debug Console）无法正常接收交互输入。
* **修改本地路径**：仓库自带的 `.vscode/launch.json` 可能包含作者本地路径，首次调试前请替换为自己机器上的测试目录路径。
* **推荐断点位置**：
  * 扫描逻辑：`internal/scan/disk_scan.go` 的 `ScanFileByPath`、`ScanEntries`、`ConvertUnit`
  * AI 建议逻辑：`internal/advisor/advisor.go` 的 `ParseScanFile`、`Advise`、`adviseBatch`、`IsProtectedPath`
  * 清理与信号中断：`internal/clean/disk_clean.go` 的 `deleteFIleOrDir`、`writeDelResult`、`SetAdviceMap`
  * 工具执行逻辑：`internal/tools/tools.go` 的 `Definitions`、`Executor.Execute`、`withinAllowRoot`
  * 参数与语言加载：`cmd/disk/main.go` 的 `loadLanguage`、`scanFile`、`adviseFile`、`cleanFile`
* **调试单元测试**：在 VS Code 中打开 `tests/scan`、`tests/locales`、`tests/advisor`、`tests/clean` 或 `tests/tools` 下的任意测试文件，点击测试函数上方的 `debug test` 即可单步调试。

## 常用开发命令

```bash
# 运行全部测试
go test ./...
# 或
make test

# 仅运行 tests/ 目录下的测试
go test ./tests/...

# 编译 bin/go-disk 与 bin/go-disk-tools
make build

# 单独编译某个二进制
make build-disk
make build-disk-tool

# 清理编译产物（bin/）
make clean
```

## 常见问题

请参考 [FAQ.md](FAQ.md) 获取权限不足、Linux 可执行权限等常见问题的解决方法。

## 许可证

详见 [LICENSE](LICENSE)。