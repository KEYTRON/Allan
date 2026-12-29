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

type OpenAILike struct {
	name    string
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
	// effort — уровень размышлений из /think ("" — не передавать);
	// noEffort — провайдер его отверг, больше не шлём.
	effort   string
	noEffort bool
	// noStreamOpts — сервер отверг stream_options, просим usage без него.
	noStreamOpts bool
}

func (o *OpenAILike) SetEffort(level string) { o.effort, o.noEffort = level, false }

// applyEffort кладёт уровень размышлений в запрос в том виде, какой понимает
// провайдер: OpenRouter — reasoning.effort, остальные — reasoning_effort.
func (o *OpenAILike) applyEffort(r *oaiRequest) {
	if o.effort == "" || o.noEffort {
		return
	}
	e := o.effort
	if o.name == "openrouter" {
		switch e {
		case "off":
			r.Reasoning = map[string]any{"enabled": false}
		case "max":
			r.Reasoning = map[string]any{"effort": "xhigh"}
		default:
			r.Reasoning = map[string]any{"effort": e}
		}
		return
	}
	switch e {
	case "off":
		e = "none"
	case "max":
		e = "high"
		if o.name == "openai" {
			e = "xhigh"
		}
	}
	r.ReasoningEffort = e
}

func NewOpenAILike(name, baseURL, apiKey, model string) *OpenAILike {
	return &OpenAILike{
		name:    name,
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		model:   model,
		// стрим идёт всё время, пока модель пишет: лимит общий на весь ответ
		client: &http.Client{Timeout: 15 * time.Minute},
	}
}

func (o *OpenAILike) Name() string { return o.name }

type oaiMessage struct {
	Role       string        `json:"role"`
	Content    string        `json:"content"`
	ToolCalls  []oaiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	Name       string        `json:"name,omitempty"`
	// ответы: рассуждения (DeepSeek, NIM, vLLM — reasoning_content; OpenRouter, Ollama — reasoning)
	ReasoningContent string `json:"reasoning_content,omitempty"`
	Reasoning        string `json:"reasoning,omitempty"`
}

type oaiToolCall struct {
	// Index — позиция вызова в потоке: фрагменты одного вызова приходят
	// с одинаковым index, id и name есть только у первого.
	Index    int         `json:"index"`
	ID       string      `json:"id"`
	Type     string      `json:"type"`
	Function oaiFuncCall `json:"function"`
}

type oaiFuncCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type oaiTool struct {
	Type     string      `json:"type"`
	Function oaiFunction `json:"function"`
}

type oaiFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type oaiRequest struct {
	Model    string       `json:"model"`
	Messages []oaiMessage `json:"messages"`
	Tools    []oaiTool    `json:"tools,omitempty"`
	Stream   bool         `json:"stream,omitempty"`
	// StreamOptions — просить usage в последнем чанке потока.
	StreamOptions map[string]any `json:"stream_options,omitempty"`
	// уровень размышлений: см. applyEffort
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	Reasoning       map[string]any `json:"reasoning,omitempty"`
}

type oaiResponse struct {
	Choices []struct {
		Message oaiMessage `json:"message"`
		Delta   oaiMessage `json:"delta"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

type oaiModelsResp struct {
	Data []ModelInfo `json:"data"`
}

func toOAIMessages(messages []Message) []oaiMessage {
	out := make([]oaiMessage, 0, len(messages))
	for _, m := range messages {
		om := oaiMessage{
			Role:       string(m.Role),
			Content:    m.Content,
			ToolCallID: m.ToolCallID,
			Name:       m.Name,
		}
		if m.Role == RoleTool {
			om.Role = "tool"
		}
		for _, tc := range m.ToolCalls {
			args, _ := json.Marshal(tc.Arguments)
			if tc.Arguments == nil {
				// вызов с неразобранными аргументами остаётся в истории: API
				// ждёт объект, а не null
				args = []byte("{}")
			}
			om.ToolCalls = append(om.ToolCalls, oaiToolCall{
				ID:   tc.ID,
				Type: "function",
				Function: oaiFuncCall{
					Name:      tc.Name,
					Arguments: string(args),
				},
			})
		}
		out = append(out, om)
	}
	return out
}

func toOAITools(tools []ToolDef) []oaiTool {
	out := make([]oaiTool, 0, len(tools))
	for _, t := range tools {
		out = append(out, oaiTool{
			Type: "function",
			Function: oaiFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}
	return out
}

func (o *OpenAILike) authHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	if o.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.apiKey)
	}
}

func (o *OpenAILike) Chat(ctx context.Context, messages []Message, tools []ToolDef) (*Response, error) {
	var data []byte
	status := http.StatusOK
	for {
		body := oaiRequest{
			Model:    o.model,
			Messages: toOAIMessages(messages),
			Tools:    toOAITools(tools),
		}
		o.applyEffort(&body)
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/chat/completions", bytes.NewReader(buf))
		if err != nil {
			return nil, err
		}
		o.authHeaders(req)
		resp, err := o.client.Do(req)
		if err != nil {
			return nil, err
		}
		status = resp.StatusCode
		data, _ = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			if (body.ReasoningEffort != "" || body.Reasoning != nil) && effortRejected(resp.StatusCode, data) {
				o.noEffort = true // модель не умеет уровень размышлений — повторяем без него
				continue
			}
			return nil, APIError(o.name, resp.StatusCode, data)
		}
		break
	}
	var or oaiResponse
	if err := json.Unmarshal(data, &or); err != nil {
		return nil, fmt.Errorf("decode response: %w (body: %s)", err, string(data))
	}
	if len(or.Choices) == 0 {
		// некоторые шлюзы отвечают 200 с объектом ошибки вместо choices
		var env struct {
			Error oaiError `json:"error"`
		}
		if json.Unmarshal(data, &env) == nil && env.Error.Message != "" {
			return nil, APIError(o.name, status, data)
		}
		return &Response{}, nil
	}
	msg := or.Choices[0].Message
	out := &Response{
		Content:   msg.Content,
		Reasoning: strings.TrimSpace(msg.ReasoningContent + msg.Reasoning),
		TokensIn:  or.Usage.PromptTokens,
		TokensOut: or.Usage.CompletionTokens,
	}
	for _, tc := range msg.ToolCalls {
		args, raw := parseArguments(tc.Function.Arguments)
		if tc.ID == "" {
			tc.ID = fmt.Sprintf("call_%d", len(out.ToolCalls))
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: args,
			RawArgs:   raw,
		})
	}
	return out, nil
}

// Stream delivers the reply as tokens and closes the channel; see StreamChat
// for the request itself.
func (o *OpenAILike) Stream(ctx context.Context, messages []Message, tools []ToolDef, out chan<- Token) error {
	defer close(out)
	_, err := o.StreamChat(ctx, messages, tools, func(d Delta) {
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

func (o *OpenAILike) Models(ctx context.Context) ([]string, error) {
	infos, err := o.ModelInfos(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(infos))
	for _, m := range infos {
		out = append(out, m.ID)
	}
	return out, nil
}

// ModelInfos is Models with whatever the catalog says about each model.
func (o *OpenAILike) ModelInfos(ctx context.Context) ([]ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", o.baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	o.authHeaders(req)
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, APIError(o.name, resp.StatusCode, data)
	}
	var mr oaiModelsResp
	if err := json.Unmarshal(data, &mr); err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0, len(mr.Data))
	for _, m := range mr.Data {
		// catalogs like KEYTRON Prime also list image, speech and embedding models;
		// the agent can only talk to chat ones (a missing kind means chat)
		if m.ID == "" || m.Kind != "" && m.Kind != "chat" || notChatName(m.ID) {
			continue
		}
		m.ID = strings.TrimPrefix(m.ID, "models/") // Gemini prefixes ids with models/
		out = append(out, m)
	}
	return out, nil
}

func (o *OpenAILike) Health(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", o.baseURL+"/models", nil)
	if err != nil {
		return err
	}
	o.authHeaders(req)
	resp, err := o.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("backend unhealthy: %d", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return APIError(o.name, resp.StatusCode, data)
	}
	return nil
}

// notChatName drops models a plain /models list mixes in without a kind (NVIDIA, Gemini, Mistral, Morph):
// embeddings, rerankers, safety classifiers, detectors and task-specific merge/compact/grep models cannot hold a conversation.
func notChatName(id string) bool {
	id = strings.ToLower(id)
	for _, w := range []string{
		"embed", "rerank", "nvclip", "safety", "nemoguard", "detector",
		"moderation", "tts", "transcribe", "whisper", "imagen", "veo-",
		"morph-v3-fast", "morph-v3-large", "morph-compactor", "warp-grep",
	} {
		if strings.Contains(id, w) {
			return true
		}
	}
	return false
}
