package tests

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shootercheng/disk/v3/internal/llm"
	"github.com/shootercheng/disk/v3/internal/server"
	"github.com/shootercheng/disk/v3/internal/store"
)

func TestServerPreviewDeleteAndExplainCache(t *testing.T) {
	dir := t.TempDir()
	nonEmptyDir := filepath.Join(dir, "folder")
	if err := os.MkdirAll(nonEmptyDir, 0755); err != nil {
		t.Fatal(err)
	}
	fileInDir := filepath.Join(nonEmptyDir, "keep.txt")
	if err := os.WriteFile(fileInDir, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
	scanPath := filepath.Join(dir, "scan.txt")
	scanData := strings.Join([]string{
		"[File]:" + fileInDir + ",4B",
		"[Folder]:" + nonEmptyDir + ",4B",
	}, "\n")
	if err := os.WriteFile(scanPath, []byte(scanData), 0644); err != nil {
		t.Fatal(err)
	}

	mockCalls := 0
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mockCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"summary\":\"测试文本文件\",\"category\":\"文本\",\"impact\":\"无\",\"action\":\"delete\",\"risk\":\"low\"}"}}]}`))
	}))
	defer mockLLM.Close()

	st, err := store.LoadScanStore(scanPath, "", "zh")
	if err != nil {
		t.Fatal(err)
	}
	exp := llm.NewExplainer(llm.Config{BaseURL: mockLLM.URL, Model: "mock", Lang: "zh"})
	srv, err := server.New(server.Options{
		Lang:         "zh",
		LLMEnabled:   true,
		LLMModel:     "mock",
		LoopbackOnly: true,
	}, st, store.NewExplainCache(), exp)
	if err != nil {
		t.Fatal(err)
	}

	// Fetch CSRF token from /api/meta
	reqMeta := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/meta", nil)
	recMeta := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recMeta, reqMeta)
	if recMeta.Code != http.StatusOK {
		t.Fatalf("meta status = %d", recMeta.Code)
	}
	var meta map[string]any
	if err := json.Unmarshal(recMeta.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	token := meta["csrfToken"].(string)

	// Reject POST without CSRF token
	badReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/delete/preview", bytes.NewBufferString(`{"paths":[]}`))
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF token, got %d", badRec.Code)
	}

	// Preview non-empty folder returns children
	previewBody, _ := json.Marshal(map[string]any{"paths": []string{nonEmptyDir}})
	prevReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/delete/preview", bytes.NewReader(previewBody))
	prevReq.Header.Set("X-Disk-Web-Token", token)
	prevRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(prevRec, prevReq)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, body=%s", prevRec.Code, prevRec.Body.String())
	}
	if !strings.Contains(prevRec.Body.String(), "non_empty") || !strings.Contains(prevRec.Body.String(), "keep.txt") {
		t.Fatalf("expected non_empty status with keep.txt listing, got %s", prevRec.Body.String())
	}

	// Explain caches on second call
	for i := 0; i < 2; i++ {
		expBody, _ := json.Marshal(map[string]any{"path": fileInDir})
		expReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/explain", bytes.NewReader(expBody))
		expReq.Header.Set("X-Disk-Web-Token", token)
		expRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(expRec, expReq)
		if expRec.Code != http.StatusOK {
			t.Fatalf("explain status = %d, body=%s", expRec.Code, expRec.Body.String())
		}
	}
	if mockCalls != 1 {
		t.Fatalf("expected LLM to be called once due to cache, got %d", mockCalls)
	}

	// Delete file first, then folder succeeds
	delBody, _ := json.Marshal(map[string]any{"paths": []string{nonEmptyDir, fileInDir}})
	delReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/delete", bytes.NewReader(delBody))
	delReq.Header.Set("X-Disk-Web-Token", token)
	delRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, body=%s", delRec.Code, delRec.Body.String())
	}
	if _, err := os.Stat(nonEmptyDir); !os.IsNotExist(err) {
		t.Fatalf("expected folder to be removed after file deleted first")
	}
}
