package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shootercheng/disk/v3/internal/advisor"
	"github.com/shootercheng/disk/v3/internal/scan"
	"github.com/shootercheng/disk/v3/pkg/constants"
)

const (
	ToolDiskScan       = "disk_scan"
	ToolDiskDelete     = "disk_delete"
	defaultScanTimeout = 30 * time.Second
	maxScanItems       = 1000
)

// ToolDef is the single canonical JSON Schema definition shared by
// OpenAI tool calling, MCP tools/list, and CLI -m=tools / -m=call.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// OpenAITool matches the OpenAI Chat Completions `tools` array item format.
type OpenAITool struct {
	Type     string  `json:"type"`
	Function ToolDef `json:"function"`
}

// MCPTool matches the Model Context Protocol `tools/list` item format.
type MCPTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Definitions returns the canonical definitions of all exposed tools.
func Definitions() []ToolDef {
	return []ToolDef{
		{
			Name:        ToolDiskScan,
			Description: "Scan a directory recursively and return up to 1000 files/folders whose size is >= threshold_bytes (default 1GB). Scan timeout: 30 seconds. The truncated flag indicates more matches.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"root_path": map[string]any{
						"type":        "string",
						"description": "Path of the directory to scan",
					},
					"threshold_bytes": map[string]any{
						"type":        "integer",
						"description": "Minimum file/folder size in bytes (default 1073741824, i.e. 1GB)",
					},
				},
				"required": []string{"root_path"},
			},
		},
		{
			Name:        ToolDiskDelete,
			Description: "Safely delete specified files or empty folders. Refuses protected system/sensitive paths and defaults dry_run to true.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"paths": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "File or empty folder paths to delete",
					},
					"dry_run": map[string]any{
						"type":        "boolean",
						"description": "When true, simulate deletion without removing files (default true)",
					},
				},
				"required": []string{"paths"},
			},
		},
	}
}

func OpenAITools() []OpenAITool {
	defs := Definitions()
	res := make([]OpenAITool, len(defs))
	for i, d := range defs {
		res[i] = OpenAITool{Type: "function", Function: d}
	}
	return res
}

func MCPTools() []MCPTool {
	defs := Definitions()
	res := make([]MCPTool, len(defs))
	for i, d := range defs {
		res[i] = MCPTool{
			Name:        d.Name,
			Description: d.Description,
			InputSchema: d.Parameters,
		}
	}
	return res
}

// Executor runs tool calls with optional allow-root sandboxing.
type Executor struct {
	AllowRoot string
}

func NewExecutor(allowRoot string) *Executor {
	return &Executor{AllowRoot: strings.TrimSpace(allowRoot)}
}

type scanArgs struct {
	RootPath       string `json:"root_path"`
	ThresholdBytes int64  `json:"threshold_bytes"`
}

type scanItemResult struct {
	Type      string `json:"type"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
	Protected bool   `json:"protected"`
}

type scanResult struct {
	RootPath       string           `json:"root_path"`
	ThresholdBytes int64            `json:"threshold_bytes"`
	TotalBytes     int64            `json:"total_bytes"`
	TotalHuman     string           `json:"total_human"`
	Count          int              `json:"count"`
	Truncated      bool             `json:"truncated"`
	Items          []scanItemResult `json:"items"`
}

type deleteArgs struct {
	Paths  []string `json:"paths"`
	DryRun *bool    `json:"dry_run"`
}

type deleteItemResult struct {
	Path   string `json:"path"`
	Status string `json:"status"` // deleted | would_delete | skipped_protected | skipped_outside_root | skipped_non_empty | not_found | error
	Error  string `json:"error,omitempty"`
}

type deleteResult struct {
	DryRun  bool               `json:"dry_run"`
	Results []deleteItemResult `json:"results"`
}

func (e *Executor) withinAllowRoot(target string) (bool, error) {
	if e.AllowRoot == "" {
		return true, nil
	}
	root, err := resolvePath(e.AllowRoot)
	if err != nil {
		return false, fmt.Errorf("cannot resolve allow_root %s: %w", e.AllowRoot, err)
	}
	resolved, err := resolvePath(target)
	if err != nil {
		return false, err
	}
	// Rel compares path components case-insensitively on Windows.
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return false, err
	}
	return filepath.IsLocal(rel), nil
}

func (e *Executor) withinDeleteRoot(path string) (bool, error) {
	allowed, err := e.withinAllowRoot(path)
	if err != nil || !allowed || e.AllowRoot == "" {
		return allowed, err
	}
	// Remove unlinks a final symlink itself, so its directory must also be
	// inside the sandbox even when its destination is allowed.
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		dir, _ := filepath.Split(path)
		return e.withinAllowRoot(dir)
	}
	return true, nil
}

func deletePathError(path string, err error) deleteItemResult {
	if os.IsNotExist(err) {
		return deleteItemResult{Path: path, Status: "not_found"}
	}
	return deleteItemResult{Path: path, Status: "error", Error: err.Error()}
}

// Execute runs the named tool with JSON-encoded arguments and returns a JSON-serializable result.
func (e *Executor) Execute(name string, rawArgs json.RawMessage) (any, error) {
	return e.ExecuteContext(context.Background(), name, rawArgs)
}

// ExecuteContext lets callers cancel a disk scan in addition to its default timeout.
func (e *Executor) ExecuteContext(ctx context.Context, name string, rawArgs json.RawMessage) (any, error) {
	switch name {
	case ToolDiskScan:
		ctx, cancel := context.WithTimeout(ctx, defaultScanTimeout)
		defer cancel()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var args scanArgs
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, fmt.Errorf("invalid arguments for %s: %w", name, err)
		}
		if strings.TrimSpace(args.RootPath) == "" {
			return nil, fmt.Errorf("root_path is required")
		}
		allowed, err := e.withinAllowRoot(args.RootPath)
		if err != nil {
			return nil, fmt.Errorf("cannot access root_path %s: %w", args.RootPath, err)
		}
		if !allowed {
			return nil, fmt.Errorf("root_path %s is outside allow_root %s", args.RootPath, e.AllowRoot)
		}
		info, err := os.Stat(args.RootPath)
		if err != nil {
			return nil, fmt.Errorf("cannot access root_path %s: %w", args.RootPath, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("root_path %s is not a directory", args.RootPath)
		}
		if args.ThresholdBytes <= 0 {
			args.ThresholdBytes = constants.GB_CAP
		}

		entries, total, truncated, err := scan.ScanEntriesContext(ctx, args.RootPath, args.ThresholdBytes, maxScanItems)
		if err != nil {
			return nil, err
		}
		items := make([]scanItemResult, 0, len(entries))
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			items = append(items, scanItemResult{
				Type:      entry.Type,
				Path:      entry.Path,
				SizeBytes: entry.SizeBytes,
				SizeHuman: entry.SizeHuman,
				Protected: advisor.IsProtectedPath(entry.Path),
			})
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return scanResult{
			RootPath:       args.RootPath,
			ThresholdBytes: args.ThresholdBytes,
			TotalBytes:     total,
			TotalHuman:     scan.ConvertUnit(total),
			Count:          len(items),
			Truncated:      truncated,
			Items:          items,
		}, nil

	case ToolDiskDelete:
		var args deleteArgs
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, fmt.Errorf("invalid arguments for %s: %w", name, err)
		}
		dryRun := true
		if args.DryRun != nil {
			dryRun = *args.DryRun
		}
		results := make([]deleteItemResult, 0, len(args.Paths))
		for _, p := range args.Paths {
			if strings.TrimSpace(p) == "" {
				continue
			}
			allowed, err := e.withinDeleteRoot(p)
			if err != nil {
				results = append(results, deletePathError(p, err))
				continue
			}
			if !allowed {
				results = append(results, deleteItemResult{Path: p, Status: "skipped_outside_root"})
				continue
			}
			if advisor.IsProtectedPath(p) {
				results = append(results, deleteItemResult{Path: p, Status: "skipped_protected"})
				continue
			}
			info, err := os.Stat(p)
			if err != nil {
				results = append(results, deletePathError(p, err))
				continue
			}
			if info.IsDir() {
				children, err := os.ReadDir(p)
				if err != nil {
					results = append(results, deleteItemResult{Path: p, Status: "error", Error: err.Error()})
					continue
				}
				if len(children) > 0 {
					results = append(results, deleteItemResult{Path: p, Status: "skipped_non_empty"})
					continue
				}
			}
			if dryRun {
				results = append(results, deleteItemResult{Path: p, Status: "would_delete"})
				continue
			}
			if err := os.Remove(p); err != nil {
				results = append(results, deleteItemResult{Path: p, Status: "error", Error: err.Error()})
				continue
			}
			results = append(results, deleteItemResult{Path: p, Status: "deleted"})
		}
		return deleteResult{DryRun: dryRun, Results: results}, nil

	default:
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
}
