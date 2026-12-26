package scan

import (
	"fmt"
	"os"
	"sync"

	"github.com/shootercheng/disk/v3/internal/usage"
	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
	"github.com/shootercheng/disk/v3/pkg/system"
)

type parallelScanResult struct {
	path    string
	size    int64
	readErr error
	items   []parallelScanItem
}

type parallelScanItem struct {
	entry     *ScanEntry
	child     *parallelScanResult
	childDone <-chan *parallelScanResult
	path      string
	err       error
}

type parallelFileTask struct {
	entry os.DirEntry
	path  string
	size  int64
	err   error
}

// ScanInputPathParallel scans a root directory using at most parallelism workers.
// A parallelism value of 1 or less uses the original scanner.
func (s *Scanner) ScanInputPathParallel(path string, parallelism int) int64 {
	if parallelism <= 1 {
		return s.ScanInputPath(path)
	}

	semaphore := make(chan struct{}, parallelism-1)
	result := s.scanFileByPathParallel(path, semaphore)
	s.emitParallelScanResult(result)
	if result.size >= s.thresholdByte {
		s.recordOverThresHoldFile(&ScanEntry{
			Type:      constants.FILE_DIR,
			Path:      path,
			SizeBytes: result.size,
		})
	}
	return result.size
}

// ScanFileByPathParallel scans a directory using at most parallelism workers.
// A parallelism value of 1 or less uses the original scanner.
func (s *Scanner) ScanFileByPathParallel(path string, parallelism int) int64 {
	if parallelism <= 1 {
		return s.ScanFileByPath(path)
	}

	semaphore := make(chan struct{}, parallelism-1)
	result := s.scanFileByPathParallel(path, semaphore)
	s.emitParallelScanResult(result)
	return result.size
}

func (s *Scanner) scanFileByPathParallel(path string, semaphore chan struct{}) *parallelScanResult {
	result := &parallelScanResult{path: path}
	entries, err := os.ReadDir(path)
	if err != nil {
		result.readErr = err
		return result
	}

	const fileBatchSize = 256
	fileTasks := make([]parallelFileTask, 0, fileBatchSize)
	flushFileTasks := func() {
		if len(fileTasks) == 0 {
			return
		}
		runParallelFileTasks(fileTasks, semaphore)
		for _, task := range fileTasks {
			if task.err != nil {
				result.items = append(result.items, parallelScanItem{path: task.path, err: task.err})
				continue
			}
			result.size += task.size
			if task.size >= s.thresholdByte {
				result.items = append(result.items, parallelScanItem{
					entry: &ScanEntry{
						Type:      constants.FILE,
						Path:      task.path,
						SizeBytes: task.size,
					},
				})
			}
		}
		fileTasks = fileTasks[:0]
	}

	for _, file := range entries {
		if file.Type()&os.ModeSymlink != 0 {
			continue
		}
		if file.IsDir() {
			flushFileTasks()
			childPath := path + system.FileSeparator + file.Name()
			select {
			case semaphore <- struct{}{}:
				done := make(chan *parallelScanResult, 1)
				result.items = append(result.items, parallelScanItem{
					path:      childPath,
					childDone: done,
				})
				go func(childPath string, done chan<- *parallelScanResult) {
					defer func() { <-semaphore }()
					done <- s.scanFileByPathParallel(childPath, semaphore)
				}(childPath, done)
			default:
				child := s.scanFileByPathParallel(childPath, semaphore)
				result.size += child.size
				result.items = append(result.items, parallelScanItem{child: child})
			}
			continue
		}

		filePath := path + system.FileSeparator + file.Name()
		fileTasks = append(fileTasks, parallelFileTask{entry: file, path: filePath})
		if len(fileTasks) == cap(fileTasks) {
			flushFileTasks()
		}
	}
	flushFileTasks()

	for i := range result.items {
		item := &result.items[i]
		if item.childDone != nil {
			item.child = <-item.childDone
			item.childDone = nil
			result.size += item.child.size
		}
	}
	return result
}

func runParallelFileTasks(tasks []parallelFileTask, semaphore chan struct{}) {
	if len(tasks) == 0 {
		return
	}

	workers := cap(semaphore)
	if workers > len(tasks)-1 {
		workers = len(tasks) - 1
	}
	chunks := workers + 1
	var wait sync.WaitGroup
	for chunk := 1; chunk < chunks; chunk++ {
		start := len(tasks) * chunk / chunks
		end := len(tasks) * (chunk + 1) / chunks
		select {
		case semaphore <- struct{}{}:
			wait.Add(1)
			go func(start, end int) {
				defer wait.Done()
				defer func() { <-semaphore }()
				scanFileInfoTasks(tasks[start:end])
			}(start, end)
		default:
			scanFileInfoTasks(tasks[start:end])
		}
	}
	scanFileInfoTasks(tasks[:len(tasks)/chunks])
	wait.Wait()
}

func scanFileInfoTasks(tasks []parallelFileTask) {
	for i := range tasks {
		info, err := tasks[i].entry.Info()
		if err != nil {
			tasks[i].err = err
			continue
		}
		tasks[i].size = info.Size()
	}
}

func (s *Scanner) emitParallelScanResult(result *parallelScanResult) {
	if result.readErr != nil {
		fmt.Printf(locales.GetMsg(constants.SCAN_READ_FOLDER_FAIL_KEY), result.path, result.readErr.Error())
	}

	for _, item := range result.items {
		if item.err != nil {
			fmt.Printf(locales.GetMsg(constants.SCAN_GET_FILE_INFO_FAIL_KEY), item.path, item.err.Error())
		}
		if item.entry != nil {
			s.recordOverThresHoldFile(item.entry)
		}
		if item.child != nil {
			s.emitParallelScanResult(item.child)
			if item.child.size >= s.thresholdByte {
				s.recordOverThresHoldFile(&ScanEntry{
					Type:      constants.FILE_DIR,
					Path:      item.child.path,
					SizeBytes: item.child.size,
				})
			}
		}
	}
}

// ScanEntriesParallel returns the same entries and logical byte total as ScanEntries,
// while limiting concurrent directory scans to parallelism workers.
func ScanEntriesParallel(rootPath string, thresholdByte int64, parallelism int) ([]*ScanEntry, int64) {
	s := NewScanner(thresholdByte, nil, &usage.LogicalUsage{})
	s.collect = true
	total := s.ScanInputPathParallel(rootPath, parallelism)
	return s.entries, total
}
