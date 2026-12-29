package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/agent"
	"github.com/keytron/allan/agent/internal/i18n"
	"github.com/keytron/allan/agent/internal/tools"
)

func newTestModel() *Model {
	cfg := config.Default()
	ag := agent.New(cfg, nil, tools.NewRegistry(), nil, nil, nil, "/tmp")
	m := New(cfg, ag, "/tmp", "0.4.14")
	m.width = 100
	m.height = 30
	m.recalcLayout()
	return m
}

func TestBusyTypingQueueAndExpandToggle(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()
	m.thinking = true
	m.thinkingSince = time.Now()
	m.thinkingLabel = "Allan думает"
	m.updateInputPlaceholder()

	// 1. User must be able to type characters while the agent is busy.
	for _, r := range "check tests" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if got := m.textarea.Value(); got != "check tests" {
		t.Fatalf("textarea while busy = %q, want %q", got, "check tests")
	}

	// 2. Pressing Enter while busy queues the message instead of dropping it.
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.queue) != 1 || m.queue[0] != "check tests" {
		t.Fatalf("queue = %v, want [check tests]", m.queue)
	}
	if m.textarea.Value() != "" {
		t.Fatalf("textarea should clear after queuing, got %q", m.textarea.Value())
	}

	// 3. Pressing Up on empty input pops the queued message back for editing.
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if len(m.queue) != 0 || m.textarea.Value() != "check tests" {
		t.Fatalf("Up did not pop queued message: queue=%v input=%q", m.queue, m.textarea.Value())
	}

	// 4. Alt+Enter while tools are running injects a steering message.
	m.runningTools = 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if m.textarea.Value() != "" {
		t.Fatalf("textarea should clear after Alt+Enter steer")
	}

	// 5. Ctrl+O toggles expand/collapse across think, tool, and compact blocks.
	m.appendMsg(Message{Kind: MsgThink, Text: "line1\nline2\nline3\nline4\nline5"})
	m.appendMsg(Message{Kind: MsgToolBlock, Tool: "bash", Args: `{"command":"ls"}`, Status: "done", Text: "a\nb\nc\nd\ne\nf\ng", Duration: 250 * time.Millisecond})
	m.appendMsg(Message{Kind: MsgCompact, Text: "summary line 1\nsummary line 2", Compact: &CompactInfo{BeforeMsgs: 12, AfterMsgs: 4, BeforeTokens: 4000, AfterTokens: 600, UsedMorph: true}})

	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if !m.expandAll {
		t.Fatal("expected expandAll=true after Ctrl+O")
	}
	for _, msg := range m.messages {
		if msg.Expandable() && !msg.Expanded {
			t.Fatalf("expandable msg kind=%d stayed collapsed after Ctrl+O", msg.Kind)
		}
	}
	// Verify expanded renders contain full content & metadata.
	for _, msg := range m.messages {
		if msg.Kind == MsgCompact {
			rendered := renderMessage(msg, 80)
			if !strings.Contains(rendered, "Morph") || !strings.Contains(rendered, "12 → 4") {
				t.Fatalf("compact card missing metrics: %s", rendered)
			}
		}
		if msg.Kind == MsgToolBlock {
			rendered := renderMessage(msg, 80)
			if !strings.Contains(rendered, "250ms") || !strings.Contains(rendered, "ls") {
				t.Fatalf("expanded tool block missing details: %s", rendered)
			}
		}
	}
}

func TestHandleLangFormatsArguments(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()
	m.handleLang([]string{"en"})
	last := m.messages[len(m.messages)-1].Text
	if strings.Contains(last, "%s") || !strings.Contains(last, "English") {
		t.Fatalf("/lang en output broken: %q", last)
	}
	m.handleLang([]string{"xx"})
	last = m.messages[len(m.messages)-1].Text
	if strings.Contains(last, "%s") || !strings.Contains(last, "xx") {
		t.Fatalf("/lang xx output broken: %q", last)
	}
}

func TestSlashPopupArrowsTabAndCleanOverlay(t *testing.T) {
	defer i18n.Set(i18n.Ru)
	m := newTestModel()
	initialMsgs := len(m.messages)

	// Type "/" -> popup opens with /model, /usage, /compact visible right at the top.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.popupOpen || len(m.popupItems) < 10 {
		t.Fatalf("expected slash popup open, got open=%v items=%d", m.popupOpen, len(m.popupItems))
	}
	if m.popupSelected != 0 {
		t.Fatalf("initial popupSelected = %d, want 0", m.popupSelected)
	}
	// Down arrow moves selection; Up moves back.
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.popupSelected != 2 || m.popupItems[m.popupSelected].Name != "/compact" {
		t.Fatalf("after 2x Down: selected=%d item=%v, want /compact", m.popupSelected, m.popupItems[m.popupSelected].Name)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.popupSelected != 1 || m.popupItems[m.popupSelected].Name != "/usage" {
		t.Fatalf("after Up: selected=%d item=%v, want /usage", m.popupSelected, m.popupItems[m.popupSelected].Name)
	}

	// Tab on "/memory" inserts "/memory " and immediately keeps subcommand popup open for arrow navigation.
	m.textarea.SetValue("/mem")
	m.updatePopup()
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.textarea.Value() != "/memory " {
		t.Fatalf("after Tab on /mem: input=%q, want '/memory '", m.textarea.Value())
	}
	if !m.popupOpen || len(m.popupItems) < 3 {
		t.Fatalf("expected subcommand popup open right after Tab, got open=%v items=%d", m.popupOpen, len(m.popupItems))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.popupSelected != 1 {
		t.Fatalf("subcommand Down arrow did not advance selection: %d", m.popupSelected)
	}

	// Running /usage opens modal overlay without polluting the chat transcript.
	m.textarea.SetValue("/usage")
	m.popupOpen = false
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.messages) != initialMsgs {
		t.Fatalf("/usage polluted chat: messages=%d, want %d", len(m.messages), initialMsgs)
	}
	if m.overlay == nil || m.overlay.id != "usage" {
		t.Fatalf("expected usage overlay open, got %+v", m.overlay)
	}
	// Async usageMsg updates the open overlay in place without appending to chat.
	m.Update(usageMsg{})
	if len(m.messages) != initialMsgs {
		t.Fatalf("usageMsg polluted chat: messages=%d, want %d", len(m.messages), initialMsgs)
	}
	if !strings.Contains(m.overlay.body, "/compact") {
		t.Fatalf("usage overlay should show context /compact readiness: %s", m.overlay.body)
	}
	// Esc closes overlay cleanly.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay != nil {
		t.Fatal("Esc should close overlay")
	}

	// Running /compact on a short conversation opens an informative overlay instead of a red error in chat.
	m.textarea.SetValue("/compact")
	m.popupOpen = false
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.messages) != initialMsgs {
		t.Fatalf("/compact info polluted chat: messages=%d, want %d", len(m.messages), initialMsgs)
	}
	if m.overlay == nil || m.overlay.id != "compact" {
		t.Fatalf("expected compact info overlay, got %+v", m.overlay)
	}
}
