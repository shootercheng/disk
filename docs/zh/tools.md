# 工具调用桥接（`go-disk-tools`）

[English](../tools.md) · [返回 README](../../README_zh.md)

`cmd/disk-tools` 提供兼容 OpenAI Chat Completions 格式的工具 Schema 与本地执行入口，支持 `disk_scan` 与 `disk_delete`。

## 使用示例

```bash
# 1. 输出 OpenAI Chat Completions 格式的工具 Schema
go run ./cmd/disk-tools -m=schema

# 2. 在限定根目录内调用 disk_scan
go run ./cmd/disk-tools -m=call -name=disk_scan \
  -allow-root=/path/to/target \
  -args='{"root_path":"/path/to/target","threshold_bytes":104857600,"parallelism":4}'

# 3. 模拟删除（dry_run 默认为 true）
go run ./cmd/disk-tools -m=call -name=disk_delete \
  -allow-root=/path/to/target \
  -args='{"paths":["/path/to/target/old.log"],"dry_run":true}'

# 4. 实际执行删除（显式设置 dry_run=false）
go run ./cmd/disk-tools -m=call -name=disk_delete \
  -allow-root=/path/to/target \
  -args='{"paths":["/path/to/target/old.log"],"dry_run":false}'
```

## 单独构建

```bash
make build-disk-tool
# 生成：bin/go-disk-tools
```
