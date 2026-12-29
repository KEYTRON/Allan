package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Anthropic struct {
	apiKey   string
	model    string
	baseURL  string
	client   *http.Client
	effort   string
	noEffort bool
}

func (a *Anthropic) SetEffort(level string) { a.effort, a.noEffort = level, false }

// outputConfig — уровень размышлений Claude: output_config.effort. Выключить
// мышление у новых моделей нельзя, поэтому off — это low.
func (a *Anthropic) outputConfig() map[string]any {
	if a.effort == "" || a.noEffort {
		return nil
	}
	e := a.effort
	if e == "off" {
		e = "low"
	}
	return map[string]any{"effort": e}
}

func NewAnthropic(apiKey, model, baseURL string) *Anthropic {
	if baseURL == "" {
		baseURL = "https://api.anthropic.com"
	}
	return &Anthropic{
		apiKey:  apiKey,
		model:   model,
		baseURL: strings.TrimRight(baseURL, "/"),
		// стрим идёт всё время, пока модель пишет: лимит общий на весь ответ
		client: &http.Client{Timeout: 15 * time.Minute},
	}
}

func (a *Anthropic) Name() string { return "anthropic" }

type anthBlock struct {
	Type      string         `json:"type"`
	Text      string         `json:"text,omitempty"`
	Thinking  string         `json:"thinking,omitempty"`
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	Content   string         `json:"content,omitempty"`
}

type anthMessage struct {
	Role    string      `json:"role"`
	Content []anthBlock `json:"content"`
}

type anthTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

type anthRequest struct {
	Model        string         `json:"model"`
	System       string         `json:"system,omitempty"`
	Messages     []anthMessage  `json:"messages"`
	Tools        []anthTool     `json:"tools,omitempty"`
	MaxTokens    int            `json:"max_tokens"`
	Stream       bool           `json:"stream,omitempty"`
	OutputConfig map[string]any `json:"output_config,omitempty"`
}

type anthResponse struct {
	Content    []anthBlock `json:"content"`
	StopReason string      `json:"stop_reason"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

type anthModelsResp struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
	HasMore bool   `json:"has_more"`
	LastID  string `json:"last_id"`
}

func toAnthropicMessages(messages []Message) (system string, msgs []anthMessage) {
	for _, m := range messages {
		switch m.Role {
		case RoleSystem:
			if system != "" {
				system += "\n\n"
			}
			system += m.Content
		case RoleUser:
			msgs = append(msgs, anthMessage{
				Role:    "user",
				Content: []anthBlock{{Type: "text", Text: m.Content}},
			})
		case RoleAssistant:
			blocks := []anthBlock{}
			if m.Content != "" {
				blocks = append(blocks, anthBlock{Type: "text", Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				input := tc.Arguments
				if input == nil {
					// вызов с неразобранными аргументами остаётся в истории: API
					// ждёт объект, а не null
					input = map[string]any{}
				}
				blocks = append(blocks, anthBlock{
					Type:  "tool_use",
					ID:    tc.ID,
					Name:  tc.Name,
					Input: input,
				})
			}
			msgs = append(msgs, anthMessage{Role: "assistant", Content: blocks})
		case RoleTool:
			msgs = append(msgs, anthMessage{
				Role: "user",
				Content: []anthBlock{{
					Type:      "tool_result",
					ToolUseID: m.ToolCallID,
					Content:   m.Content,
				}},
			})
		}
	}
	return
}

func toAnthropicTools(tools []ToolDef) []anthTool {
	out := make([]anthTool, 0, len(tools))
	for _, t := range tools {
		out = append(out, anthTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.Parameters,
		})
	}
	return out
}

func (a *Anthropic) headers(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", a.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
}

func (a *Anthropic) Chat(ctx context.Context, messages []Message, tools []ToolDef) (*Response, error) {
	system, msgs := toAnthropicMessages(messages)
	var data []byte
	for {
		// новые Claude думают всегда, и мысли тратят тот же лимит: 4096 им мало
		body := anthRequest{
			Model:        a.model,
			System:       system,
			Messages:     msgs,
			Tools:        toAnthropicTools(tools),
			MaxTokens:    16000,
			OutputConfig: a.outputConfig(),
		}
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", a.baseURL+"/v1/messages", bytes.NewReader(buf))
		if err != nil {
			return nil, err
		}
		a.headers(req)
		resp, err := a.client.Do(req)
		if err != nil {
			return nil, err
		}
		data, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			if body.OutputConfig != nil && effortRejected(resp.StatusCode, data) {
				a.noEffort = true
				continue
			}
			return nil, APIError("anthropic", resp.StatusCode, data)
		}
		break
	}
	var ar anthResponse
	if err := json.Unmarshal(data, &ar); err != nil {
		return nil, fmt.Errorf("decode response: %w (body: %s)", err, clipLine(string(data), 300))
	}
	out := &Response{
		Stop:      ar.StopReason,
		TokensIn:  ar.Usage.InputTokens,
		TokensOut: ar.Usage.OutputTokens,
	}
	for _, block := range ar.Content {
		switch block.Type {
		case "text":
			out.Content += block.Text
		case "thinking":
			if out.Reasoning != "" {
				out.Reasoning += "\n"
			}
			out.Reasoning += block.Thinking
		case "tool_use":
			args := block.Input
			if args == nil {
				args = map[string]any{}
			}
			id := block.ID
			if id == "" {
				id = fmt.Sprintf("call_%d", len(out.ToolCalls))
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: id, Name: block.Name, Arguments: args})
		}
	}
	out.Reasoning = strings.TrimSpace(out.Reasoning)
	return out, nil
}

// Stream delivers the reply as tokens and closes the channel; see StreamChat
// in stream.go for the request itself.
func (a *Anthropic) Stream(ctx context.Context, messages []Message, tools []ToolDef, out chan<- Token) error {
	defer close(out)
	_, err := a.StreamChat(ctx, messages, tools, func(d Delta) {
		switch {
		case d.Text != "":
			out <- Token{Text: d.Text}
		case d.Reasoning != "":
			out <- Token{Reasoning: d.Reasoning}
		}
	})
	if err != nil {
		out <- Token{Err: err, Done: true}
		return err
	}
	out <- Token{Done: true}
	return nil
}

func (a *Anthropic) Models(ctx context.Context) ([]string, error) {
	var out []string
	afterID := ""
	for {
		u := a.baseURL + "/v1/models?limit=1000"
		if afterID != "" {
			u += "&after_id=" + afterID
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return nil, err
		}
		a.headers(req)
		resp, err := a.client.Do(req)
		if err != nil {
			return nil, err
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("anthropic models error %d: %s", resp.StatusCode, string(data))
		}
		var mr anthModelsResp
		if err := json.Unmarshal(data, &mr); err != nil {
			return nil, err
		}
		for _, model := range mr.Data {
			if model.ID != "" {
				out = append(out, model.ID)
			}
		}
		if !mr.HasMore || mr.LastID == "" {
			break
		}
		afterID = mr.LastID
	}
	return out, nil
}

func (a *Anthropic) Health(ctx context.Context) error {
	if a.apiKey == "" {
		return fmt.Errorf("anthropic api key not set")
	}
	return nil
}
