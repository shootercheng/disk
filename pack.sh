#!/usr/bin/env bash
# pack.sh — Pack a working tree into a tarball, excluding specified directories.
# Usage: ./pack.sh [output-file] [repo-dir]
set -euo pipefail

OUT="${1:-disk-$(date +%Y%m%d-%H%M%S).tar.gz}"
REPO_DIR="${2:-.}"

# === Directories / files to exclude (relative to repo root) ===
EXCLUDES=(
  # Version control
  ".git"
  ".gitignore"
  ".gitattributes"
  # Dependencies / build artifacts
  "node_modules"
  "vendor"
  "dist"
  "build"
  "out"
  "target"
  "coverage"
  # Python
  "__pycache__"
  "*.pyc"
  "*.pyo"
  ".venv"
  "venv"
  ".pytest_cache"
  ".mypy_cache"
  "bin"
  # Editors / OS
  ".idea"
  ".vscode"
  ".DS_Store"
  "Thumbs.db"
  # Logs / temp
  "*.log"
  "*.tmp"
  "*.swp"
  # Add or remove as needed
  # "docs"
  # "tests/fixtures"
)

if [ ! -d "$REPO_DIR" ]; then
  echo "Directory does not exist: $REPO_DIR" >&2
  exit 1
fi

# Write to a temp file first, then move — avoids tar including its own output
# and guarantees atomicity.
TMP_OUT="$(mktemp "${TMPDIR:-/tmp}/pack.XXXXXX.tar.gz")"
trap 'rm -f "$TMP_OUT"' EXIT

args=()
for e in "${EXCLUDES[@]}"; do
  args+=(--exclude="$e")
done

tar -czf "$TMP_OUT" \
  "${args[@]}" \
  -C "$REPO_DIR" \
  .

# Resolve OUT to an absolute path and move the temp file into place.
OUT_ABS="$(cd "$(dirname "$OUT")" 2>/dev/null && pwd || echo "$PWD")/$(basename "$OUT")"
mv "$TMP_OUT" "$OUT_ABS"
trap - EXIT

echo "Created: $OUT_ABS"
echo "Size: $(du -h "$OUT_ABS" | cut -f1)"