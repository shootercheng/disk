package advisor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shootercheng/disk/v3/internal/advisor"
)

func TestAdviseBatchRetries(t *testing.T) {
	for _, tc := range []struct {
		name       string
		failures   [2]int32
		wantFailed string
	}{
		{"retry succeeds", [2]int32{1, 0}, ""},
		{"one exhausted batch", [2]int32{2, 0}, "1 of 2"},
		{"both exhausted", [2]int32{2, 2}, "2 of 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts [2]atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Messages []struct{ Content string } }
				var batch []advisor.ScanEntry
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 2 {
					t.Errorf("unexpected request: %+v, %v", req, err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if err := json.Unmarshal([]byte(req.Messages[1].Content), &batch); err != nil || len(batch) != 1 {
					t.Errorf("unexpected batch: %+v, %v", batch, err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				id := batch[0].Id
				index := 0
				if id == "2" {
					index = 1
				}
				attempt := attempts[index].Add(1)
				if attempt <= tc.failures[index] {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				content, _ := json.Marshal([]advisor.Advice{{Id: id, Action: advisor.ActionReview}})
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{
					map[string]any{"message": map[string]string{"content": string(content)}},
				}})
			}))
			defer srv.Close()

			adv := advisor.NewAdvisor(advisor.Config{
				BaseURL: srv.URL, BatchSize: 1, ConcurrencySize: 2, MaxRetry: 2,
			}, t.Context())
			got, err := adv.Advise([]advisor.ScanEntry{{Path: "/tmp/one"}, {Path: "/tmp/two"}})
			for i, failures := range tc.failures {
				if want := min(failures+1, 2); attempts[i].Load() != want {
					t.Fatalf("batch %d got %d attempts, want %d", i+1, attempts[i].Load(), want)
				}
			}
			if tc.wantFailed == "" {
				if err != nil || len(got) != 2 {
					t.Fatalf("expected both batches after retry, got %v, %v", got, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantFailed) || got != nil {
				t.Fatalf("expected no partial advice and %s batches failed, got %v, %v", tc.wantFailed, got, err)
			}
		})
	}
}
