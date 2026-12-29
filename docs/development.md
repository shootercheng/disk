# Development, Testing & Debugging

[中文文档](zh/development.md) · [Back to README](../README.md)

## Requirements

- Go `1.25.5` or compatible (zero third-party dependencies).

## Common Commands

```bash
make build           # Build bin/go-disk, bin/go-disk-tools, bin/disk-web
make build-disk      # Build CLI only
make build-disk-tool # Build tool-calling bridge only
make build-disk-web  # Build Web UI only
make run-web         # Run disk-web with default flags
make test            # go test -v ./...
go test -race ./...  # Recommended when touching scan/ws/server/store
make clean           # Remove bin/
```

## Test Structure

- `tests/scan/` — single & parallel scanner tests + benchmark
- `tests/advisor/` — advice parsing, protection rules, batching
- `tests/clean/` — interactive cleanup & writeback
- `tests/locales/` — i18n loading
- `tests/tools/` — `disk-tools` schema & execution
- `tests/usage/` — OS file size usage
- `tests/web/` — `safety`, `store`, `server`, and pure-stdlib `ws` / live scan tests

## Conventions

- Keep `go.mod` free of external dependencies.
- Never call `os.Exit` inside `internal/`.
- When updating CLI user-facing strings, keep `pkg/constants/constants.go`, `pkg/locales/en.json`, and `pkg/locales/zh.json` in sync.
- When debugging `clean` mode in VS Code, keep `"console": "integratedTerminal"` in `.vscode/launch.json` so stdin works properly.
