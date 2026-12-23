package advisor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/shootercheng/disk/v3/internal/advisor"
)

func TestParseScanFileSkipsDeleted(t *testing.T) {
	scanPath := filepath.Join(t.TempDir(), "scan.txt")
	content := "{deleted}[File]:/tmp/old.log,10MB\n[File]:/tmp/cache.tmp,20MB\n[Folder]:/tmp/build,50MB\n"
	if err := os.WriteFile(scanPath, []byte(content), 0644); err != nil {
		t.Fatalf("write scan file: %v", err)
	}
	entries, err := advisor.ParseScanFile(scanPath)
	if err != nil {
		t.Fatalf("ParseScanFile failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].Path != "/tmp/cache.tmp" || entries[1].Type != "Folder" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}

func TestAdviseAndGuardrails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		resp := map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]string{
						"role":    "assistant",
						"content": "```json\n[{\"id\":\"1\",\"path\":\"/tmp/app.cache\",\"action\":\"delete\",\"risk\":\"low\",\"reason\":\"cache\"}]\n```",
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	adv := advisor.NewAdvisor(advisor.Config{
		BaseURL:  srv.URL + "/v1",
		APIKey:   "test-key",
		Model:    "test-model",
		Language: "en",
	}, context.Background())

	entries := []advisor.ScanEntry{
		{Type: "File", Path: "/tmp/app.cache", Size: "12MB"},
		{Type: "File", Path: "/home/user/.ssh/id_rsa", Size: "4KB"},
	}
	list, err := adv.Advise(entries)
	if err != nil {
		t.Fatalf("Advise failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 results, got %d", len(list))
	}
	for _, advise := range list {
		switch advise.Id {
		case "1":
			if advise.Action != advisor.ActionDelete {
				t.Fatalf("expected delete for cache, got %+v", list[0])
			}
		case "2":
			if advise.Action != advisor.ActionKeep || advise.Risk != advisor.RiskHigh {
				t.Fatalf("expected protected path override to keep/high, got %+v", list[1])
			}
		default:
			t.Fatalf("unknown return id")
		}
	}
}
