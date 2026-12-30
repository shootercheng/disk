package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shootercheng/disk/v3/internal/llm"
	"github.com/shootercheng/disk/v3/internal/safety"
	"github.com/shootercheng/disk/v3/internal/store"
	"github.com/shootercheng/disk/v3/internal/ws"
)

const csrfHeaderName = "X-Disk-Web-Token"

// Options configures the HTTP server.
type Options struct {
	Lang         string
	LLMEnabled   bool
	LLMModel     string
	LoopbackOnly bool
	StaticFS     fs.FS
}

// Server serves the REST API, WebSocket scan stream, and embedded desktop web frontend.
type Server struct {
	opts      Options
	scan      *store.ScanStore
	cache     *store.ExplainCache
	explainer *llm.Explainer
	scanMgr   *scanManager
	csrfToken string
	deleteMu  sync.Mutex
	handler   http.Handler
}

// New constructs a configured Server instance.
func New(opts Options, scanStore *store.ScanStore, cache *store.ExplainCache, explainer *llm.Explainer) (*Server, error) {
	token, err := generateToken()
	if err != nil {
		return nil, err
	}
	s := &Server{
		opts:      opts,
		scan:      scanStore,
		cache:     cache,
		explainer: explainer,
		scanMgr:   newScanManager(scanStore, opts.Lang),
		csrfToken: token,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("GET /api/items", s.handleItems)
	mux.HandleFunc("GET /api/folder-contents", s.handleFolderContents)
	mux.HandleFunc("POST /api/explain", s.handleExplain)
	mux.HandleFunc("POST /api/delete/preview", s.handleDeletePreview)
	mux.HandleFunc("POST /api/delete", s.handleDelete)

	// Live scan & WebSocket endpoints.
	mux.HandleFunc("POST /api/scan/start", s.handleScanStart)
	mux.HandleFunc("POST /api/scan/cancel", s.handleScanCancel)
	mux.HandleFunc("GET /api/scan/status", s.handleScanStatus)
	mux.HandleFunc("GET /api/ws/scan", s.handleScanWS)

	if opts.StaticFS != nil {
		mux.Handle("/", http.FileServer(http.FS(opts.StaticFS)))
	}

	s.handler = s.securityMiddleware(mux)
	return s, nil
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")

		if s.opts.LoopbackOnly {
			if !isLoopbackHost(r.Host) {
				writeJSONError(w, http.StatusForbidden, "forbidden host")
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" {
				if u, err := url.Parse(origin); err != nil || !isLoopbackHost(u.Host) {
					writeJSONError(w, http.StatusForbidden, "forbidden origin")
					return
				}
			}
		}

		if r.Method == http.MethodPost {
			token := r.Header.Get(csrfHeaderName)
			if subtle.ConstantTimeCompare([]byte(token), []byte(s.csrfToken)) != 1 {
				writeJSONError(w, http.StatusForbidden, "invalid or missing CSRF token")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"scanPath":     s.scan.ScanPath(),
		"scanLoaded":   s.scan.ScanLoaded(),
		"advicePath":   s.scan.AdvicePath(),
		"adviceLoaded": s.scan.AdviceLoaded(),
		"llmEnabled":   s.opts.LLMEnabled,
		"llmModel":     s.opts.LLMModel,
		"lang":         s.opts.Lang,
		"csrfToken":    s.csrfToken,
	})
}

func (s *Server) handleScanStart(w http.ResponseWriter, r *http.Request) {
	var req ScanRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	status, err := s.scanMgr.startScan(req)
	if err != nil {
		if errors.Is(err, ErrScanAlreadyRunning) {
			writeJSONError(w, http.StatusConflict, err.Error())
			return
		}
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, status)
}

func (s *Server) handleScanCancel(w http.ResponseWriter, r *http.Request) {
	cancelled := s.scanMgr.cancelScan()
	writeJSON(w, http.StatusOK, map[string]any{
		"cancelled": cancelled,
		"status":    s.scanMgr.getStatus(),
	})
}

func (s *Server) handleScanStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.scanMgr.getStatus())
}

func (s *Server) handleScanWS(w http.ResponseWriter, r *http.Request) {
	conn, err := ws.Upgrade(w, r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "websocket upgrade failed: "+err.Error())
		return
	}
	s.scanMgr.addSubscriber(conn)
	defer s.scanMgr.removeSubscriber(conn)

	// Keep-alive ping loop until client disconnects.
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := conn.WritePing(); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	defer close(done)

	for {
		if _, err := conn.ReadText(); err != nil {
			return
		}
	}
}

func (s *Server) handleItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, stats := s.scan.List(store.QueryFilter{
		Type:   q.Get("type"),
		Status: q.Get("status"),
		Action: q.Get("action"),
		Risk:   q.Get("risk"),
		Query:  q.Get("q"),
		Sort:   q.Get("sort"),
		Order:  q.Get("order"),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      items,
		"stats":      stats,
		"scanLoaded": s.scan.ScanLoaded(),
	})
}

func (s *Server) handleFolderContents(w http.ResponseWriter, r *http.Request) {
	targetPath := r.URL.Query().Get("path")
	if targetPath == "" {
		writeJSONError(w, http.StatusBadRequest, "path is required")
		return
	}
	item, ok := s.scan.Get(targetPath)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "path not found in scan.txt")
		return
	}
	if item.Type != safety.TypeFolder {
		writeJSONError(w, http.StatusBadRequest, "path is not a folder")
		return
	}
	info, err := os.Lstat(item.Path)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSONError(w, http.StatusNotFound, "folder no longer exists on disk")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		writeJSONError(w, http.StatusBadRequest, "refusing to inspect symlink")
		return
	}
	contents, err := safety.ListFolderContents(item.Path, safety.DefaultFolderListLimit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, contents)
}

type explainRequest struct {
	Path  string `json:"path"`
	Force bool   `json:"force"`
}

func (s *Server) handleExplain(w http.ResponseWriter, r *http.Request) {
	var req explainRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	item, ok := s.scan.Get(req.Path)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "path not found in scan.txt")
		return
	}

	if !req.Force {
		if cached, hit := s.cache.Get(item.Path); hit {
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}

	if !s.opts.LLMEnabled || s.explainer == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "LLM is not configured; set LLM_BASE_URL (and optional LLM_API_KEY / LLM_MODEL) before starting disk-web")
		return
	}

	exp, err := s.explainer.Explain(r.Context(), item)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.cache.Set(exp)
	writeJSON(w, http.StatusOK, exp)
}

type pathsRequest struct {
	Paths []string `json:"paths"`
}

type previewItem struct {
	Path           string                 `json:"path"`
	Name           string                 `json:"name"`
	Type           string                 `json:"type"`
	SizeText       string                 `json:"sizeText"`
	SizeBytes      int64                  `json:"sizeBytes"`
	Action         string                 `json:"action"`
	Risk           string                 `json:"risk"`
	Reason         string                 `json:"reason"`
	Status         string                 `json:"status"` // ready | missing | non_empty | protected | symlink | already_deleted | error
	StatusMessage  string                 `json:"statusMessage"`
	HighRisk       bool                   `json:"highRisk"`
	ChildrenCount  int                    `json:"childrenCount,omitempty"`
	FolderContents *safety.FolderContents `json:"folderContents,omitempty"`
}

type previewSummary struct {
	Total           int    `json:"total"`
	FileCount       int    `json:"fileCount"`
	FolderCount     int    `json:"folderCount"`
	ReadyCount      int    `json:"readyCount"`
	MissingCount    int    `json:"missingCount"`
	NonEmptyCount   int    `json:"nonEmptyCount"`
	ProtectedCount  int    `json:"protectedCount"`
	BlockedCount    int    `json:"blockedCount"`
	HighRiskCount   int    `json:"highRiskCount"`
	ReclaimBytes    int64  `json:"reclaimBytes"`
	ReclaimSizeText string `json:"reclaimSizeText"`
}

func (s *Server) handleDeletePreview(w http.ResponseWriter, r *http.Request) {
	var req pathsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	selected := s.resolveOrderedItems(req.Paths)
	ordered := make([]previewItem, 0, len(selected))
	readyFiles := make([]store.Item, 0, len(selected))
	var summary previewSummary

	for _, it := range selected {
		summary.Total++
		if it.Type == safety.TypeFile {
			summary.FileCount++
		} else {
			summary.FolderCount++
		}

		pi := previewItem{
			Path:      it.Path,
			Name:      it.Name,
			Type:      it.Type,
			SizeText:  it.SizeText,
			SizeBytes: it.SizeBytes,
			Action:    it.Action,
			Risk:      it.Risk,
			Reason:    it.Reason,
			HighRisk:  it.Action == "keep" || it.Risk == "high" || it.Protected,
		}
		if pi.HighRisk {
			summary.HighRiskCount++
		}

		if it.Deleted {
			pi.Status = "already_deleted"
			pi.StatusMessage = msg(s.opts.Lang, "已在 scan.txt 标记删除", "Already marked deleted in scan.txt")
			summary.BlockedCount++
			ordered = append(ordered, pi)
			continue
		}

		insp := safety.InspectPath(it.Path, it.Type, s.opts.Lang)
		switch {
		case insp.IsProtected:
			pi.Status = "protected"
			pi.StatusMessage = insp.ProtectedReason
			summary.ProtectedCount++
			summary.BlockedCount++
		case insp.Error != "":
			pi.Status = "error"
			pi.StatusMessage = insp.Error
			summary.BlockedCount++
		case !insp.Exists:
			pi.Status = "missing"
			pi.StatusMessage = msg(s.opts.Lang, "文件已不存在，执行时将直接标记为 {deleted}", "No longer exists on disk; will be marked {deleted}")
			summary.MissingCount++
		case insp.IsSymlink:
			pi.Status = "symlink"
			pi.StatusMessage = msg(s.opts.Lang, "符号链接已拦截，不支持删除", "Symlink blocked for safety")
			summary.BlockedCount++
		case it.Type == safety.TypeFolder && !insp.IsEmpty:
			pi.Status = "non_empty"
			pi.StatusMessage = msg(s.opts.Lang, "文件夹不为空，请先删除内部文件", "Folder is not empty; delete files inside first")
			pi.ChildrenCount = insp.ChildrenCount
			pi.FolderContents = insp.FolderContents
			summary.NonEmptyCount++
			summary.BlockedCount++
		default:
			pi.Status = "ready"
			pi.StatusMessage = msg(s.opts.Lang, "可安全删除", "Ready to delete")
			summary.ReadyCount++
			if it.Type == safety.TypeFile {
				readyFiles = append(readyFiles, it)
			}
		}

		ordered = append(ordered, pi)
	}

	summary.ReclaimBytes = store.ReclaimBytes(readyFiles)
	summary.ReclaimSizeText = safety.FormatSize(summary.ReclaimBytes)

	writeJSON(w, http.StatusOK, map[string]any{
		"orderedItems": ordered,
		"summary":      summary,
	})
}

type deleteRequest struct {
	Paths           []string `json:"paths"`
	ConfirmHighRisk bool     `json:"confirmHighRisk"`
}

type deleteResultItem struct {
	Path    string `json:"path"`
	Type    string `json:"type"`
	Status  string `json:"status"` // deleted | marked_missing | skipped | failed
	Message string `json:"message"`
}

type deleteSummary struct {
	Deleted       int `json:"deleted"`
	MarkedMissing int `json:"markedMissing"`
	Skipped       int `json:"skipped"`
	Failed        int `json:"failed"`
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req deleteRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	s.deleteMu.Lock()
	defer s.deleteMu.Unlock()

	selected := s.resolveOrderedItems(req.Paths)
	hasHighRisk := false
	for _, it := range selected {
		if !it.Deleted && !it.Protected && (it.Action == "keep" || it.Risk == "high") {
			hasHighRisk = true
			break
		}
	}
	if hasHighRisk && !req.ConfirmHighRisk {
		writeJSONError(w, http.StatusBadRequest, msg(s.opts.Lang, "包含高风险或建议保留项，请先勾选高风险确认", "Selection contains high-risk or keep items; confirmHighRisk is required"))
		return
	}

	results := make([]deleteResultItem, 0, len(selected))
	toMarkDeleted := make([]string, 0, len(selected))
	var summary deleteSummary

	for _, it := range selected {
		if it.Deleted {
			summary.Skipped++
			results = append(results, deleteResultItem{
				Path:    it.Path,
				Type:    it.Type,
				Status:  "skipped",
				Message: msg(s.opts.Lang, "已标记删除，跳过", "Already marked deleted"),
			})
			continue
		}

		insp := safety.InspectPath(it.Path, it.Type, s.opts.Lang)
		if insp.IsProtected {
			summary.Skipped++
			results = append(results, deleteResultItem{
				Path:    it.Path,
				Type:    it.Type,
				Status:  "skipped",
				Message: insp.ProtectedReason,
			})
			continue
		}
		if insp.Error != "" {
			summary.Failed++
			results = append(results, deleteResultItem{
				Path:    it.Path,
				Type:    it.Type,
				Status:  "failed",
				Message: insp.Error,
			})
			continue
		}
		if !insp.Exists {
			summary.MarkedMissing++
			toMarkDeleted = append(toMarkDeleted, it.Path)
			results = append(results, deleteResultItem{
				Path:    it.Path,
				Type:    it.Type,
				Status:  "marked_missing",
				Message: msg(s.opts.Lang, "路径已不存在，已标记为 {deleted}", "Path no longer exists; marked {deleted}"),
			})
			continue
		}
		if insp.IsSymlink {
			summary.Skipped++
			results = append(results, deleteResultItem{
				Path:    it.Path,
				Type:    it.Type,
				Status:  "skipped",
				Message: msg(s.opts.Lang, "符号链接已拦截", "Symlink blocked for safety"),
			})
			continue
		}
		if it.Type == safety.TypeFolder && !insp.IsEmpty {
			summary.Skipped++
			results = append(results, deleteResultItem{
				Path:    it.Path,
				Type:    it.Type,
				Status:  "skipped",
				Message: msg(s.opts.Lang, "文件夹不为空，已跳过（请先删除内部文件）", "Folder is not empty; skipped"),
			})
			continue
		}

		if err := os.Remove(it.Path); err != nil {
			summary.Failed++
			results = append(results, deleteResultItem{
				Path:    it.Path,
				Type:    it.Type,
				Status:  "failed",
				Message: err.Error(),
			})
			continue
		}

		summary.Deleted++
		toMarkDeleted = append(toMarkDeleted, it.Path)
		results = append(results, deleteResultItem{
			Path:    it.Path,
			Type:    it.Type,
			Status:  "deleted",
			Message: msg(s.opts.Lang, "删除成功", "Deleted successfully"),
		})
	}

	var writebackErr string
	if err := s.scan.MarkDeleted(toMarkDeleted); err != nil {
		writebackErr = err.Error()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"results":      results,
		"summary":      summary,
		"writebackErr": writebackErr,
	})
}

// resolveOrderedItems deduplicates request paths against scan.txt whitelist
// and orders all Files before Folders (deepest folder path first so nested empty dirs clear cleanly).
func (s *Server) resolveOrderedItems(paths []string) []store.Item {
	seen := make(map[string]struct{}, len(paths))
	files := make([]store.Item, 0, len(paths))
	folders := make([]store.Item, 0)

	for _, p := range paths {
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		it, ok := s.scan.Get(p)
		if !ok {
			continue
		}
		if it.Type == safety.TypeFile {
			files = append(files, it)
		} else {
			folders = append(folders, it)
		}
	}

	sort.SliceStable(folders, func(i, j int) bool {
		return len(folders[i].Path) > len(folders[j].Path)
	})
	return append(files, folders...)
}

func isLoopbackHost(hostPort string) bool {
	host := hostPort
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("unexpected trailing data")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func msg(lang, zh, en string) string {
	if lang == "en" {
		return en
	}
	return zh
}
