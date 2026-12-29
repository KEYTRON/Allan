package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/agent"
	"github.com/keytron/allan/agent/internal/bootstrap"
	"github.com/keytron/allan/agent/internal/i18n"
)

// toggleExpandAll expands or collapses every reasoning, tool-call and /compact
// block in the current transcript (Ctrl+O).
func (m *Model) toggleExpandAll() {
	m.expandAll = !m.expandAll
	changed := false
	for i := range m.messages {
		if m.messages[i].Expandable() {
			m.messages[i].Expanded = m.expandAll
			m.messages[i].rendered = ""
			changed = true
		}
	}
	if changed {
		m.refreshContent()
	}
}

// openInspectPicker opens an interactive list of all expandable blocks
// (reasoning, tool calls, /compact cards) so the user can toggle any single one.
func (m *Model) openInspectPicker() {
	var items []pickItem
	for i := len(m.messages) - 1; i >= 0; i-- {
		msg := m.messages[i]
		if !msg.Expandable() {
			continue
		}
		stateMark := "▸"
		if msg.Expanded {
			stateMark = "▾"
		}
		lines := len(strings.Split(strings.TrimSpace(msg.Text), "\n"))
		var label, detail, group string
		switch msg.Kind {
		case MsgThink:
			group = i18n.S("Рассуждения")
			label = fmt.Sprintf("%s ✻ %s", stateMark, shorten(msg.Text, 52))
			detail = i18n.F("%d строк", lines)
			if ds := formatDurationShort(msg.Duration); ds != "" {
				detail += " · " + ds
			}
		case MsgToolBlock:
			group = i18n.S("Вызовы инструментов")
			icon := "✓"
			if msg.Status == "error" {
				icon = "✗"
			} else if msg.Status == "running" {
				icon = "…"
			}
			args := toolArgsSummary(msg.Args)
			if args != "" {
				label = fmt.Sprintf("%s ⏺ %s(%s) %s", stateMark, msg.Tool, shorten(args, 36), icon)
			} else {
				label = fmt.Sprintf("%s ⏺ %s %s", stateMark, msg.Tool, icon)
			}
			detail = i18n.F("%d строк", lines)
			if ds := formatDurationShort(msg.Duration); ds != "" {
				detail += " · " + ds
			}
		case MsgCompact:
			group = i18n.S("Сжатие контекста")
			label = fmt.Sprintf("%s ⚡ %s", stateMark, i18n.S("Контекст сжат"))
			if msg.Compact != nil {
				detail = fmt.Sprintf("%d → %d · ~%s → ~%s",
					msg.Compact.BeforeMsgs, msg.Compact.AfterMsgs,
					humanTokens(msg.Compact.BeforeTokens), humanTokens(msg.Compact.AfterTokens))
			}
		}
		items = append(items, pickItem{
			Label:   label,
			Group:   group,
			Detail:  detail,
			Current: msg.Expanded,
			Value:   i,
		})
	}
	if len(items) == 0 {
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Пока нет блоков рассуждений, вызовов инструментов или сжатий для просмотра.")})
		return
	}
	p := newPicker(i18n.S("Просмотр блоков · Enter — развернуть/свернуть · Ctrl+O — все"), items, func(it pickItem) tea.Cmd {
		idx := it.Value.(int)
		if idx >= 0 && idx < len(m.messages) {
			m.messages[idx].Expanded = !m.messages[idx].Expanded
			m.messages[idx].rendered = ""
			m.refreshContent()
		}
		return nil
	})
	m.openPicker(p)
}

// renderQueue draws the compact bar above the input box when messages are queued
// while the model is busy.
func (m *Model) renderQueue() string {
	if len(m.queue) == 0 {
		return ""
	}
	width := maxInt(20, m.width-4)
	header := StyleWarn.Bold(true).Render(i18n.F("⏳ В очереди (%d)", len(m.queue))) +
		"  " + StyleDim.Render(i18n.S("↑ — вернуть в ввод · Alt+Enter — перебить"))
	lines := []string{header}
	shown := minInt(len(m.queue), 3)
	for i := 0; i < shown; i++ {
		lines = append(lines, StyleMuted.Render(fmt.Sprintf("%d. %s", i+1, truncate(oneLine(m.queue[i]), maxInt(10, width-6)))))
	}
	if len(m.queue) > shown {
		lines = append(lines, StyleDim.Render(i18n.F("… и ещё %d", len(m.queue)-shown)))
	}
	return StyleQueueBar.Width(maxInt(20, m.width-2)).Render(strings.Join(lines, "\n"))
}

// isSafeWhileBusy reports slash commands that can run immediately without
// interrupting an in-flight model turn.
func isSafeWhileBusy(input string) bool {
	if !strings.HasPrefix(input, "/") {
		return false
	}
	parts := strings.Fields(normalizeSpaces(input))
	if len(parts) == 0 {
		return false
	}
	switch parts[0] {
	case "/help", "/tools", "/memory", "/plan", "/config", "/usage",
		"/lang", "/language", "/inspect", "/quit", "/exit", "/queue":
		return true
	case "/mcp":
		return len(parts) > 1 && (parts[1] == "list" || parts[1] == "ls")
	case "/think":
		return len(parts) > 1 && (parts[1] == "show" || parts[1] == "last")
	case "/web", "/search":
		// the settings only touch config.toml; "/web <query>" is a real turn
		return len(parts) == 1 || parts[1] == "on" || parts[1] == "off" || parts[1] == "engine" || parts[1] == "limit"
	}
	return false
}

// handleMemory shows memory status and manages persistent facts (/memory add|facts|search|del).
func (m *Model) handleMemory(args []string) {
	if m.Ag.Memory == nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Память отключена")})
		return
	}
	ctx := context.Background()
	if len(args) == 0 {
		m.openOverlay("memory", i18n.S("Память"), StyleMuted.Render(i18n.F(
			"Память включена\nsession=%s\ndb=%s\nсессий=%d · фактов=%d\nchromadb=%s\ntool_calls=%d · tokens_in=%d · tokens_out=%d\n\nКоманды: /memory facts | /memory add <текст> | /memory search <запрос> | /memory del <id>",
			m.Ag.SessionID, config.Expand(m.Cfg.Memory.DBPath),
			m.Ag.Memory.SessionCount(ctx), m.Ag.Memory.FactCount(ctx),
			m.Cfg.Memory.ChromaDBURL,
			m.Ag.Stats.ToolCalls, m.Ag.Stats.TokensIn, m.Ag.Stats.TokensOut,
		)), nil)
		return
	}
	switch strings.ToLower(args[0]) {
	case "facts", "list", "ls":
		facts, err := m.Ag.Memory.ListFacts(ctx, 20)
		if err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		if len(facts) == 0 {
			m.openOverlay("memory", i18n.S("Память · факты"), StyleMuted.Render(i18n.S("Сохранённых фактов пока нет. Добавить: /memory add <текст>")), nil)
			return
		}
		var sb strings.Builder
		for _, f := range facts {
			fmt.Fprintf(&sb, "  #%d  %s\n", f.ID, f.Content)
		}
		m.openOverlay("memory", i18n.S("Память · факты"), StyleMuted.Render(strings.TrimRight(sb.String(), "\n")), nil)
	case "add", "remember", "save":
		text := strings.TrimSpace(strings.Join(args[1:], " "))
		if text == "" {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Использование: /memory add <факт>")})
			return
		}
		if err := m.Ag.Memory.AddFact(ctx, m.Ag.SessionID, text); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Факт сохранён в память и будет подтягиваться в похожих задачах.")})
	case "search", "find":
		q := strings.TrimSpace(strings.Join(args[1:], " "))
		if q == "" {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Использование: /memory search <запрос>")})
			return
		}
		hits, err := m.Ag.Memory.SearchFacts(ctx, q, 10)
		if err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		if len(hits) == 0 {
			m.openOverlay("memory", i18n.S("Память · поиск"), StyleMuted.Render(i18n.S("По этому запросу в фактах ничего не найдено.")), nil)
			return
		}
		var sb strings.Builder
		for _, h := range hits {
			sb.WriteString("• " + h + "\n")
		}
		m.openOverlay("memory", i18n.S("Память · поиск"), StyleMuted.Render(strings.TrimRight(sb.String(), "\n")), nil)
	case "del", "delete", "rm":
		if len(args) < 2 {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Использование: /memory del <id>")})
			return
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(args[1], "#"), 10, 64)
		if err != nil {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Нужен числовой id факта (посмотреть: /memory facts)")})
			return
		}
		if err := m.Ag.Memory.DeleteFact(ctx, id); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.F("Факт #%d удалён.", id)})
	default:
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Подкоманды /memory: facts, add, search, del")})
	}
}

// openLangPicker opens an interactive language switcher.
func (m *Model) openLangPicker() {
	cur := i18n.Get()
	items := make([]pickItem, 0, len(i18n.Order))
	for _, l := range i18n.Order {
		items = append(items, pickItem{
			Label:   l.Label(),
			Detail:  "/lang " + string(l),
			Current: l == cur,
			Value:   l,
		})
	}
	m.openPicker(newPicker(i18n.S("Язык интерфейса"), items, func(it pickItem) tea.Cmd {
		m.applyLang(it.Value.(i18n.Lang))
		return nil
	}))
}

func (m *Model) applyLang(lang i18n.Lang) {
	i18n.Set(lang)
	if m.picker == nil {
		m.updateInputPlaceholder()
	}
	m.Cfg.TUI.Lang = string(lang)
	if err := config.Save(m.Cfg); err != nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: err.Error()})
	}
	for i := range m.messages {
		m.messages[i].rendered = ""
	}
	m.refreshContent()
	m.appendMsg(Message{Kind: MsgSys, Text: i18n.F("Язык интерфейса: %s", lang.Label())})
}

// resumeSession loads messages from SQLite into BOTH the model's history and the TUI screen.
func (m *Model) resumeSession(idOrPrefix string) {
	ctx := context.Background()
	id, err := m.Ag.Memory.ResolveSessionID(ctx, idOrPrefix)
	if err != nil {
		m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
		return
	}
	msgs, err := m.Ag.Memory.SessionMessages(ctx, id, 200)
	if err != nil || len(msgs) == 0 {
		m.appendMsg(Message{Kind: MsgError, Text: i18n.S("Сессия не найдена или пуста: ") + idOrPrefix})
		return
	}
	if m.Ag.SessionID != "" && m.Ag.SessionID != id {
		_ = m.Ag.Memory.DeleteSessionIfEmpty(ctx, m.Ag.SessionID)
	}
	m.Ag.History = bootstrap.HistoryFromConvMessages(msgs)
	m.Ag.Scratch = &agent.Scratchpad{}
	if m.Ag.Tools != nil {
		m.Ag.Tools.ResetLoaded()
	}
	if err := m.Ag.Memory.ReopenSession(ctx, id, time.Now(), m.Cfg.Backend.Type, m.Cfg.Backend.Model); err != nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Сессия загружена, но не переоткрыта: ") + err.Error()})
	}
	m.Ag.SessionID = id
	m.Restore(msgs)
}

// openResumePicker lets the user choose a saved session interactively.
func (m *Model) openResumePicker() {
	ctx := context.Background()
	sessions, err := m.Ag.Memory.SessionIDs(ctx, 15)
	if err != nil || len(sessions) == 0 {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Нет сохранённых сессий")})
		return
	}
	items := make([]pickItem, 0, len(sessions))
	for _, s := range sessions {
		when := "?"
		if !s.StartedAt.IsZero() {
			when = s.StartedAt.Format("02.01 15:04")
		}
		short := s.ID
		if len(short) > 8 {
			short = short[:8]
		}
		detail := fmt.Sprintf("%s · %s/%s · %s", when, s.Backend, s.Model, i18n.F("%d сообщ.", s.MessageCount))
		items = append(items, pickItem{
			Label:   short,
			Detail:  detail,
			Current: s.ID == m.Ag.SessionID,
			Value:   s.ID,
		})
	}
	m.openPicker(newPicker(i18n.S("Продолжить сессию · Enter — выбрать"), items, func(it pickItem) tea.Cmd {
		m.resumeSession(it.Value.(string))
		return nil
	}))
}
