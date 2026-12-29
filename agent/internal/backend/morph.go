package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/keytron/allan/agent/config"
)

const (
	MorphDefaultBaseURL    = "https://api.morphllm.com/v1"
	MorphDefaultApplyModel = "morph-v3-fast"
)

// MorphClient talks to MorphLLM's specialized endpoints (Fast Apply and Compact).
// All usage is strictly optional and only activates when the user configures a
// morph provider key (or MORPH_API_KEY) and opts in via [tools.morph].
type MorphClient struct {
	BaseURL    string
	APIKey     string
	ApplyModel string
	HTTP       *http.Client
}

// NewMorphClientFromConfig returns a MorphClient if a Morph API key is available
// in config (providers.morph) or MORPH_API_KEY, otherwise nil.
func NewMorphClientFromConfig(cfg *config.Config) *MorphClient {
	base := MorphDefaultBaseURL
	key := ""
	applyModel := MorphDefaultApplyModel
	if cfg != nil {
		if p, ok := cfg.Providers["morph"]; ok {
			if p.BaseURL != "" {
				base = p.BaseURL
			}
			key = p.APIKey
		}
		if cfg.Tools.Morph.ApplyModel != "" {
			applyModel = cfg.Tools.Morph.ApplyModel
		}
	}
	if key == "" {
		key = strings.TrimSpace(os.Getenv("MORPH_API_KEY"))
	}
	if key == "" {
		return nil
	}
	return &MorphClient{
		BaseURL:    strings.TrimRight(base, "/"),
		APIKey:     key,
		ApplyModel: applyModel,
		HTTP:       &http.Client{Timeout: 2 * time.Minute},
	}
}

func (c *MorphClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

// FastApply merges a lazy edit snippet (with `// ... existing code ...` markers)
// into originalCode using Morph's Fast Apply model (morph-v3-fast / morph-v3-large).
func (c *MorphClient) FastApply(ctx context.Context, instruction, originalCode, updateSnippet, model string) (string, error) {
	if c == nil || c.APIKey == "" {
		return "", fmt.Errorf("morph: API key not configured")
	}
	if model == "" {
		model = c.ApplyModel
	}
	if model == "" {
		model = MorphDefaultApplyModel
	}
	prompt := fmt.Sprintf("<instruction>%s</instruction>\n<code>%s</code>\n<update>%s</update>",
		strings.TrimSpace(instruction), originalCode, updateSnippet)
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("morph fast_apply error %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("morph fast_apply decode: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("morph fast_apply: empty response")
	}
	return out.Choices[0].Message.Content, nil
}

// Compact compresses conversation or code context via Morph's POST /v1/compact.
func (c *MorphClient) Compact(ctx context.Context, input, query string, ratio float64) (string, error) {
	if c == nil || c.APIKey == "" {
		return "", fmt.Errorf("morph: API key not configured")
	}
	if ratio <= 0 || ratio >= 1 {
		ratio = 0.35
	}
	payload := map[string]any{
		"input":             input,
		"compression_ratio": ratio,
		"preserve_recent":   0,
	}
	if strings.TrimSpace(query) != "" {
		payload["query"] = strings.TrimSpace(query)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/compact", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("morph compact error %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var res struct {
		Output     string `json:"output"`
		Compressed string `json:"compressed"`
		Text       string `json:"text"`
		Content    string `json:"content"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("morph compact decode: %w", err)
	}
	for _, s := range []string{res.Output, res.Compressed, res.Text, res.Content} {
		if strings.TrimSpace(s) != "" {
			return s, nil
		}
	}
	return "", fmt.Errorf("morph compact: empty response")
}
