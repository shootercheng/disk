package scan

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/shootercheng/disk/v3/internal/usage"
	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
	"github.com/shootercheng/disk/v3/pkg/system"
)

// ScanEvent represents a streaming scan output item or warning log.
type ScanEvent struct {
	Type  string     `json:"type"` // entry | log
	Level string     `json:"level,omitempty"`
	Line  string     `json:"line,omitempty"`
	Entry *ScanEntry `json:"entry,omitempty"`
}

type Scanner struct {
	thresholdByte int64
	outPutFile    *os.File
	collect       bool
	entries       []*ScanEntry
	sizeProvider  usage.SizeProvider

	ctx      context.Context
	silent   bool
	callback func(ScanEvent)
	cbMu     sync.Mutex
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

// SetContext attaches an optional cancellation context to the scanner.
func (s *Scanner) SetContext(ctx context.Context) {
	s.ctx = ctx
}

// SetSilent disables direct stdout printing when consumers receive events via callback.
func (s *Scanner) SetSilent(silent bool) {
	s.silent = silent
}

// SetOutputCallback registers an optional callback invoked for each matched entry and warning log.
func (s *Scanner) SetOutputCallback(fn func(ScanEvent)) {
	s.cbMu.Lock()
	defer s.cbMu.Unlock()
	s.callback = fn
}

func (s *Scanner) isCancelled() bool {
	return s.ctx != nil && s.ctx.Err() != nil
}

func (s *Scanner) emitLog(level, msg string) {
	if !s.silent {
		fmt.Print(msg)
	}
	s.cbMu.Lock()
	cb := s.callback
	s.cbMu.Unlock()
	if cb != nil {
		cb(ScanEvent{
			Type:  "log",
			Level: level,
			Line:  strings.TrimRight(msg, "\r\n"),
		})
	}
}

func (s *Scanner) ScanInputPath(path string) int64 {
	size := s.ScanFileByPath(path)
	if s.isCancelled() {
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

func (s *Scanner) ScanFileByPath(path string) int64 {
	if s.isCancelled() {
		return 0
	}
	res, err := os.ReadDir(path)
	if err != nil {
		s.emitLog("warn", fmt.Sprintf(locales.GetMsg(constants.SCAN_READ_FOLDER_FAIL_KEY), path, err.Error()))
		return 0
	}

	var fileSumSize int64 = 0
	for _, file := range res {
		if s.isCancelled() {
			break
		}
		if file.Type()&os.ModeSymlink != 0 {
			continue
		}
		if file.IsDir() {
			currenDirPath := path + system.FileSeparator + file.Name()
			dirSize := s.ScanFileByPath(currenDirPath)
			if !s.isCancelled() && dirSize >= s.thresholdByte {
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
			s.emitLog("warn", fmt.Sprintf(locales.GetMsg(constants.SCAN_GET_FILE_INFO_FAIL_KEY), filePath, err.Error()))
		} else {
			fileSize, err := s.sizeProvider.Size(filePath, fileInfo)
			if err != nil {
				s.emitLog("warn", fmt.Sprintf(locales.GetMsg(constants.SCAN_GET_FILE_SIZE_FAIL_KEY), filePath, err.Error()))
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
			s.emitLog("error", fmt.Sprintf(locales.GetMsg(constants.SCAN_WRITE_PATH_FAIL_KEY), content))
		}
	}
}

func (s *Scanner) RecordOverThresHoldFile(scanEntry *ScanEntry) {
	humanSize := ConvertUnit(scanEntry.SizeBytes)
	scanEntry.SizeHuman = humanSize
	content := fmt.Sprintf("[%s]:%s,%s\n", scanEntry.Type, scanEntry.Path, humanSize)
	if !s.silent {
		fmt.Print(content)
	}
	s.writeThresholdPathInfo(content)
	if s.collect {
		s.entries = append(s.entries, scanEntry)
	}
	s.cbMu.Lock()
	cb := s.callback
	s.cbMu.Unlock()
	if cb != nil {
		copied := *scanEntry
		cb(ScanEvent{
			Type:  "entry",
			Line:  strings.TrimRight(content, "\n"),
			Entry: &copied,
		})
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
