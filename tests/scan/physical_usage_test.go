//go:build linux || darwin

package scan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shootercheng/disk/v3/internal/scan"
	"github.com/shootercheng/disk/v3/internal/usage"
)

func TestParallelScanPhysicalUsage(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sparse")
	if err := os.WriteFile(path, []byte{1}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 32<<20); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	physical := &usage.PhysicalUsage{}
	want, err := physical.Size(path, info)
	if err != nil {
		t.Fatal(err)
	}
	if want >= info.Size() {
		t.Skipf("test filesystem did not create a sparse file: allocated %d, logical %d", want, info.Size())
	}

	scanner := scan.NewScanner(info.Size(), nil, physical)
	if got := scanner.ScanInputPath(root); got != want {
		t.Errorf("serial scan: got %d bytes, want %d allocated bytes", got, want)
	}
	parallel := scan.NewParallelScanner(4, scanner)
	if got := parallel.Scan(root).GetSize(); got != want {
		t.Errorf("parallel scan: got %d bytes, want %d allocated bytes", got, want)
	}
}
