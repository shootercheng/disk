package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
	delDryArgs, _ := json.Marshal(map[string]any{
		"paths": []string{targetFile, subDir, filepath.Join(root, ".ssh", "id_rsa"), "/etc/passwd"},
	})
	rawDryRes, err := exec.Execute(tools.ToolDiskDelete, delDryArgs)
	if err != nil {
		t.Fatalf("dry-run delete failed: %v", err)
	}
	dryStr := string(mustMarshal(t, rawDryRes))
	if !strings.Contains(dryStr, "would_delete") || !strings.Contains(dryStr, "skipped_non_empty") ||
		!strings.Contains(dryStr, "skipped_protected") || !strings.Contains(dryStr, "skipped_outside_root") {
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

// func TestMCPServerListAndCall(t *testing.T) {
// 	root := t.TempDir()
// 	reqLines := strings.Join([]string{
// 		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
// 		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
// 		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
// 		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"disk_scan","arguments":{"root_path":` + quoteJSON(t, root) + `,"threshold_bytes":10}}}`,
// 		"",
// 	}, "\n")

// 	var out bytes.Buffer
// 	srv := mcp.NewServer(strings.NewReader(reqLines), &out, tools.NewExecutor(root))
// 	if err := srv.Serve(); err != nil {
// 		t.Fatalf("MCP Serve failed: %v", err)
// 	}
// 	got := out.String()
// 	if !strings.Contains(got, `"protocolVersion"`) || !strings.Contains(got, `"disk_scan"`) || !strings.Contains(got, `"inputSchema"`) {
// 		t.Fatalf("unexpected MCP responses:\n%s", got)
// 	}
// }

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	return b
}

func quoteJSON(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("json quote failed: %v", err)
	}
	return string(b)
}
