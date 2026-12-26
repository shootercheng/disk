package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/shootercheng/disk/v3/internal/scan"
	"github.com/shootercheng/disk/v3/internal/usage"
)

// TestScanFileByPath 测试扫描功能
func TestScanFileByPath(t *testing.T) {
	// 1. 创建临时根目录，测试结束后自动清理
	rootDir := t.TempDir()

	// 2. 构造测试文件系统结构
	// 结构如下:
	// rootDir/
	// ├── small.txt (10 bytes)
	// └── subdir/
	//     └── large.dat (100 bytes)

	subDir := filepath.Join(rootDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("Failed to create subdirectory: %v", err)
	}

	// 创建小文件
	smallFile := filepath.Join(rootDir, "small.txt")
	if err := os.WriteFile(smallFile, []byte("0123456789"), 0644); err != nil {
		t.Fatalf("Failed to create small file: %v", err)
	}

	linkFile := filepath.Join(rootDir, "testLink")
	err := os.Symlink(smallFile, linkFile)
	if err != nil {
		t.Fatalf("Failed to create link file: %v", err)
		return
	}

	// 创建大文件
	largeFile := filepath.Join(subDir, "large.dat")
	// 生成100字节内容
	content := make([]byte, 100)
	for i := range content {
		content[i] = byte(i % 256)
	}
	if err := os.WriteFile(largeFile, content, 0644); err != nil {
		t.Fatalf("Failed to create large file: %v", err)
	}

	// 3. 定义测试用例结构
	tests := []struct {
		name      string
		path      string
		threshold int64 // 阈值单位：字节
		fileSize  int64
	}{
		{
			name:      "scan root dir",
			path:      rootDir,
			threshold: 50,
			fileSize:  110,
		},
		{
			name:      "Non-existent path",
			path:      filepath.Join(rootDir, "non_existent"),
			threshold: 10,
			fileSize:  0,
		},
	}

	sc := scan.NewScanner(0, nil, &usage.LogicalUsage{})

	// 4. 执行测试用例
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Logf("Running test for path: %s with threshold: %d", tt.path, tt.threshold)
			size := sc.ScanFileByPath(tt.path)
			if size != tt.fileSize {
				t.Fatal("scan file size error")
			}
		})
	}
}

func TestScanEntriesParallelMatchesSerial(t *testing.T) {
	rootDir := t.TempDir()
	childDir := filepath.Join(rootDir, "bravo", "child")
	if err := os.MkdirAll(childDir, 0755); err != nil {
		t.Fatalf("create child directory: %v", err)
	}

	files := map[string]int{
		filepath.Join(rootDir, "alpha.txt"):      20,
		filepath.Join(rootDir, "bravo", "z.dat"): 25,
		filepath.Join(childDir, "inner.dat"):     30,
	}
	for path, size := range files {
		if err := os.WriteFile(path, make([]byte, size), 0644); err != nil {
			t.Fatalf("create file %s: %v", path, err)
		}
	}
	if err := os.Symlink(filepath.Join(rootDir, "alpha.txt"), filepath.Join(rootDir, "link")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	wantEntries, wantTotal := scan.ScanEntries(rootDir, 20)
	for _, workers := range []int{1, 2, 8} {
		t.Run(fmt.Sprintf("workers_%d", workers), func(t *testing.T) {
			gotEntries, gotTotal := scan.ScanEntriesParallel(rootDir, 20, workers)
			if gotTotal != wantTotal {
				t.Fatalf("total = %d, want %d", gotTotal, wantTotal)
			}
			if !reflect.DeepEqual(gotEntries, wantEntries) {
				t.Fatalf("entries differ:\n got: %#v\nwant: %#v", gotEntries, wantEntries)
			}
		})
	}
}

func BenchmarkScanSerialAndParallel(b *testing.B) {
	rootDir := b.TempDir()
	content := make([]byte, 256)
	for dir := 0; dir < 128; dir++ {
		dirPath := filepath.Join(rootDir, fmt.Sprintf("dir-%03d", dir))
		if err := os.MkdirAll(dirPath, 0755); err != nil {
			b.Fatalf("create directory: %v", err)
		}
		for file := 0; file < 128; file++ {
			filePath := filepath.Join(dirPath, fmt.Sprintf("file-%03d.dat", file))
			if err := os.WriteFile(filePath, content, 0644); err != nil {
				b.Fatalf("create file: %v", err)
			}
		}
	}

	const threshold = int64(1 << 60)
	b.Run("serial", func(b *testing.B) {
		scanner := scan.NewScanner(threshold, nil, &usage.LogicalUsage{})
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			scanner.ScanFileByPath(rootDir)
		}
	})
	b.Run("parallel_8", func(b *testing.B) {
		scanner := scan.NewScanner(threshold, nil, &usage.LogicalUsage{})
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			scanner.ScanFileByPathParallel(rootDir, 8)
		}
	})
}

func TestDivConversion(t *testing.T) {
	tests := []struct {
		name        string
		inputSize   int64
		expectedRes string
	}{
		{
			name:        "0B",
			inputSize:   0,
			expectedRes: "0B",
		},
		{
			name:        "512B",
			inputSize:   512,
			expectedRes: "512B",
		},
		{
			name:        "1KB",
			inputSize:   1024,
			expectedRes: "1KB",
		},
		{
			name:        "1.95KB",
			inputSize:   2000,
			expectedRes: "1.95KB",
		},
		{
			name:        "1MB",
			inputSize:   1024 * 1024,
			expectedRes: "1MB",
		},
		{
			name:        "1GB",
			inputSize:   1024 * 1024 * 1024,
			expectedRes: "1GB",
		},
		{
			name:        "1.5GB",
			inputSize:   1024 * 1024 * 1024 * 1.5,
			expectedRes: "1.5GB",
		},
		{
			name:        "1.75GB",
			inputSize:   1024 * 1024 * 1024 * 1.75,
			expectedRes: "1.75GB",
		},
		{
			name:        "10GB",
			inputSize:   1024*1024*1024*10 + 1024*1024*1024/500,
			expectedRes: "10GB",
		},
	}
	for _, tt := range tests {
		calRes := scan.ConvertUnit(tt.inputSize)
		if calRes != tt.expectedRes {
			t.Fatalf("test %s div conversion error, cal %s, excepted %s", tt.name, calRes, tt.expectedRes)
		}
	}
}
