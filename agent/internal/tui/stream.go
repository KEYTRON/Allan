package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/keytron/allan/agent/internal/agent"
	"github.com/keytron/allan/agent/internal/i18n"
)

// interruptedNote is what the agent writes into the history after a reply
// the user cut short; on screen it is replaced by a marker.
const interruptedNote = agent.InterruptedNote

const (
	// liveFrame is how often a block the model is writing into is repainted.
	// Pieces arrive faster than a terminal can usefully redraw.
	liveFrame = 60 * time.Millisecond
	// housekeepingDelay is how long after the final answer the run may keep
	// going before the input is treated as free: the agent finishes
	// bookkeeping (skill extraction) in the background.
	housekeepingDelay = 350 * time.Millisecond
)

type (
	streamFlushMsg struct{} // a deferred repaint of the live block
	houseCheckMsg  struct{} // the final answer arrived a moment ago: is the run over?
)

// handleStreamMsg deals with the high-frequency messages of a streamed reply
// and repaints at most once per liveFrame.
func (m *Model) handleStreamMsg(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case agentEventMsg:
		switch msg.ev.Kind {
		case "text_delta":
			return m.liveAppend(MsgAllan, msg.ev.Text), true
		case "reasoning_delta":
			return m.liveAppend(MsgThink, msg.ev.Text), true
		}
	case streamFlushMsg:
		m.liveFlush = false
		if m.liveDirty {
			m.liveDirty = false
			m.liveAt = time.Now()
			m.recalcLayout()
		}
		return nil, true
	}
	return nil, false
}

// liveAppend adds a piece to the block the model is writing into, opening a
// new one when the kind of output changes (reasoning → reply).
func (m *Model) liveAppend(kind MsgKind, text string) tea.Cmd {
	m.eventAt = time.Now()
	if m.housekeeping {
		m.housekeeping = false
		m.updateInputPlaceholder()
	}
	if m.liveIdx < 0 || m.liveKind != kind || !m.messages[m.liveIdx].Streaming {
		m.finalizeLive()
		m.messages = append(m.messages, Message{Kind: kind, Text: text, Streaming: true, Started: time.Now(), Expanded: m.expandAll && kind == MsgThink})
		m.liveIdx = len(m.messages) - 1
		m.liveKind = kind
		if kind == MsgThink {
			m.pendingThink = m.liveIdx
		}
	} else {
		m.messages[m.liveIdx].Text += text
		m.messages[m.liveIdx].rendered = ""
	}
	now := time.Now()
	if !m.liveAt.IsZero() && now.Sub(m.liveAt) < liveFrame {
		m.liveDirty = true
		if !m.liveFlush {
			m.liveFlush = true
			return tea.Tick(liveFrame-now.Sub(m.liveAt), func(time.Time) tea.Msg { return streamFlushMsg{} })
		}
		return nil
	}
	m.liveAt = now
	m.recalcLayout()
	return nil
}

// finalizeLive closes the block the model was writing into. A block that
// stayed empty is dropped, unless a list is open that refers to blocks by
// position.
func (m *Model) finalizeLive() {
	if m.liveIdx < 0 || m.liveIdx >= len(m.messages) {
		m.liveIdx = -1
		return
	}
	msg := &m.messages[m.liveIdx]
	msg.Streaming = false
	if msg.Duration == 0 && !msg.Started.IsZero() {
		msg.Duration = time.Since(msg.Started)
	}
	if strings.TrimSpace(msg.Text) == "" && m.picker == nil {
		m.messages = append(m.messages[:m.liveIdx], m.messages[m.liveIdx+1:]...)
	} else {
		msg.rendered = ""
	}
	m.liveIdx = -1
}

// liveBlock returns the block being written, or nil.
func (m *Model) liveBlock() *Message {
	if m.liveIdx < 0 || m.liveIdx >= len(m.messages) {
		return nil
	}
	return &m.messages[m.liveIdx]
}

// resetLive forgets any live block state; called when a run is over.
func (m *Model) resetLive() {
	m.finalizeLive()
	m.liveDirty = false
	m.liveFlush = false
	m.housekeeping = false
	m.answerAt = time.Time{}
	m.pendingThink = -1
}

// busyLabel names what the agent is doing right now, for the status line.
func (m *Model) busyLabel() string {
	switch {
	case m.liveIdx >= 0 && m.liveKind == MsgThink:
		return i18n.S("Allan размышляет")
	case m.liveIdx >= 0:
		return i18n.S("Allan отвечает")
	case m.runningTools > 0:
		return i18n.S("Выполняю инструменты")
	}
	return m.thinkingLabel
}
