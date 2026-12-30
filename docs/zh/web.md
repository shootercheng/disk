# Web UI 与 WebSocket 实时扫描（`disk-web`）

[English](../web.md) · [返回 README](../../README_zh.md)

`cmd/disk-web` 提供内嵌的本地 Web 控制台，支持**输入路径并通过 WebSocket 实时推送扫描输出**、查看 AI 建议、展开文件夹内容以及安全删除。

## 启动服务

```bash
go run ./cmd/disk-web -s=scan.txt -a=advice.json -l=zh -open
```

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-s` | `scan.txt` | 扫描文件路径（若不存在仍可启动，UI 会提示先执行扫描） |
| `-a` | `advice.json` | 可选的 AI 建议 JSON 路径 |
| `-addr` | `127.0.0.1:8787` | HTTP 监听地址（默认仅监听本机回环） |
| `-l` | `zh` | UI 与 LLM 语言：`zh` 或 `en` |
| `-open` | `false` | 启动时自动打开默认浏览器 |

## WebSocket 实时路径扫描

当 `scan.txt` 尚未存在时，`disk-web` 会以空状态启动并在顶部提示横幅引导你先执行扫描：

1. 在「实时磁盘扫描」面板输入目标目录路径。
2. 设置大小阈值（`KB` / `MB` / `GB`）、并发数（`-j`）、统计方式（逻辑/物理）及输出文件。
3. 点击「开始扫描」，后端通过 `GET /api/ws/scan` 实时推送命中条目与告警日志。
4. 随时可点击「取消扫描」安全中止任务（通过 `context.Context`）。
5. 扫描结束后，服务端自动调用 `ScanStore.Reload` 刷新内存索引，前端自动更新列表与统计卡片。

## HTTP 与 WebSocket 接口

| 端点 | 方法 / 协议 | 用途 |
| --- | --- | --- |
| `/api/meta` | `GET` | 当前文件路径、`scanLoaded`、`adviceLoaded`、LLM 状态与 CSRF Token |
| `/api/items` | `GET` | 分页/筛选/排序后的条目与汇总统计 |
| `/api/folder-contents` | `GET` | 预览非空文件夹的直接子项 |
| `/api/explain` | `POST`（CSRF） | 单项 AI 用途说明（仅缓存在内存） |
| `/api/delete/preview` | `POST`（CSRF） | 删除前预检（按「先文件、后文件夹」排序） |
| `/api/delete` | `POST`（CSRF） | 执行 `os.Remove` 并原子回写 `{deleted}` |
| `/api/scan/start` | `POST`（CSRF） | 启动扫描任务（运行中返回 `409`） |
| `/api/scan/cancel` | `POST`（CSRF） | 取消当前扫描任务 |
| `/api/scan/status` | `GET` | 查询当前或最近一次扫描状态 |
| `/api/ws/scan` | `WebSocket` | 实时推送 `status`、`started`、`entry`、`log`、`done` JSON 帧 |

## 安全机制

- 默认仅绑定 `127.0.0.1:8787`，HTTP 与 WebSocket 握手均校验回环 `Host` / `Origin`。
- 所有 `POST` 请求强制校验 `X-Disk-Web-Token` CSRF 请求头。
- 符号链接自动拦截，非空文件夹自动跳过，敏感/系统路径强制 `keep` / `high`。
- 删除采用「预检 → 二次永久删除确认（含高风险勾选）」双阶段保护。

## 界面截图

![总览](../../img/summary.png)
![删除预览](../../img/preview_del.png)
![二次确认](../../img/confirm_del.png)
![LLM 详情](../../img/llm-detail.png)
