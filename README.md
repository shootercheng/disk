# disk — File Scan & Interactive Cleanup CLI

[中文文档](README_zh.md) | [FAQ](FAQ.md)

**Related repository:** [disk-web](https://github.com/shootercheng/disk-web) - Web interface for reviewing and cleaning the `scan.txt` and `advice.json` files produced by disk.

A lightweight, cross-platform Go command-line tool that scans a directory tree for large files/folders exceeding a byte threshold, outputs the results to a file, optionally generates AI-powered cleanup suggestions, and lets you interactively review and delete them.

## Features

* **Threshold-based scanning**: Recursively scans a root directory, skips symlinks, and records files/folders whose size is `>=` the configured threshold (formatted in `B` / `KB` / `MB` / `GB`).
* **AI cleanup advisor (optional)**: Queries an OpenAI-compatible `/chat/completions` API in batches to produce risk-rated suggestions (`delete` / `keep` / `review`, risk `low` / `medium` / `high`, and a short reason) saved atomically to a JSON file (default `advice.json`).
* **Protected-path guardrails**: Hard-coded safety rules always override AI output to `keep` / `high` for sensitive or system paths (such as `/.ssh/`, `/.gnupg/`, `/.git/`, `/etc/`, `/usr/`, `/bin/`, `/sbin/`, `/system/`, `/library/keychains/`, `/windows/system32/`, and `/windows/syswow64/`).
* **Interactive cleanup**: Reads the scan result file (and optional advice JSON) and deletes files first, then empty folders, prompting `Y` (yes), `N` (no), or `Q` (quit) for each entry.
* **Progress tracking**: Successfully deleted (or already missing) entries are prefixed with `{deleted}` in the scan result file so cleanup can be resumed safely.
* **Graceful interruption**: Handles `SIGINT` / `SIGTERM` during cleanup and AI advising; saves deletion progress before exiting cleanup.
* **Multi-language output**: Supports English (`en`, default) and Chinese (`zh`) via embedded locale files (`-l`).
* **Safe directory deletion**: Refuses to delete non-empty folders.

## Requirements

* Go `1.25.5` (only required when building/running from source)
* Optional: An OpenAI-compatible API endpoint and API key (only required when running `-m=advisor`)

## Architecture

The project follows standard Go layered layout (`main.go` + `internal/` + `pkg/`) with zero third-party dependencies:

```mermaid
flowchart TD
    CLI["main.go<br/>CLI flags / i18n loader / signal context"]
    SCAN["internal/scan<br/>Recursive scanner / size aggregation / unit formatting"]
    ADV["internal/advisor<br/>Scan parser / LLM batch client / safety guardrails / JSON I/O"]
    CLEAN["internal/clean<br/>Interactive prompts / AI hint / file & empty dir removal"]
    CONST["pkg/constants<br/>Constants / markers / units / locale keys"]
    LOC["pkg/locales<br/>go:embed en.json & zh.json"]
    SYS["pkg/system<br/>OS type & path separator"]
    OUT[("scan.txt<br/>Scan results & deletion state")]
    ADVICE[("advice.json<br/>AI cleanup suggestions")]
    LLM["OpenAI-compatible API<br/>/chat/completions"]

    CLI -->|"m=scan"| SCAN
    CLI -->|"m=advisor + ctx"| ADV
    CLI -->|"m=clean + ctx"| CLEAN
    CLI --> LOC
    CLI --> SYS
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
| `main.go` | CLI entry point: parses `-m`/`-r`/`-o`/`-t`/`-l`/`-a`, loads locales, dispatches `scan` / `advisor` / `clean`, reads `LLM_*` environment variables, and binds `SIGINT`/`SIGTERM` via `signal.NotifyContext` |
| `internal/scan/disk_scan.go` | Recursive scanner: skips symlinks, aggregates directory sizes in post-order, writes matching entries to the output file, formats units via `ConvertUnit` |
| `internal/advisor/advisor.go` | AI advisor: parses pending entries from `scan.txt`, calls an OpenAI-compatible `/chat/completions` API in batches, enforces `IsProtectedPath` guardrails, and atomically saves/loads `advice.json` |
| `internal/clean/disk_clean.go` | Interactive cleaner: `Cleaner` reads stdin in a dedicated goroutine, uses `select` to react to cancellation signals, optionally displays AI advice via `SetAdviceMap`, removes files before empty folders, writes back `{deleted}` markers, and returns control cleanly instead of calling `os.Exit` directly |
| `pkg/constants/constants.go` | Shared locale keys, `[File]` / `[Folder]` / `{deleted}` markers, size constants (`KB_CAP` / `MB_CAP` / `GB_CAP`), and language codes |
| `pkg/locales/` | Embeds `en.json` and `zh.json` into the binary via `//go:embed *.json` and loads the requested language at runtime |
| `pkg/system/system_info.go` | Exposes runtime OS (`runtime.GOOS`) and path separator (`os.PathSeparator`) |
| `tests/` | Unit tests for scanning/unit conversion (`tests/scan`), locale loading (`tests/locales`), and AI advisor parsing/guardrails (`tests/advisor`) |

## Design Philosophy

1. **Decoupled pipeline (Scan → Advise → Clean)** Scanning is strictly read-only on target directories and writes results to a plain-text file (default `scan.txt`). The optional AI advisor reads pending entries and outputs suggestions to a separate JSON file (default `advice.json`). Cleanup reads `scan.txt` (and optionally `advice.json`) to perform interactive deletion.
2. **Post-order traversal & bottom-up deletion** `ScanFileByPath` aggregates sizes recursively in post-order so child entries naturally appear before parent folders. `CleanFile` deletes `[File]` entries before `[Folder]` entries so parent folders are empty when evaluated.
3. **Idempotent, resumable progress** Deleted (or already missing) entries are prefixed with `{deleted}` in the scan result file and skipped on subsequent runs (and by `advisor` parsing). Entering `Q` or interrupting via `Ctrl+C` writes current progress back immediately.
4. **Safety by default**
   * Skips symlinks (`os.ModeSymlink`) to avoid infinite loops or unintended cross-directory traversal.
   * Checks `os.ReadDir` before deleting any folder and refuses to remove non-empty directories.
   * Applies hard-coded `IsProtectedPath` guardrails in `internal/advisor` so sensitive/system paths are always overridden to `keep` / `high` regardless of LLM output.
   * Prints help and exits with code `1` when invoked with no arguments; validation errors in `scan` and `clean` write to `stderr` and exit with code `1`.
5. **Non-blocking interactive input & clean exit handling** Stdin reading runs in a separate goroutine feeding `inputCh`, while the main loop waits on `select` across `c.ctx.Done()` and `c.inputCh`. `deleteFIleOrDir` returns a `bool` so `Cleaner` exits cleanly without calling `os.Exit` deep inside internal packages.
6. **Zero external dependencies & single-binary distribution** Uses only the Go standard library (`net/http`, `encoding/json`, etc.) and embeds locale JSON files with `go:embed`, producing a self-contained binary.

## CLI Parameters

| Flag | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `scan` | Execution mode: `scan`, `advisor`, or `clean` |
| `-r` | `string` | `""` | Scan root directory path (required when `-m=scan`) |
| `-o` | `string` | `scan.txt` | Scan result output/input file path (if a directory is passed in `scan` mode, `scan.txt` is used inside it) |
| `-t` | `int64` | `1073741824` | File/folder size threshold in bytes (default: 1 GB) |
| `-l` | `string` | `en` | Output language environment (`en` or `zh`) |
| `-a` | `string` | `""` | AI advice JSON file path (in `advisor` mode, defaults to `advice.json` if omitted; in `clean` mode, optionally loads advice from this file to display hints before each prompt) |

Running the binary without any arguments prints the flag defaults and exits with code `1`.

## AI Advisor Environment Variables

Used only when running with `-m=advisor`:

| Variable | Default | Description |
| :--- | :--- | :--- |
| `LLM_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible API base URL (requests are sent to `<LLM_BASE_URL>/chat/completions`) |
| `LLM_API_KEY` | `""` | Bearer API key sent in the `Authorization` header (omitted when empty, useful for local servers) |
| `LLM_MODEL` | `gpt-4o-mini` | Model name passed in the chat completion request |
| `LLM_REQUEST_BATCH` | `50` | Number of pending scan entries sent per API request |

Each HTTP request uses a default timeout of `60s`.

## Installation & Running

### Option 1: Run from Source

```bash
# Scan files/folders >= 5 bytes
go run . -r=/path/to/target -t=5

# Scan with Chinese output
go run . -r=/path/to/target -t=5 -l=zh

# Build binary to bin/go-disk using Makefile
make build
```

### Option 2: Install via `go install`

```bash
go install github.com/shootercheng/disk/v3@latest
disk -h
```

### Option 3: Download Prebuilt Binary

* **Windows (amd64)**: [v3.0.1/disk.exe](https://www.google.com/search?q=https%3A%2F%2Fgithub.com%2Fshootercheng%2Fdisk%2Freleases%2Fdownload%2Fv3.0.1%2Fdisk.exe)
* **Linux (amd64)**: [v3.0.1/disk](https://www.google.com/search?q=https%3A%2F%2Fgithub.com%2Fshootercheng%2Fdisk%2Freleases%2Fdownload%2Fv3.0.1%2Fdisk)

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

### Step 2: Generate AI Cleanup Suggestions (Optional)

Configure your OpenAI-compatible API environment variables and run `advisor` mode against `scan.txt` (entries already prefixed with `{deleted}` are skipped):

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
export LLM_REQUEST_BATCH=50

disk -m=advisor -o=scan.txt -a=advice.json -l=en
```

The generated `advice.json` contains an array of recommendations:

```json
[
  {
    "path": "/path/to/ROOT/dir1/1.txt",
    "action": "delete",
    "risk": "low",
    "reason": "temp file"
  },
  {
    "path": "/path/to/ROOT/dir1",
    "action": "review",
    "risk": "medium",
    "reason": "unknown directory purpose"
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

Pressing `Ctrl+C` (`SIGINT`) or sending `SIGTERM` also saves current progress before exiting.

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
            "program": "${workspaceFolder}/main.go",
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
            "program": "${workspaceFolder}/main.go",
            "console": "integratedTerminal",
            "env": {
                "LLM_BASE_URL": "https://api.openai.com/v1",
                "LLM_API_KEY": "your-api-key",
                "LLM_MODEL": "gpt-4o-mini",
                "LLM_REQUEST_BATCH": "50"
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
            "program": "${workspaceFolder}/main.go",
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
* **Adjust local paths**: The existing `.vscode/launch.json` references author-local paths (`/home/scd/Downloads/Test/` and `/home/scd/scan.txt`). Update them to match your local test directory before launching.
* **Useful breakpoints**:
  * Scanning: `ScanFileByPath`, `ConvertUnit` in `internal/scan/disk_scan.go`
  * AI Advisor: `ParseScanFile`, `Advise`, `adviseBatch`, `IsProtectedPath` in `internal/advisor/advisor.go`
  * Cleanup & signal handling: `deleteFIleOrDir`, `writeDelResult`, `SetAdviceMap` in `internal/clean/disk_clean.go`
  * CLI & i18n setup: `loadLanguage`, `scanFile`, `adviseFile`, `cleanFile` in `main.go`
* **Debugging tests**: Open `tests/scan/disk_scan_test.go`, `tests/locales/disk_locales_test.go`, or `tests/advisor/advisor_test.go` and click `debug test` above any test function.

## Development & Tests

```bash
# Run all tests
go test ./...
# or
make test

# Run tests inside tests/
go test ./tests/...

# Build binary to bin/go-disk
make build

# Remove build output (bin/)
make clean
```

## License

See [LICENSE](https://www.google.com/search?q=LICENSE) for details.