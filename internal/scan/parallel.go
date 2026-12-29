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
	// os.ReadDir => syscall openat getdents64
	res, err := os.ReadDir(path)
	if err != nil {
		fmt.Printf("Failed read dir: %v", err)
	}

	fileList := []*ScanFileInfo{}
	result := &ScanFileInfo{
		path: path,
	}
	for _, file := range res {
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
	if len(fileList) > 0 {
		dirFileSize := p.calFilesSize(fileList)
		result.size += dirFileSize
	}
	if result.size >= p.thresholdByte {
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
		p.semaphore <- struct{}{}
		wg.Add(1)
		go func(scanFile *ScanFileInfo) {
			defer wg.Done()
			defer func() {
				<-p.semaphore
			}()
			// file.Info() => sycall newfstatat
			fileInfo, err := scanFile.file.Info()
			if err != nil {
				fmt.Printf(locales.GetMsg(constants.SCAN_GET_FILE_INFO_FAIL_KEY), scanFile.path, err.Error())
			} else {
				fileSize, err := p.sizeProvider.Size(scanFile.path, fileInfo)
				if err != nil {
					fmt.Printf(locales.GetMsg(constants.SCAN_GET_FILE_SIZE_FAIL_KEY), scanFile.path, err.Error())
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
