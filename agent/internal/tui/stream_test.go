package tui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/agent"
	"github.com/keytron/allan/agent/internal/backend"
	"github.com/keytron/allan/agent/internal/i18n"
	"github.com/keytron/allan/agent/internal/memory"
	"github.com/keytron/allan/agent/internal/tools"
)

// recordingBackend is a model that answers from a script and remembers what
// it was asked.
type recordingBackend struct {
	reply   string
	asked   [][]backend.Message
	answers int
}

func (b *recordingBackend) Name() string { return "recording" }
func (b *recordingBackend) Chat(_ context.Context, msgs []backend.Message, _ []backend.ToolDef) (*backend.Response, error) {
	b.asked = append(b.asked, msgs)
	b.answers++
	return &backend.Response{Content: b.reply, TokensIn: 5, TokensOut: b.answers}, nil
}
func (b *recordingBackend) Stream(context.Context, []backend.Message, []backend.ToolDef, chan<- backend.Token) error {
	return nil
}
func (b *recordingBackend) Models(context.Context) ([]string, error) { return nil, nil }
func (b *recordingBackend) Health(context.Context) error             { return nil }

// beginBusy puts the model into the state a running turn has.
func beginBusy(m *Model) {
	m.thinking = true
	m.thinkingSince = time.Now().Add(-time.Second)
	m.thinkingLabel = "Allan думает"
	m.turnModel = "stub/model"
	m.updateInputPlaceholder()
	m.appendMsg(Message{Kind: MsgYou, Text: "вопрос"}) // a turn always starts with the user's message
}

func typeText(m *Model, s string) {
	for _, r := range s {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func lastMessage(m *Model) Message { return m.messages[len(m.messages)-1] }

func countKind(m *Model, k MsgKind) int {
	n := 0
	for i := range m.messages {
		if m.messages[i].Kind == k {
			n++
		}
	}
	return n
}

func TestStreamedReplyGrowsInOneBlockAndFinalizesOnce(t *testing.T) {
	m := newTestModel()
	beginBusy(m)
	m.handleAgentEvent(agent.Event{Kind: "text_delta", Text: "При"})
	m.handleAgentEvent(agent.Event{Kind: "text_delta", Text: "вет"})
	if countKind(m, MsgAllan) != 1 {
		t.Fatalf("deltas opened %d reply blocks, want 1", countKind(m, MsgAllan))
	}
	live := lastMessage(m)
	if live.Text != "Привет" || !live.Streaming || m.liveIdx != len(m.messages)-1 {
		t.Fatalf("live block = %+v, liveIdx=%d", live, m.liveIdx)
	}
	if got := m.busyLabel(); got != "Allan отвечает" {
		t.Fatalf("busy label while answering = %q", got)
	}
	if strings.Contains(xansi.Strip(m.View()), "Привет") {
		t.Fatal("the second piece arrived inside the frame: its repaint must wait")
	}
	m.handleStreamMsg(streamFlushMsg{})
	if !strings.Contains(xansi.Strip(m.View()), "Привет") {
		t.Fatal("the partial reply is not on screen")
	}

	m.handleAgentEvent(agent.Event{Kind: "final", Text: "Привет"})
	if countKind(m, MsgAllan) != 1 {
		t.Fatalf("final duplicated the reply: %d blocks", countKind(m, MsgAllan))
	}
	done := lastMessage(m)
	if done.Streaming || done.Text != "Привет" || !strings.Contains(done.Meta, "stub/model") || done.Stopped {
		t.Fatalf("finalized block = %+v", done)
	}
	if m.liveIdx != -1 || m.answerAt.IsZero() {
		t.Fatalf("live block not closed: liveIdx=%d answerAt=%v", m.liveIdx, m.answerAt)
	}
	m.Update(agentDoneMsg{})
	if m.thinking || strings.Contains(m.View(), "Esc — остановить") {
		t.Fatal("the turn is over, the status line must go")
	}
}

func TestStreamRepaintsAtMostOncePerFrame(t *testing.T) {
	m := newTestModel()
	beginBusy(m)
	if cmd, _ := m.handleStreamMsg(agentEventMsg{ev: agent.Event{Kind: "text_delta", Text: "a"}}); cmd != nil {
		t.Fatal("the first piece is painted at once, nothing to schedule")
	}
	cmd, handled := m.handleStreamMsg(agentEventMsg{ev: agent.Event{Kind: "text_delta", Text: "b"}})
	if !handled || cmd == nil || !m.liveDirty || !m.liveFlush {
		t.Fatalf("second piece: handled=%v cmd=%v dirty=%v flush=%v", handled, cmd != nil, m.liveDirty, m.liveFlush)
	}
	for _, p := range []string{"c", "d", "e", "f"} {
		if cmd, _ := m.handleStreamMsg(agentEventMsg{ev: agent.Event{Kind: "text_delta", Text: p}}); cmd != nil {
			t.Fatal("only one repaint may be scheduled per frame")
		}
	}
	if got := lastMessage(m).Text; got != "abcdef" {
		t.Fatalf("text = %q", got)
	}
	m.handleStreamMsg(streamFlushMsg{})
	if m.liveDirty || m.liveFlush {
		t.Fatalf("flush left dirty=%v flush=%v", m.liveDirty, m.liveFlush)
	}
}

func TestStreamedReasoningIsUpdatedByItsEventNotDuplicated(t *testing.T) {
	m := newTestModel()
	beginBusy(m)
	m.handleAgentEvent(agent.Event{Kind: "reasoning_delta", Text: "ду"})
	if got := m.busyLabel(); got != "Allan размышляет" {
		t.Fatalf("busy label while reasoning = %q", got)
	}
	m.handleAgentEvent(agent.Event{Kind: "reasoning_delta", Text: "маю"})
	m.handleAgentEvent(agent.Event{Kind: "text_delta", Text: "Ответ"})
	if countKind(m, MsgThink) != 1 || countKind(m, MsgAllan) != 1 {
		t.Fatalf("blocks: think=%d reply=%d", countKind(m, MsgThink), countKind(m, MsgAllan))
	}
	think := m.messages[len(m.messages)-2]
	if think.Streaming || think.Text != "думаю" {
		t.Fatalf("think block = %+v", think)
	}
	// the complete reasoning arrives after the deltas: it updates the block
	m.handleAgentEvent(agent.Event{Kind: "reasoning", Text: "думаю, и довольно долго", Duration: 2 * time.Second})
	if countKind(m, MsgThink) != 1 {
		t.Fatalf("the reasoning event opened a second block: %d", countKind(m, MsgThink))
	}
	think = m.messages[len(m.messages)-2]
	if think.Text != "думаю, и довольно долго" || think.Duration != 2*time.Second {
		t.Fatalf("think block after the event = %+v", think)
	}
	m.handleAgentEvent(agent.Event{Kind: "final", Text: "Ответ"})
	if countKind(m, MsgThink) != 1 || countKind(m, MsgAllan) != 1 || m.pendingThink != -1 {
		t.Fatalf("blocks: think=%d reply=%d pendingThink=%d", countKind(m, MsgThink), countKind(m, MsgAllan), m.pendingThink)
	}
}

func TestReasoningWithoutStreamingStillGetsABlock(t *testing.T) {
	m := newTestModel()
	beginBusy(m)
	m.handleAgentEvent(agent.Event{Kind: "reasoning", Text: "всё сразу", Duration: time.Second})
	if countKind(m, MsgThink) != 1 || m.lastReasoning != "всё сразу" {
		t.Fatalf("think blocks = %d, lastReasoning = %q", countKind(m, MsgThink), m.lastReasoning)
	}
}

func TestInterruptedReplyKeepsWhatWasWritten(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()
	beginBusy(m)
	m.handleAgentEvent(agent.Event{Kind: "text_delta", Text: "Недописанный "})
	m.handleAgentEvent(agent.Event{Kind: "text_delta", Text: "ответ"})
	m.handleAgentEvent(agent.Event{Kind: "interrupted", Text: "Недописанный ответ"})
	m.Update(agentDoneMsg{})
	if countKind(m, MsgAllan) != 1 {
		t.Fatalf("reply blocks = %d", countKind(m, MsgAllan))
	}
	msg := lastMessage(m)
	if msg.Text != "Недописанный ответ" || !msg.Stopped || msg.Streaming {
		t.Fatalf("block after Esc = %+v", msg)
	}
	rendered := xansi.Strip(renderMessage(msg, 80))
	if !strings.Contains(rendered, "Недописанный ответ") || !strings.Contains(rendered, "⏹") {
		t.Fatalf("rendered:\n%s", rendered)
	}
}

func TestEnterWhileToolRunsIsASteerNotAQueue(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()
	beginBusy(m)
	m.runningTools = 1
	typeText(m, "используй postgres")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.queue) != 0 {
		t.Fatalf("a correction typed during a tool went to the queue: %v", m.queue)
	}
	if last := lastMessage(m); last.Kind != MsgSys || !strings.Contains(last.Text, "Уточнение передано") {
		t.Fatalf("last message = %+v", last)
	}
	if got := m.busyLabel(); got != "Выполняю инструменты" {
		t.Fatalf("busy label = %q", got)
	}
}

func TestEnterDuringHousekeepingCutsTheBookkeeping(t *testing.T) {
	m := newTestModel()
	beginBusy(m)
	canceled := false
	m.cancelRun = func() { canceled = true }
	m.housekeeping = true
	m.updateInputPlaceholder()
	if m.textarea.Placeholder == i18n.S(inputBusyPlaceholder) {
		t.Fatal("after the answer the input must look free")
	}
	typeText(m, "дальше")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.interruptNext != "дальше" || !canceled || m.housekeeping || len(m.queue) != 0 {
		t.Fatalf("next=%q canceled=%v housekeeping=%v queue=%v", m.interruptNext, canceled, m.housekeeping, m.queue)
	}
	// Esc in the same state just drops the bookkeeping, no "stopped" line
	m.housekeeping = true
	n := len(m.messages)
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !canceled || m.housekeeping || len(m.messages) != n {
		t.Fatalf("Esc during housekeeping: canceled=%v housekeeping=%v messages %d→%d", canceled, m.housekeeping, n, len(m.messages))
	}
}

func TestHousekeepingStartsOnlyAfterAQuietFinalAnswer(t *testing.T) {
	m := newTestModel()
	beginBusy(m)
	if cmd := m.handleAgentEvent(agent.Event{Kind: "final", Text: "готово"}); cmd == nil {
		t.Fatal("final must schedule the housekeeping check")
	}
	m.Update(houseCheckMsg{})
	if !m.housekeeping {
		t.Fatal("nothing followed the answer: the input should be free")
	}

	m.housekeeping = false
	m.handleAgentEvent(agent.Event{Kind: "final", Text: "ещё"})
	m.handleAgentEvent(agent.Event{Kind: "steer", Text: "а теперь другое"})
	m.Update(houseCheckMsg{})
	if m.housekeeping {
		t.Fatal("a steer followed the answer: the turn is still going")
	}
}

func TestRestoreHidesTheInterruptedNote(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()
	m.Restore([]memory.ConvMessage{
		{Role: "assistant", Content: "Часть ответа\n\n" + interruptedNote},
		{Role: "assistant", Content: interruptedNote},
		{Role: "assistant", Content: "Целый ответ"},
	})
	var replies []Message
	for _, msg := range m.messages {
		if msg.Kind == MsgAllan {
			replies = append(replies, msg)
		}
	}
	if len(replies) != 3 {
		t.Fatalf("replies = %d", len(replies))
	}
	if replies[0].Text != "Часть ответа" || !replies[0].Stopped {
		t.Fatalf("cut reply = %+v", replies[0])
	}
	if replies[1].Text != "" || !replies[1].Stopped {
		t.Fatalf("note-only reply = %+v", replies[1])
	}
	if replies[2].Text != "Целый ответ" || replies[2].Stopped {
		t.Fatalf("whole reply = %+v", replies[2])
	}
	for _, r := range replies {
		if strings.Contains(xansi.Strip(renderMessage(r, 80)), "Ответ прерван пользователем") {
			t.Fatal("the model-facing note leaked on screen")
		}
	}
}

func TestWebSlashSettings(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()

	// without a gateway key: an explanation instead of a picker or a turn
	m.handleWebSlash(nil)
	if m.picker != nil || lastMessage(m).Kind != MsgWarn || !strings.Contains(lastMessage(m).Text, "allan key set keytron") {
		t.Fatalf("no key: picker=%v last=%+v", m.picker != nil, lastMessage(m))
	}
	m.handleWebSlash([]string{"что", "нового"})
	if m.thinking {
		t.Fatal("/web <query> must not start a turn without a key")
	}

	m.Cfg.Providers["keytron"] = config.ProviderConfig{Type: "openai", APIKey: "k", BaseURL: "http://127.0.0.1:9/v1"}
	m.handleWebSlash(nil)
	if m.picker == nil || len(m.picker.items) != 2+len(tools.WebEngines) {
		t.Fatalf("picker = %+v", m.picker)
	}
	current := 0
	for _, it := range m.picker.items {
		if it.Current {
			current++
		}
	}
	if current != 2 { // state + engine
		t.Fatalf("marked choices = %d", current)
	}
	m.closePicker()

	m.handleWebSlash([]string{"off"})
	if !m.Cfg.Tools.Web.Disabled || m.Ag.Tools.IsActive("web_search") {
		t.Fatalf("/web off: disabled=%v registered=%v", m.Cfg.Tools.Web.Disabled, m.Ag.Tools.IsActive("web_search"))
	}
	m.handleWebSlash([]string{"on"})
	if m.Cfg.Tools.Web.Disabled || !m.Ag.Tools.IsActive("web_search") {
		t.Fatalf("/web on: disabled=%v registered=%v", m.Cfg.Tools.Web.Disabled, m.Ag.Tools.IsActive("web_search"))
	}
	m.handleWebSlash([]string{"engine", "Brave"})
	if m.Cfg.Tools.Web.Engine != "brave" || lastMessage(m).Kind != MsgSys {
		t.Fatalf("engine = %q, last = %+v", m.Cfg.Tools.Web.Engine, lastMessage(m))
	}
	m.handleWebSlash([]string{"engine", "nope"})
	if lastMessage(m).Kind != MsgWarn || m.Cfg.Tools.Web.Engine != "brave" {
		t.Fatalf("unknown engine: last = %+v", lastMessage(m))
	}
	m.handleWebSlash([]string{"limit", "9"})
	if m.Cfg.Tools.Web.Limit != 9 {
		t.Fatalf("limit = %d", m.Cfg.Tools.Web.Limit)
	}
	m.handleWebSlash([]string{"limit", "99"})
	if m.Cfg.Tools.Web.Limit != 9 || lastMessage(m).Kind != MsgWarn {
		t.Fatalf("limit out of range: %d, last = %+v", m.Cfg.Tools.Web.Limit, lastMessage(m))
	}
	// what the settings touched must survive a save
	saved, _, err := config.Load()
	if err != nil || saved.Tools.Web.Limit != 9 || saved.Tools.Web.Engine != "brave" {
		t.Fatalf("saved web settings = %+v (err %v)", saved.Tools.Web, err)
	}
	if !strings.Contains(m.webSummary(), "brave") || !strings.Contains(m.webSummary(), "9") {
		t.Fatalf("web summary = %q", m.webSummary())
	}
}

func TestWebSlashCompletionsAndBusySafety(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()
	var names []string
	for _, c := range m.completionsFor("/web ") {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "on,off,engine,limit" {
		t.Fatalf("/web completions = %v", names)
	}
	if got := len(m.completionsFor("/web engine ")); got != len(tools.WebEngines) {
		t.Fatalf("engine completions = %d", got)
	}
	if !isSafeWhileBusy("/web") || !isSafeWhileBusy("/web off") || !isSafeWhileBusy("/web engine searxng") {
		t.Fatal("the /web settings must run while the agent is busy")
	}
	if isSafeWhileBusy("/web weather in Oslo") {
		t.Fatal("/web <query> is a turn, it must wait")
	}
	if len(MatchSlash("/we")) != 1 || MatchSlash("/we")[0].Name != "/web" {
		t.Fatal("/web is missing from the slash popup")
	}
}

func TestWebTurnSearchesThenHandsTheResultsToTheModel(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" || r.Header.Get("Authorization") != "Bearer kp-test" {
			http.Error(w, "unexpected request", http.StatusForbidden)
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		io.WriteString(w, `{"object":"search","engines":["searxng"],"results":[{"title":"Go 1.26 Release Notes","url":"https://go.dev/doc/go1.26","snippet":"simd package","source":"web"}],"errors":[]}`)
	}))
	defer srv.Close()

	be := &recordingBackend{reply: "В Go 1.26 появился пакет simd [1]."}
	cfg := config.Default()
	m := New(cfg, agent.New(cfg, be, tools.NewRegistry(), nil, nil, nil, "/tmp"), "/tmp", "test")
	m.width = 100
	m.height = 30
	beginBusy(m)
	events := make(chan agent.Event, 64)
	tool := tools.NewWebSearchTool(srv.URL+"/v1", "kp-test", "", 0)
	m.webTurn(context.Background(), tool, "что нового в Go 1.26", events)

	var kinds []string
	for ev := range events { // the run closes the channel when it is over
		kinds = append(kinds, ev.Kind)
		m.handleAgentEvent(ev)
	}
	if strings.Join(kinds, " ") != "tool_call tool_result final" {
		t.Fatalf("events = %v", kinds)
	}
	toolMsg := m.messages[len(m.messages)-2]
	if toolMsg.Kind != MsgToolBlock || toolMsg.Tool != "web_search" || toolMsg.Status != "done" || !strings.Contains(toolMsg.Text, "Go 1.26 Release Notes") {
		t.Fatalf("tool block = %+v", toolMsg)
	}
	if lastMessage(m).Kind != MsgAllan || !strings.Contains(lastMessage(m).Text, "simd [1]") {
		t.Fatalf("reply = %+v", lastMessage(m))
	}
	asked := be.asked[0]
	last := asked[len(asked)-1]
	if last.Role != backend.RoleUser || !strings.HasPrefix(last.Content, "что нового в Go 1.26") ||
		!strings.Contains(last.Content, "Веб-поиск по твоему запросу уже выполнен") || !strings.Contains(last.Content, "https://go.dev/doc/go1.26") {
		t.Fatalf("the model did not get question+results:\n%s", last.Content)
	}
	// a failed search is reported and the model is told to answer without it
	be.reply = "Поиск не работал, отвечаю по памяти."
	events = make(chan agent.Event, 64)
	m.webTurn(context.Background(), tools.NewWebSearchTool(srv.URL+"/v1", "wrong-key", "", 0), "ещё раз", events)
	for ev := range events {
		m.handleAgentEvent(ev)
	}
	last = be.asked[1][len(be.asked[1])-1]
	if !strings.Contains(last.Content, "Веб-поиск не удался") {
		t.Fatalf("failed search note missing:\n%s", last.Content)
	}
	toolMsg = m.messages[len(m.messages)-2]
	if toolMsg.Status != "error" || !strings.Contains(toolMsg.Text, "HTTP 403") {
		t.Fatalf("failed tool block = %+v", toolMsg)
	}
}
