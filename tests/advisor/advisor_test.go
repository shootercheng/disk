package advisor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestAdvisorResponseFormat(t *testing.T) {
	// The input description already mentions id. Check the output fields specifically.
	if !strings.Contains(advisor.SystemPromptEn, "id, path, action, risk") {
		t.Error("English response rule must include the entry id")
	}
	if !strings.Contains(advisor.SystemPromptZh, "id、path、action、risk") {
		t.Error("Chinese response rule must include the entry id")
	}

	var example []advisor.Advice
	if err := json.Unmarshal([]byte(advisor.ResponseEg), &example); err != nil {
		t.Fatalf("invalid response example: %v", err)
	}
	if len(example) == 0 {
		t.Fatal("response example must include at least one item")
	}
	for i, item := range example {
		if item.Id == "" {
			t.Errorf("response example item %d has no id", i)
		}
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
	found1 := false
	found2 := false
	for _, advise := range list {
		switch advise.Id {
		case "1":
			if advise.Action != advisor.ActionDelete {
				t.Fatalf("expected delete for cache, got %+v", list[0])
			}
			found1 = true
		case "2":
			if advise.Action != advisor.ActionKeep || advise.Risk != advisor.RiskHigh {
				t.Fatalf("expected protected path override to keep/high, got %+v", list[1])
			}
			found2 = true
		default:
			t.Fatalf("unknown return id")
		}
	}
	if !found1 {
		t.Fatal("expected id 1")
	}

	if !found2 {
		t.Fatal("excepted id 2")
	}
}

func TestAdviseOmitsRequestTimingFromStdout(t *testing.T) {
	for _, tc := range []struct {
		name       string
		firstFails bool
		wantOutput string
	}{
		{name: "successful request"},
		{name: "retried request", firstFails: true, wantOutput: "Requesting the large model failed: 1 times\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				attempts++
				status := http.StatusOK
				body := `{"choices":[{"message":{"content":"[{\"id\":\"1\",\"action\":\"keep\",\"risk\":\"low\",\"reason\":\"fixture\"}]"}}]}`
				if tc.firstFails && attempts == 1 {
					status = http.StatusServiceUnavailable
					body = `{"error":{"message":"temporary failure"}}`
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}

			output := filepath.Join(t.TempDir(), "stdout")
			capture, err := os.Create(output)
			if err != nil {
				t.Fatal(err)
			}
			original := os.Stdout
			os.Stdout = capture
			defer func() {
				os.Stdout = original
				_ = capture.Close()
			}()

			adv := advisor.NewAdvisor(advisor.Config{BaseURL: "http://fixture.invalid/v1", HTTPClient: client, MaxRetry: 2}, context.Background())
			result, err := adv.Advise([]advisor.ScanEntry{{Type: "File", Path: "/tmp/test-cache", Size: "1KB"}})
			if err != nil || len(result) != 1 || result[0].Path != "/tmp/test-cache" {
				t.Fatalf("Advise returned %v, %v", result, err)
			}
			wantAttempts := 1
			if tc.firstFails {
				wantAttempts = 2
			}
			if attempts != wantAttempts {
				t.Fatalf("attempts = %d, want %d", attempts, wantAttempts)
			}
			os.Stdout = original
			if err := capture.Close(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(data); got != tc.wantOutput {
				t.Errorf("stdout = %q, want %q", got, tc.wantOutput)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
