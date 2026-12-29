# CLI 使用指南（`go-disk`）

[English](../cli.md) · [返回 README](../../README_zh.md)

`cmd/disk` 提供三种运行模式：`scan`、`advisor`、`clean`。

## 命令行参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-m` | `scan` | 运行模式：`scan`、`advisor`、`clean` |
| `-r` | `""` | 扫描根目录（`scan` 模式必填） |
| `-o` | `scan.txt` | 扫描输出 / 清理输入文件路径 |
| `-t` | `1073741824` | 文件/目录大小阈值，单位字节（默认 `1GB`） |
| `-j` | `1` | 并发扫描 worker 数（`1` 使用原单线程扫描器） |
| `-l` | `en` | 输出语言：`en` 或 `zh` |
| `-a` | `""` | AI 建议 JSON 文件路径（`advisor` 模式默认 `advice.json`） |
| `-u` | `logical` | 体积统计方式：`logical`（逻辑大小）或 `physical`（物理占用） |

## 环境变量（`advisor` 模式）

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `LLM_BASE_URL` | `https://api.openai.com/v1` | OpenAI 兼容接口地址 |
| `LLM_API_KEY` | `""` | 可选；留空时不发送 `Authorization` 头（适用于免鉴权本地服务） |
| `LLM_MODEL` | `gpt-4o-mini` | 模型名称 |
| `LLM_REQUEST_BATCH` | `50` | 单批发送的条目数量 |
| `LLM_REQUEST_CONCURRENCY` | `5` | 并发批次数 |
| `LLM_REQUEST_RETRY` | `3` | 失败重试次数 |

## 标准工作流

### 1. 扫描目录

只读遍历目标目录，写入前会删除 `-o` 处的旧文件：

```bash
go run ./cmd/disk -m=scan -r=/path/to/target -t=104857600 -o=scan.txt -j=4 -l=zh
```

输出格式示例：

```text
[File]:/path/to/target/large.dmg,520.5MB
[Folder]:/path/to/target/cache,1.2GB
```

### 2. 生成 AI 清理建议（可选）

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
go run ./cmd/disk -m=advisor -o=scan.txt -a=advice.json -l=zh
```

命中系统或敏感路径保护规则的条目会被强制覆写为 `action="keep"`、`risk="high"`。

### 3. 交互式清理（支持断点续删）

先删 `[File]`，再删空的 `[Folder]`；每次操作都会回写 `{deleted}` 标记到 `scan.txt`：

```bash
# 普通交互式清理
go run ./cmd/disk -m=clean -o=scan.txt -l=zh

# 展示 AI 清理建议
go run ./cmd/disk -m=clean -o=scan.txt -a=advice.json -l=zh
```

交互快捷键：`Y` 删除 · `N` 跳过 · `Q` 保存进度并退出。
