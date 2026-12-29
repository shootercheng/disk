package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/shootercheng/disk/v3/internal/safety"
)

const (
	DeleteFlag = "{deleted}"
)

// Advice mirrors the JSON structure produced by shootercheng/disk/v3 advisor.
type Advice struct {
	Path   string `json:"path"`
	Action string `json:"action"` // delete | keep | review
	Risk   string `json:"risk"`   // low | medium | high
	Reason string `json:"reason"`
	ID     string `json:"id"`
}

// Item is the unified view model returned by /api/items.
type Item struct {
	LineIndex       int    `json:"lineIndex"`
	Type            string `json:"type"` // File | Folder
	Name            string `json:"name"`
	Path            string `json:"path"`
	SizeText        string `json:"sizeText"`
	SizeBytes       int64  `json:"sizeBytes"`
	Deleted         bool   `json:"deleted"`
	Protected       bool   `json:"protected"`
	ProtectedReason string `json:"protectedReason,omitempty"`
	HasAdvice       bool   `json:"hasAdvice"`
	Action          string `json:"action"` // delete | review | keep | ""
	Risk            string `json:"risk"`   // low | medium | high | ""
	Reason          string `json:"reason"`
	AdviceID        string `json:"adviceId,omitempty"`
}

// Stats aggregates overview counters for the UI summary bar.
type Stats struct {
	Total        int `json:"total"`
	Pending      int `json:"pending"`
	Deleted      int `json:"deleted"`
	DeleteAdvice int `json:"deleteAdvice"`
	Protected    int `json:"protected"`
	Files        int `json:"files"`
	Folders      int `json:"folders"`
}

// QueryFilter controls list filtering and sorting.
type QueryFilter struct {
	Type   string
	Status string
	Action string
	Risk   string
	Query  string
	Sort   string
	Order  string
}

// ScanStore manages scan.txt parsing, whitelist lookups, and atomic {deleted} writeback.
type ScanStore struct {
	mu           sync.RWMutex
	scanPath     string
	scanLoaded   bool
	rawLines     []string
	items        []Item
	byPath       map[string]int // path -> index in items
	adviceLoaded bool
	advicePath   string
	lang         string
}

// NewEmptyScanStore constructs an empty store so disk-web can start before scan.txt exists.
func NewEmptyScanStore(scanPath, advicePath, lang string) *ScanStore {
	return &ScanStore{
		scanPath:   scanPath,
		scanLoaded: false,
		rawLines:   []string{},
		items:      []Item{},
		byPath:     make(map[string]int),
		advicePath: advicePath,
		lang:       lang,
	}
}

// LoadScanStore reads scan.txt and optional advice.json into memory.
func LoadScanStore(scanPath, advicePath, lang string) (*ScanStore, error) {
	st := NewEmptyScanStore(scanPath, advicePath, lang)
	if err := st.Reload(scanPath, advicePath); err != nil {
		return nil, err
	}
	return st, nil
}

// Reload parses scanPath (and optional advicePath) and atomically replaces in-memory state.
func (s *ScanStore) Reload(scanPath, advicePath string) error {
	data, err := os.ReadFile(scanPath)
	if err != nil {
		return fmt.Errorf("read scan file %s: %w", scanPath, err)
	}

	s.mu.RLock()
	lang := s.lang
	s.mu.RUnlock()

	var adviceMap map[string]Advice
	adviceLoaded := false
	if advicePath != "" {
		if m, err := LoadAdviceMap(advicePath); err == nil {
			adviceMap = m
			adviceLoaded = true
		}
	}

	rawLines := strings.Split(string(data), "\n")
	items := make([]Item, 0, len(rawLines))
	byPath := make(map[string]int, len(rawLines))

	for lineIdx, rawLine := range rawLines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		deleted := false
		if trimmed, ok := strings.CutPrefix(line, DeleteFlag); ok {
			deleted = true
			line = strings.TrimSpace(trimmed)
		}
		for _, itemType := range []string{safety.TypeFile, safety.TypeFolder} {
			prefix := "[" + itemType + "]:"
			rest, found := strings.CutPrefix(line, prefix)
			if !found {
				continue
			}
			lastComma := strings.LastIndex(rest, ",")
			if lastComma == -1 {
				continue
			}
			itemPath := rest[:lastComma]
			sizeText := strings.TrimSpace(rest[lastComma+1:])
			item := Item{
				LineIndex: lineIdx,
				Type:      itemType,
				Name:      filepath.Base(itemPath),
				Path:      itemPath,
				SizeText:  sizeText,
				SizeBytes: safety.ParseSize(sizeText),
				Deleted:   deleted,
			}

			if adv, ok := adviceMap[itemPath]; ok {
				item.HasAdvice = true
				item.Action = strings.ToLower(strings.TrimSpace(adv.Action))
				item.Risk = strings.ToLower(strings.TrimSpace(adv.Risk))
				item.Reason = adv.Reason
				item.AdviceID = adv.ID
			}

			if safety.IsProtectedPath(itemPath) {
				item.Protected = true
				item.Action = "keep"
				item.Risk = "high"
				if lang == "en" {
					item.ProtectedReason = "Protected system or sensitive path (forced keep)"
				} else {
					item.ProtectedReason = "命中系统或敏感路径保护规则，强制保留"
				}
				if item.Reason == "" {
					item.Reason = item.ProtectedReason
				}
			}

			byPath[itemPath] = len(items)
			items = append(items, item)
			break
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.scanPath = scanPath
	s.scanLoaded = true
	s.rawLines = rawLines
	s.items = items
	s.byPath = byPath
	s.adviceLoaded = adviceLoaded
	s.advicePath = advicePath
	return nil
}

// ScanPath returns the path to scan.txt.
func (s *ScanStore) ScanPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.scanPath
}

// ScanLoaded returns whether a scan file has been loaded into memory.
func (s *ScanStore) ScanLoaded() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.scanLoaded
}

// AdvicePath returns the configured advice.json path.
func (s *ScanStore) AdvicePath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.advicePath
}

// AdviceLoaded returns whether advice.json was loaded successfully.
func (s *ScanStore) AdviceLoaded() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.adviceLoaded
}

// Get returns a copy of the item matching path if present in scan.txt.
func (s *ScanStore) Get(path string) (Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	idx, ok := s.byPath[path]
	if !ok {
		return Item{}, false
	}
	return s.items[idx], true
}

// Stats returns aggregate statistics over all loaded items.
func (s *ScanStore) Stats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var st Stats
	st.Total = len(s.items)
	for _, it := range s.items {
		if it.Deleted {
			st.Deleted++
		} else {
			st.Pending++
			if it.Action == "delete" && !it.Protected {
				st.DeleteAdvice++
			}
		}
		if it.Protected {
			st.Protected++
		}
		if it.Type == safety.TypeFile {
			st.Files++
		} else {
			st.Folders++
		}
	}
	return st
}

// List returns filtered and sorted items plus overall stats.
func (s *ScanStore) List(f QueryFilter) ([]Item, Stats) {
	stats := s.Stats()

	s.mu.RLock()
	defer s.mu.RUnlock()

	q := strings.ToLower(strings.TrimSpace(f.Query))
	typeFilter := strings.ToLower(strings.TrimSpace(f.Type))
	statusFilter := strings.ToLower(strings.TrimSpace(f.Status))
	actionFilter := strings.ToLower(strings.TrimSpace(f.Action))
	riskFilter := strings.ToLower(strings.TrimSpace(f.Risk))

	result := make([]Item, 0, len(s.items))
	for _, it := range s.items {
		if typeFilter != "" && typeFilter != "all" && strings.ToLower(it.Type) != typeFilter {
			continue
		}
		switch statusFilter {
		case "pending":
			if it.Deleted {
				continue
			}
		case "deleted":
			if !it.Deleted {
				continue
			}
		}
		switch actionFilter {
		case "", "all":
		case "none":
			if it.HasAdvice || it.Protected {
				continue
			}
		default:
			if it.Action != actionFilter {
				continue
			}
		}
		switch riskFilter {
		case "", "all":
		case "none":
			if it.Risk != "" {
				continue
			}
		default:
			if it.Risk != riskFilter {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(it.Path), q) && !strings.Contains(strings.ToLower(it.Reason), q) {
			continue
		}
		result = append(result, it)
	}

	sortKey := strings.ToLower(strings.TrimSpace(f.Sort))
	if sortKey == "" {
		sortKey = "size"
	}
	desc := strings.ToLower(strings.TrimSpace(f.Order)) != "asc"

	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]
		var less bool
		switch sortKey {
		case "path":
			less = strings.ToLower(a.Path) < strings.ToLower(b.Path)
		case "name":
			less = strings.ToLower(a.Name) < strings.ToLower(b.Name)
		case "risk":
			less = riskRank(a.Risk) < riskRank(b.Risk)
		case "action":
			less = actionRank(a.Action) < actionRank(b.Action)
		case "type":
			less = a.Type < b.Type
		default: // size
			if a.SizeBytes == b.SizeBytes {
				return strings.ToLower(a.Path) < strings.ToLower(b.Path)
			}
			less = a.SizeBytes < b.SizeBytes
		}
		if desc {
			return !less
		}
		return less
	})

	return result, stats
}

// MarkDeleted marks the specified paths as {deleted} in memory and atomically writes scan.txt.
func (s *ScanStore) MarkDeleted(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.scanLoaded {
		return nil
	}

	changed := false
	for _, p := range paths {
		idx, ok := s.byPath[p]
		if !ok {
			continue
		}
		if s.items[idx].Deleted {
			continue
		}
		lineIdx := s.items[idx].LineIndex
		if lineIdx >= 0 && lineIdx < len(s.rawLines) {
			if !strings.HasPrefix(strings.TrimSpace(s.rawLines[lineIdx]), DeleteFlag) {
				s.rawLines[lineIdx] = DeleteFlag + s.rawLines[lineIdx]
			}
		}
		s.items[idx].Deleted = true
		changed = true
	}

	if !changed {
		return nil
	}

	return atomicWriteFile(s.scanPath, []byte(strings.Join(s.rawLines, "\n")))
}

// ReclaimBytes estimates reclaimable space for selected items without double-counting parent folders.
// Only File items contribute directly to reclaimBytes because folders can only be removed when empty.
func ReclaimBytes(items []Item) int64 {
	var total int64
	seen := make(map[string]struct{}, len(items))
	for _, it := range items {
		if it.Type != safety.TypeFile || it.Deleted || it.Protected {
			continue
		}
		if _, ok := seen[it.Path]; ok {
			continue
		}
		seen[it.Path] = struct{}{}
		total += it.SizeBytes
	}
	return total
}

func riskRank(r string) int {
	switch r {
	case "low":
		return 1
	case "medium":
		return 2
	case "high":
		return 3
	default:
		return 0
	}
}

func actionRank(a string) int {
	switch a {
	case "delete":
		return 1
	case "review":
		return 2
	case "keep":
		return 3
	default:
		return 0
	}
}

func atomicWriteFile(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(dir, ".scan-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }

	if err := os.Chmod(tmpPath, 0644); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return err
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		cleanup()
		return err
	}
	return nil
}
