package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shootercheng/disk/v3/internal/scan"
	"github.com/shootercheng/disk/v3/internal/store"
	"github.com/shootercheng/disk/v3/internal/usage"
	"github.com/shootercheng/disk/v3/internal/ws"
	"github.com/shootercheng/disk/v3/pkg/system"
)

// ErrScanAlreadyRunning is returned when starting a scan while another scan is active.
var ErrScanAlreadyRunning = errors.New("scan task is already running")

// ScanRequest defines the parameters for a UI-triggered disk scan.
type ScanRequest struct {
	RootPath       string `json:"rootPath"`
	ThresholdBytes int64  `json:"thresholdBytes"`
	Parallelism    int    `json:"parallelism"`
	UsageType      string `json:"usageType"`
	OutputPath     string `json:"outputPath"`
}

// ScanStatus reports the current or most recent scan state.
type ScanStatus struct {
	Status         string `json:"status"` // idle | running | completed | cancelled | failed
	RootPath       string `json:"rootPath,omitempty"`
	OutputPath     string `json:"outputPath,omitempty"`
	ThresholdBytes int64  `json:"thresholdBytes,omitempty"`
	Parallelism    int    `json:"parallelism,omitempty"`
	UsageType      string `json:"usageType,omitempty"`
	MatchedCount   int    `json:"matchedCount"`
	TotalBytes     int64  `json:"totalBytes"`
	DurationMs     int64  `json:"durationMs"`
	Error          string `json:"error,omitempty"`
	StartedAt      string `json:"startedAt,omitempty"`
}

type wsMessage struct {
	Type           string `json:"type"` // started | entry | log | done | status
	Level          string `json:"level,omitempty"`
	Line           string `json:"line,omitempty"`
	Message        string `json:"message,omitempty"`
	ItemType       string `json:"itemType,omitempty"`
	Path           string `json:"path,omitempty"`
	SizeBytes      int64  `json:"sizeBytes,omitempty"`
	SizeHuman      string `json:"sizeHuman,omitempty"`
	MatchedCount   int    `json:"matchedCount,omitempty"`
	TotalBytes     int64  `json:"totalBytes,omitempty"`
	DurationMs     int64  `json:"durationMs,omitempty"`
	Status         string `json:"status,omitempty"`
	RootPath       string `json:"rootPath,omitempty"`
	OutputPath     string `json:"outputPath,omitempty"`
	ThresholdBytes int64  `json:"thresholdBytes,omitempty"`
	Parallelism    int    `json:"parallelism,omitempty"`
	UsageType      string `json:"usageType,omitempty"`
	ScanPath       string `json:"scanPath,omitempty"`
	Error          string `json:"error,omitempty"`
	Timestamp      string `json:"ts,omitempty"`
}

type scanManager struct {
	store  *store.ScanStore
	lang   string
	mu     sync.Mutex
	status ScanStatus
	cancel context.CancelFunc

	subsMu sync.Mutex
	subs   map[*ws.Conn]struct{}
}

func newScanManager(s *store.ScanStore, lang string) *scanManager {
	return &scanManager{
		store:  s,
		lang:   lang,
		status: ScanStatus{Status: "idle"},
		subs:   make(map[*ws.Conn]struct{}),
	}
}

func (m *scanManager) addSubscriber(conn *ws.Conn) {
	m.subsMu.Lock()
	m.subs[conn] = struct{}{}
	m.subsMu.Unlock()

	st := m.getStatus()
	payload, err := json.Marshal(wsMessage{
		Type:           "status",
		Status:         st.Status,
		RootPath:       st.RootPath,
		OutputPath:     st.OutputPath,
		ThresholdBytes: st.ThresholdBytes,
		Parallelism:    st.Parallelism,
		UsageType:      st.UsageType,
		MatchedCount:   st.MatchedCount,
		TotalBytes:     st.TotalBytes,
		DurationMs:     st.DurationMs,
		Error:          st.Error,
		Timestamp:      time.Now().Format(time.RFC3339),
	})
	if err == nil {
		_ = conn.WriteText(payload)
	}
}

func (m *scanManager) removeSubscriber(conn *ws.Conn) {
	m.subsMu.Lock()
	delete(m.subs, conn)
	m.subsMu.Unlock()
	_ = conn.Close()
}

func (m *scanManager) broadcast(msg wsMessage) {
	if msg.Timestamp == "" {
		msg.Timestamp = time.Now().Format(time.RFC3339)
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return
	}

	m.subsMu.Lock()
	conns := make([]*ws.Conn, 0, len(m.subs))
	for c := range m.subs {
		conns = append(conns, c)
	}
	m.subsMu.Unlock()

	var dead []*ws.Conn
	for _, c := range conns {
		if err := c.WriteText(payload); err != nil {
			dead = append(dead, c)
		}
	}
	if len(dead) > 0 {
		m.subsMu.Lock()
		for _, c := range dead {
			delete(m.subs, c)
			_ = c.Close()
		}
		m.subsMu.Unlock()
	}
}

func (m *scanManager) getStatus() ScanStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *scanManager) cancelScan() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.Status != "running" || m.cancel == nil {
		return false
	}
	m.cancel()
	return true
}

func (m *scanManager) startScan(req ScanRequest) (ScanStatus, error) {
	rootPath := strings.TrimSpace(req.RootPath)
	if rootPath == "" {
		return ScanStatus{}, errors.New(msg(m.lang, "请输入要扫描的目录路径", "rootPath is required"))
	}
	rootPath = strings.TrimSuffix(rootPath, system.FileSeparator)
	if rootPath == "" {
		rootPath = system.FileSeparator
	}

	info, err := os.Stat(rootPath)
	if err != nil {
		return ScanStatus{}, fmt.Errorf(msg(m.lang, "无法访问目录 %s：%v", "cannot access %s: %v"), rootPath, err)
	}
	if !info.IsDir() {
		return ScanStatus{}, errors.New(msg(m.lang, "输入路径不是目录", "rootPath must be a directory"))
	}

	threshold := req.ThresholdBytes
	if threshold <= 0 {
		threshold = 100 * 1024 * 1024 // default 100MB for web UI
	}
	parallelism := req.Parallelism
	if parallelism < 1 {
		parallelism = 1
	}
	usageType := strings.ToLower(strings.TrimSpace(req.UsageType))
	if usageType == "" {
		usageType = "logical"
	}
	var sizeProvider usage.SizeProvider
	switch usageType {
	case "logical":
		sizeProvider = new(usage.LogicalUsage)
	case "physical":
		sizeProvider = new(usage.PhysicalUsage)
	default:
		return ScanStatus{}, errors.New(msg(m.lang, "usageType 仅支持 logical 或 physical", "usageType only supports logical or physical"))
	}

	outputPath := strings.TrimSpace(req.OutputPath)
	if outputPath == "" {
		outputPath = m.store.ScanPath()
	}
	if outputPath == "" {
		outputPath = "scan.txt"
	}
	if outStat, err := os.Stat(outputPath); err == nil && outStat.IsDir() {
		outputPath = filepath.Join(outputPath, "scan.txt")
	}

	m.mu.Lock()
	if m.status.Status == "running" {
		m.mu.Unlock()
		return ScanStatus{}, ErrScanAlreadyRunning
	}

	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	m.cancel = cancel
	m.status = ScanStatus{
		Status:         "running",
		RootPath:       rootPath,
		OutputPath:     outputPath,
		ThresholdBytes: threshold,
		Parallelism:    parallelism,
		UsageType:      usageType,
		StartedAt:      now.Format(time.RFC3339),
	}
	snapshot := m.status
	m.mu.Unlock()

	go m.runScan(ctx, snapshot, sizeProvider, now)
	return snapshot, nil
}

func (m *scanManager) runScan(ctx context.Context, st ScanStatus, sizeProvider usage.SizeProvider, startTime time.Time) {
	defer func() {
		m.mu.Lock()
		if m.cancel != nil {
			m.cancel = nil
		}
		m.mu.Unlock()
	}()

	m.broadcast(wsMessage{
		Type:           "started",
		Status:         "running",
		RootPath:       st.RootPath,
		OutputPath:     st.OutputPath,
		ThresholdBytes: st.ThresholdBytes,
		Parallelism:    st.Parallelism,
		UsageType:      st.UsageType,
		Message:        fmt.Sprintf(msg(m.lang, "开始扫描：%s (阈值 %d B，并发 %d)", "Scanning: %s (threshold %d B, workers %d)"), st.RootPath, st.ThresholdBytes, st.Parallelism),
	})

	if dir := filepath.Dir(st.OutputPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			m.finishFailed(startTime, 0, 0, fmt.Errorf("create output directory: %w", err))
			return
		}
	}

	outFile, err := os.OpenFile(st.OutputPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		m.finishFailed(startTime, 0, 0, fmt.Errorf("open output file %s: %w", st.OutputPath, err))
		return
	}

	var countMu sync.Mutex
	matchedCount := 0

	scanner := scan.NewScanner(st.ThresholdBytes, outFile, sizeProvider)
	scanner.SetContext(ctx)
	scanner.SetSilent(true)
	scanner.SetOutputCallback(func(ev scan.ScanEvent) {
		switch ev.Type {
		case "entry":
			if ev.Entry == nil {
				return
			}
			countMu.Lock()
			matchedCount++
			current := matchedCount
			countMu.Unlock()

			m.mu.Lock()
			m.status.MatchedCount = current
			m.mu.Unlock()

			m.broadcast(wsMessage{
				Type:         "entry",
				Line:         ev.Line,
				ItemType:     ev.Entry.Type,
				Path:         ev.Entry.Path,
				SizeBytes:    ev.Entry.SizeBytes,
				SizeHuman:    ev.Entry.SizeHuman,
				MatchedCount: current,
			})
		case "log":
			m.broadcast(wsMessage{
				Type:    "log",
				Level:   ev.Level,
				Message: ev.Line,
			})
		}
	})

	var totalBytes int64
	if st.Parallelism == 1 {
		totalBytes = scanner.ScanInputPath(st.RootPath)
	} else {
		ps := scan.NewParallelScanner(st.Parallelism, scanner)
		res := ps.Scan(st.RootPath)
		if res != nil {
			totalBytes = res.GetSize()
		}
	}
	_ = outFile.Sync()
	_ = outFile.Close()

	durationMs := time.Since(startTime).Milliseconds()
	finalStatus := "completed"
	if ctx.Err() != nil {
		finalStatus = "cancelled"
	}

	reloadErr := m.store.Reload(st.OutputPath, m.store.AdvicePath())
	var errText string
	if reloadErr != nil {
		errText = reloadErr.Error()
		finalStatus = "failed"
	}

	countMu.Lock()
	finalCount := matchedCount
	countMu.Unlock()

	m.mu.Lock()
	m.status.Status = finalStatus
	m.status.MatchedCount = finalCount
	m.status.TotalBytes = totalBytes
	m.status.DurationMs = durationMs
	m.status.Error = errText
	m.mu.Unlock()

	m.broadcast(wsMessage{
		Type:         "done",
		Status:       finalStatus,
		MatchedCount: finalCount,
		TotalBytes:   totalBytes,
		DurationMs:   durationMs,
		ScanPath:     st.OutputPath,
		Error:        errText,
	})
}

func (m *scanManager) finishFailed(startTime time.Time, matched int, total int64, err error) {
	durationMs := time.Since(startTime).Milliseconds()
	errText := err.Error()
	m.mu.Lock()
	m.status.Status = "failed"
	m.status.MatchedCount = matched
	m.status.TotalBytes = total
	m.status.DurationMs = durationMs
	m.status.Error = errText
	m.mu.Unlock()

	m.broadcast(wsMessage{
		Type:         "done",
		Status:       "failed",
		MatchedCount: matched,
		TotalBytes:   total,
		DurationMs:   durationMs,
		Error:        errText,
	})
}
