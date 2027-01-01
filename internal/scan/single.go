package scan

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/shootercheng/disk/v3/internal/usage"
	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
	"github.com/shootercheng/disk/v3/pkg/system"
)

type Scanner struct {
	thresholdByte int64
	outPutFile    *os.File
	collect       bool
	entries       []*ScanEntry
	sizeProvider  usage.SizeProvider
	ctx           context.Context
	maxEntries    int
	truncated     bool
}

func NewScanner(thresholdByte int64, outPutFile *os.File, u usage.SizeProvider) *Scanner {
	if u == nil {
		u = new(usage.LogicalUsage)
	}
	return &Scanner{
		thresholdByte: thresholdByte,
		outPutFile:    outPutFile,
		sizeProvider:  u,
	}
}

func (s *Scanner) ScanInputPath(path string) int64 {
	size := s.ScanFileByPath(path)
	if s.cancelled() {
		return size
	}
	if size >= s.thresholdByte {
		entry := &ScanEntry{
			Type:      constants.FILE_DIR,
			Path:      path,
			SizeBytes: size,
		}
		s.RecordOverThresHoldFile(entry)
	}
	return size
}

func (s *Scanner) cancelled() bool { return s.ctx != nil && s.ctx.Err() != nil }

func (s *Scanner) ScanFileByPath(path string) int64 {
	if s.cancelled() {
		return 0
	}
	res, err := os.ReadDir(path)
	if err != nil {
		fmt.Printf(locales.GetMsg(constants.SCAN_READ_FOLDER_FAIL_KEY), path, err.Error())
		return 0
	}

	var fileSumSize int64 = 0
	for _, file := range res {
		if s.cancelled() {
			break
		}
		if file.Type()&os.ModeSymlink != 0 {
			continue
		}
		if file.IsDir() {
			currenDirPath := path + system.FileSeparator + file.Name()
			dirSize := s.ScanFileByPath(currenDirPath)
			if s.cancelled() {
				break
			}
			if dirSize >= s.thresholdByte {
				entry := &ScanEntry{
					Type:      constants.FILE_DIR,
					Path:      currenDirPath,
					SizeBytes: dirSize,
				}
				s.RecordOverThresHoldFile(entry)
			}
			fileSumSize += dirSize
			continue
		}
		filePath := path + system.FileSeparator + file.Name()
		fileInfo, err := file.Info()
		if err != nil {
			fmt.Printf(locales.GetMsg(constants.SCAN_GET_FILE_INFO_FAIL_KEY), filePath, err.Error())
		} else {
			fileSize, err := s.sizeProvider.Size(filePath, fileInfo)
			if err != nil {
				fmt.Printf(locales.GetMsg(constants.SCAN_GET_FILE_SIZE_FAIL_KEY), filePath, err.Error())
			}
			fileSumSize += fileSize
			if fileSize >= s.thresholdByte {
				entry := &ScanEntry{
					Type:      constants.FILE,
					Path:      filePath,
					SizeBytes: fileSize,
				}
				s.RecordOverThresHoldFile(entry)
			}
		}
	}
	return fileSumSize
}

func (s *Scanner) writeThresholdPathInfo(content string) {
	if s.outPutFile != nil {
		_, err := s.outPutFile.WriteString(content)
		if err != nil {
			fmt.Printf(locales.GetMsg(constants.SCAN_WRITE_PATH_FAIL_KEY), content)
		}
	}
}

func (s *Scanner) RecordOverThresHoldFile(scanEntry *ScanEntry) {
	if s.collect && s.maxEntries > 0 && len(s.entries) >= s.maxEntries {
		s.truncated = true
		return
	}
	humanSize := ConvertUnit(scanEntry.SizeBytes)
	scanEntry.SizeHuman = humanSize
	content := fmt.Sprintf("[%s]:%s,%s\n", scanEntry.Type, scanEntry.Path, humanSize)
	fmt.Print(content)
	s.writeThresholdPathInfo(content)
	if s.collect {
		s.entries = append(s.entries, scanEntry)
	}
}

func ConvertUnit(inputSize int64) string {
	if inputSize < constants.KB_CAP {
		return strconv.FormatInt(inputSize, 10) + "B"
	}
	if inputSize < constants.MB_CAP {
		return DivConversion(inputSize, constants.KB_CAP, "KB")
	}
	if inputSize < constants.GB_CAP {
		return DivConversion(inputSize, constants.MB_CAP, "MB")
	}
	return DivConversion(inputSize, constants.GB_CAP, "GB")
}

func DivConversion(inputSize int64, unitSize int64, unitStr string) string {
	if inputSize%unitSize == 0 {
		return strconv.FormatInt(inputSize/unitSize, 10) + unitStr
	} else {
		result := float64(inputSize) / float64(unitSize)
		format := fmt.Sprintf("%.2f", result)
		trimStr := strings.TrimRight(format, "0")
		// 10. => 10 + GB
		cutStr, _ := strings.CutSuffix(trimStr, ".")
		return cutStr + unitStr
	}
}

type ScanEntry struct {
	Type      string `json:"type"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
}

func ScanEntries(rootPath string, thresholdByte int64) ([]*ScanEntry, int64) {
	s := NewScanner(thresholdByte, nil, &usage.LogicalUsage{})
	s.collect = true
	total := s.ScanInputPath(rootPath)
	return s.entries, total
}

// ScanEntriesContext collects up to maxEntries matching entries while still
// computing the full total. Cancellation returns an error, never partial success.
// A filesystem operation already in progress cannot be interrupted by the context.
func ScanEntriesContext(ctx context.Context, rootPath string, thresholdByte int64, maxEntries int) ([]*ScanEntry, int64, bool, error) {
	s := NewScanner(thresholdByte, nil, &usage.LogicalUsage{})
	s.collect = true
	s.ctx = ctx
	s.maxEntries = maxEntries
	total := s.ScanInputPath(rootPath)
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	return s.entries, total, s.truncated, nil
}
