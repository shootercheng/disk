# AGENTS.md — AI Developer Guide for `shootercheng/disk`

Module: `github.com/shootercheng/disk/v3` | Go `1.25.5` | **Zero third-party dependencies**

## Repository Map

- `cmd/disk/` — Original CLI (`scan`, `advisor`, `clean`). **Preserve all flags, stdout format, and exit codes.**
- `cmd/disk-tools/` — OpenAI Chat Completions tool-calling bridge (`disk_scan`, `disk_delete`).
- `cmd/disk-web/` — Embedded Web UI server (`127.0.0.1:8787`), live scan runner, and WebSocket broadcaster.
- `internal/scan/` — Single (`single.go`) and parallel (`parallel.go`) scanners with optional `SetContext`, `SetSilent`, and `SetOutputCallback` hooks.
- `internal/advisor/` — Batch LLM advice generator & `advice.json` atomic loader/writer.
- `internal/clean/` — Interactive terminal cleaner with `{deleted}` resume writeback.
- `internal/tools/` — Tool schemas & execution handlers for `disk-tools`.
- `internal/usage/` — Logical & physical file size providers (`usage_unix.go`, `usage_windows.go`).
- `internal/config/`, `internal/llm/`, `internal/safety/`, `internal/server/`, `internal/store/` — Web backend packages (intentionally kept independent of `internal/advisor` protection helpers for now).
- `internal/ws/` — Pure-stdlib RFC 6455 WebSocket upgrade and frame codec.
- `web/` — Embedded frontend assets (`index.html`, `style.css`, `app.js`, `embed.go`).
- `pkg/constants/`, `pkg/locales/`, `pkg/system/` — Shared constants, embedded `en.json`/`zh.json`, OS helpers.
- `tests/` — Unit tests (`scan`, `advisor`, `clean`, `locales`, `tools`, `usage`, `web`).

## Hard Invariants (Do Not Violate)

1. **Zero external dependencies**: Only use the Go standard library (`go.mod` must have no `require` block). Use `internal/ws` for WebSocket instead of pulling third-party libraries.
2. **No `os.Exit` inside `internal/`**: Return errors or booleans up to `cmd/*/main.go`.
3. **Preserve CLI backward compatibility**: Keep `cmd/disk` flags (`-m`, `-r`, `-o`, `-t`, `-j`, `-l`, `-a`, `-u`), `scan.txt` line format (`[File]:<path>,<size>` / `[Folder]:<path>,<size>` with optional `{deleted}` prefix), and `advice.json` schema unchanged.
4. **Safety rules are mandatory**:
   - Skip symlinks (`os.ModeSymlink`) during scanning; block symlink deletion in Web UI.
   - Never recursively delete non-empty folders; verify emptiness before `os.Remove`.
   - Keep `IsProtectedPath` enforcement in both `internal/advisor` and `internal/safety` so sensitive/system paths are always forced to `action="keep"`, `risk="high"`.
   - Use temp file + `Sync` + `Close` + `Rename` for atomic writes to `scan.txt` / `advice.json`.
   - Keep `disk-web` loopback `Host`/`Origin` checks (including on `GET /api/ws/scan`) and `X-Disk-Web-Token` CSRF validation on all `POST` endpoints.
5. **Sync i18n keys**: Any new CLI user-facing message must update `pkg/constants/constants.go`, `pkg/locales/en.json`, and `pkg/locales/zh.json`.
6. **Keep docs bilingual & concise**: Update both English (`docs/*.md`, `README.md`) and Chinese (`docs/zh/*.md`, `README_zh.md`) when changing public behavior or flags.

## Common Commands

```bash
go test ./...
go test -race ./...
make build
make run-web
make clean
```

## Known Gotchas

- `ADVISOR_KEEP_RESON_KEY` in `pkg/constants/constants.go` maps to `"advisor_keep_reson"` (historical spelling; keep consistent unless doing a repo-wide refactor).
- `disk-web` intentionally allows starting when `scan.txt` does not exist yet (`store.NewEmptyScanStore`); UI displays a banner prompting the user to run a scan first and reloads automatically on WebSocket `done`.
- `internal/advisor` and `internal/safety` intentionally maintain separate `IsProtectedPath` / `Advice` definitions to minimize cross-package coupling during the initial merge.
- `LLM_API_KEY` is optional for local OpenAI-compatible servers (omitted from `Authorization` header when empty).
- When modifying `web/`, all assets listed in `web/embed.go` (`index.html`, `style.css`, `app.js`) are compiled into the binary; rebuild `bin/disk-web` to see changes.

## Before Finishing Any Change

1. Run `go test ./...` (and `go test -race ./...` if touching `internal/scan`, `internal/ws`, `internal/server`, or `internal/store`).
2. Run `make build` to verify all three binaries compile cleanly.
3. Confirm no generated artifacts (`scan.txt`, `advice.json`, `bin/`) are committed.
