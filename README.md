# disk — File Scan, AI Advisor & Interactive Cleanup CLI

[中文文档](README_zh.md) | [FAQ](FAQ.md) | [Contributing](CONTRIBUTING.md)

[![Code scanning](badges/code-scanning.svg)](https://github.com/shootercheng/disk/security/code-scanning)

**Related repository:** [disk-web](https://github.com/shootercheng/disk-web) - Web interface for reviewing and cleaning the `scan.txt` and `advice.json` files produced by disk.

A lightweight, cross-platform Go command-line toolset (`disk` and `disk-tools`) that scans a directory tree for large files/folders exceeding a byte threshold, optionally generates concurrent AI-powered cleanup suggestions with protected-path guardrails, supports safe interactive cleanup with resume tracking, and exposes JSON Schema tools for OpenAI tool calling / MCP integrations.


## Features

* **Threshold-based scanning**: Recursively scans a root directory, skips symlinks, and records files/folders whose size is `>=` the configured threshold (formatted in `B` / `KB` / `MB` / `GB`).
* **AI cleanup advisor (optional)**: Queries an OpenAI-compatible `/chat/completions` API in concurrent batches with retry support to produce risk-rated suggestions (`delete` / `keep` / `review`, risk `low` / `medium` / `high`, and a short reason) bound by entry `id` and saved atomically to a JSON file (default `advice.json`).
* **Protected-path guardrails**: Hard-coded safety rules intercept sensitive or system paths (such as `/.ssh/`, `/.gnupg/`, `/.git/`, `/etc/`, `/usr/`, `/bin/`, `/sbin/`, `/system/`, `/library/keychains/`, `/windows/system32/`, and `/windows/syswow64/`) before calling the LLM, marking them directly as `keep` / `high`.
* **Interactive cleanup**: Reads the scan result file (and optional advice JSON) and deletes files first, then empty folders, prompting `Y` (yes), `N` (no), or `Q` (quit) for each entry.
* **Progress tracking**: Successfully deleted (or already missing) entries are prefixed with `{deleted}` in the scan result file so cleanup can be resumed safely.
* **Graceful interruption & EOF handling**: Handles `SIGINT` / `SIGTERM` during cleanup and AI advising; closes the stdin channel cleanly and saves deletion progress before exiting.
* **OpenAI / MCP tool CLI (`disk-tools`)**: Separate binary exposing `disk_scan` and `disk_delete` JSON Schema definitions (`-m=info`) and executing tool calls (`-m=call`) with optional `-allow-root` sandboxing and `dry_run` defaulting to `true`.

`disk_scan` defaults to a 1 GiB threshold and a 30-second cooperative timeout. It returns at most 1,000 matching items; `truncated` indicates additional matches, while total bytes still describe the complete scan. Cancellation returns an error (not a partial successful result); an in-progress filesystem call may take longer than the timeout.

* **Multi-language output**: Supports English (`en`, default) and Chinese (`zh`) via embedded locale files (`-l`).
* **Safe directory deletion**: Refuses to delete non-empty folders.

## Requirements

* Go `1.25.5` (only required when building/running from source)
* Optional: An OpenAI-compatible API endpoint and API key (only required when running `-m=advisor`)

## Architecture

The project follows standard Go multi-command layout (`cmd/` + `internal/` + `pkg/`) with zero third-party dependencies:

```mermaid
flowchart TD
    DISK["cmd/disk<br/>CLI flags / i18n loader / signal context"]
    TOOLS_CLI["cmd/disk-tools<br/>OpenAI tool schema & call CLI"]
    SCAN["internal/scan<br/>Recursive scanner / ScanEntries / unit formatting"]
    ADV["internal/advisor<br/>Scan parser / ID binding / concurrent LLM client / guardrails"]
    CLEAN["internal/clean<br/>Interactive prompts / AI hint / file & empty dir removal"]
    TOOLS["internal/tools<br/>ToolDef / OpenAITool / MCPTool / allow-root Executor"]
    CONST["pkg/constants<br/>Constants / markers / units / locale keys"]
    LOC["pkg/locales<br/>go:embed en.json & zh.json"]
    SYS["pkg/system<br/>OS type & path separator"]
    OUT[("scan.txt<br/>Scan results & deletion state")]
    ADVICE[("advice.json<br/>AI cleanup suggestions")]
    LLM["OpenAI-compatible API<br/>/chat/completions"]

    DISK -->|"m=scan"| SCAN
    DISK -->|"m=advisor + ctx"| ADV
    DISK -->|"m=clean + ctx"| CLEAN
    DISK --> LOC
    DISK --> SYS
    TOOLS_CLI --> TOOLS
    TOOLS --> SCAN
    TOOLS --> ADV
    SCAN --> OUT
    OUT --> ADV
    ADV <--> LLM
    ADV -->|"atomic write"| ADVICE
    OUT --> CLEAN
    ADVICE -.->|"optional -a"| CLEAN
    CLEAN -->|"writeback {deleted}"| OUT
    SCAN --> CONST
    SCAN --> LOC
    SCAN --> SYS
    ADV --> CONST
    ADV --> LOC
    CLEAN --> CONST
    CLEAN --> LOC
```

| Module / File | Responsibility |
| :--- | :--- |
| `cmd/disk/main.go` | Main CLI entry point: parses `-m`/`-r`/`-o`/`-t`/`-j`/`-u`/`-l`/`-a`, loads locales, dispatches `scan` / `advisor` / `clean`, reads `LLM_*` environment variables, and binds `SIGINT`/`SIGTERM` via `signal.NotifyContext` |
| `cmd/disk-tools/main.go` | Tooling CLI entry point: exports OpenAI tool schemas (`-m=info`) and executes `disk_scan` / `disk_delete` calls (`-m=call`) with optional `-allow-root` restriction |
| `internal/scan/disk_scan.go` | Recursive scanner: skips symlinks, aggregates directory sizes in post-order, writes matching entries to the output file, formats units via `ConvertUnit`, and provides `ScanEntries` for structured in-memory results |
| `internal/scan/parallel.go` | Bounded parallel scanner that skips symbolic links like the serial scanner |
| `internal/advisor/advisor.go` | AI advisor: parses pending entries from `scan.txt`, assigns entry `id`s, short-circuits `IsProtectedPath` entries locally as `keep`/`high`, dispatches concurrent batched requests with retries to `/chat/completions`, maps responses back by `id`, and atomically saves/loads `advice.json` |
| `internal/clean/disk_clean.go` | Interactive cleaner: `Cleaner` reads stdin in a dedicated goroutine, uses `select` to react to cancellation signals or channel close (`EOF`), supports `SetAdviceMap`, removes files before empty folders, writes back `{deleted}` markers, and returns control cleanly instead of calling `os.Exit` directly |
| `internal/tools/tools.go` | Shared JSON Schema definitions (`ToolDef`, `OpenAITool`, `MCPTool`) and `Executor` implementing `disk_scan` and `disk_delete` with `AllowRoot` sandboxing, protected-path checks, empty-dir checks, and `dry_run` (default `true`) |
| `pkg/constants/constants.go` | Shared locale keys, `[File]` / `[Folder]` / `{deleted}` markers, size constants (`KB_CAP` / `MB_CAP` / `GB_CAP`), and language codes |
| `pkg/locales/` | Embeds `en.json` and `zh.json` into the binary via `//go:embed *.json` and loads the requested language at runtime |
| `pkg/system/system_info.go` | Exposes runtime OS (`runtime.GOOS`) and path separator (`os.PathSeparator`) |
| `tests/` | Unit tests for scanning (`tests/scan`), locales (`tests/locales`), AI advisor (`tests/advisor`), cleanup (`tests/clean`), and tools (`tests/tools`) |
| `skills/` | Ready-to-use CLI usage skills (`skills/disk-cli-usage`, `skills/disk-cli-usage-zh`) |

## Design Philosophy

1. **Decoupled pipeline (Scan → Advise → Clean)** Scanning is strictly read-only on target directories and writes results to a plain-text file (default `scan.txt`). The optional AI advisor reads pending entries and outputs suggestions to a separate JSON file (default `advice.json`). Cleanup reads `scan.txt` (and optionally `advice.json`) to perform interactive deletion.
2. **Post-order traversal & bottom-up deletion** `ScanFileByPath` aggregates sizes recursively in post-order so child entries naturally appear before parent folders. `CleanFile` deletes `[File]` entries before `[Folder]` entries so parent folders are empty when evaluated.
3. **ID-bound, concurrent AI advice with retries** `Advisor.Advise` binds each pending entry to a sequential `id` before calling the LLM so responses are matched back to exact original paths reliably. Batches run concurrently up to `LLM_REQUEST_CONCURRENCY` with up to `LLM_REQUEST_RETRY` attempts per batch.
4. **Idempotent, resumable progress** Deleted (or already missing) entries are prefixed with `{deleted}` in the scan result file and skipped on subsequent runs (and by `advisor` parsing). Entering `Q`, closing stdin (`EOF`), or interrupting via `Ctrl+C` writes current progress back immediately.
5. **Safety by default**
   * Skips symlinks (`os.ModeSymlink`) to avoid infinite loops or unintended cross-directory traversal.
   * Checks `os.ReadDir` before deleting any folder and refuses to remove non-empty directories.
   * Applies hard-coded `IsProtectedPath` guardrails in `internal/advisor` (skipping LLM requests for protected paths and returning `keep` / `high`) and in `internal/tools` (`skipped_protected`).
   * In `disk-tools`, `disk_delete` defaults `dry_run` to `true` and supports `-allow-root` sandboxing.
   * Prints help and exits with code `1` when invoked with no arguments; validation errors in `scan` and `clean` write to `stderr` and exit with code `1`.
6. **Non-blocking interactive input & clean exit handling** Stdin reading runs in a separate goroutine feeding `inputCh` (closing it cleanly on return), while the main loop waits on `select` across `c.ctx.Done()` and `c.inputCh`. `deleteFIleOrDir` returns a `bool` so `Cleaner` exits cleanly without calling `os.Exit` deep inside internal packages.
7. **Zero external dependencies & single-binary distribution** Uses only the Go standard library (`net/http`, `encoding/json`, etc.) and embeds locale JSON files with `go:embed`, producing self-contained binaries.

## CLI Parameters

### `disk` (`cmd/disk`)

| Flag | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `scan` | Execution mode: `scan`, `advisor`, or `clean` |
| `-r` | `string` | `""` | Scan root directory path (required when `-m=scan`) |
| `-o` | `string` | `scan.txt` | Scan result output/input file path (if a directory is passed in `scan` mode, `scan.txt` is used inside it) |
| `-t` | `int64` | `1073741824` | File/folder size threshold in bytes (default: 1 GB) |
| `-j` | `int` | `1` | Maximum number of parallel scan workers; `1` keeps the original scanner |
| `-u` | `string` | `logical` | Size used for scan thresholds and results: `logical` (file length) or `physical` (allocated space) |
| `-l` | `string` | `en` | Output language environment (`en` or `zh`) |
| `-a` | `string` | `""` | AI advice JSON file path (in `advisor` mode, defaults to `advice.json` if omitted; in `clean` mode, optionally loads advice from this file to display hints before each prompt) |

Running the binary without any arguments prints the flag defaults and exits with code `1`. An unrecognized `-m` value also exits with code `1`.

### `disk-tools` (`cmd/disk-tools`)

| Flag | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `info` | Execution mode: `info` (print OpenAI tool schemas JSON) or `call` (execute a tool) |
| `-tool` | `string` | `""` | Tool name for `-m=call` (`disk_scan` or `disk_delete`) |
| `-args` | `string` | `"{}"` | JSON arguments for `-m=call` |
| `-allow-root` | `string` | `""` | Optional root directory sandbox restricting `disk_scan` / `disk_delete` operations |

## AI Advisor Environment Variables

Used only when running `disk -m=advisor`:

| Variable | Default | Description |
| :--- | :--- | :--- |
| `LLM_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible API base URL (requests are sent to `<LLM_BASE_URL>/chat/completions`) |
| `LLM_API_KEY` | `""` | Bearer API key sent in the `Authorization` header (omitted when empty, useful for local servers) |
| `LLM_MODEL` | `gpt-4o-mini` | Model name passed in the chat completion request |
| `LLM_REQUEST_BATCH` | `50` | Number of pending scan entries sent per API request |
| `LLM_REQUEST_CONCURRENCY` | `5` | Maximum number of concurrent batch requests sent to the LLM |
| `LLM_REQUEST_RETRY` | `3` | Maximum attempts per batch, including the first request. If any batch exhausts its attempts, the advisor reports how many batches failed, exits with status 1 and leaves any existing advice file unchanged. |


## Installation & Running

### Option 1: Build or Run from Source

```bash
# Build both bin/go-disk and bin/go-disk-tools using Makefile
make build

# Scan files/folders >= 5 bytes
go run ./cmd/disk -r=/path/to/target -t=5

# Scan with up to 8 parallel workers
go run ./cmd/disk -r=/path/to/target -t=5 -j=8

# Scan with Chinese output
go run ./cmd/disk -r=/path/to/target -t=5 -l=zh

# Print OpenAI tool schemas
go run ./cmd/disk-tools -m=info
```

### Option 2: Install via `go install`

```bash
go install github.com/shootercheng/disk/v3/cmd/disk@latest
go install github.com/shootercheng/disk/v3/cmd/disk-tools@latest
disk -h
```

### Option 3: Download Prebuilt Binary

* **Windows (amd64)**: [v3.0.1/disk.exe](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk.exe)
* **Linux (amd64)**: [v3.0.1/disk](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk)

```bash
wget https://github.com/shootercheng/disk/releases/download/v3.0.1/disk
chmod +x ./disk
./disk -h
```

## End-to-End Usage Workflow

```mermaid
flowchart LR
    A["1. Set root & threshold<br/>run -m=scan"] --> B["2. Generate result file<br/>scan.txt"]
    B --> C["3. (Optional) Generate AI advice<br/>run -m=advisor"]
    C --> D["4. Review entries & advice.json"]
    D --> E["5. Run -m=clean<br/>(optional -a=advice.json)<br/>confirm Y / N / Q"]
    E --> F{"Quit (Q) or signal?"}
    F -->|"Yes"| G["Save {deleted} progress<br/>resume later"]
    F -->|"No"| H["Finish & write back scan.txt"]
```

### Step 1: Scan

Suppose you have the following directory tree:

```text
ROOT/
├── root_1.txt
├── root_2.txt
├── dir1/
│   ├── 1.txt
│   └── dir1-1/
│       └── 1-1.txt
├── dir2/
│   └── 2.txt
└── dir3/
    └── 3.txt
```

Run a scan:

```bash
disk -r=/path/to/ROOT -t=5 -o=scan.txt
```

The tool removes any existing output file at `-o` before scanning, then writes matching entries in `[File]:<path>,<size>` and `[Folder]:<path>,<size>` format:

```txt
[File]:/path/to/ROOT/dir1/1.txt,7B
[File]:/path/to/ROOT/dir1/dir1-1/1-1.txt,11B
[Folder]:/path/to/ROOT/dir1/dir1-1,11B
[Folder]:/path/to/ROOT/dir1,18B
[File]:/path/to/ROOT/dir3/3.txt,8B
[Folder]:/path/to/ROOT/dir3,8B
[File]:/path/to/ROOT/root_1.txt,13B
[File]:/path/to/ROOT/root_2.txt,11B
[Folder]:/path/to/ROOT,51B
```

To find files and folders using at least 1 GiB of disk space, select physical usage. A sparse file can exceed the threshold in logical mode but fall below it in physical mode.

```bash
disk -r=/path/to/ROOT -u=physical -t=1073741824 -o=physical.txt
```

On Unix the scanner counts allocated 512-byte blocks and falls back to file length if the system stat record is unavailable. On Windows it calls `GetCompressedFileSizeW`, which accounts for compression and sparse files.

### Step 2: Generate AI Cleanup Suggestions (Optional)

Configure your OpenAI-compatible API environment variables and run `advisor` mode against `scan.txt` (entries already prefixed with `{deleted}` are skipped; protected paths are marked locally without calling the LLM):

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
export LLM_REQUEST_BATCH=50
export LLM_REQUEST_CONCURRENCY=5
export LLM_REQUEST_RETRY=3

disk -m=advisor -o=scan.txt -a=advice.json -l=en
```

The advisor does not print per-request timing diagnostics; retry notices remain on stdout.

The generated `advice.json` contains an array of recommendations with `id` bound to each entry:

```json
[
  {
    "path": "/path/to/ROOT/dir1/1.txt",
    "action": "delete",
    "risk": "low",
    "reason": "temp file",
    "id": "1"
  },
  {
    "path": "/path/to/ROOT/dir1",
    "action": "review",
    "risk": "medium",
    "reason": "unknown directory purpose",
    "id": "2"
  }
]
```

> `advice.json` is listed in `.gitignore` so local scan metadata is not accidentally committed.

### Step 3: Clean

Run interactive cleanup against the scan result file (pass `-a=advice.json` to display AI recommendations before each prompt):

```bash
# Standard interactive cleanup
disk -m=clean -o=scan.txt

# Interactive cleanup with AI suggestions displayed
disk -m=clean -o=scan.txt -a=advice.json
```

When an entry matches a path in `advice.json`, the prompt displays:

```text
[AI: delete | risk: low | reason: temp file]
```

Interactive commands (case-insensitive):

* `Y`: Delete the file or empty folder (marks entry as `{deleted}`).
* `N`: Skip the entry.
* `Q`: Save current `{deleted}` progress and exit immediately.

Pressing `Ctrl+C` (`SIGINT`) or sending `SIGTERM` also saves current progress before exiting. See `CLEAN_PIPE_TEST.md` for examples of piped stdin behavior.

Example result in `scan.txt` after cleanup:

```txt
{deleted}[File]:/path/to/ROOT/dir1/1.txt,7B
{deleted}[File]:/path/to/ROOT/dir1/dir1-1/1-1.txt,11B
{deleted}[Folder]:/path/to/ROOT/dir1/dir1-1,11B
{deleted}[Folder]:/path/to/ROOT/dir1,18B
{deleted}[File]:/path/to/ROOT/dir3/3.txt,8B
{deleted}[Folder]:/path/to/ROOT/dir3,8B
{deleted}[File]:/path/to/ROOT/root_1.txt,13B
{deleted}[File]:/path/to/ROOT/root_2.txt,11B
[Folder]:/path/to/ROOT,51B
```

## Tool Calling Integration (`disk-tools`)

Use `bin/go-disk-tools` to expose structured schemas or run tool calls from an agent/automation pipeline:

```bash
# 1. Print OpenAI Chat Completions tool definitions
./bin/go-disk-tools -m=info

# 2. Call disk_scan restricted to an allowed root directory
./bin/go-disk-tools -m=call -tool=disk_scan -allow-root=/path/to/ROOT -args='{"root_path":"/path/to/ROOT","threshold_bytes":5}'

# 3. Simulate deletion (dry_run defaults to true)
./bin/go-disk-tools -m=call -tool=disk_delete -allow-root=/path/to/ROOT -args='{"paths":["/path/to/ROOT/dir1/1.txt"]}'

# 4. Perform actual deletion (explicitly set dry_run=false)
./bin/go-disk-tools -m=call -tool=disk_delete -allow-root=/path/to/ROOT -args='{"paths":["/path/to/ROOT/dir1/1.txt"],"dry_run":false}'
```

Possible per-item statuses returned by `disk_delete`: `deleted`, `would_delete`, `skipped_protected`, `skipped_outside_root`, `skipped_non_empty`, `not_found`, and `error`.

## Local Debugging & Development (VS Code)

The repository includes `.vscode/launch.json`. With the official VS Code **Go** extension installed, you can launch debugging directly from **Run and Debug**.

### `.vscode/launch.json` Example

```json
{
    "version": "0.2.0",
    "configurations": [
        {
            "name": "debug-scan",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/cmd/disk/main.go",
            "console": "integratedTerminal",
            "args": [
                "-m=scan",
                "-r=${workspaceFolder}/testdata",
                "-o=${workspaceFolder}/scan.txt",
                "-t=5",
                "-l=en"
            ]
        },
        {
            "name": "debug-advisor",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/cmd/disk/main.go",
            "console": "integratedTerminal",
            "env": {
                "LLM_BASE_URL": "https://api.openai.com/v1",
                "LLM_API_KEY": "your-api-key",
                "LLM_MODEL": "gpt-4o-mini",
                "LLM_REQUEST_BATCH": "50",
                "LLM_REQUEST_CONCURRENCY": "5",
                "LLM_REQUEST_RETRY": "3"
            },
            "args": [
                "-m=advisor",
                "-o=${workspaceFolder}/scan.txt",
                "-a=${workspaceFolder}/advice.json",
                "-l=en"
            ]
        },
        {
            "name": "debug-clean",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/cmd/disk/main.go",
            "console": "integratedTerminal",
            "args": [
                "-m=clean",
                "-o=${workspaceFolder}/scan.txt",
                "-a=${workspaceFolder}/advice.json",
                "-l=en"
            ]
        }
    ]
}
```

### Debugging Tips

* **Keep `"console": "integratedTerminal"`**: `debug-clean` reads interactive `Y` / `N` / `Q` input from `os.Stdin`, which the default Debug Console does not support well.
* **Adjust local paths**: The existing `.vscode/launch.json` may reference author-local paths. Update them to match your local test directory before launching.
* **Useful breakpoints**:
  * Scanning: `ScanFileByPath`, `ScanEntries`, `ConvertUnit` in `internal/scan/disk_scan.go`
  * AI Advisor: `ParseScanFile`, `Advise`, `adviseBatch`, `IsProtectedPath` in `internal/advisor/advisor.go`
  * Cleanup & signal handling: `deleteFIleOrDir`, `writeDelResult`, `SetAdviceMap` in `internal/clean/disk_clean.go`
  * Tool execution: `Definitions`, `Executor.Execute`, `withinAllowRoot` in `internal/tools/tools.go`
  * CLI & i18n setup: `loadLanguage`, `scanFile`, `adviseFile`, `cleanFile` in `cmd/disk/main.go`
* **Debugging tests**: Open any test file under `tests/scan`, `tests/locales`, `tests/advisor`, `tests/clean`, or `tests/tools` and click `debug test` above a test function.

## Development & Tests

```bash
# Run all tests
go test ./...
# or
make test

# Run tests inside tests/
go test ./tests/...

# Build bin/go-disk and bin/go-disk-tools
make build

# Build a single binary
make build-disk
make build-disk-tool

# Remove build output (bin/)
make clean
```

## License

See [LICENSE](LICENSE) for details.