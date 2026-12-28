package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDiskScanStdoutIsJSON(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "test file.txt")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]any{"root_path": root, "threshold_bytes": 5})
	if err != nil {
		t.Fatal(err)
	}

	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		goBin += ".exe"
	}
	cmd := exec.CommandContext(t.Context(), goBin, "run", ".", "-m=call", "-tool=disk_scan", "-allow-root="+root, "-args="+string(args))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		t.Fatalf("disk_scan failed: %v\n%s", err, stderr.String())
	}
	var result struct {
		TotalBytes int64 `json:"total_bytes"`
		Items      []struct {
			Path      string `json:"path"`
			SizeHuman string `json:"size_human"`
		} `json:"items"`
	}
	if err := json.Unmarshal(stdout, &result); err != nil {
		t.Fatalf("expected one JSON document on stdout: %v\n%s", err, stdout)
	}
	if result.TotalBytes != 5 || len(result.Items) != 2 ||
		result.Items[0].Path != path || result.Items[0].SizeHuman != "5B" || result.Items[1].Path != root {
		t.Fatalf("unexpected disk_scan result: %s", stdout)
	}
}
