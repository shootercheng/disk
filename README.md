# disk

[中文文档](README_zh.md)

A zero-dependency Go (`1.25.5`) toolkit for **threshold-based disk scanning**, **optional AI cleanup advice**, **interactive CLI deletion**, **OpenAI tool calling**, and a **local Web UI with live WebSocket scanning**.

## Components

| Binary | Entry | Purpose |
| --- | --- | --- |
| `go-disk` | `cmd/disk` | CLI for `scan`, `advisor`, and interactive `clean` |
| `disk-web` | `cmd/disk-web` | Local Web UI with live WebSocket scan output, AI explain drawer, preview & safe deletion |
| `go-disk-tools` | `cmd/disk-tools` | OpenAI Chat Completions tool-calling bridge (`disk_scan`, `disk_delete`) |

## Quick Start

### Build Everything

```bash
make build
# Produces: bin/go-disk, bin/go-disk-tools, bin/disk-web
```

### Option A: Web UI (Recommended)

Start the local web console (works even before `scan.txt` exists—just enter a directory path in the UI and stream scan output live via WebSocket):

```bash
go run ./cmd/disk-web -s=scan.txt -a=advice.json -l=en -open
```

### Option B: CLI Workflow

```bash
# 1. Scan files/folders >= 100 MB (parallel workers optional via -j)
go run ./cmd/disk -m=scan -r=/path/to/target -t=104857600 -o=scan.txt -j=4 -l=en

# 2. (Optional) Generate AI cleanup advice via OpenAI-compatible API
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
go run ./cmd/disk -m=advisor -o=scan.txt -a=advice.json -l=en

# 3. Interactive deletion with resume support (Y delete / N skip / Q quit)
go run ./cmd/disk -m=clean -o=scan.txt -a=advice.json -l=en
```

## Documentation

| Guide | English | 中文 |
| --- | --- | --- |
| CLI (`scan` / `advisor` / `clean`) | [docs/cli.md](docs/cli.md) | [docs/zh/cli.md](docs/zh/cli.md) |
| Web UI & WebSocket Live Scan | [docs/web.md](docs/web.md) | [docs/zh/web.md](docs/zh/web.md) |
| OpenAI Tool Calling (`disk-tools`) | [docs/tools.md](docs/tools.md) | [docs/zh/tools.md](docs/zh/tools.md) |
| Architecture & Data Contracts | [docs/architecture.md](docs/architecture.md) | [docs/zh/architecture.md](docs/zh/architecture.md) |
| Development, Testing & Debugging | [docs/development.md](docs/development.md) | [docs/zh/development.md](docs/zh/development.md) |
| AI Developer Guide | [AGENTS.md](AGENTS.md) | [AGENTS.md](AGENTS.md) |

## Safety Defaults

- Symlinks (`os.ModeSymlink`) are always skipped during scanning and blocked during Web deletion.
- Non-empty folders are never removed recursively; delete files inside first.
- Sensitive/system paths (`/.ssh/`, `/.gnupg/`, `/.git/`, `/etc/`, `/usr/`, `/bin/`, `/sbin/`, `/system/`, `/library/keychains/`, `/windows/system32/`, `/windows/syswow64/`) are forced to `action="keep"`, `risk="high"`.
- `disk-web` binds to loopback (`127.0.0.1:8787`) by default with `Host`/`Origin` validation and CSRF token protection on `POST` endpoints.

## License

See [LICENSE](LICENSE).