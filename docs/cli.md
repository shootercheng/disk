# CLI Guide (`go-disk`)

[中文文档](zh/cli.md) · [Back to README](../README.md)

`cmd/disk` provides three modes: `scan`, `advisor`, and `clean`.

## Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-m` | `scan` | Execution mode: `scan`, `advisor`, or `clean` |
| `-r` | `""` | Root directory to scan (required in `scan` mode) |
| `-o` | `scan.txt` | Scan output / input file path |
| `-t` | `1073741824` | Size threshold in bytes (`1GB` default) |
| `-j` | `1` | Parallel scan workers (`1` uses original single-threaded scanner) |
| `-l` | `en` | Language: `en` or `zh` |
| `-a` | `""` | AI advice JSON path (defaults to `advice.json` in `advisor` mode) |
| `-u` | `logical` | File size mode: `logical` or `physical` |

## Environment Variables (`advisor` Mode)

| Variable | Default | Notes |
| --- | --- | --- |
| `LLM_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible base URL |
| `LLM_API_KEY` | `""` | Optional; omitted from header when empty (for local servers) |
| `LLM_MODEL` | `gpt-4o-mini` | Model identifier |
| `LLM_REQUEST_BATCH` | `50` | Entries sent per request |
| `LLM_REQUEST_CONCURRENCY` | `5` | Concurrent batch requests |
| `LLM_REQUEST_RETRY` | `3` | Retry count on transient failures |

## Workflow

### 1. Scan

Read-only traversal of the target directory. Removes any existing file at `-o` before writing:

```bash
go run ./cmd/disk -m=scan -r=/path/to/target -t=104857600 -o=scan.txt -j=4 -l=en
```

Output lines follow:

```text
[File]:/path/to/target/large.dmg,520.5MB
[Folder]:/path/to/target/cache,1.2GB
```

### 2. Generate AI Advice (Optional)

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
go run ./cmd/disk -m=advisor -o=scan.txt -a=advice.json -l=en
```

Protected system/sensitive paths are always overridden to `action="keep"`, `risk="high"` regardless of model output.

### 3. Interactive Cleanup

Deletes `[File]` items first, then empty `[Folder]` items. Progress is saved back to `scan.txt` with a `{deleted}` prefix so interrupted sessions can resume seamlessly:

```bash
# Standard interactive cleanup
go run ./cmd/disk -m=clean -o=scan.txt -l=en

# Show AI suggestions during cleanup
go run ./cmd/disk -m=clean -o=scan.txt -a=advice.json -l=en
```

Prompt controls: `Y` delete · `N` skip · `Q` save progress and exit.
