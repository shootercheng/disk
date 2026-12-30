# Web UI & WebSocket Live Scan (`disk-web`)

[中文文档](zh/web.md) · [Back to README](../README.md)

`cmd/disk-web` serves an embedded local desktop web UI for **live path scanning over WebSocket**, reviewing AI recommendations, inspecting folder contents, and performing safe deletions.

## Starting the Server

```bash
go run ./cmd/disk-web -s=scan.txt -a=advice.json -l=en -open
```

| Flag | Default | Description |
| --- | --- | --- |
| `-s` | `scan.txt` | Path to `scan.txt` (may not exist yet; UI will prompt you to scan first) |
| `-a` | `advice.json` | Optional path to `advice.json` |
| `-addr` | `127.0.0.1:8787` | HTTP listen address (loopback only by default) |
| `-l` | `zh` | UI and LLM language: `zh` or `en` |
| `-open` | `false` | Open the default browser automatically on startup |

## Live Path Scanning (WebSocket)

When `scan.txt` does not exist yet, `disk-web` starts in empty mode and displays a banner prompting you to run a scan from the **Live Disk Scan** panel:

1. Enter a target directory path.
2. Adjust threshold (`KB` / `MB` / `GB`), parallel workers (`-j`), size mode (`logical` / `physical`), and output file path.
3. Click **Start Scan** — matched entries and warnings stream in real time over `GET /api/ws/scan`.
4. Click **Cancel Scan** anytime to stop gracefully via `context.Context`.
5. Once finished, `ScanStore` reloads automatically and refreshes the item table and summary cards.

## HTTP & WebSocket Endpoints

| Endpoint | Method | Purpose |
| --- | --- | --- |
| `/api/meta` | `GET` | Loaded paths, `scanLoaded`, `adviceLoaded`, LLM status, CSRF token |
| `/api/items` | `GET` | Filtered/sorted scan items and summary counters |
| `/api/folder-contents` | `GET` | Direct child preview for non-empty folders |
| `/api/explain` | `POST` (CSRF) | On-demand LLM explanation (cached in memory only) |
| `/api/delete/preview` | `POST` (CSRF) | Safety pre-flight check ordered Files-before-Folders |
| `/api/delete` | `POST` (CSRF) | Execute permanent `os.Remove` & atomic `{deleted}` writeback |
| `/api/scan/start` | `POST` (CSRF) | Start a scan task (`409` if already running) |
| `/api/scan/cancel` | `POST` (CSRF) | Cancel the active scan task |
| `/api/scan/status` | `GET` | Inspect current or latest scan status |
| `/api/ws/scan` | `WebSocket` | Real-time stream of `status`, `started`, `entry`, `log`, `done` JSON frames |

## Security Model

- Default loopback binding (`127.0.0.1:8787`) with `Host` and `Origin` validation on HTTP **and** WebSocket upgrades.
- All `POST` routes require `X-Disk-Web-Token` matching the server-generated session CSRF token.
- Symlinks are blocked, non-empty folders are skipped, and protected paths are forced to `keep` / `high`.
- Delete requires a preview step, a second permanent-delete confirmation modal, and explicit high-risk acknowledgement when applicable.

## Screenshots

![Summary](../img/summary.png)
![Preview Delete](../img/preview_del.png)
![Confirm Delete](../img/confirm_del.png)
![LLM Detail](../img/llm-detail.png)
