package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestScanEntriesContextBoundsAndTotal(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, total, truncated, err := ScanEntriesContext(context.Background(), root, 1, 2)
	if err != nil || len(entries) != 2 || total != 9 || !truncated {
		t.Fatalf("entries=%v total=%d truncated=%v err=%v", entries, total, truncated, err)
	}
	entries, total, truncated, err = ScanEntriesContext(context.Background(), root, 1, 4)
	if err != nil || len(entries) != 4 || total != 9 || truncated {
		t.Fatalf("exact limit: %v %d %v %v", entries, total, truncated, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	entries, total, truncated, err = ScanEntriesContext(ctx, root, 1, 4)
	if !errors.Is(err, context.Canceled) || entries != nil || total != 0 || truncated {
		t.Fatalf("cancelled scan: %v %d %v %v", entries, total, truncated, err)
	}
}

type cancellingProvider struct {
	cancel context.CancelFunc
	calls  int
}

func (p *cancellingProvider) Size(_ string, info os.FileInfo) (int64, error) {
	p.calls++
	p.cancel()
	return info.Size(), nil
}
func TestScannerStopsBetweenEntries(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := &cancellingProvider{cancel: cancel}
	scanner := NewScanner(1, nil, provider)
	scanner.ctx = ctx
	scanner.ScanInputPath(root)
	if provider.calls != 1 {
		t.Fatalf("scanned %d files after cancellation", provider.calls)
	}
}
