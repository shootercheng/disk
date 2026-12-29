package store

import (
	"encoding/json"
	"os"
	"sync"
)

// Explanation holds a cached LLM explanation for a single file or folder.
type Explanation struct {
	Path            string `json:"path"`
	Type            string `json:"type"`
	Summary         string `json:"summary"`
	Category        string `json:"category"`
	Impact          string `json:"impact"`
	Action          string `json:"action"` // delete | review | keep
	Risk            string `json:"risk"`   // low | medium | high
	Protected       bool   `json:"protected"`
	ProtectedReason string `json:"protectedReason,omitempty"`
	Cached          bool   `json:"cached"`
	Model           string `json:"model,omitempty"`
	CreatedAt       string `json:"createdAt"`
}

// ExplainCache stores single-item LLM explanations in memory only (never modifies advice.json).
type ExplainCache struct {
	mu    sync.RWMutex
	items map[string]Explanation
}

// NewExplainCache constructs an empty in-memory explanation cache.
func NewExplainCache() *ExplainCache {
	return &ExplainCache{
		items: make(map[string]Explanation),
	}
}

// Get returns a cached explanation with Cached=true when found.
func (c *ExplainCache) Get(path string) (Explanation, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	exp, ok := c.items[path]
	if !ok {
		return Explanation{}, false
	}
	exp.Cached = true
	return exp, true
}

// Set stores an explanation in memory without mutating any file on disk.
func (c *ExplainCache) Set(exp Explanation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	exp.Cached = false
	c.items[exp.Path] = exp
}

// LoadAdviceMap reads advice.json produced by shootercheng/disk/v3 into a path-indexed map.
func LoadAdviceMap(path string) (map[string]Advice, error) {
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
