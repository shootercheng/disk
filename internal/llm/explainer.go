package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shootercheng/disk/v3/internal/safety"
	"github.com/shootercheng/disk/v3/internal/store"
)

const (
	maxFolderPreviewItems = 20

	systemPromptZh = `你是一个桌面磁盘清理助手。用户会提供一个文件或文件夹的元数据（不包含任何文件内容）。
请判断它的用途，并仅返回一个 JSON 对象，字段如下：
{
  "summary": "简明说明这个文件或文件夹是什么、干什么用的（1-2句中文）",
  "category": "所属类别（如：缓存、安装包、媒体文件、开发工具、日志、备份、源码/配置、未知等）",
  "impact": "删除后可能带来的影响（1句中文）",
  "action": "delete | review | keep",
  "risk": "low | medium | high"
}
规则：
1. 缓存、临时文件、安装包残留、旧日志通常标为 action="delete"、risk="low"。
2. 不确定用途的文件、备份、虚拟机镜像、大压缩包标为 action="review"、risk="medium"。
3. 源码、文档、配置、数据库、密钥、系统文件标为 action="keep"、risk="high"。
4. 只返回 JSON 对象，不要包含其他说明文字。`

	systemPromptEn = `You are a desktop disk cleanup assistant. The user provides metadata for a single file or folder (never file contents).
Explain what it is used for and return ONLY a JSON object with these fields:
{
  "summary": "Brief explanation of what this file or folder is and what it is used for (1-2 sentences)",
  "category": "Category (e.g., cache, installer, media, dev tool, log, backup, source/config, unknown)",
  "impact": "Likely impact of deleting it (1 sentence)",
  "action": "delete | review | keep",
  "risk": "low | medium | high"
}
Rules:
1. Caches, temp files, installer leftovers, and old logs are usually action="delete", risk="low".
2. Unknown files, backups, VM images, and large archives should be action="review", risk="medium".
3. Source code, documents, configs, databases, keys, and system files must be action="keep", risk="high".
4. Return ONLY valid JSON with no extra prose.`
)

// Config configures the OpenAI-compatible explanation client.
type Config struct {
	BaseURL    string
	APIKey     string
	Model      string
	Lang       string
	Timeout    time.Duration
	HTTPClient *http.Client
}

// Explainer calls an OpenAI-compatible /chat/completions endpoint for a single item.
type Explainer struct {
	cfg    Config
	client *http.Client
}

// NewExplainer constructs an Explainer with sane defaults.
func NewExplainer(cfg Config) *Explainer {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.openai.com/v1"
	}
	if cfg.Model == "" {
		cfg.Model = "gpt-4o-mini"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &Explainer{cfg: cfg, client: client}
}

// Model returns the configured model name.
func (e *Explainer) Model() string { return e.cfg.Model }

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

type llmExplainPayload struct {
	Summary  string `json:"summary"`
	Category string `json:"category"`
	Impact   string `json:"impact"`
	Action   string `json:"action"`
	Risk     string `json:"risk"`
}

type metadataInput struct {
	Type           string   `json:"type"`
	Path           string   `json:"path"`
	Size           string   `json:"size"`
	ExistingAdvice string   `json:"existingAdvice,omitempty"`
	FolderSample   []string `json:"folderSample,omitempty"`
}

// Explain requests a structured explanation for a single scan item using metadata only.
func (e *Explainer) Explain(ctx context.Context, item store.Item) (store.Explanation, error) {
	input := metadataInput{
		Type: item.Type,
		Path: item.Path,
		Size: item.SizeText,
	}
	if item.HasAdvice {
		input.ExistingAdvice = fmt.Sprintf("action=%s, risk=%s, reason=%s", item.Action, item.Risk, item.Reason)
	}
	if item.Type == safety.TypeFolder {
		if contents, err := safety.ListFolderContents(item.Path, maxFolderPreviewItems); err == nil && len(contents.Entries) > 0 {
			samples := make([]string, 0, len(contents.Entries))
			for _, child := range contents.Entries {
				samples = append(samples, fmt.Sprintf("[%s] %s (%s)", child.Type, child.Name, child.SizeText))
			}
			input.FolderSample = samples
		}
	}

	userContent, err := json.Marshal(input)
	if err != nil {
		return store.Explanation{}, err
	}

	sysPrompt := systemPromptZh
	if e.cfg.Lang == "en" {
		sysPrompt = systemPromptEn
	}

	reqBody := chatRequest{
		Model:       e.cfg.Model,
		Temperature: 0,
		Messages: []chatMessage{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: string(userContent)},
		},
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return store.Explanation{}, err
	}

	endpoint := e.cfg.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return store.Explanation{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.cfg.APIKey)
	}

	resp, err := e.client.Do(req)
	if err != nil {
		return store.Explanation{}, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return store.Explanation{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return store.Explanation{}, fmt.Errorf("LLM API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var chatResp chatResponse
	if err := json.Unmarshal(respBytes, &chatResp); err != nil {
		return store.Explanation{}, fmt.Errorf("parse LLM response: %w", err)
	}
	if chatResp.Error != nil && chatResp.Error.Message != "" {
		return store.Explanation{}, errors.New(chatResp.Error.Message)
	}
	if len(chatResp.Choices) == 0 {
		return store.Explanation{}, errors.New("LLM response contained no choices")
	}

	cleaned := stripCodeFence(chatResp.Choices[0].Message.Content)
	var parsed llmExplainPayload
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return store.Explanation{}, fmt.Errorf("parse explanation JSON: %w", err)
	}

	exp := store.Explanation{
		Path:      item.Path,
		Type:      item.Type,
		Summary:   strings.TrimSpace(parsed.Summary),
		Category:  strings.TrimSpace(parsed.Category),
		Impact:    strings.TrimSpace(parsed.Impact),
		Action:    normalizeAction(parsed.Action),
		Risk:      normalizeRisk(parsed.Risk),
		Model:     e.cfg.Model,
		CreatedAt: time.Now().Format(time.RFC3339),
	}

	if safety.IsProtectedPath(item.Path) {
		exp.Protected = true
		exp.Action = "keep"
		exp.Risk = "high"
		if e.cfg.Lang == "en" {
			exp.ProtectedReason = "Protected system or sensitive path (forced keep)"
		} else {
			exp.ProtectedReason = "命中系统或敏感路径保护规则，强制保留"
		}
	}

	return exp, nil
}

func normalizeAction(a string) string {
	switch strings.ToLower(strings.TrimSpace(a)) {
	case "delete", "review", "keep":
		return strings.ToLower(strings.TrimSpace(a))
	default:
		return "review"
	}
}

func normalizeRisk(r string) string {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "low", "medium", "high":
		return strings.ToLower(strings.TrimSpace(r))
	default:
		return "medium"
	}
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
