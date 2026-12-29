//go:build linux || darwin

package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shootercheng/disk/v3/internal/scan"
	"github.com/shootercheng/disk/v3/internal/usage"
)

func TestParallelScan(t *testing.T) {
	rootDir := t.TempDir()
	subDir := filepath.Join(rootDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("Failed to create subdirectory: %v", err)
	}
	err := createFile(subDir)
	if err != nil {
		t.Fatalf("Failed to create file: %v", err)
	}

	subDir1 := filepath.Join(subDir, "subdir1")
	if err := os.MkdirAll(subDir1, 0755); err != nil {
		t.Fatalf("Failed to create subdirectory: %v", err)
	}
	err = createFile(subDir1)
	if err != nil {
		t.Fatalf("Failed to create file: %v", err)
	}

	subDir2 := filepath.Join(subDir, "subdir2")
	if err := os.MkdirAll(subDir2, 0755); err != nil {
		t.Fatalf("Failed to create subdirectory: %v", err)
	}
	err = createFile(subDir2)
	if err != nil {
		t.Fatalf("Failed to create file: %v", err)
	}

	sc := scan.NewScanner(1, nil, &usage.LogicalUsage{})
	ps := scan.NewParallelScanner(2, sc)
	subDir1Size := ps.Scan(subDir1).GetSize()
	if subDir1Size != 3 {
		t.Fatalf("excepted dir size 3 actual size %d", subDir1Size)
	}
	t.Log("subDir1 test has been completed.")
	subDir2Size := ps.Scan(subDir2).GetSize()
	if subDir2Size != 3 {
		t.Fatalf("excepted dir size 3 actual size %d", subDir2Size)
	}
	t.Log("subDir2 test has been completed.")
	subDirSize := ps.Scan(subDir).GetSize()
	if subDirSize != 9 {
		t.Fatalf("excepted dir size 9 actual size %d", subDirSize)
	}
	t.Log("subDir test has been completed.")
	rootDirSize := ps.Scan(rootDir).GetSize()
	if rootDirSize != 9 {
		t.Fatalf("excepted dir size 9 actual size %d", rootDirSize)
	}
}

func createFile(path string) error {
	for i := range 3 {
		filePath := filepath.Join(path, fmt.Sprintf("%d", i))
		err := os.WriteFile(filePath, []byte("s"), 0644)
		if err != nil {
			return err
		}
	}
	return nil
}

func TestParallelScanMatchesSerial(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "sub", "nested")
	if err := os.MkdirAll(nested, 0755); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(nested, "large")
	for path, size := range map[string]int{
		filepath.Join(root, "at-threshold"): 8,
		filepath.Join(nested, "small"):      2,
		large:                               256,
	} {
		if err := os.WriteFile(path, make([]byte, size), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(large, filepath.Join(root, "file-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(nested, filepath.Join(root, "dir-link")); err != nil {
		t.Fatal(err)
	}

	const threshold = 8
	entries, wantSize := scan.ScanEntries(root, threshold)
	if wantSize != 266 || len(entries) != 5 {
		t.Fatalf("serial scan returned %d bytes and %d entries, want 266 bytes and 5 entries", wantSize, len(entries))
	}
	var want []string
	for _, entry := range entries {
		want = append(want, fmt.Sprintf("[%s]:%s,%s", entry.Type, entry.Path, entry.SizeHuman))
	}

	out, err := os.CreateTemp(t.TempDir(), "parallel")
	if err != nil {
		t.Fatal(err)
	}
	sc := scan.NewScanner(threshold, out, &usage.LogicalUsage{})
	gotSize := scan.NewParallelScanner(4, sc).Scan(root).GetSize()
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if gotSize != wantSize {
		t.Errorf("parallel size = %d, serial size = %d", gotSize, wantSize)
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("parallel entries = %q, serial entries = %q", got, want)
	}
}
