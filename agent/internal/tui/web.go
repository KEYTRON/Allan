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
	"github.com/keytron/allan/agent/internal/i18n"
	"github.com/keytron/allan/agent/internal/tools"
)

// webEngineNotes is one line per search engine, for the picker and completions.
var webEngineNotes = map[string]string{
	"searxng": "свой SearXNG на сервере — бесплатно",
	"brave":   "Brave Search API — платно после бесплатного лимита",
	"both":    "SearXNG и Brave вместе",
	"ygg":     "сеть Yggdrasil — бесплатно, но медленно",
	"all":     "все двигатели сразу",
	"auto":    "как на сайте: Brave, если есть ключ, иначе SearXNG",
}

func (m *Model) webEngine() string {
	if e := tools.NormalizeWebEngine(m.Cfg.Tools.Web.Engine); e != "" {
		return e
	}
	return config.DefaultWebEngine
}

func (m *Model) webLimit() int {
	if n := m.Cfg.Tools.Web.Limit; n > 0 {
		return n
	}
	return config.DefaultWebLimit
}

// webHasKey reports whether the KEYTRON Prime gateway, which does the
// searching, can be reached from this machine.
func (m *Model) webHasKey() bool { return m.Cfg.Providers["keytron"].APIKey != "" }

// webSummary is the state of web search on one line, for /config.
func (m *Model) webSummary() string {
	state := i18n.S("вкл")
	if m.Cfg.Tools.Web.Disabled {
		state = i18n.S("выкл")
	}
	key := i18n.S("ключа KEYTRON Prime нет")
	if m.webHasKey() {
		key = i18n.S("ключ KEYTRON Prime есть")
	}
	return fmt.Sprintf("%s · %s · %s · %d", state, m.webEngine(), key, m.webLimit())
}

// handleWebSlash is /web: settings without a query, a search with one.
func (m *Model) handleWebSlash(args []string) tea.Cmd {
	if len(args) == 0 {
		m.openWebPicker()
		return nil
	}
	switch strings.ToLower(args[0]) {
	case "on", "enable":
		m.setWebDisabled(false)
		return nil
	case "off", "disable":
		m.setWebDisabled(true)
		return nil
	case "engine":
		if len(args) < 2 {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Движок: /web engine <имя>") + " · " + strings.Join(tools.WebEngines, ", ")})
			return nil
		}
		engine := tools.NormalizeWebEngine(args[1])
		if engine == "" {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.F("Неизвестный движок: %s. Доступны: %s.", args[1], strings.Join(tools.WebEngines, ", "))})
			return nil
		}
		m.setWebEngine(engine)
		return nil
	case "limit":
		if len(args) < 2 {
			m.appendMsg(Message{Kind: MsgWarn, Text: "/web limit <1..20>"})
			return nil
		}
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > 20 {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.F("Сколько результатов возвращать: число от 1 до 20, получено %s.", args[1])})
			return nil
		}
		m.setWebLimit(n)
		return nil
	}
	return m.submitWeb(strings.Join(args, " "))
}

func (m *Model) saveWeb() {
	if err := config.Save(m.Cfg); err != nil {
		m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
	}
	m.applyWebTool()
}

func (m *Model) setWebDisabled(disabled bool) {
	m.Cfg.Tools.Web.Disabled = disabled
	m.saveWeb()
	if disabled {
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Автоматический веб-поиск выключен: модель не ищет сама, /web <запрос> по-прежнему работает.")})
		return
	}
	m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Инструмент web_search включён: модель сама ищет, когда вопросу нужны свежие данные.")})
	if !m.webHasKey() {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Для поиска нужен ключ KEYTRON Prime: allan connect (связать машину) или allan key set keytron.")})
	}
}

func (m *Model) setWebEngine(engine string) {
	m.Cfg.Tools.Web.Engine = engine
	m.saveWeb()
	m.appendMsg(Message{Kind: MsgSys, Text: i18n.F("Движок веб-поиска: %s — %s", engine, i18n.S(webEngineNotes[engine]))})
}

func (m *Model) setWebLimit(n int) {
	m.Cfg.Tools.Web.Limit = n
	m.saveWeb()
	m.appendMsg(Message{Kind: MsgSys, Text: i18n.F("Веб-поиск возвращает %d результатов.", n)})
}

// applyWebTool mirrors [tools.web] into the agent's tool set.
func (m *Model) applyWebTool() {
	m.Ag.Tools.Unregister("web_search")
	if t := tools.NewWebSearchFromConfig(m.Cfg); t != nil {
		m.Ag.Tools.Register(t)
	}
}

// openWebPicker lists the on/off switch and the engines; the current choice
// is marked.
func (m *Model) openWebPicker() {
	if !m.webHasKey() {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Веб-поиск идёт через KEYTRON Prime, а ключа у этого агента нет. Свяжите машину (allan connect) или задайте ключ: allan key set keytron")})
		return
	}
	on := i18n.S("Включён")
	off := i18n.S("Выключен")
	state, engines := i18n.S("Состояние"), i18n.S("Двигатель")
	items := []pickItem{
		{Label: on, Group: state, Detail: i18n.S("модель сама решает, когда искать"), Current: !m.Cfg.Tools.Web.Disabled, Value: "on"},
		{Label: off, Group: state, Detail: i18n.S("только по /web <запрос>"), Current: m.Cfg.Tools.Web.Disabled, Value: "off"},
	}
	for _, e := range tools.WebEngines {
		items = append(items, pickItem{Label: e, Group: engines, Detail: i18n.S(webEngineNotes[e]), Current: e == m.webEngine(), Value: "engine " + e})
	}
	p := newPicker(i18n.S("Веб-поиск"), items, func(it pickItem) tea.Cmd {
		v, _ := it.Value.(string)
		switch {
		case v == "on":
			m.setWebDisabled(false)
		case v == "off":
			m.setWebDisabled(true)
		case strings.HasPrefix(v, "engine "):
			m.setWebEngine(strings.TrimPrefix(v, "engine "))
		}
		return nil
	})
	p.setSections(nil) // no tabs, but the groups get their headers and ←/→
	m.openPicker(p)
}

func webEngineCompletions() []SlashCommand {
	out := make([]SlashCommand, 0, len(tools.WebEngines))
	for _, e := range tools.WebEngines {
		out = append(out, SlashCommand{Name: e, Help: webEngineNotes[e], Insert: "/web engine " + e})
	}
	return out
}

// submitWeb searches first and then asks the model to answer on top of the
// results. It runs even when the automatic tool is off, because the user
// asked for it explicitly.
func (m *Model) submitWeb(query string) tea.Cmd {
	tool := tools.NewWebSearchFromKey(m.Cfg)
	if tool == nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Веб-поиск идёт через KEYTRON Prime, а ключа у этого агента нет. Свяжите машину (allan connect) или задайте ключ: allan key set keytron")})
		return nil
	}
	m.appendMsg(Message{Kind: MsgYou, Text: redactSensitiveInput(query)})
	m.turnInput = query
	m.interrupted = false
	return m.startTurn(func(ctx context.Context, events chan agent.Event) {
		m.webTurn(ctx, tool, query, events)
	})
}

// webTurn is the body of such a turn: one search shown as a tool block, then
// the model answering with the results as a note behind the user's question.
func (m *Model) webTurn(ctx context.Context, tool *tools.WebSearchTool, query string, events chan<- agent.Event) {
	args := map[string]any{"query": query}
	events <- agent.Event{Kind: "tool_call", Tool: tool.Name(), ToolID: "web", Args: args}
	started := time.Now()
	out, err := tool.Run(ctx, args)
	note := tools.WebSearchNote(out)
	if err != nil {
		out = "Error: " + err.Error()
		note = tools.WebSearchFailedNote(err)
	}
	events <- agent.Event{Kind: "tool_result", Tool: tool.Name(), ToolID: "web", Result: out, IsError: err != nil, Duration: time.Since(started)}
	m.Ag.RunPrefaced(ctx, query, note, events)
}
