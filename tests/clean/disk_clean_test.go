package clean

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shootercheng/disk/v3/internal/advisor"
	"github.com/shootercheng/disk/v3/internal/clean"
	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
)

// 交互等待的超时上限:超过该时间 CleanFile 仍未返回,即判定为输入耗尽时的死循环。
const caseTimeout = 5 * time.Second

func TestMain(m *testing.M) {
	locales.LoadLocales(constants.LANG_ZH)
	os.Exit(m.Run())
}

// scanLine 构造一行扫描结果,格式与 internal/scan 输出保持一致。
func scanLine(fileType, path, size string) string {
	return fmt.Sprintf("[%s]:%s,%s", fileType, path, size)
}

// writeFileOfSize 在指定路径创建一个 size 字节的文件。
func writeFileOfSize(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("创建父目录失败: %v", err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0644); err != nil {
		t.Fatalf("创建文件失败: %v", err)
	}
}

// writeScanFile 写入扫描结果文件,保留结尾换行以贴近真实产物。
func writeScanFile(t *testing.T, path string, lines []string) {
	t.Helper()
	content := ""
	if len(lines) > 0 {
		content = strings.Join(lines, "\n") + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("写入扫描结果文件失败: %v", err)
	}
}

// readScanLines 读取扫描结果文件并按行拆分。
func readScanLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取扫描结果文件失败: %v", err)
	}
	return strings.Split(string(data), "\n")
}

// mockStdin 用匿名管道替换 os.Stdin 以模拟交互输入。
// closeWriter 为 true 表示输入写完后立即关闭写端,等价于标准输入到达 EOF。
func mockStdin(t *testing.T, input string, closeWriter bool) (restore func()) {
	t.Helper()
	oldStdin := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("创建管道失败: %v", err)
	}
	if input != "" {
		if _, err := w.WriteString(input); err != nil {
			t.Fatalf("写入模拟输入失败: %v", err)
		}
	}
	if closeWriter {
		if err := w.Close(); err != nil {
			t.Fatalf("关闭管道写端失败: %v", err)
		}
	}
	os.Stdin = r
	return func() {
		if !closeWriter {
			_ = w.Close()
		}
		_ = r.Close()
		os.Stdin = oldStdin
	}
}

// runCleanWithTimeout 在限定时间内运行清理流程,超时即判定为死循环。
func runCleanWithTimeout(t *testing.T, c *clean.Cleaner) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.CleanFile()
	}()
	select {
	case <-done:
	case <-time.After(caseTimeout):
		t.Fatalf("CleanFile 未在 %s 内返回,可能存在输入耗尽时的死循环", caseTimeout)
	}
}

func assertNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("期望路径已被删除但仍存在: %s (stat err=%v)", path, err)
	}
}

func assertExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("期望路径仍然存在但不可访问: %s (%v)", path, err)
	}
}

// waitForNotExist 轮询等待路径被删除,用于等待某条确认动作生效。
func waitForNotExist(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待路径被删除超时: %s", path)
}

func assertLine(t *testing.T, got []string, index int, want string) {
	t.Helper()
	if index >= len(got) {
		t.Fatalf("扫描结果行数不足,期望第 %d 行为 %q", index, want)
	}
	if got[index] != want {
		t.Fatalf("扫描结果第 %d 行不符,期望 %q,实际 %q", index, want, got[index])
	}
}

// TestCleanFileYesNoQuit 覆盖 Y(确认删除)、N(跳过)、Q(退出) 三种交互指令。
func TestCleanFileYesNoQuit(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a.txt")
	fileB := filepath.Join(dir, "b.txt")
	fileC := filepath.Join(dir, "c.txt")
	writeFileOfSize(t, fileA, 10)
	writeFileOfSize(t, fileB, 10)
	writeFileOfSize(t, fileC, 10)

	scanPath := filepath.Join(dir, "scan.txt")
	writeScanFile(t, scanPath, []string{
		scanLine(constants.FILE, fileA, "10B"),
		scanLine(constants.FILE, fileB, "10B"),
		scanLine(constants.FILE, fileC, "10B"),
	})

	restore := mockStdin(t, "Y\nN\nQ\n", true)
	defer restore()

	c := clean.NewCleaner(scanPath, context.Background())
	runCleanWithTimeout(t, c)

	assertNotExist(t, fileA) // Y: 已删除
	assertExist(t, fileB)    // N: 保留
	assertExist(t, fileC)    // Q: 提前退出,未处理

	lines := readScanLines(t, scanPath)
	assertLine(t, lines, 0, constants.DELETE_FLAG+scanLine(constants.FILE, fileA, "10B"))
	assertLine(t, lines, 1, scanLine(constants.FILE, fileB, "10B"))
	assertLine(t, lines, 2, scanLine(constants.FILE, fileC, "10B"))
}

// TestCleanFileInputExhaustedEOF 覆盖标准输入耗尽(EOF)时必须正常退出而非死循环。
func TestCleanFileInputExhaustedEOF(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a.txt")
	fileB := filepath.Join(dir, "b.txt")
	writeFileOfSize(t, fileA, 10)
	writeFileOfSize(t, fileB, 10)

	scanPath := filepath.Join(dir, "scan.txt")
	writeScanFile(t, scanPath, []string{
		scanLine(constants.FILE, fileA, "10B"),
		scanLine(constants.FILE, fileB, "10B"),
	})

	// 只提供一条指令随即关闭写端,模拟管道/脚本输入不足导致的 EOF
	restore := mockStdin(t, "Y\n", true)
	defer restore()

	c := clean.NewCleaner(scanPath, context.Background())
	runCleanWithTimeout(t, c) // 关键断言:必须在超时内返回

	assertNotExist(t, fileA)
	assertExist(t, fileB) // 输入耗尽,后续条目未被处理

	lines := readScanLines(t, scanPath)
	assertLine(t, lines, 0, constants.DELETE_FLAG+scanLine(constants.FILE, fileA, "10B"))
	assertLine(t, lines, 1, scanLine(constants.FILE, fileB, "10B"))
}

// TestCleanFileContextCancel 覆盖交互过程中收到中断信号(上下文取消)的优雅退出与进度落盘。
func TestCleanFileContextCancel(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a.txt")
	fileB := filepath.Join(dir, "b.txt")
	writeFileOfSize(t, fileA, 10)
	writeFileOfSize(t, fileB, 10)

	scanPath := filepath.Join(dir, "scan.txt")
	writeScanFile(t, scanPath, []string{
		scanLine(constants.FILE, fileA, "10B"),
		scanLine(constants.FILE, fileB, "10B"),
	})

	// 写端保持打开:给出第一条指令后不再有输入,模拟程序停在第二个确认提示上等待
	restore := mockStdin(t, "Y\n", false)
	defer restore()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := clean.NewCleaner(scanPath, ctx)

	done := make(chan struct{})
	go func() {
		defer close(done)
		c.CleanFile()
	}()

	// 等第一条删除生效(此时程序已停在第二条确认提示上),再发出取消
	waitForNotExist(t, fileA, 3*time.Second)
	cancel()

	select {
	case <-done:
	case <-time.After(caseTimeout):
		t.Fatalf("收到取消信号后 CleanFile 未在 %s 内返回", caseTimeout)
	}

	assertNotExist(t, fileA)
	assertExist(t, fileB)

	lines := readScanLines(t, scanPath)
	assertLine(t, lines, 0, constants.DELETE_FLAG+scanLine(constants.FILE, fileA, "10B"))
	assertLine(t, lines, 1, scanLine(constants.FILE, fileB, "10B"))
}

// TestCleanFileFolderDeletionRules 覆盖目录删除规则:空目录可删,非空目录拒绝删除。
func TestCleanFileFolderDeletionRules(t *testing.T) {
	dir := t.TempDir()
	emptyDir := filepath.Join(dir, "empty")
	nonEmptyDir := filepath.Join(dir, "notempty")
	if err := os.MkdirAll(emptyDir, 0755); err != nil {
		t.Fatalf("创建空目录失败: %v", err)
	}
	writeFileOfSize(t, filepath.Join(nonEmptyDir, "inner.txt"), 10)

	scanPath := filepath.Join(dir, "scan.txt")
	writeScanFile(t, scanPath, []string{
		scanLine(constants.FILE_DIR, emptyDir, "1GB"),
		scanLine(constants.FILE_DIR, nonEmptyDir, "1GB"),
	})

	restore := mockStdin(t, "Y\nY\n", true)
	defer restore()

	c := clean.NewCleaner(scanPath, context.Background())
	runCleanWithTimeout(t, c)

	assertNotExist(t, emptyDir)
	assertExist(t, nonEmptyDir) // 非空目录拒绝删除,保持原样

	lines := readScanLines(t, scanPath)
	assertLine(t, lines, 0, constants.DELETE_FLAG+scanLine(constants.FILE_DIR, emptyDir, "1GB"))
	assertLine(t, lines, 1, scanLine(constants.FILE_DIR, nonEmptyDir, "1GB"))
}

// TestCleanFileUnknownCommandRetry 覆盖非法指令重试后仍能正常完成删除。
func TestCleanFileUnknownCommandRetry(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a.txt")
	writeFileOfSize(t, fileA, 10)

	scanPath := filepath.Join(dir, "scan.txt")
	writeScanFile(t, scanPath, []string{
		scanLine(constants.FILE, fileA, "10B"),
	})

	// 先输入非法指令触发重试,再输入 Y 完成删除
	restore := mockStdin(t, "X\nY\n", true)
	defer restore()

	c := clean.NewCleaner(scanPath, context.Background())
	runCleanWithTimeout(t, c)

	assertNotExist(t, fileA)

	lines := readScanLines(t, scanPath)
	assertLine(t, lines, 0, constants.DELETE_FLAG+scanLine(constants.FILE, fileA, "10B"))
}

func TestCleanFileRefusesProtectedPaths(t *testing.T) {
	for _, tc := range []struct {
		name       string
		withAdvice bool
	}{
		{name: "without advice"},
		{name: "with delete advice", withAdvice: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			protectedFile := filepath.Join(dir, ".ssh", "synthetic.txt")
			protectedDir := filepath.Join(dir, ".gnupg")
			missingProtected := filepath.Join(dir, ".git", "missing.txt")
			ordinaryFile := filepath.Join(dir, "ordinary.txt")
			keptFile := filepath.Join(dir, "keep.txt")
			ordinaryDir := filepath.Join(dir, "empty")
			writeFileOfSize(t, protectedFile, 10)
			writeFileOfSize(t, ordinaryFile, 10)
			writeFileOfSize(t, keptFile, 10)
			for _, path := range []string{protectedDir, ordinaryDir} {
				if err := os.Mkdir(path, 0755); err != nil {
					t.Fatal(err)
				}
			}

			scanPath := filepath.Join(dir, "scan.txt")
			original := []string{
				scanLine(constants.FILE, protectedFile, "10B"),
				scanLine(constants.FILE, keptFile, "10B"),
				scanLine(constants.FILE, ordinaryFile, "10B"),
				scanLine(constants.FILE, missingProtected, "10B"),
				scanLine(constants.FILE_DIR, protectedDir, "1GB"),
				scanLine(constants.FILE_DIR, ordinaryDir, "1GB"),
			}
			writeScanFile(t, scanPath, original)
			// Piped answers still map to the same entries, including protected ones.
			restore := mockStdin(t, "Y\nN\nY\nY\nY\nY\n", true)
			defer restore()

			c := clean.NewCleaner(scanPath, context.Background())
			if tc.withAdvice {
				c.SetAdviceMap(map[string]advisor.Advice{
					protectedFile: {Action: advisor.ActionDelete, Risk: advisor.RiskLow},
					protectedDir:  {Action: advisor.ActionDelete, Risk: advisor.RiskLow},
				})
			}
			runCleanWithTimeout(t, c)
			assertExist(t, protectedFile)
			assertExist(t, protectedDir)
			assertExist(t, keptFile)
			assertNotExist(t, ordinaryFile)
			assertNotExist(t, ordinaryDir)
			lines := readScanLines(t, scanPath)
			assertLine(t, lines, 0, original[0])
			assertLine(t, lines, 1, original[1])
			assertLine(t, lines, 2, constants.DELETE_FLAG+original[2])
			assertLine(t, lines, 3, original[3])
			assertLine(t, lines, 4, original[4])
			assertLine(t, lines, 5, constants.DELETE_FLAG+original[5])
		})
	}
}
