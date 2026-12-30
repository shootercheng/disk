# 开发、测试与调试

[English](../development.md) · [返回 README](../../README_zh.md)

## 环境要求

- Go `1.25.5` 或兼容版本（零第三方依赖）。

## 常用命令

```bash
make build           # 构建 bin/go-disk、bin/go-disk-tools、bin/disk-web
make build-disk      # 仅构建 CLI
make build-disk-tool # 仅构建工具调用桥接
make build-disk-web  # 仅构建 Web 控制台
make run-web         # 使用默认参数启动 disk-web
make test            # 执行 go test -v ./...
go test -race ./...  # 涉及 scan/ws/server/store 时建议开启竞态检测
make clean           # 清理 bin/
```

## 测试目录

- `tests/scan/` — 单线程/并行扫描单元测试与基准测试
- `tests/advisor/` — AI 建议解析、保护规则与批处理测试
- `tests/clean/` — 交互式清理与回写测试
- `tests/locales/` — 多语言资源加载测试
- `tests/tools/` — `disk-tools` Schema 与调用测试
- `tests/usage/` — 文件大小统计测试
- `tests/web/` — `safety`、`store`、`server` 及纯标准库 `ws` / 实时扫描测试

## 开发规范

- 保持 `go.mod` 零第三方依赖。
- 禁止在 `internal/` 包内直接调用 `os.Exit`。
- 新增或修改 CLI 文案时，同步更新 `pkg/constants/constants.go`、`pkg/locales/en.json` 和 `pkg/locales/zh.json`。
- 在 VS Code 中调试 `clean` 模式时，`.vscode/launch.json` 需保留 `"console": "integratedTerminal"` 以确保标准输入正常。
