package safety

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	TypeFile   = "File"
	TypeFolder = "Folder"

	KB = 1024
	MB = 1024 * 1024
	GB = 1024 * 1024 * 1024
	TB = 1024 * 1024 * 1024 * 1024

	DefaultFolderListLimit = 100
)

// FolderEntry represents one direct child item inside a directory.
type FolderEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Type      string `json:"type"` // File | Folder | Symlink | Other
	SizeBytes int64  `json:"sizeBytes"`
	SizeText  string `json:"sizeText"`
	ModTime   string `json:"modTime"`
}

// FolderContents summarizes direct children of a non-empty folder.
type FolderContents struct {
	Path       string        `json:"path"`
	TotalCount int           `json:"totalCount"`
	Truncated  bool          `json:"truncated"`
	Entries    []FolderEntry `json:"entries"`
}

// PathInspection represents the live filesystem safety check result for a path.
type PathInspection struct {
	Path           string          `json:"path"`
	Exists         bool            `json:"exists"`
	IsSymlink      bool            `json:"isSymlink"`
	IsDir          bool            `json:"isDir"`
	IsProtected    bool            `json:"isProtected"`
	ProtectedReason string         `json:"protectedReason,omitempty"`
	IsEmpty        bool            `json:"isEmpty"`
	ChildrenCount  int             `json:"childrenCount"`
	FolderContents *FolderContents `json:"folderContents,omitempty"`
	Error          string          `json:"error,omitempty"`
}

// IsProtectedPath checks sensitive directories at any depth and system directories at root prefix only.
// For example, "/home/user/Downloads/cline/lib/bin/node" is NOT flagged, whereas "/usr/bin/env"
// and "/home/user/.ssh/id_rsa" ARE flagged.
func IsProtectedPath(p string) bool {
	if p == "" {
		return false
	}
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
	for strings.Contains(normalized, "//") {
		normalized = strings.ReplaceAll(normalized, "//", "/")
	}

	// Sensitive directories protected at any depth.
	anyDepthSegments := []string{
		"/.ssh/",
		"/.gnupg/",
		"/.git/",
	}
	for _, seg := range anyDepthSegments {
		trimmed := strings.TrimSuffix(seg, "/")
		if strings.Contains(normalized, seg) || strings.HasSuffix(normalized, trimmed) {
			return true
		}
	}

	// Unix/macOS system directories protected at root prefix only.
	rootPrefixes := []string{
		"/etc",
		"/usr",
		"/bin",
		"/sbin",
		"/system",
		"/library/keychains",
	}
	for _, prefix := range rootPrefixes {
		if normalized == prefix || strings.HasPrefix(normalized, prefix+"/") {
			return true
		}
	}

	// Windows system directories (with optional drive letter such as "c:/windows/system32").
	winPath := normalized
	if len(winPath) >= 3 && winPath[1] == ':' && winPath[2] == '/' {
		winPath = winPath[2:] // keep leading "/"
	}
	winPrefixes := []string{
		"/windows/system32",
		"/windows/syswow64",
	}
	for _, prefix := range winPrefixes {
		if winPath == prefix || strings.HasPrefix(winPath, prefix+"/") {
			return true
		}
	}

	return false
}

// ParseSize converts human-readable sizes like "769.64MB", "8.66GB", "57MB" to bytes (1024-based).
func ParseSize(s string) int64 {
	raw := strings.ToUpper(strings.TrimSpace(s))
	if raw == "" {
		return 0
	}
	type unit struct {
		suffix string
		factor float64
	}
	units := []unit{
		{"TB", TB},
		{"GB", GB},
		{"MB", MB},
		{"KB", KB},
		{"B", 1},
	}
	for _, u := range units {
		if numStr, ok := strings.CutSuffix(raw, u.suffix); ok {
			val, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
			if err != nil || math.IsNaN(val) || val < 0 {
				return 0
			}
			return int64(math.Round(val * u.factor))
		}
	}
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(val) || val < 0 {
		return 0
	}
	return int64(math.Round(val))
}

// FormatSize formats a byte count using 1024-based units matching disk CLI conventions.
func FormatSize(b int64) string {
	if b < 0 {
		b = 0
	}
	switch {
	case b >= TB:
		return trimFloat(float64(b)/float64(TB)) + "TB"
	case b >= GB:
		return trimFloat(float64(b)/float64(GB)) + "GB"
	case b >= MB:
		return trimFloat(float64(b)/float64(MB)) + "MB"
	case b >= KB:
		return trimFloat(float64(b)/float64(KB)) + "KB"
	default:
		return fmt.Sprintf("%dB", b)
	}
}

func trimFloat(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

// ListFolderContents reads direct children of dirPath (capped at limit).
func ListFolderContents(dirPath string, limit int) (*FolderContents, error) {
	if limit <= 0 {
		limit = DefaultFolderListLimit
	}
	dirEntries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}
	result := &FolderContents{
		Path:       dirPath,
		TotalCount: len(dirEntries),
		Truncated:  len(dirEntries) > limit,
		Entries:    make([]FolderEntry, 0, min(len(dirEntries), limit)),
	}

	items := make([]FolderEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		info, err := de.Info()
		entry := FolderEntry{
			Name: de.Name(),
			Path: filepath.Join(dirPath, de.Name()),
		}
		switch {
		case de.Type()&os.ModeSymlink != 0:
			entry.Type = "Symlink"
		case de.IsDir():
			entry.Type = TypeFolder
		case de.Type().IsRegular():
			entry.Type = TypeFile
		default:
			entry.Type = "Other"
		}
		if err == nil {
			entry.SizeBytes = info.Size()
			entry.SizeText = FormatSize(info.Size())
			entry.ModTime = info.ModTime().Format(time.RFC3339)
		}
		items = append(items, entry)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Type == TypeFolder && items[j].Type != TypeFolder {
			return true
		}
		if items[i].Type != TypeFolder && items[j].Type == TypeFolder {
			return false
		}
		if items[i].SizeBytes != items[j].SizeBytes {
			return items[i].SizeBytes > items[j].SizeBytes
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	if len(items) > limit {
		items = items[:limit]
	}
	result.Entries = items
	return result, nil
}

// InspectPath performs live filesystem safety inspection without following symlinks.
func InspectPath(targetPath, expectedType, lang string) PathInspection {
	insp := PathInspection{Path: targetPath}
	if IsProtectedPath(targetPath) {
		insp.IsProtected = true
		if lang == "en" {
			insp.ProtectedReason = "Protected system or sensitive path (forced keep)"
		} else {
			insp.ProtectedReason = "命中系统或敏感路径保护规则，强制保留"
		}
	}

	info, err := os.Lstat(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			insp.Exists = false
			return insp
		}
		insp.Error = err.Error()
		return insp
	}

	insp.Exists = true
	if info.Mode()&os.ModeSymlink != 0 {
		insp.IsSymlink = true
		return insp
	}
	insp.IsDir = info.IsDir()

	if insp.IsDir || expectedType == TypeFolder {
		if !insp.IsDir {
			insp.Error = "path is not a directory"
			return insp
		}
		contents, err := ListFolderContents(targetPath, DefaultFolderListLimit)
		if err != nil {
			insp.Error = err.Error()
			return insp
		}
		insp.ChildrenCount = contents.TotalCount
		insp.IsEmpty = contents.TotalCount == 0
		if !insp.IsEmpty {
			insp.FolderContents = contents
		}
	}
	return insp
}
