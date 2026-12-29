package backend

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/keytron/allan/agent/config"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
	// RawArgs — аргументы, которые не оказались JSON-объектом: тогда
	// Arguments пуст, а агент сообщает модели об ошибке вместо вызова.
	RawArgs string `json:"-"`
}

type Response struct {
	Content   string
	Reasoning string // рассуждения модели, если провайдер их отдаёт
	ToolCalls []ToolCall
	TokensIn  int
	TokensOut int
	Stop      string
}

type Token struct {
	Text      string
	Reasoning string
	ToolCall  *ToolCall
	Done      bool
	Err       error
}

type Backend interface {
	Name() string
	Chat(ctx context.Context, messages []Message, tools []ToolDef) (*Response, error)
	Stream(ctx context.Context, messages []Message, tools []ToolDef, out chan<- Token) error
	Models(ctx context.Context) ([]string, error)
	Health(ctx context.Context) error
}

// ModelInfo is a catalog entry. Plain OpenAI-compatible servers fill only ID;
// KEYTRON Prime and OpenRouter-style catalogs add the rest.
type ModelInfo struct {
	ID      string     `json:"id"`
	Kind    string     `json:"kind"`
	Name    string     `json:"name"`
	OwnedBy string     `json:"owned_by"`
	Free    *bool      `json:"free"`
	Price   *ModelCost `json:"price"`
	Caps    []string   `json:"caps"`
	Context int        `json:"context"`
	Worker  string     `json:"worker"` // KEYTRON: the user's computer that serves the model
	Pick    string     `json:"pick"`   // KEYTRON: "recent" or "popular" — the short list for the menu
}

// ModelCost is dollars per million tokens.
type ModelCost struct {
	In  *float64 `json:"in"`
	Out *float64 `json:"out"`
}

// ModelLister is implemented by backends whose catalog carries more than names.
type ModelLister interface {
	ModelInfos(ctx context.Context) ([]ModelInfo, error)
}

// EffortLevels — уровни размышлений, которые понимает /think.
var EffortLevels = []string{"off", "low", "medium", "high", "max"}

// EffortSetter — бэкенд, умеющий передавать модели уровень размышлений.
type EffortSetter interface {
	SetEffort(level string)
}

func New(cfg *config.Config) (Backend, error) {
	b, err := newBackend(cfg)
	if err == nil {
		if s, ok := b.(EffortSetter); ok {
			s.SetEffort(cfg.ThinkFor(cfg.Backend.Type, cfg.Backend.Model))
		}
	}
	return b, err
}

// effortRejected — провайдер отверг параметр размышлений (модель его не знает):
// такой запрос повторяется без него.
func effortRejected(status int, body []byte) bool {
	if status != 400 && status != 422 {
		return false
	}
	b := strings.ToLower(string(body))
	for _, w := range []string{"reasoning", "effort", "think", "output_config"} {
		if strings.Contains(b, w) {
			return true
		}
	}
	return false
}

func newBackend(cfg *config.Config) (Backend, error) {
	if p, ok := cfg.Providers[cfg.Backend.Type]; ok {
		model := cfg.Backend.Model
		switch p.Type {
		case "anthropic":
			return NewAnthropic(p.APIKey, model, p.BaseURL), nil
		case "openai":
			return NewOpenAILike(cfg.Backend.Type, p.BaseURL, p.APIKey, model), nil
		case "gigachat":
			return NewGigaChat(p.BaseURL, p.APIKey, model), nil
		}
	}
	switch cfg.Backend.Type {
	case "anthropic":
		return NewAnthropic(cfg.Backend.APIKey, cfg.Backend.Model, cfg.Backend.BaseURL), nil
	case "openai":
		base := cfg.Backend.BaseURL
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		return NewOpenAILike("openai", base, cfg.Backend.APIKey, cfg.Backend.Model), nil
	case "gigachat":
		return NewGigaChat(cfg.Backend.BaseURL, cfg.Backend.APIKey, cfg.Backend.Model), nil
	case "ollama":
		base := cfg.Backend.BaseURL
		if base == "" {
			base = "http://localhost:11434/v1"
		}
		return NewOpenAILike("ollama", base, "", cfg.Backend.Model), nil
	case "llamacpp":
		base := cfg.Backend.BaseURL
		if base == "" {
			base = "http://localhost:8080/v1"
		}
		return NewOpenAILike("llamacpp", base, "", cfg.Backend.Model), nil
	case "lmstudio":
		base := cfg.Backend.BaseURL
		if base == "" {
			base = "http://localhost:1234/v1"
		}
		return NewOpenAILike("lmstudio", base, "", cfg.Backend.Model), nil
	default:
		return nil, fmt.Errorf("unknown backend type: %s", cfg.Backend.Type)
	}
}

// Detect tries to find an available local backend.
// Returns the type name on success, or empty string if none.
func Detect(ctx context.Context) string {
	candidates := []struct {
		name string
		url  string
	}{
		{"ollama", "http://localhost:11434/v1/models"},
		{"llamacpp", "http://localhost:8080/v1/models"},
		{"lmstudio", "http://localhost:1234/v1/models"},
	}
	client := &http.Client{Timeout: 600 * time.Millisecond}
	for _, c := range candidates {
		req, err := http.NewRequestWithContext(ctx, "GET", c.url, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 500 {
				return c.name
			}
		}
	}
	return ""
}
