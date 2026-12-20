---
name: disk-cli-usage-zh
description: 使用 shootercheng/disk v3 命令行工具扫描大文件与大文件夹、可选调用 OpenAI 兼容接口生成 AI 清理建议，并安全地执行交互式删除与断点续删。当用户询问如何使用 disk 扫描磁盘空间、查找大文件、执行 -m=scan/-m=advisor/-m=clean、配置 LLM_BASE_URL/LLM_API_KEY/LLM_MODEL/LLM_REQUEST_BATCH、解读 advice.json 或从 scan.txt 恢复清理进度时使用。
---

# Disk CLI 使用指南

`github.com/shootercheng/disk/v3` 的三阶段使用说明：扫描、可选 AI 建议、交互式清理。

## 适用场景

- 在 Linux、macOS 或 Windows 上按字节阈值查找大文件与大文件夹
- 通过 OpenAI 兼容的 `/chat/completions` 接口生成风险评级的 AI 清理建议（`advice.json`）
- 交互式确认删除大文件与空目录，并通过 `{deleted}` 标记跟踪删除进度
- 中断后恢复清理任务，或排查命令行参数与环境变量配置问题

## 安装方式

### 方式一：直接下载 Release 二进制文件（推荐，无需安装 Go）

前往 [GitHub Releases](https://github.com/shootercheng/disk/releases) 下载对应平台的可执行文件即可直接使用：

- **Windows (amd64)**：下载 `disk.exe`，在终端中直接运行。
- **Linux (amd64)**：下载 `disk`，赋予可执行权限后运行：

```bash
chmod +x ./disk
./disk -h
```

### 方式二：通过 Go 安装（可选）

如果本机已安装 Go `1.25.5`：

```bash
go install github.com/shootercheng/disk/v3@latest
disk -h
```

或在源码目录直接运行 `go run . -h`。

## 三阶段使用流程

### 1. 扫描（`-m=scan`）

扫描阶段对目标目录只读不写，会自动跳过符号链接（Symlink），按后序遍历汇总目录大小。若 `-o` 指定的输出文件已存在，会先删除旧文件再写入 `[File]:<路径>,<大小>` 和 `[Folder]:<路径>,<大小>` 记录。

```bash
# 扫描 >= 100 MB（104857600 字节）的文件与文件夹
disk -m=scan -r=/path/to/target -t=104857600 -o=scan.txt -l=zh
```

常用字节阈值参考：

- `1024`：1 KB
- `1048576`：1 MB
- `104857600`：100 MB
- `1073741824`：1 GB（默认值）

### 2. 生成 AI 清理建议（`-m=advisor`，可选）

配置 OpenAI 兼容接口的环境变量后执行 `advisor` 模式。`scan.txt` 中已标记 `{deleted}` 的条目会被自动跳过。

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
export LLM_REQUEST_BATCH=50

disk -m=advisor -o=scan.txt -a=advice.json -l=zh
```

环境变量说明：

- `LLM_BASE_URL`：API 基础地址（默认 `https://api.openai.com/v1`，实际请求 `POST <LLM_BASE_URL>/chat/completions`）。
- `LLM_API_KEY`：Bearer 密钥（可选；留空时不附加 `Authorization` 请求头，适用于免鉴权本地服务）。
- `LLM_MODEL`：模型名称（默认 `gpt-4o-mini`）。
- `LLM_REQUEST_BATCH`：单次请求打包的待处理条目数（默认 `50`）。

生成的 `advice.json` 为 JSON 数组，每项包含 `path`、`action`（`delete` / `keep` / `review`）、`risk`（`low` / `medium` / `high`）与 `reason`。内置的 `IsProtectedPath` 安全规则会强制将敏感及系统路径（如 `/.ssh/`、`/.gnupg/`、`/.git/`、`/etc/`、`/usr/`、`/bin/`、`/sbin/`、`/system/`、`/library/keychains/`、`/windows/system32/`、`/windows/syswow64/`）覆写为 `keep` / `high`。

### 3. 交互式清理（`-m=clean`）

清理阶段先处理 `[File]` 再处理 `[Folder]`，确保子文件清空后父目录满足空目录删除条件。

```bash
# 普通交互式清理
disk -m=clean -o=scan.txt -l=zh

# 结合 AI 建议提示进行交互式清理
disk -m=clean -o=scan.txt -a=advice.json -l=zh
```

命中 `advice.json` 中的路径时，终端会先打印提示：

```text
[AI: delete | 风险等级: low | 理由: 临时文件]
```

交互指令（不区分大小写）：

- `Y`：删除当前文件或空文件夹，并在 `scan.txt` 对应行添加 `{deleted}` 前缀。
- `N`：跳过当前条目。
- `Q`：保存当前的 `{deleted}` 进度并立即退出。

按下 `Ctrl+C`（`SIGINT`）或发送 `SIGTERM` 信号时，同样会先保存进度再退出。再次执行相同 `clean` 命令即可继续处理剩余未标记条目。

## 命令行参数速查

- `-m`（`string`，默认 `scan`）：运行模式，可选 `scan`、`advisor` 或 `clean`。
- `-r`（`string`，默认 `""`）：扫描根路径（`scan` 模式必填）。
- `-o`（`string`，默认 `scan.txt`）：扫描结果输出/读取文件路径。
- `-t`（`int64`，默认 `1073741824`）：大小阈值，单位为字节。
- `-l`（`string`，默认 `en`）：输出语言（`en` 或 `zh`），同时决定 AI 建议理由的输出语言。
- `-a`（`string`，默认 `""`）：AI 建议 JSON 文件路径（`advisor` 模式留空时默认 `advice.json`；`clean` 模式可选）。

## 安全建议与常见问题

- 执行删除前建议先人工检查 `scan.txt`（及可选的 `advice.json`）。
- 非空文件夹会被拒绝删除，请先处理或跳过其子文件。
- 若在 `clean` 模式传入 `-a` 但文件不存在或格式非法，程序会以退出码 `1` 退出；不需要 AI 提示时省略 `-a` 即可。
- 若 `scan` 或 `clean` 以退出码 `1` 退出，请查看 `stderr` 确认是否缺少 `-r`/`-o` 参数或路径无效。
- 不要将 `scan.txt` 和 `advice.json` 提交到 Git，避免泄露本地文件路径。
