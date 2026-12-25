//go:build !windows

package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/shootercheng/disk/v3/internal/usage"
)

func TestPhysicalSizeDirError(t *testing.T) {
	rootDir := t.TempDir()
	subDir := filepath.Join(rootDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("Failed to create subdirectory: %v", err)
	}
	file, err := os.Stat(subDir)
	if err != nil {
		t.Fatalf("Failed to get file info: %v", err)
	}
	size, err := usage.PhysicalSize(subDir, file)
	if err == nil {
		t.Fatal("excepted dir error")
	}
	if err.Error() != "file is dir" {
		t.Fatal("excepted error info 'file is dir'")
	}
	if size != 0 {
		t.Fatal("excepted size 0")
	}
}

// getBlockSize 返回指定路径所在文件系统的分配块大小。
func getBlockSize(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	// 优先使用 Frsize (Linux 的实际分配单位)，回退到 Bsize (macOS/Darwin)
	if uint64(stat.Frsize) != 0 {
		return uint64(stat.Frsize), nil
	}
	return uint64(stat.Bsize), nil
}

func TestBlockSize(t *testing.T) {
	// 使用测试临时目录，确保路径存在于当前文件系统上
	blockSize, err := getBlockSize(t.TempDir())
	if err != nil {
		t.Fatalf("Failed to obtain the block size: %v", err)
	}
	t.Logf("Current file system block size: %d byte", blockSize)
	// 典型值应为 4096 (4 KiB)，但也可能是 1024、512 等
	if blockSize != 1024 && blockSize != 2048 && blockSize != 4096 && blockSize != 512 {
		t.Logf("Observed non-standard block size: %d", blockSize)
	}
}

// 写入文件的逻辑大小 <= 块大小时, 实际占用一块大小的磁盘空间
func TestPhysicalSmallFile(t *testing.T) {
	rootDir := t.TempDir()
	subDir := filepath.Join(rootDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("Failed to create subdirectory: %v", err)
	}
	blockSize, err := getBlockSize(subDir)
	if err != nil {
		t.Fatalf("Failed to get block size: %v", err)
	}
	strs := make([]string, blockSize)
	for i := range strs {
		strs[i] = strings.Repeat("0", i+1)
	}
	for i, s := range strs {
		smallFile := filepath.Join(rootDir, fmt.Sprintf("small_%04d.txt", i+1))
		if err := os.WriteFile(smallFile, []byte(s), 0644); err != nil {
			t.Fatalf("Failed to create small file: %v", err)
		}
		file, err := os.Stat(smallFile)
		logicSize := file.Size()
		if logicSize != int64(i+1) {
			t.Fatalf("excepted logic size:%d, actual size:%d", i+1, logicSize)
		}
		if err != nil {
			t.Fatalf("Failed to get file info: %v", err)
		}
		size, err := usage.PhysicalSize(smallFile, file)
		if err != nil {
			t.Fatal("Failed to get physical size")
		}
		if size != int64(blockSize) {
			t.Fatalf("expected size %d", blockSize)
		}
	}
}
