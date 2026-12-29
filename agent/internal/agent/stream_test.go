package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/backend"
	"github.com/keytron/allan/agent/internal/tools"
)

// scriptedBackend is a backend.Streamer whose every call plays back one step:
// a few deltas, then the complete reply (or an error).
type scriptedBackend struct {
	steps    []scriptStep
	calls    int
	onDeltas func(ctx context.Context, call int) // runs after the step's deltas were handed out
	seen     [][]backend.Message
}

type scriptStep struct {
	deltas []backend.Delta
	resp   *backend.Response
	err    error
}

func (b *scriptedBackend) Name() string { return "scripted" }

func (b *scriptedBackend) StreamChat(ctx context.Context, msgs []backend.Message, _ []backend.ToolDef, onDelta func(backend.Delta)) (*backend.Response, error) {
	call := b.calls
	b.calls++
	b.seen = append(b.seen, msgs)
	step := b.steps[call]
	for _, d := range step.deltas {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		onDelta(d)
	}
	if b.onDeltas != nil {
		b.onDeltas(ctx, call)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return step.resp, step.err
}

func (b *scriptedBackend) Chat(context.Context, []backend.Message, []backend.ToolDef) (*backend.Response, error) {
	return nil, errors.New("Chat must not be called on a streaming backend")
}
func (b *scriptedBackend) Stream(context.Context, []backend.Message, []backend.ToolDef, chan<- backend.Token) error {
	return nil
}
func (b *scriptedBackend) Models(context.Context) ([]string, error) { return nil, nil }
func (b *scriptedBackend) Health(context.Context) error             { return nil }

type recordingTool struct {
	runs int
	// cancel simulates the user pressing Esc while the tool is running
	cancel context.CancelFunc
}

func (t *recordingTool) Name() string           { return "probe" }
func (t *recordingTool) Description() string    { return "records that it ran" }
func (t *recordingTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *recordingTool) Run(ctx context.Context, _ map[string]any) (string, error) {
	t.runs++
	if t.cancel != nil {
		t.cancel() // Esc: a long job the user gets tired of
		<-ctx.Done()
		return "", ctx.Err()
	}
	return "probed", nil
}

func runTurn(t *testing.T, be backend.Backend, reg *tools.Registry, input string, prepare func(ctx context.CancelFunc, ag *Agent)) []Event {
	t.Helper()
	ag := New(config.Default(), be, reg, nil, nil, nil, ".")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if prepare != nil {
		prepare(cancel, ag)
	}
	events := make(chan Event, 256)
	done := make(chan struct{})
	go func() {
		ag.Run(ctx, input, events)
		close(done)
	}()
	var out []Event
	for ev := range events {
		out = append(out, ev)
	}
	<-done
	return out
}

func kinds(events []Event) string {
	var b strings.Builder
	for _, ev := range events {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(ev.Kind)
	}
	return b.String()
}

func lastText(events []Event, kind string) (Event, bool) {
	var found Event
	ok := false
	for _, ev := range events {
		if ev.Kind == kind {
			found, ok = ev, true
		}
	}
	return found, ok
}

func TestRunStreamsTheReplyBeforeFinal(t *testing.T) {
	be := &scriptedBackend{steps: []scriptStep{{
		deltas: []backend.Delta{{Reasoning: "ду"}, {Reasoning: "маю"}, {Text: "При"}, {Text: "вет"}},
		resp:   &backend.Response{Content: "Привет", Reasoning: "думаю", TokensIn: 3, TokensOut: 2},
	}}}
	events := runTurn(t, be, tools.NewRegistry(), "hi", nil)

	if got, want := kinds(events), "reasoning_delta reasoning_delta text_delta text_delta reasoning final"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if r, ok := lastText(events, "reasoning"); !ok || r.Text != "думаю" || r.Duration <= 0 {
		t.Fatalf("reasoning event = %+v", r)
	}
	if f, ok := lastText(events, "final"); !ok || f.Text != "Привет" {
		t.Fatalf("final event = %+v", f)
	}
}

func TestSteerTypedWhileTheModelWritesIsAnsweredInSameTurn(t *testing.T) {
	be := &scriptedBackend{
		steps: []scriptStep{
			{deltas: []backend.Delta{{Text: "Первая "}, {Text: "часть"}}, resp: &backend.Response{Content: "Первая часть ответа"}},
			{deltas: []backend.Delta{{Text: "Учёл"}}, resp: &backend.Response{Content: "Учёл уточнение"}},
		},
	}
	var agent *Agent
	events := runTurn(t, be, tools.NewRegistry(), "начни", func(_ context.CancelFunc, ag *Agent) {
		agent = ag
		be.onDeltas = func(_ context.Context, call int) {
			if call == 0 {
				ag.Steer("уточнение: сделай короче")
			}
		}
	})

	want := "text_delta text_delta final steer text_delta final"
	if got := kinds(events); got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if be.calls != 2 {
		t.Fatalf("model calls = %d, want 2", be.calls)
	}
	// the second model call must see the first answer followed by the correction
	second := be.seen[1]
	n := len(second)
	if n < 3 || second[n-2].Role != backend.RoleAssistant || second[n-2].Content != "Первая часть ответа" ||
		second[n-1].Role != backend.RoleUser || second[n-1].Content != "уточнение: сделай короче" {
		t.Fatalf("model did not see answer+steer: %+v", second[n-3:])
	}
	if agent.lastInput != "начни" {
		t.Fatalf("lastInput = %q: /retry must repeat the request, not the correction", agent.lastInput)
	}
}

func TestEscKeepsWhatWasAlreadyWritten(t *testing.T) {
	be := &scriptedBackend{steps: []scriptStep{{
		deltas: []backend.Delta{{Text: "Недописанный "}, {Text: "ответ"}},
		resp:   &backend.Response{Content: "Недописанный ответ целиком"},
	}}}
	var agent *Agent
	events := runTurn(t, be, tools.NewRegistry(), "расскажи", func(cancel context.CancelFunc, ag *Agent) {
		agent = ag
		be.onDeltas = func(context.Context, int) { cancel() }
	})

	if got, want := kinds(events), "text_delta text_delta interrupted"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
	ev, _ := lastText(events, "interrupted")
	if ev.Text != "Недописанный ответ" {
		t.Fatalf("interrupted text = %q", ev.Text)
	}
	last := agent.History[len(agent.History)-1]
	if last.Role != backend.RoleAssistant || last.Content != "Недописанный ответ\n\n"+InterruptedNote {
		t.Fatalf("history tail = %+v", last)
	}
}

func TestEscWithNothingWrittenStillLeavesAValidHistory(t *testing.T) {
	be := &scriptedBackend{steps: []scriptStep{{resp: &backend.Response{Content: "never seen"}}}}
	var agent *Agent
	events := runTurn(t, be, tools.NewRegistry(), "долго думай", func(cancel context.CancelFunc, ag *Agent) {
		agent = ag
		be.onDeltas = func(context.Context, int) { cancel() }
	})
	if got := kinds(events); got != "interrupted" {
		t.Fatalf("events = %q", got)
	}
	if ev, _ := lastText(events, "interrupted"); ev.Text != "" {
		t.Fatalf("nothing was written, text = %q", ev.Text)
	}
	// providers such as Anthropic refuse an empty assistant message: the note stands in
	last := agent.History[len(agent.History)-1]
	if last.Role != backend.RoleAssistant || last.Content != InterruptedNote {
		t.Fatalf("history tail = %+v", last)
	}
}

func TestEscDuringToolStopsTheTurnWithoutAnotherModelCall(t *testing.T) {
	tool := &recordingTool{}
	be := &scriptedBackend{steps: []scriptStep{{
		deltas: []backend.Delta{{Text: "Запускаю"}},
		resp:   &backend.Response{Content: "Запускаю", ToolCalls: []backend.ToolCall{{ID: "c1", Name: "probe", Arguments: map[string]any{}}}},
	}}}
	var agent *Agent
	reg := tools.NewRegistry()
	reg.Register(tool)
	events := runTurn(t, be, reg, "запусти", func(cancel context.CancelFunc, ag *Agent) {
		agent = ag
		tool.cancel = cancel
	})

	if got, want := kinds(events), "text_delta tool_call tool_result interrupted"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if be.calls != 1 {
		t.Fatalf("model was asked again after Esc: %d calls", be.calls)
	}
	if res, _ := lastText(events, "tool_result"); !res.IsError {
		t.Fatalf("cancelled tool must be reported as an error: %+v", res)
	}
	last := agent.History[len(agent.History)-1]
	if last.Role != backend.RoleTool || last.ToolCallID != "c1" {
		t.Fatalf("history must end with the tool result, got %+v", last)
	}
}

func TestToolCallWithBrokenArgumentsIsReportedNotRun(t *testing.T) {
	tool := &recordingTool{}
	reg := tools.NewRegistry()
	reg.Register(tool)
	be := &scriptedBackend{steps: []scriptStep{
		{resp: &backend.Response{ToolCalls: []backend.ToolCall{{ID: "c1", Name: "probe", RawArgs: `{"x": `}}}},
		{resp: &backend.Response{Content: "исправился"}},
	}}
	events := runTurn(t, be, reg, "запусти", nil)

	res, ok := lastText(events, "tool_result")
	if !ok || !res.IsError || !strings.Contains(res.Result, "не JSON-объект") || !strings.Contains(res.Result, `{"x": `) {
		t.Fatalf("tool result = %+v", res)
	}
	if tool.runs != 0 {
		t.Fatalf("tool ran %d times with broken arguments", tool.runs)
	}
	if f, _ := lastText(events, "final"); f.Text != "исправился" {
		t.Fatalf("events = %s", kinds(events))
	}
}

func TestEmptyReplyIsReportedAndLeftOutOfHistory(t *testing.T) {
	be := &scriptedBackend{steps: []scriptStep{{resp: &backend.Response{}}}}
	var agent *Agent
	events := runTurn(t, be, tools.NewRegistry(), "привет", func(_ context.CancelFunc, ag *Agent) { agent = ag })
	if got := kinds(events); got != "warn" {
		t.Fatalf("events = %q", got)
	}
	if ev, _ := lastText(events, "warn"); ev.Text != emptyReplyNote {
		t.Fatalf("warn = %q", ev.Text)
	}
	last := agent.History[len(agent.History)-1]
	if last.Role != backend.RoleUser {
		t.Fatalf("an empty assistant reply must not stay in the history: %+v", last)
	}
}

type plainBackend struct{ resp *backend.Response }

func (p *plainBackend) Name() string { return "plain" }
func (p *plainBackend) Chat(context.Context, []backend.Message, []backend.ToolDef) (*backend.Response, error) {
	return p.resp, nil
}
func (p *plainBackend) Stream(context.Context, []backend.Message, []backend.ToolDef, chan<- backend.Token) error {
	return nil
}
func (p *plainBackend) Models(context.Context) ([]string, error) { return nil, nil }
func (p *plainBackend) Health(context.Context) error             { return nil }

func TestPlainBackendWithoutStreamingStillAnswers(t *testing.T) {
	be := &plainBackend{resp: &backend.Response{Content: "целиком"}}
	events := runTurn(t, be, tools.NewRegistry(), "hi", nil)
	if got, want := kinds(events), "final"; got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if f, _ := lastText(events, "final"); f.Text != "целиком" {
		t.Fatalf("final = %q", f.Text)
	}
}

func TestRunPrefacedShowsTheNoteToTheModelOnly(t *testing.T) {
	be := &scriptedBackend{steps: []scriptStep{{resp: &backend.Response{Content: "вот что нашёл"}}}}
	var agent *Agent
	agent = New(config.Default(), be, tools.NewRegistry(), nil, nil, nil, ".")
	events := make(chan Event, 16)
	agent.RunPrefaced(context.Background(), "что нового в Go?", "[результаты поиска]", events)
	for range events {
	}
	if be.calls != 1 {
		t.Fatalf("calls = %d", be.calls)
	}
	first := be.seen[0]
	n := len(first)
	if first[n-1].Role != backend.RoleUser || !strings.Contains(first[n-1].Content, "[результаты поиска]") ||
		!strings.HasPrefix(first[n-1].Content, "что нового в Go?") {
		t.Fatalf("model did not get the note after the question: %+v", first[n-1])
	}
	if agent.lastInput != "что нового в Go?" {
		t.Fatalf("lastInput = %q, the note must not count as the user's request", agent.lastInput)
	}
}
