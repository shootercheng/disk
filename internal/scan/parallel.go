package scan

import (
	"fmt"
	"os"
	"sync"

	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
	"github.com/shootercheng/disk/v3/pkg/system"
)

type ScanFileInfo struct {
	path string
	size int64
	file os.DirEntry
}

func (s *ScanFileInfo) GetSize() int64 {
	return s.size
}

type ParallelScanner struct {
	*Scanner
	parallelism int
	semaphore   chan struct{}
}

func NewParallelScanner(parallelism int, scanner *Scanner) *ParallelScanner {
	if parallelism <= 0 {
		parallelism = 1
	}
	return &ParallelScanner{
		Scanner:     scanner,
		parallelism: parallelism,
		semaphore:   make(chan struct{}, parallelism),
	}
}

func (p *ParallelScanner) Scan(path string) *ScanFileInfo {
	result := &ScanFileInfo{
		path: path,
	}
	if p.isCancelled() {
		return result
	}
	// os.ReadDir => syscall openat getdents64
	res, err := os.ReadDir(path)
	if err != nil {
		p.emitLog("warn", fmt.Sprintf("Failed read dir: %v\n", err))
		return result
	}

	fileList := []*ScanFileInfo{}
	for _, file := range res {
		if p.isCancelled() {
			break
		}
		if file.Type()&os.ModeSymlink != 0 {
			continue
		}
		fileName := file.Name()
		filePath := path + system.FileSeparator + fileName
		if file.IsDir() {
			subDirRes := p.Scan(filePath)
			result.size += subDirRes.size
			continue
		}
		scanFile := &ScanFileInfo{
			path: filePath,
			file: file,
		}
		fileList = append(fileList, scanFile)
	}
	if len(fileList) > 0 && !p.isCancelled() {
		dirFileSize := p.calFilesSize(fileList)
		result.size += dirFileSize
	}
	if !p.isCancelled() && result.size >= p.thresholdByte {
		entry := &ScanEntry{
			Type:      constants.FILE_DIR,
			Path:      path,
			SizeBytes: result.size,
		}
		p.RecordOverThresHoldFile(entry)
	}
	return result
}

func (p *ParallelScanner) calFilesSize(fileList []*ScanFileInfo) int64 {
	var wg sync.WaitGroup
	for _, scanFile := range fileList {
		if p.isCancelled() {
			break
		}
		p.semaphore <- struct{}{}
		wg.Add(1)
		go func(scanFile *ScanFileInfo) {
			defer wg.Done()
			defer func() {
				<-p.semaphore
			}()
			if p.isCancelled() {
				return
			}
			// file.Info() => sycall newfstatat
			fileInfo, err := scanFile.file.Info()
			if err != nil {
				p.emitLog("warn", fmt.Sprintf(locales.GetMsg(constants.SCAN_GET_FILE_INFO_FAIL_KEY), scanFile.path, err.Error()))
			} else {
				fileSize, err := p.sizeProvider.Size(scanFile.path, fileInfo)
				if err != nil {
					p.emitLog("warn", fmt.Sprintf(locales.GetMsg(constants.SCAN_GET_FILE_SIZE_FAIL_KEY), scanFile.path, err.Error()))
				}
				scanFile.size = fileSize
			}
		}(scanFile)
	}
	wg.Wait()
	var result int64
	for _, scanFile := range fileList {
		if scanFile.size >= p.thresholdByte {
			entry := &ScanEntry{
				Type:      constants.FILE,
				Path:      scanFile.path,
				SizeBytes: scanFile.size,
			}
			p.RecordOverThresHoldFile(entry)
		}
		result += scanFile.size
	}
	return result
}
