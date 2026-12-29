# Architecture & Data Contracts

[中文文档](zh/architecture.md) · [Back to README](../README.md)

All three binaries live in one zero-dependency Go `1.25.5` module (`github.com/shootercheng/disk/v3`).

## Package Layout

```text
cmd/
  disk/          # CLI entry (scan, advisor, clean)
  disk-tools/    # OpenAI tool-calling bridge
  disk-web/      # Local Web UI + live WebSocket scanner
internal/
  scan/          # Single & parallel scanners with optional context + callback hooks
  advisor/       # Batch LLM advisor & advice.json persistence
  clean/         # Interactive CLI cleaner with {deleted} writeback
  tools/         # Tool schemas & handlers for disk-tools
  usage/         # Logical / physical size providers (OS-specific)
  config/        # Web CLI & env config
  llm/           # On-demand Web LLM explainer
  safety/        # Protected path checks, size parsing, folder listing
  store/         # ScanStore (empty-start & atomic Reload) + ExplainCache
  server/        # HTTP API handlers + scanManager WebSocket broadcaster
  ws/            # Pure-stdlib RFC 6455 WebSocket upgrade & frame codec
pkg/
  constants/     # Shared keys, tags, unit caps
  locales/       # Embedded en.json & zh.json
  system/        # OS type & path separator helpers
web/             # Embedded static UI (index.html, style.css, app.js)
```

## Data Contracts

### `scan.txt`

One entry per line; deleted entries are prefixed with `{deleted}`:

```text
[File]:/path/to/file.bin,512MB
{deleted}[File]:/path/to/old.log,120MB
[Folder]:/path/to/cache,2.1GB
```

### `advice.json`

JSON array produced by `advisor` and optionally loaded by `clean` and `disk-web`:

```json
[
  {
    "id": "1",
    "path": "/path/to/file.bin",
    "action": "delete",
    "risk": "low",
    "reason": "Temporary cache file"
  }
]
```

### WebSocket Messages (`GET /api/ws/scan`)

Server pushes UTF-8 JSON text frames:

- `status`: initial snapshot sent on connect (`idle` | `running` | `completed` | `cancelled` | `failed`)
- `started`: emitted when a new scan begins
- `entry`: emitted for each matched item (`line`, `itemType`, `path`, `sizeBytes`, `sizeHuman`, `matchedCount`)
- `log`: emitted for non-fatal read warnings (`level`, `message`)
- `done`: emitted when finished (`status`, `matchedCount`, `totalBytes`, `durationMs`, `scanPath`, `error`)
