---
name: disk-cli-usage
description: Run and operate the shootercheng/disk v3 CLI tool to scan large files and folders, generate optional AI cleanup recommendations via an OpenAI-compatible API, and safely perform interactive deletions with resume support. Use when the user asks to scan disk space, find large files, run disk with -m=scan/-m=advisor/-m=clean, configure LLM_BASE_URL/LLM_API_KEY/LLM_MODEL/LLM_REQUEST_BATCH, interpret advice.json, or resume interrupted cleanup from scan.txt.
---

# Disk CLI Usage

User guide for running `github.com/shootercheng/disk/v3` safely across its three-stage workflow: scan, optional AI advice, and interactive cleanup.

## When to Use

- Finding files and directories exceeding a byte threshold on Linux, macOS, or Windows
- Generating AI cleanup suggestions (`advice.json`) using an OpenAI-compatible `/chat/completions` endpoint
- Interactively deleting large files and empty folders with `{deleted}` progress tracking
- Resuming an interrupted cleanup session or troubleshooting CLI flags and environment variables

## Installation

### Option 1: Download Prebuilt Binary (No Go Required)

Download the executable for your platform from the [GitHub Releases](https://github.com/shootercheng/disk/releases) page:

- **Windows (amd64)**: download `disk.exe` and run it from a terminal.
- **Linux (amd64)**: download `disk`, grant execute permission, and run it:

```bash
chmod +x ./disk
./disk -h
```

### Option 2: Install via Go (Optional)

If Go `1.25.5` is installed:

```bash
go install github.com/shootercheng/disk/v3@latest
disk -h
```

Or run from a local source checkout with `go run . -h`.

## Three-Stage Workflow

### 1. Scan (`-m=scan`)

Scan is read-only on the target directory. It skips symlinks, aggregates sizes in post-order, and removes any existing file at `-o` before writing matching entries (`[File]:<path>,<size>` and `[Folder]:<path>,<size>`).

```bash
# Scan entries >= 100 MB (104857600 bytes)
disk -m=scan -r=/path/to/target -t=104857600 -o=scan.txt -l=en
```

Common byte thresholds:

- `1024`: 1 KB
- `1048576`: 1 MB
- `104857600`: 100 MB
- `1073741824`: 1 GB (default)

### 2. AI Cleanup Advice (`-m=advisor`, Optional)

Set the OpenAI-compatible environment variables and run `advisor` mode. Entries already prefixed with `{deleted}` in `scan.txt` are skipped automatically.

```bash
export LLM_BASE_URL="https://api.openai.com/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="gpt-4o-mini"
export LLM_REQUEST_BATCH=50

disk -m=advisor -o=scan.txt -a=advice.json -l=en
```

Environment variables:

- `LLM_BASE_URL`: API base URL (default `https://api.openai.com/v1`; sends `POST <LLM_BASE_URL>/chat/completions`).
- `LLM_API_KEY`: Bearer token (optional; omitted when empty for local servers without auth).
- `LLM_MODEL`: Model name (default `gpt-4o-mini`).
- `LLM_REQUEST_BATCH`: Number of entries per API request (default `50`).

Output `advice.json` contains an array of objects with `path`, `action` (`delete`, `keep`, or `review`), `risk` (`low`, `medium`, or `high`), and `reason`. Built-in `IsProtectedPath` rules always force sensitive/system paths (such as `/.ssh/`, `/.gnupg/`, `/.git/`, `/etc/`, `/usr/`, `/bin/`, `/sbin/`, `/system/`, `/library/keychains/`, `/windows/system32/`, and `/windows/syswow64/`) to `keep` / `high`.

### 3. Interactive Cleanup (`-m=clean`)

Clean processes `[File]` entries before `[Folder]` entries so parent folders are empty when checked.

```bash
# Standard interactive cleanup
disk -m=clean -o=scan.txt -l=en

# Cleanup with AI hints displayed before each prompt
disk -m=clean -o=scan.txt -a=advice.json -l=en
```

When an entry matches `advice.json`, the terminal shows:

```text
[AI: delete | risk: low | reason: temp file]
```

Interactive commands (case-insensitive):

- `Y`: Delete the file or empty folder and prefix the line in `scan.txt` with `{deleted}`.
- `N`: Skip the entry without deleting.
- `Q`: Save current `{deleted}` progress and exit immediately.

Pressing `Ctrl+C` (`SIGINT`) or sending `SIGTERM` also saves progress before exiting. Re-running the same `clean` command resumes from remaining un-marked entries.

## CLI Flags Reference

- `-m` (`string`, default `scan`): Mode (`scan`, `advisor`, or `clean`).
- `-r` (`string`, default `""`): Scan root directory path (required for `scan`).
- `-o` (`string`, default `scan.txt`): Scan output/input file path.
- `-t` (`int64`, default `1073741824`): Minimum size threshold in bytes.
- `-l` (`string`, default `en`): Language (`en` or `zh`). Also controls AI advice reason language.
- `-a` (`string`, default `""`): AI advice JSON path (defaults to `advice.json` in `advisor` mode; optional in `clean` mode).

## Safety Guidelines & Troubleshooting

- Always review `scan.txt` (and `advice.json` if used) before confirming deletions.
- Non-empty folders are never deleted; remove or skip child files first.
- If `-a` is passed to `clean` and the JSON file is missing or invalid, the CLI exits with code `1`. Omit `-a` to clean without AI hints.
- If `scan` or `clean` exits with code `1`, check `stderr` for missing `-r`/`-o` flags or path errors.
- Avoid committing `scan.txt` or `advice.json` to Git because they contain local file paths.
