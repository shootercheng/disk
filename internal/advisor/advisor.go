package advisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
)

const (
	ActionDelete = "delete"
	ActionKeep   = "keep"
	ActionReview = "review"

	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"

	DefaultBaseURL         = "https://api.openai.com/v1"
	DefaultModel           = "gpt-4o-mini"
	DefaultBatchSize       = 50
	DefaultTimeout         = 60 * time.Second
	DefaultConcurrencySize = 5
	DefaultMaxRetry        = 3

	SystemPromptEn = `You are a safe disk cleanup assistant. Given file/folder metadata (id, type, path, size), recommend what to do with each item.
	Rules:
		1. Caches, temp files, installer leftovers, and old logs are usually action="delete", risk="low".
		2. Unknown files, backups, or VM images should be action="review", risk="medium".
		3. Source code, documents, configs, databases, keys, and system files must be action="keep", risk="high".
		4. Return only a JSON array where each element has id, path, action, risk, and a short reason. Copy the id string verbatim from the corresponding input item.
	Response example:
		%s
	`
	SystemPromptZh = `你是一个磁盘清理安全助手。根据给定的文件/文件夹元数据（id、type、path、size）判断每项的清理建议。
	规则：
		1. 缓存、临时文件、安装包残留、旧日志通常标为 action="delete"、risk="low"。
		2. 不确定用途的文件、备份、虚拟机镜像标为 action="review"、risk="medium"。
		3. 源码、文档、配置、数据库、密钥、系统文件一律标为 action="keep"、risk="high"。
		4. 仅返回 JSON 数组，每项包含 id、path、action、risk、reason 五个字段。必须原样复制对应输入项的 id 字符串，reason 使用简短中文。
	响应示例:
		%s
	`
	ResponseEg = `
		[
			{"id":"1","path":"/tmp/app.cache","action":"delete","risk":"low","reason":"cache"},
			{"id":"2","path":"/backup/","action":"review","risk":"medium","reason":"backup"},
			{"id":"3","path":"/etc/","action":"keep","risk":"high","reason":"system path"}
		]
	`
)

// Config configures the OpenAI-compatible chat completions client.
type Config struct {
	BaseURL         string
	APIKey          string
	Model           string
	Language        string
	BatchSize       int
	Timeout         time.Duration
	HTTPClient      *http.Client
	ConcurrencySize int
	MaxRetry        int
}

// ScanEntry represents one pending (non-deleted) line from scan.txt.
type ScanEntry struct {
	Type string `json:"type"`
	Path string `json:"path"`
	Size string `json:"size"`
	Id   string `json:"id"`
}

// Advice holds the LLM cleanup recommendation for a single path.
type Advice struct {
	Path   string `json:"path"`
	Action string `json:"action"` // delete | keep | review
	Risk   string `json:"risk"`   // low | medium | high
	Reason string `json:"reason"`
	Id     string `json:"id"`
}

// Advisor queries an OpenAI-compatible API to produce cleanup suggestions.
type Advisor struct {
	cfg    Config
	client *http.Client
	ctx    context.Context
}

func NewAdvisor(cfg Config, ctx context.Context) *Advisor {
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = DefaultBatchSize
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.ConcurrencySize <= 0 {
		cfg.ConcurrencySize = DefaultConcurrencySize
	}
	if cfg.MaxRetry <= 0 {
		cfg.MaxRetry = DefaultMaxRetry
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &Advisor{cfg: cfg, client: client, ctx: ctx}
}

// ParseScanFile extracts non-deleted [File]/[Folder] entries from scan.txt.
func ParseScanFile(path string) ([]ScanEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []ScanEntry
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, constants.DELETE_FLAG) {
			continue
		}
		for _, itemType := range []string{constants.FILE, constants.FILE_DIR} {
			prefix := fmt.Sprintf("[%s]:", itemType)
			rest, found := strings.CutPrefix(line, prefix)
			if !found {
				continue
			}
			lastComma := strings.LastIndex(rest, ",")
			if lastComma == -1 {
				continue
			}
			entries = append(entries, ScanEntry{
				Type: itemType,
				Path: rest[:lastComma],
				Size: rest[lastComma+1:],
			})
			break
		}
	}
	return entries, nil
}

// IsProtectedPath applies hard-coded safety guardrails that always override the LLM.
func IsProtectedPath(p string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	protectedSegments := []string{
		"/.ssh/", "/.gnupg/", "/.git/",
		"/etc/", "/usr/", "/bin/", "/sbin/",
		"/system/", "/library/keychains/",
		"/windows/system32/", "/windows/syswow64/",
	}
	for _, seg := range protectedSegments {
		if strings.Contains(normalized, seg) || strings.HasSuffix(normalized, strings.TrimSuffix(seg, "/")) {
			return true
		}
	}
	return false
}

// Advise returns cleanup suggestions for all entries, batching API calls.
// If a batch exhausts its attempts, Advise returns an error and no partial results.
func (a *Advisor) Advise(entries []ScanEntry) ([]Advice, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	var results []Advice
	idEntryMap := make(map[string]ScanEntry, len(entries))
	var requestEntries []ScanEntry
	for i, entry := range entries {
		strId := strconv.Itoa(i + 1)
		if IsProtectedPath(entry.Path) {
			advice := Advice{
				Id:     strId,
				Path:   entry.Path,
				Action: ActionKeep,
				Risk:   RiskHigh,
				Reason: locales.GetMsg(constants.ADVISOR_KEEP_RESON_KEY),
			}
			results = append(results, advice)
			continue
		}
		entry.Id = strId
		idEntryMap[entry.Id] = entry
		requestEntries = append(requestEntries, entry)
	}

	maxConcurrency := make(chan struct{}, a.cfg.ConcurrencySize)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var totalBatches, failedBatches int
	toRequestLen := len(requestEntries)
	for start := 0; start < toRequestLen; start += a.cfg.BatchSize {
		totalBatches++
		end := min(start+a.cfg.BatchSize, toRequestLen)
		wg.Add(1)
		maxConcurrency <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() {
				<-maxConcurrency
			}()
			var batchAdvice []Advice
			var err error
			for i := range a.cfg.MaxRetry {
				batchAdvice, err = a.adviseBatch(requestEntries[start:end])
				if err != nil {
					fmt.Printf("Requesting the large model failed: %d times\n", i+1)
					continue
				}
				break
			}
			for i := range batchAdvice {
				if entry, ok := idEntryMap[batchAdvice[i].Id]; ok {
					batchAdvice[i].Path = entry.Path
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failedBatches++
				return
			}
			results = append(results, batchAdvice...)
		}()
	}
	wg.Wait()
	if failedBatches > 0 {
		return nil, fmt.Errorf("%d of %d advisor batches failed after %d attempts each", failedBatches, totalBatches, a.cfg.MaxRetry)
	}
	return results, nil
}

type chatRequest struct {
	Model       string        `json:"model"`
	Temperature float64       `json:"temperature"`
	Messages    []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (a *Advisor) adviseBatch(batch []ScanEntry) ([]Advice, error) {
	payloadBytes, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}

	reqBody := chatRequest{
		Model:       a.cfg.Model,
		Temperature: 0,
		Messages: []chatMessage{
			{Role: "system", Content: a.systemPrompt()},
			{Role: "user", Content: string(payloadBytes)},
		},
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	endpoint := a.cfg.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(a.ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.cfg.APIKey)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("LLM API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var chatResp chatResponse
	if err := json.Unmarshal(respBytes, &chatResp); err != nil {
		return nil, fmt.Errorf("failed to parse LLM response: %w", err)
	}
	if chatResp.Error != nil && chatResp.Error.Message != "" {
		return nil, errors.New(chatResp.Error.Message)
	}
	if len(chatResp.Choices) == 0 {
		return nil, errors.New("LLM response contained no choices")
	}

	content := stripCodeFence(chatResp.Choices[0].Message.Content)
	var list []Advice
	if err := json.Unmarshal([]byte(content), &list); err != nil {
		return nil, fmt.Errorf("failed to parse advice JSON: %w", err)
	}
	return list, nil
}

func (a *Advisor) systemPrompt() string {
	responseExample := strings.ReplaceAll(ResponseEg, "\n", "")
	responseExample = strings.ReplaceAll(responseExample, "\t", "")
	if a.cfg.Language == constants.LANG_ZH {
		return fmt.Sprintf(SystemPromptZh, responseExample)
	}
	return fmt.Sprintf(SystemPromptEn, responseExample)
}

func stripCodeFence(s string) string {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "```") {
		if idx := strings.Index(trimmed, "\n"); idx != -1 {
			trimmed = trimmed[idx+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end != -1 {
			trimmed = trimmed[:end]
		}
	}
	return strings.TrimSpace(trimmed)
}

// SaveAdvice atomically writes advice entries as formatted JSON.
func SaveAdvice(path string, list []Advice) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".advice-*.tmp")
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
	if err := os.Rename(tmpPath, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// LoadAdvice reads an advice JSON file into a path-indexed map.
func LoadAdvice(path string) (map[string]Advice, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list []Advice
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	res := make(map[string]Advice, len(list))
	for _, item := range list {
		res[item.Path] = item
	}
	return res, nil
}
