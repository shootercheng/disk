# disk — File Scan & Interactive Cleanup CLI

[中文文档](README_zh.md) | [FAQ](FAQ.md)

A lightweight, cross-platform Go command-line tool that scans a directory tree for large files/folders exceeding a byte threshold, outputs the results to a file, and lets you interactively review and delete them.

## Features

- **Threshold-based scanning**: Recursively scans a root directory, skips symlinks, and records files/folders whose size is `>=` the configured threshold (formatted in `B` / `KB` / `MB` / `GB`).
- **Interactive cleanup**: Reads the scan result file and deletes files first, then empty folders, prompting `Y` (yes), `N` (no), or `Q` (quit) for each entry.
- **Progress tracking**: Successfully deleted (or already missing) entries are prefixed with `{deleted}` in the scan result file so cleanup can be resumed safely.
- **Graceful interruption**: Handles `SIGINT` / `SIGTERM` during cleanup and saves deletion progress before exiting.
- **Multi-language output**: Supports English (`en`, default) and Chinese (`zh`) via embedded locale files (`-l`).
- **Safe directory deletion**: Refuses to delete non-empty folders.

## Requirements

- Go `1.25.5` (only required when building/running from source)

## Architecture

The project follows standard Go layered layout (`main.go` + `internal/` + `pkg/`) with zero third-party dependencies:

```mermaid
flowchart TD
    CLI["main.go<br/>CLI flags / i18n loader / signal context"]
    SCAN["internal/scan<br/>Recursive scanner / size aggregation / unit formatting"]
    CLEAN["internal/clean<br/>Interactive prompts / file & empty dir removal / state writeback"]
    CONST["pkg/constants<br/>Constants / markers / units / locale keys"]
    LOC["pkg/locales<br/>go:embed en.json & zh.json"]
    SYS["pkg/system<br/>OS type & path separator"]
    OUT[("scan.txt<br/>Scan results & deletion state")]

    CLI -->|"m=scan"| SCAN
    CLI -->|"m=clean + ctx"| CLEAN
    CLI --> LOC
    CLI --> SYS
    SCAN --> OUT
    OUT --> CLEAN
    CLEAN -->|"writeback {deleted}"| OUT
    SCAN --> CONST
    SCAN --> LOC
    SCAN --> SYS
    CLEAN --> CONST
    CLEAN --> LOC
```

| Module / File | Responsibility |
| :--- | :--- |
| `main.go` | CLI entry point: parses `-m`/`-r`/`-o`/`-t`/`-l`, loads locales, dispatches `scan` / `clean`, and binds `SIGINT`/`SIGTERM` via `signal.NotifyContext` for cleanup |
| `internal/scan/disk_scan.go` | Recursive scanner: skips symlinks, aggregates directory sizes in post-order, writes matching entries to the output file, formats units via `ConvertUnit` |
| `internal/clean/disk_clean.go` | Interactive cleaner: `Cleaner` reads stdin in a dedicated goroutine and uses `select` to react to cancellation signals; removes files before empty folders and writes back `{deleted}` markers |
| `pkg/constants/constants.go` | Shared locale keys, `[File]` / `[Folder]` / `{deleted}` markers, size constants (`KB_CAP` / `MB_CAP` / `GB_CAP`), and language codes |
| `pkg/locales/` | Embeds `en.json` and `zh.json` into the binary via `//go:embed *.json` and loads the requested language at runtime |
| `pkg/system/system_info.go` | Exposes runtime OS (`runtime.GOOS`) and path separator (`os.PathSeparator`) |
| `tests/` | Unit tests for scanning/unit conversion (`tests/scan`) and locale loading (`tests/locales`) |

## Design Philosophy

1. **Two-phase decoupling (Scan vs. Clean)**
   Scanning is strictly read-only on target directories and writes results to a plain-text file (default `scan.txt`). Cleanup reads that file separately, allowing users to inspect or edit candidates before deleting anything.
2. **Post-order traversal & bottom-up deletion**
   `ScanFileByPath` aggregates sizes recursively in post-order so child entries naturally appear before parent folders. `CleanFile` deletes `[File]` entries before `[Folder]` entries so parent folders are empty when evaluated.
3. **Idempotent, resumable progress**
   Deleted (or already missing) entries are prefixed with `{deleted}` in the scan result file and skipped on subsequent runs. Entering `Q` or interrupting via `Ctrl+C` writes current progress back immediately.
4. **Safety by default**
   - Skips symlinks (`os.ModeSymlink`) to avoid infinite loops or unintended cross-directory traversal.
   - Checks `os.ReadDir` before deleting any folder and refuses to remove non-empty directories.
   - Prints help and exits with code `1` when invoked with no arguments.
5. **Non-blocking interactive input & signal handling**
   Stdin reading runs in a separate goroutine feeding `inputCh`, while the main loop waits on `select` across `c.ctx.Done()` and `c.inputCh` so `SIGINT`/`SIGTERM` exits cleanly without hanging on console input.
6. **Zero external dependencies & single-binary distribution**
   Uses only the Go standard library and embeds locale JSON files with `go:embed`, producing a self-contained binary.

## CLI Parameters

| Flag | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `-m` | `string` | `scan` | Execution mode: `scan` or `clean` |
| `-r` | `string` | `""` | Scan root directory path (required when `-m=scan`) |
| `-o` | `string` | `scan.txt` | Scan result output/input file path (if a directory is passed in `scan` mode, `scan.txt` is used inside it) |
| `-t` | `int64` | `1073741824` | File/folder size threshold in bytes (default: 1 GB) |
| `-l` | `string` | `en` | Output language environment (`en` or `zh`) |

Running the binary without any arguments prints the flag defaults and exits with code `1`.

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

- **Windows (amd64)**: [v3.0.1/disk.exe](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk.exe)
- **Linux (amd64)**: [v3.0.1/disk](https://github.com/shootercheng/disk/releases/download/v3.0.1/disk)

```bash
wget https://github.com/shootercheng/disk/releases/download/v3.0.1/disk
chmod +x ./disk
./disk -h
```

## End-to-End Usage Workflow

```mermaid
flowchart LR
    A["1. Set root & threshold<br/>run -m=scan"] --> B["2. Generate result file<br/>scan.txt"]
    B --> C["3. Review entries<br/>(optional edit/backup)"]
    C --> D["4. Run -m=clean<br/>confirm Y / N / Q"]
    D --> E{"Quit (Q) or signal?"}
    E -->|"Yes"| F["Save {deleted} progress<br/>resume later"]
    E -->|"No"| G["Finish & write back scan.txt"]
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

### Step 2: Clean

Run interactive cleanup against the generated file:

```bash
disk -m=clean -o=scan.txt
```

Interactive commands (case-insensitive):
- `Y`: Delete the file or empty folder (marks entry as `{deleted}`).
- `N`: Skip the entry.
- `Q`: Save current `{deleted}` progress and exit immediately.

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
            "name": "debug-clean",
            "type": "go",
            "request": "launch",
            "mode": "auto",
            "program": "${workspaceFolder}/main.go",
            "console": "integratedTerminal",
            "args": [
                "-m=clean",
                "-o=${workspaceFolder}/scan.txt",
                "-l=en"
            ]
        }
    ]
}
```

### Debugging Tips

- **Keep `"console": "integratedTerminal"`**: `debug-clean` reads interactive `Y` / `N` / `Q` input from `os.Stdin`, which the default Debug Console does not support well.
- **Adjust local paths**: The existing `.vscode/launch.json` references author-local paths (`/home/scd/Downloads/Test/` and `/home/scd/scan.txt`). Update them to match your local test directory before launching.
- **Useful breakpoints**:
  - Scanning: `ScanFileByPath`, `ConvertUnit` in `internal/scan/disk_scan.go`
  - Cleanup & signal handling: `deleteFIleOrDir`, `writeDelResult` in `internal/clean/disk_clean.go`
  - CLI & i18n setup: `loadLanguage`, `scanFile`, `cleanFile` in `main.go`
- **Debugging tests**: Open `tests/scan/disk_scan_test.go` or `tests/locales/disk_locales_test.go` and click `debug test` above any test function.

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

See [LICENSE](LICENSE) for details.
