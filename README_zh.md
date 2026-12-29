# disk

[English README](README.md)

零第三方依赖的 Go（`1.25.5`）工具集，提供**按阈值磁盘扫描**、**可选 AI 清理建议**、**交互式 CLI 清理**、**OpenAI Tool Calling** 以及支持 **WebSocket 实时扫描输出**的本地 Web 控制台。

## 组件一览

| 可执行文件 | 入口目录 | 用途 |
| --- | --- | --- |
| `go-disk` | `cmd/disk` | CLI 工具：`scan` 扫描、`advisor` AI 建议、`clean` 交互式清理 |
| `disk-web` | `cmd/disk-web` | 本地 Web UI：输入路径实时扫描（WebSocket）、AI 用途说明、删除预览与安全清理 |
| `go-disk-tools` | `cmd/disk-tools` | OpenAI Chat Completions 工具调用桥接（`disk_scan` / `disk_delete`） |

## 快速上手

### 一键构建全部组件

```bash
make build
# 生成：bin/go-disk、bin/go-disk-tools、bin/disk-web
```

### 方式一：Web 控制台（推荐）

即使当前没有 `scan.txt` 也能直接启动；打开浏览器后在「实时磁盘扫描」面板输入目录路径即可开始扫描并实时查看输出：

```bash
go run ./cmd/disk-web -s=scan.txt -a=advice.json -l=zh -open
```

### 方式二：CLI 工作流

```bash
# 1. 扫描 >= 100MB 的文件与文件夹（可通过 -j 开启并发）
go run ./cmd/disk -m=scan -r=/path/to/target -t=104857600 -o=scan.txt -j=4 -l=zh

# 2. （可选）调用 OpenAI 兼容接口生成 AI 清理建议
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
go run ./cmd/disk -m=advisor -o=scan.txt -a=advice.json -l=zh

# 3. 交互式清理（支持断点续删：Y 删除 / N 跳过 / Q 保存并退出）
go run ./cmd/disk -m=clean -o=scan.txt -a=advice.json -l=zh
```

## 文档导航

| 主题 | 中文 | English |
| --- | --- | --- |
| CLI 使用（`scan` / `advisor` / `clean`） | [docs/zh/cli.md](docs/zh/cli.md) | [docs/cli.md](docs/cli.md) |
| Web UI 与 WebSocket 实时扫描 | [docs/zh/web.md](docs/zh/web.md) | [docs/web.md](docs/web.md) |
| OpenAI 工具调用（`disk-tools`） | [docs/zh/tools.md](docs/zh/tools.md) | [docs/tools.md](docs/tools.md) |
| 架构与数据契约 | [docs/zh/architecture.md](docs/zh/architecture.md) | [docs/architecture.md](docs/architecture.md) |
| 开发、测试与调试 | [docs/zh/development.md](docs/zh/development.md) | [docs/development.md](docs/development.md) |
| AI 开发指导 | [AGENTS.md](AGENTS.md) | [AGENTS.md](AGENTS.md) |

## 安全机制

- 扫描阶段始终跳过符号链接（`os.ModeSymlink`），Web 端拒绝删除符号链接。
- 非空文件夹不会递归删除，需先删除内部文件。
- 系统与敏感路径（`/.ssh/`、`/.gnupg/`、`/.git/`、`/etc/`、`/usr/`、`/bin/`、`/sbin/`、`/system/`、`/library/keychains/`、`/windows/system32/`、`/windows/syswow64/`）强制标为 `keep` / `high`。
- `disk-web` 默认仅监听回环地址 `127.0.0.1:8787`，启用 `Host`/`Origin` 校验及 `POST` CSRF Token 校验。

## 许可证

详见 [LICENSE](LICENSE)。