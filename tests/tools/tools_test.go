package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/shootercheng/disk/v3/internal/tools"
)

func TestOpenAIToolsSchema(t *testing.T) {
	list := tools.OpenAITools()
	if len(list) != 2 {
		t.Fatalf("expected 2 OpenAI tools, got %d", len(list))
	}
	if list[0].Type != "function" || list[0].Function.Name != tools.ToolDiskScan {
		t.Fatalf("unexpected first tool: %+v", list[0])
	}
	if list[1].Type != "function" || list[1].Function.Name != tools.ToolDiskDelete {
		t.Fatalf("unexpected second tool: %+v", list[1])
	}
}

func TestExecutorScanAndDeleteSafety(t *testing.T) {
	root := t.TempDir()
	subDir := filepath.Join(root, "sub")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	targetFile := filepath.Join(subDir, "big.bin")
	if err := os.WriteFile(targetFile, make([]byte, 128), 0644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	exec := tools.NewExecutor(root)

	scanArgs, _ := json.Marshal(map[string]any{
		"root_path":       root,
		"threshold_bytes": 64,
		"workers":         2,
	})
	rawScanRes, err := exec.Execute(tools.ToolDiskScan, scanArgs)
	if err != nil {
		t.Fatalf("disk_scan failed: %v", err)
	}
	scanBytes, _ := json.Marshal(rawScanRes)
	if !strings.Contains(string(scanBytes), "big.bin") {
		t.Fatalf("expected big.bin in scan output: %s", string(scanBytes))
	}

	// Default dry_run must be true and must not remove the file.
	protected := filepath.Join(root, ".ssh")
	if err := os.Mkdir(protected, 0700); err != nil {
		t.Fatal(err)
	}
	delDryArgs, _ := json.Marshal(map[string]any{
		"paths": []string{targetFile, subDir, protected, t.TempDir(), filepath.Join(root, "missing")},
	})
	rawDryRes, err := exec.Execute(tools.ToolDiskDelete, delDryArgs)
	if err != nil {
		t.Fatalf("dry-run delete failed: %v", err)
	}
	dryStr := string(mustMarshal(t, rawDryRes))
	if !strings.Contains(dryStr, "would_delete") || !strings.Contains(dryStr, "skipped_non_empty") ||
		!strings.Contains(dryStr, "skipped_protected") || !strings.Contains(dryStr, "skipped_outside_root") ||
		!strings.Contains(dryStr, "not_found") {
		t.Fatalf("unexpected dry-run statuses: %s", dryStr)
	}
	if _, err := os.Stat(targetFile); err != nil {
		t.Fatalf("file should still exist after dry-run: %v", err)
	}

	// Real deletion removes targetFile when dry_run=false.
	delRealArgs, _ := json.Marshal(map[string]any{
		"paths":   []string{targetFile},
		"dry_run": false,
	})
	rawRealRes, err := exec.Execute(tools.ToolDiskDelete, delRealArgs)
	if err != nil {
		t.Fatalf("real delete failed: %v", err)
	}
	if !strings.Contains(string(mustMarshal(t, rawRealRes)), `"deleted"`) {
		t.Fatalf("expected deleted status: %s", string(mustMarshal(t, rawRealRes)))
	}
	if _, err := os.Stat(targetFile); !os.IsNotExist(err) {
		t.Fatalf("file should have been deleted")
	}
}

func TestExecutorAllowRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "allowed")
	inside := filepath.Join(root, "sub")
	outside := filepath.Join(base, "allowed-other")
	for _, dir := range []string{inside, outside} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}

	scan := func(t *testing.T, allowRoot, target string, wantAllowed bool) {
		t.Helper()
		args := mustMarshal(t, map[string]string{"root_path": target})
		_, err := tools.NewExecutor(allowRoot).Execute(tools.ToolDiskScan, args)
		if wantAllowed {
			if err != nil {
				t.Fatalf("scan %q under %q: %v", target, allowRoot, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "outside allow_root") {
			t.Fatalf("expected %q outside %q, got %v", target, allowRoot, err)
		}
	}
	scan(t, root, inside, true)
	scan(t, root, outside, false)
	t.Run("relative paths", func(t *testing.T) {
		t.Chdir(base)
		scan(t, "allowed", inside, true)
		scan(t, root, "allowed-other", false)
	})
	if runtime.GOOS == "windows" {
		t.Run("Windows case", func(t *testing.T) {
			scan(t, filepath.Join(base, "ALLOWED"), inside, true)
		})
	}

	t.Run("unresolvable root", func(t *testing.T) {
		args := mustMarshal(t, map[string]string{"root_path": inside})
		_, err := tools.NewExecutor(filepath.Join(base, "missing")).Execute(tools.ToolDiskScan, args)
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected missing allow_root error, got %v", err)
		}
	})

	t.Run("symlinks", func(t *testing.T) {
		link := filepath.Join(root, "link")
		if err := os.Symlink(outside, link); err != nil {
			const privilegeNotHeld = syscall.Errno(1314) // Windows ERROR_PRIVILEGE_NOT_HELD
			if runtime.GOOS == "windows" && (errors.Is(err, os.ErrPermission) || errors.Is(err, privilegeNotHeld)) {
				t.Skipf("cannot create symlinks: %v", err)
			}
			t.Fatal(err)
		}
		scan(t, root, link, false)
		scan(t, link, outside, true)
		if runtime.GOOS != "windows" {
			// Keep .. intact so the filesystem evaluates it after the link.
			scan(t, root, link+"/..", false)
		}

		if err := os.WriteFile(filepath.Join(outside, "file"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		outsideLink := filepath.Join(outside, "back")
		if err := os.Symlink(inside, outsideLink); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{filepath.Join(link, "file"), outsideLink} {
			args := mustMarshal(t, map[string][]string{"paths": {path}})
			result, err := tools.NewExecutor(root).Execute(tools.ToolDiskDelete, args)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(mustMarshal(t, result)); !strings.Contains(got, `"skipped_outside_root"`) {
				t.Errorf("expected delete of %q to be blocked, got %s", path, got)
			}
		}
	})
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	return b
}

func TestExecutorScanContextAndCap(t *testing.T) {
	root := t.TempDir()
	exec := tools.NewExecutor(root)
	args := mustMarshal(t, map[string]any{"root_path": root, "threshold_bytes": 1})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := exec.ExecuteContext(ctx, tools.ToolDiskScan, args); !errors.Is(err, context.Canceled) || result != nil {
		t.Fatalf("cancelled result=%v err=%v", result, err)
	}
	for i := 0; i < 1000; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%04d", i)), []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := exec.Execute(tools.ToolDiskScan, args)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Count     int
		Items     []json.RawMessage
		Truncated bool
		Total     int64 `json:"total_bytes"`
	}
	if err := json.Unmarshal(mustMarshal(t, result), &got); err != nil {
		t.Fatal(err)
	}
	if got.Count != 1000 || len(got.Items) != 1000 || !got.Truncated || got.Total != 1000 {
		t.Fatalf("count=%d items=%d truncated=%v total=%d", got.Count, len(got.Items), got.Truncated, got.Total)
	}
}
