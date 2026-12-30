# 架构与数据契约

[English](../architecture.md) · [返回 README](../../README_zh.md)

全部三个可执行文件位于同一个零第三方依赖的 Go `1.25.5` 模块（`github.com/shootercheng/disk/v3`）中。

## 包结构

```text
cmd/
  disk/          # CLI 入口（scan / advisor / clean）
  disk-tools/    # OpenAI Tool Calling 桥接
  disk-web/      # 本地 Web UI + WebSocket 实时扫描
internal/
  scan/          # 单线程与并行扫描器（支持可选 context 与事件回调）
  advisor/       # 批量 LLM 建议生成与 advice.json 读写
  clean/         # 交互式 CLI 清理器与 {deleted} 回写
  tools/         # disk-tools 的 Schema 与执行逻辑
  usage/         # 逻辑/物理文件大小统计（跨平台）
  config/        # Web 服务配置解析
  llm/           # Web 端按需 AI 用途解释
  safety/        # 路径保护、大小解析、目录内容预览
  store/         # ScanStore（空启动与原子 Reload）+ ExplainCache
  server/        # HTTP API 处理器与 scanManager WebSocket 广播中心
  ws/            # 纯标准库 RFC 6455 WebSocket 升级与帧编解码
pkg/
  constants/     # 共享常量、标记与容量单位
  locales/       # 内嵌 en.json / zh.json 语言包
  system/        # 操作系统与路径分隔符封装
web/             # 内嵌前端资源（index.html, style.css, app.js）
```

## 数据契约

### `scan.txt`

每行一条记录，已删除记录以 `{deleted}` 开头：

```text
[File]:/path/to/file.bin,512MB
{deleted}[File]:/path/to/old.log,120MB
[Folder]:/path/to/cache,2.1GB
```

### `advice.json`

由 `advisor` 生成、可被 `clean` 与 `disk-web` 读取的 JSON 数组：

```json
[
  {
    "id": "1",
    "path": "/path/to/file.bin",
    "action": "delete",
    "risk": "low",
    "reason": "临时缓存文件"
  }
]
```

### WebSocket 消息（`GET /api/ws/scan`）

服务端推送 UTF-8 JSON 文本帧：

- `status`：建立连接时发送的当前状态快照（`idle` | `running` | `completed` | `cancelled` | `failed`）
- `started`：新扫描任务启动时推送
- `entry`：每命中一条超阈值记录时推送（`line`、`itemType`、`path`、`sizeBytes`、`sizeHuman`、`matchedCount`）
- `log`：读取异常等非致命告警（`level`、`message`）
- `done`：扫描结束或取消/失败时推送（`status`、`matchedCount`、`totalBytes`、`durationMs`、`scanPath`、`error`）
