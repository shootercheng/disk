# disk — 文件扫描与交互式清理命令行工具

[English](README.md) | [常见问题 FAQ](FAQ.md)

**关联仓库：** [disk-web](https://github.com/shootercheng/disk-web) - 用于在 Web 界面中查看和清理 disk 生成的 `scan.txt` 与可选 `advice.json`。

一个轻量级、跨平台的 Go 命令行工具，用于按字节阈值递归扫描目录中的大文件与大文件夹，将结果输出到文件，可选调用 AI 生成清理建议与风险评级，并支持在命令行中交互式确认与删除。

## 功能特性

* **按阈值扫描**：递归扫描指定根目录，自动跳过符号链接（Symlink），记录大小 `>=` 阈值的文件与文件夹（输出单位自动格式化为 `B` / `KB` / `MB` / `GB`）。
* **AI 清理建议（可选）**：支持通过 OpenAI 兼容的 `/chat/completions` 接口按批次分析待清理项，生成包含操作建议（`delete` / `keep` / `review`）、风险等级（`low` / `medium` / `high`）和简短理由的 JSON 建议文件（默认 `advice.json`），采用原子写入方式保存。
* **敏感路径硬保护**：内置路径保护规则，即使模型建议删除，也会强制覆写为 `keep` / `high`（覆盖 `/.ssh/`、`/.gnupg/`、`/.git/`、`/etc/`、`/usr/`、`/bin/`、`/sbin/`、`/system/`、`/library/keychains/`、`/windows/system32/`、`/windows/syswow64/` 等系统与敏感路径）。
* **交互式清理**：读取扫描结果文件（可选加载 AI 建议 JSON），先处理文件再处理文件夹，逐项提示用户输入 `Y`（是）、`N`（否）或 `Q`（退出程序）。
* **删除进度标记**：成功删除（或已不存在）的记录会在结果文件中添加 `{deleted}` 前缀，支持中断后继续清理。
* **优雅退出**：清理与 AI 建议生成过程中均监听 `SIGINT` / `SIGTERM` 信号；清理中断时会先保存已删除记录的进度再退出。
* **多语言支持**：内置英文（`en`，默认）与中文（`zh`）语言包，可通过 `-l` 参数切换（同时决定 AI 建议理由的输出语言）。
* **非空目录保护**：清理文件夹时会检查是否为空，避免误删非空目录。

## 环境要求

* Go `1.25.5`（仅从源码运行或编译时需要）
* 可选：OpenAI 兼容的 API 服务地址与密钥（仅在执行 `-m=advisor` 时需要）

## 项目架构

项目遵循标准 Go 分层目录结构（`main.go` + `internal/` + `pkg/`），仅依赖 Go 标准库，无第三方外部依赖：

```mermaid
flowchart TD
    CLI["main.go<br/>参数解析 / 语言加载 / 环境变量 / 信号监听"]
    SCAN["internal/scan<br/>递归扫描 / 体积汇总 / 单位转换"]
    ADV["internal/advisor<br/>扫描结果解析 / LLM 批量请求 / 路径保护 / JSON 读写"]
    CLEAN["internal/clean<br/>交互确认 / AI 建议展示 / 文件与空目录删除"]
    CONST["pkg/constants<br/>常量 / 标记 / 单位 / 语言键"]
    LOC["pkg/locales<br/>go:embed 内嵌 en.json & zh.json"]
    SYS["pkg/system<br/>操作系统与路径分隔符"]
    OUT[("scan.txt<br/>扫描结果与删除状态")]
    ADVICE[("advice.json<br/>AI 清理建议")]
    LLM["OpenAI 兼容 API<br/>/chat/completions"]

    CLI -->|"m=scan"| SCAN
    CLI -->|"m=advisor + ctx"| ADV
    CLI -->|"m=clean + ctx"| CLEAN
    CLI --> LOC
    CLI --> SYS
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
| `main.go` | CLI 入口：解析 `-m`/`-r`/`-o`/`-t`/`-l`/`-a` 参数，加载语言包，分发 `scan` / `advisor` / `clean` 任务，读取 `LLM_*` 环境变量，并通过 `signal.NotifyContext` 监听 `SIGINT`、`SIGTERM` |
| `internal/scan/disk_scan.go` | 递归扫描核心：跳过符号链接，后序汇总目录大小，将达到阈值的条目写入输出文件，提供 `ConvertUnit` 单位转换 |
| `internal/advisor/advisor.go` | AI 清理建议核心：解析 `scan.txt` 中未删除条目，按批次请求 OpenAI 兼容的 `/chat/completions` 接口，执行 `IsProtectedPath` 强制保护规则，并提供 `advice.json` 的原子写入与加载 |
| `internal/clean/disk_clean.go` | 交互式清理核心：`Cleaner` 通过独立 goroutine 读取标准输入并结合 `select` 响应退出信号；支持通过 `SetAdviceMap` 在确认前展示 AI 建议；先删文件再删空目录，回写 `{deleted}` 标记，并通过返回布尔值交由上层控制退出 |
| `pkg/constants/constants.go` | 集中管理多语言键名、`[File]` / `[Folder]` / `{deleted}` 标记、容量常量（`KB_CAP` / `MB_CAP` / `GB_CAP`）及语言标识 |
| `pkg/locales/` | 通过 `//go:embed *.json` 将 `en.json` 和 `zh.json` 打包进二进制文件，运行时按 `-l` 自动加载，无需外部配置文件 |
| `pkg/system/system_info.go` | 封装当前操作系统类型（`runtime.GOOS`）和路径分隔符（`os.PathSeparator`） |
| `tests/` | 单元测试：`tests/scan`（扫描与单位转换）、`tests/locales`（多语言资源加载）、`tests/advisor`（扫描解析与路径保护规则测试） |

## 设计思想

1. **三阶段解耦（扫描 → AI 建议 → 清理）** 扫描阶段只读不写目标目录，将结果持久化到中间文本文件（默认 `scan.txt`）；可选的 AI 建议阶段基于未删除条目生成独立的 JSON 建议文件（默认 `advice.json`）；清理阶段读取 `scan.txt`（可选加载 `advice.json`）执行人工确认删除。
2. **后序遍历与自底向上清理** `ScanFileByPath` 采用递归后序汇总目录体积，输出天然呈现“子文件/子目录在前、父目录在后”的顺序；清理阶段 `CleanFile` 也先遍历删除 `[File]`，再遍历删除 `[Folder]`，确保子文件清空后父目录能够顺利满足空目录删除条件。
3. **幂等与断点续删** 每条成功删除（或已不存在）的记录会在结果文件中被加上 `{deleted}` 前缀。再次执行 `clean` 或 `advisor` 时会自动跳过已标记行；用户输入 `Q` 或触发 `Ctrl+C` 中断时，清理模式会立即将本轮进度写回文件，支持随时中断与恢复。
4. **安全优先**
   * 扫描时显式跳过符号链接（`os.ModeSymlink`），防止循环引用或误跟到其他分区/目录。
   * 删除目录前调用 `os.ReadDir` 检查目录是否为空，非空目录拒绝删除，防止递归误删未确认的文件。
   * `internal/advisor` 内置 `IsProtectedPath` 硬编码保护规则，无论 LLM 返回什么，系统与敏感路径都会被强制改为 `keep` / `high`。
   * 无参数运行时输出帮助并退出码 `1`；`scan` 与 `clean` 阶段的参数校验错误统一输出到 `stderr` 并以退出码 `1` 退出。
5. **非阻塞交互与规范退出** `Cleaner` 将标准输入读取放在独立 goroutine 中，主循环使用 `select` 同时监听 `c.ctx.Done()` 与用户输入通道 `c.inputCh`，避免控制台输入阻塞导致无法及时响应退出信号。`deleteFIleOrDir` 通过返回布尔值结束循环，不在 `internal` 包内直接调用 `os.Exit`。
6. **零外部依赖与单文件分发** 全部功能（含 HTTP 客户端与 JSON 解析）基于 Go 标准库实现，多语言 JSON 通过 `go:embed` 内嵌进可执行文件，编译后即可作为单个二进制文件跨平台分发。

## 命令行参数

| 参数 | 类型 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `scan` | 执行模式：`scan`（扫描）、`advisor`（生成 AI 建议）或 `clean`（清理） |
| `-r` | `string` | `""` | 扫描根路径（`-m=scan` 时必填） |
| `-o` | `string` | `scan.txt` | 扫描结果输出/读取文件路径（扫描模式下若传入目录，则默认使用其下的 `scan.txt`） |
| `-t` | `int64` | `1073741824` | 文件/文件夹大小阈值，单位为字节（默认 1 GB） |
| `-l` | `string` | `en` | 输出语言环境（`en` 或 `zh`） |
| `-a` | `string` | `""` | AI 建议 JSON 文件路径（`advisor` 模式下留空时默认写入 `advice.json`；`clean` 模式下指定该参数会在每次确认前展示对应 AI 建议） |

不带任何参数直接运行时，会输出参数帮助信息并以退出码 `1` 退出。

## AI 建议环境变量

仅在 `-m=advisor` 模式下生效：

| 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `LLM_BASE_URL` | `https://api.openai.com/v1` | OpenAI 兼容的 API 基础地址（实际请求 `<LLM_BASE_URL>/chat/completions`） |
| `LLM_API_KEY` | `""` | Bearer API 密钥，通过 `Authorization` 请求头发送（留空时不附加请求头，适用于免鉴权的本地服务） |
| `LLM_MODEL` | `gpt-4o-mini` | 请求使用的模型名称 |
| `LLM_REQUEST_BATCH` | `50` | 每次 API 请求打包的待处理条目数量 |

单次 HTTP 请求默认超时时间为 `60s`。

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

* **Windows (amd64)**：[v3.0.1/disk.exe](https://www.google.com/search?q=https%3A%2F%2Fgithub.com%2Fshootercheng%2Fdisk%2Freleases%2Fdownload%2Fv3.0.1%2Fdisk.exe)
* **Linux (amd64)**：[v3.0.1/disk](https://www.google.com/search?q=https%3A%2F%2Fgithub.com%2Fshootercheng%2Fdisk%2Freleases%2Fdownload%2Fv3.0.1%2Fdisk)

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

### 步骤 2：生成 AI 清理建议（可选）

配置 OpenAI 兼容 API 的环境变量后，针对 `scan.txt` 中尚未标记 `{deleted}` 的条目运行 `advisor` 模式：

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
export LLM_REQUEST_BATCH=50

disk -m=advisor -o=scan.txt -a=advice.json -l=zh
```

生成的 `advice.json` 示例内容如下：

```json
[
  {
    "path": "/path/to/ROOT/dir1/1.txt",
    "action": "delete",
    "risk": "low",
    "reason": "临时文件"
  },
  {
    "path": "/path/to/ROOT/dir1",
    "action": "review",
    "risk": "medium",
    "reason": "不确定用途"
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
            "name": "debug-advisor",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/main.go",
            "console": "integratedTerminal",
            "env": {
                "LLM_BASE_URL": "https://api.openai.com/v1",
                "LLM_API_KEY": "your-api-key",
                "LLM_MODEL": "gpt-4o-mini",
                "LLM_REQUEST_BATCH": "50"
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
            "program": "${workspaceFolder}/main.go",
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
* **修改本地路径**：仓库自带的 `.vscode/launch.json` 使用了作者本地路径（如 `/home/scd/Downloads/Test/` 和 `/home/scd/scan.txt`），首次调试前请替换为自己机器上的测试目录路径。
* **推荐断点位置**：
  * 扫描逻辑：`internal/scan/disk_scan.go` 的 `ScanFileByPath`、`ConvertUnit`
  * AI 建议逻辑：`internal/advisor/advisor.go` 的 `ParseScanFile`、`Advise`、`adviseBatch`、`IsProtectedPath`
  * 清理与信号中断：`internal/clean/disk_clean.go` 的 `deleteFIleOrDir`、`writeDelResult`、`SetAdviceMap`
  * 参数与语言加载：`main.go` 的 `loadLanguage`、`scanFile`、`adviseFile`、`cleanFile`
* **调试单元测试**：在 VS Code 中打开 `tests/scan/disk_scan_test.go`、`tests/locales/disk_locales_test.go` 或 `tests/advisor/advisor_test.go`，直接点击测试函数上方的 `debug test` 即可单步调试。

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

请参考 [FAQ.md](https://www.google.com/search?q=FAQ.md) 获取权限不足、Linux 可执行权限等常见问题的解决方法。

## 许可证

详见 [LICENSE](https://www.google.com/search?q=LICENSE)。