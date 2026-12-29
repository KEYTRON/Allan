package agent

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/backend"
	"github.com/keytron/allan/agent/internal/tools"
)

func TestTruncateStringUTF8(t *testing.T) {
	s := "Привет, мир! Проверка обрезки кириллицы"
	got := truncateString(s, 10)
	if !utf8.ValidString(got) {
		t.Fatalf("invalid UTF-8 after truncate: %q", got)
	}
	if len([]rune(got)) != 10 {
		t.Fatalf("rune length = %d, want 10", len([]rune(got)))
	}
}

type mockTool struct {
	onRun func()
}

func (m *mockTool) Name() string           { return "demo" }
func (m *mockTool) Description() string    { return "demo tool" }
func (m *mockTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (m *mockTool) Run(_ context.Context, _ map[string]any) (string, error) {
	if m.onRun != nil {
		m.onRun()
	}
	return "tool-ok", nil
}

type steerMockBackend struct {
	step        int
	sawSteerMsg bool
}

func (b *steerMockBackend) Name() string { return "mock" }
func (b *steerMockBackend) Chat(_ context.Context, msgs []backend.Message, _ []backend.ToolDef) (*backend.Response, error) {
	b.step++
	if b.step == 1 {
		return &backend.Response{
			ToolCalls: []backend.ToolCall{{ID: "tc1", Name: "demo", Arguments: map[string]any{}}},
		}, nil
	}
	for _, m := range msgs {
		if m.Role == backend.RoleUser && strings.Contains(m.Content, "focus on tests") {
			b.sawSteerMsg = true
		}
	}
	return &backend.Response{Content: "done with steer"}, nil
}
func (b *steerMockBackend) Stream(context.Context, []backend.Message, []backend.ToolDef, chan<- backend.Token) error {
	return nil
}
func (b *steerMockBackend) Models(context.Context) ([]string, error) { return nil, nil }
func (b *steerMockBackend) Health(context.Context) error             { return nil }

func TestAgentSteerMidTurn(t *testing.T) {
	cfg := config.Default()
	be := &steerMockBackend{}
	reg := tools.NewRegistry()
	var ag *Agent
	reg.Register(&mockTool{onRun: func() {
		ag.Steer("focus on tests")
	}})
	ag = New(cfg, be, reg, nil, nil, nil, ".")

	events := make(chan Event, 16)
	go ag.Run(context.Background(), "start task", events)
	sawSteerEvent := false
	for ev := range events {
		if ev.Kind == "steer" && ev.Text == "focus on tests" {
			sawSteerEvent = true
		}
	}
	if !sawSteerEvent {
		t.Fatal("expected steer event from agent loop")
	}
	if !be.sawSteerMsg {
		t.Fatal("backend did not see injected steering user message on next step")
	}
}

type compactMockBackend struct{}

func (compactMockBackend) Name() string { return "mock" }
func (compactMockBackend) Chat(_ context.Context, _ []backend.Message, _ []backend.ToolDef) (*backend.Response, error) {
	return &backend.Response{Content: "- goal: fix CLI\n- next: run tests", TokensIn: 100, TokensOut: 20}, nil
}
func (compactMockBackend) Stream(context.Context, []backend.Message, []backend.ToolDef, chan<- backend.Token) error {
	return nil
}
func (compactMockBackend) Models(context.Context) ([]string, error) { return nil, nil }
func (compactMockBackend) Health(context.Context) error             { return nil }

func TestCompactDetailed(t *testing.T) {
	cfg := config.Default()
	ag := New(cfg, compactMockBackend{}, tools.NewRegistry(), nil, nil, nil, ".")
	ag.History = []backend.Message{
		{Role: backend.RoleUser, Content: strings.Repeat("длинное сообщение пользователя ", 20)},
		{Role: backend.RoleAssistant, Content: strings.Repeat("подробный ответ ассистента ", 20)},
		{Role: backend.RoleUser, Content: "ещё вопрос"},
		{Role: backend.RoleAssistant, Content: "ещё ответ"},
	}
	res, err := ag.CompactDetailed(context.Background())
	if err != nil {
		t.Fatalf("CompactDetailed: %v", err)
	}
	if res.BeforeMsgs != 4 || res.AfterMsgs != 4 || res.BeforeTokens <= res.AfterTokens {
		t.Fatalf("unexpected CompactResult: %+v", res)
	}
	if !strings.Contains(res.Summary, "fix CLI") {
		t.Fatalf("unexpected summary: %q", res.Summary)
	}
}
