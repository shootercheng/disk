# Tool Calling Bridge (`go-disk-tools`)

[中文文档](zh/tools.md) · [Back to README](../README.md)

`cmd/disk-tools` exposes OpenAI Chat Completions–compatible tool schemas and execution endpoints for `disk_scan` and `disk_delete`.

## Usage

```bash
# 1. Print OpenAI Chat Completions tool definitions
go run ./cmd/disk-tools -m=schema

# 2. Run disk_scan restricted to an allowed root directory
go run ./cmd/disk-tools -m=call -name=disk_scan \
  -allow-root=/path/to/target \
  -args='{"root_path":"/path/to/target","threshold_bytes":104857600,"parallelism":4}'

# 3. Simulate deletion (dry_run defaults to true)
go run ./cmd/disk-tools -m=call -name=disk_delete \
  -allow-root=/path/to/target \
  -args='{"paths":["/path/to/target/old.log"],"dry_run":true}'

# 4. Execute actual deletion (explicitly set dry_run=false)
go run ./cmd/disk-tools -m=call -name=disk_delete \
  -allow-root=/path/to/target \
  -args='{"paths":["/path/to/target/old.log"],"dry_run":false}'
```

## Build

```bash
make build-disk-tool
# Produces: bin/go-disk-tools
```
