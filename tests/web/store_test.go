package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shootercheng/disk/v3/internal/store"
)

func TestScanStoreLoadAndMarkDeleted(t *testing.T) {
	dir := t.TempDir()
	scanPath := filepath.Join(dir, "scan.txt")
	advicePath := filepath.Join(dir, "advice.json")

	scanContent := strings.Join([]string{
		"[File]:/tmp/a,b.mp4,10MB",
		"[Folder]:/tmp/empty_dir,1MB",
		"{deleted}[File]:/tmp/old.iso,2GB",
	}, "\n")
	if err := os.WriteFile(scanPath, []byte(scanContent), 0644); err != nil {
		t.Fatal(err)
	}
	adviceContent := `[
		{"path":"/tmp/a,b.mp4","action":"delete","risk":"low","reason":"临时视频","id":"1"}
	]`
	if err := os.WriteFile(advicePath, []byte(adviceContent), 0644); err != nil {
		t.Fatal(err)
	}

	st, err := store.LoadScanStore(scanPath, advicePath, "zh")
	if err != nil {
		t.Fatal(err)
	}
	stats := st.Stats()
	if stats.Total != 3 || stats.Pending != 2 || stats.Deleted != 1 || stats.DeleteAdvice != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	it, ok := st.Get("/tmp/a,b.mp4")
	if !ok || !it.HasAdvice || it.Action != "delete" || it.Risk != "low" {
		t.Fatalf("unexpected item: %+v", it)
	}

	if err := st.MarkDeleted([]string{"/tmp/a,b.mp4"}); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(scanPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), "{deleted}[File]:/tmp/a,b.mp4,10MB") {
		t.Fatalf("expected {deleted} prefix in updated scan.txt, got:\n%s", string(updated))
	}
}
