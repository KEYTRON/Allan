package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/agent"
	"github.com/keytron/allan/agent/internal/backend"
	"github.com/keytron/allan/agent/internal/i18n"
	"github.com/keytron/allan/agent/internal/link"
	"github.com/keytron/allan/agent/internal/memory"
)

// bubbles/textarea draws the cursor over the placeholder's first byte,
// which garbles a leading Cyrillic letter, so it starts with ASCII.
const inputPlaceholder = "/ — команды, или просто напишите задачу"

type FocusMode int

const (
	FocusTUI FocusMode = iota
	FocusPTY
)

type Model struct {
	Cfg       *config.Config
	Ag        *agent.Agent
	Workspace string
	Version   string

	width  int
	height int

	textarea textarea.Model
	viewport viewport.Model
	messages []Message

	history    []string
	historyIdx int

	popupOpen      bool
	popupItems     []SlashCommand
	popupSelected  int
	popupNavigated bool // arrows were used, so Enter takes the highlighted item
	picker         *picker
	cancelRun      context.CancelFunc
	thinkingLabel  string
	lastReasoning  string    // последние рассуждения модели: /think show
	turnTokens     int       // Stats tokens when the current turn started
	turnModel      string    // provider/model that answers the current turn
	quitArmedAt    time.Time // first Ctrl+C on an empty input; a second one quits
	modelCatalog   []modelChoice
	sessionUsage   map[string]*modelUsage // provider/model → spent this session
	turnIn         int
	turnOut        int
	turnProvider   string
	statusBalance  string    // money behind the current model, under the input
	balanceAt      time.Time // last time it was asked for

	focus     FocusMode
	ptyActive bool
	ptyCmd    string
	ptyOutput string

	// interrupted marks a turn that never reached a final answer (Esc, backend
	// error, crash). After a /model switch such a turn is repeated on the new
	// model instead of leaving the user to retype the request.
	interrupted bool
	turnInput   string

	thinking      bool
	thinkingSince time.Time
	spinner       spinner.Model
	startedAt     time.Time
	voice         *VoiceHub
}

type modelChoice struct {
	Provider string
	Model    string
	Info     backend.ModelInfo
	Section  int    // sec* constant, see catalog.go
	Group    string // header inside the section
}

func New(cfg *config.Config, ag *agent.Agent, workspace, version string) *Model {
	ta := textarea.New()
	ta.Placeholder = i18n.S(inputPlaceholder)
	ta.ShowLineNumbers = false
	ta.SetHeight(1)
	ta.Prompt = ""
	// Default textarea styles paint the cursor line grey; keep it transparent.
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.Base = lipgloss.NewStyle()
	ta.FocusedStyle.Text = StyleText
	ta.FocusedStyle.Placeholder = StyleDim
	ta.BlurredStyle = ta.FocusedStyle
	ta.Cursor.Style = StyleBrand
	ta.CharLimit = 8192
	ta.Focus()
	ta.KeyMap.InsertNewline.SetEnabled(false)

	vp := viewport.New(80, 20)
	vp.MouseWheelEnabled = true
	// Only page keys scroll: the default map also binds k/j/u/d/space,
	// which would scroll the chat while typing.
	vp.KeyMap = viewport.KeyMap{
		PageUp:   key.NewBinding(key.WithKeys("pgup")),
		PageDown: key.NewBinding(key.WithKeys("pgdown")),
	}

	sp := spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(StyleDotAllan))

	m := &Model{
		Cfg:       cfg,
		Ag:        ag,
		Workspace: workspace,
		Version:   version,
		textarea:  ta,
		viewport:  vp,
		spinner:   sp,
		startedAt: time.Now(),
		voice:     newVoiceHub(),
	}
	m.welcome()
	return m
}

func (m *Model) welcome() {
	m.appendMsg(Message{Kind: MsgWelcome})
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.refreshBalance(true), m.refreshVoiceCatalog(false, ""))
}

type agentEventMsg struct{ ev agent.Event }
type agentDoneMsg struct{}
type tickMsg time.Time

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	if cmd, handled := m.handleVoiceMsg(msg); handled {
		m.recalcLayout()
		return m, cmd
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.recalcLayout()
	case tea.MouseMsg:
		if m.picker != nil {
			// the wheel scrolls the list, not the chat behind it
			if msg.Action == tea.MouseActionPress {
				switch msg.Button {
				case tea.MouseButtonWheelUp:
					m.picker.move(-1)
				case tea.MouseButtonWheelDown:
					m.picker.move(1)
				}
			}
			m.recalcLayout()
			return m, nil
		}
	case tea.KeyMsg:
		if isMouseGarbage(msg) {
			return m, nil
		}
		if cmd, consumed := m.handleKey(msg); consumed {
			m.recalcLayout()
			return m, cmd
		}
	case agentEventMsg:
		if cmd := m.handleAgentEvent(msg.ev); cmd != nil {
			cmds = append(cmds, cmd)
		}
	case mcpStateMsg:
		m.onMCPState(msg)
	case statusBalanceMsg:
		m.statusBalance = msg.text
	case usageMsg:
		m.appendMsg(Message{Kind: MsgSys, Text: m.renderUsage(msg)})
	case compactDoneMsg:
		m.thinking = false
		m.endTurnUsage()
		if msg.err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: "/compact: " + humanError(msg.err.Error())})
		} else {
			m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("История сжата. Модель дальше видит эту сводку:")})
			m.appendMsg(Message{Kind: MsgAllan, Text: msg.summary, Meta: m.turnMeta()})
		}
	case agentDoneMsg:
		m.thinking = false
		m.endTurnUsage()
		cmds = append(cmds, m.refreshBalance(false))
		if m.cancelRun != nil {
			m.cancelRun()
			m.cancelRun = nil
		}
		m.recalcLayout()
	case tickMsg:
		// future PTY tick
	case spinner.TickMsg:
		if m.thinking {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			m.recalcLayout()
			cmds = append(cmds, cmd)
		}
	}

	if !m.thinking && m.focus == FocusTUI {
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		cmds = append(cmds, cmd)
		if m.picker != nil {
			m.picker.filter(m.textarea.Value())
		} else {
			m.updatePopup()
		}
		m.recalcLayout()
	}
	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	cmds = append(cmds, cmd)
	return m, tea.Batch(cmds...)
}

// handleKey processes navigation and submit keys. consumed=false passes the
// key on to the input box.
func (m *Model) handleKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if msg.Type == tea.KeyCtrlC {
		if m.voice != nil && m.voice.State == VoiceRecording {
			return m.stopVoiceRecording(true), true
		}
		m.stopVoiceSpeaking()
		switch {
		case m.picker != nil:
			m.closePicker()
		case m.textarea.Value() != "":
			m.textarea.SetValue("")
			m.popupOpen = false
		case time.Since(m.quitArmedAt) < 2*time.Second:
			return tea.Quit, true
		default:
			m.quitArmedAt = time.Now()
			m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Нажмите Ctrl+C ещё раз, чтобы выйти")})
		}
		return nil, true
	}
	if cmd, consumed := m.handleVoiceKey(msg); consumed {
		return cmd, true
	}
	if msg.Type == tea.KeyEsc && m.thinking && m.cancelRun != nil {
		m.cancelRun()
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Остановлено")})
		return nil, true
	}
	if m.picker != nil {
		return m.pickerKey(msg)
	}
	switch msg.Type {
	case tea.KeyEsc:
		if m.popupOpen {
			m.popupOpen = false
			return nil, true
		}
	case tea.KeyTab:
		if m.popupOpen && len(m.popupItems) > 0 {
			m.insertCompletion(m.popupItems[m.popupSelected])
			return nil, true
		}
		if m.ptyActive {
			if m.focus == FocusTUI {
				m.focus = FocusPTY
			} else {
				m.focus = FocusTUI
			}
			return nil, true
		}
	case tea.KeyUp, tea.KeyShiftTab:
		if m.popupOpen {
			m.popupSelected = (m.popupSelected - 1 + len(m.popupItems)) % len(m.popupItems)
			m.popupNavigated = true
			return nil, true
		}
		if msg.Type == tea.KeyUp && !m.thinking && len(m.history) > 0 && m.historyIdx > 0 {
			m.historyIdx--
			m.textarea.SetValue(m.history[m.historyIdx])
			return nil, true
		}
	case tea.KeyDown:
		if m.popupOpen {
			m.popupSelected = (m.popupSelected + 1) % len(m.popupItems)
			m.popupNavigated = true
			return nil, true
		}
		if !m.thinking && len(m.history) > 0 && m.historyIdx < len(m.history) {
			m.historyIdx++
			if m.historyIdx == len(m.history) {
				m.textarea.SetValue("")
			} else {
				m.textarea.SetValue(m.history[m.historyIdx])
			}
			return nil, true
		}
	case tea.KeyEnter:
		if m.thinking {
			return nil, true
		}
		val := normalizeSpaces(strings.TrimSpace(m.textarea.Value()))
		if m.popupOpen && len(m.popupItems) > 0 {
			item := m.popupItems[m.popupSelected]
			if m.popupNavigated || isPartialCommand(val, item) {
				if strings.HasSuffix(item.Insert, " ") && !strings.HasPrefix(item.Name, "/") {
					// Subcommand that needs arguments: complete it, don't run it.
					m.insertCompletion(item)
					return nil, true
				}
				val = strings.TrimSpace(item.Insert)
				if val == "" {
					val = item.Name
				}
			}
		}
		if val == "" {
			return nil, true
		}
		m.textarea.SetValue("")
		m.popupOpen = false
		m.popupNavigated = false
		m.history = append(m.history, redactSensitiveInput(val))
		m.historyIdx = len(m.history)
		return m.submit(val), true
	}
	return nil, false
}

func (m *Model) insertCompletion(item SlashCommand) {
	insert := item.Insert
	if insert == "" {
		insert = item.Name + " "
	}
	m.textarea.SetValue(insert)
	m.textarea.CursorEnd()
	m.popupOpen = false
	m.popupNavigated = false
}

// isPartialCommand reports that the user typed only the start of a top-level
// command ("/mo" for "/model"), so Enter should run the suggestion.
func isPartialCommand(val string, item SlashCommand) bool {
	return strings.HasPrefix(item.Name, "/") && !strings.Contains(val, " ") &&
		val != item.Name && strings.HasPrefix(item.Name, val)
}

// normalizeSpaces turns non-breaking and zero-width spaces (they sneak in
// with pasted text) into plain spaces, so "/model 4" always splits.
func normalizeSpaces(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\u200b' || r == '\u2060' || r == '\ufeff':
			return ' '
		case unicode.IsSpace(r):
			return ' '
		}
		return r
	}, s)
}

func (m *Model) updatePopup() {
	if m.thinking || m.picker != nil {
		m.popupOpen = false
		return
	}
	val := m.textarea.Value()
	if strings.HasPrefix(val, "/") {
		matches := m.completionsFor(val)
		if len(matches) > 0 {
			if !m.popupOpen || len(matches) != len(m.popupItems) {
				m.popupNavigated = false
			}
			m.popupOpen = true
			m.popupItems = matches
			if m.popupSelected >= len(matches) {
				m.popupSelected = 0
			}
			return
		}
	}
	m.popupOpen = false
}

func (m *Model) completionsFor(input string) []SlashCommand {
	if !strings.Contains(input, " ") {
		return MatchSlash(input)
	}
	if strings.HasPrefix(input, "/api ") {
		return m.apiCompletions(input)
	}
	if strings.HasPrefix(input, "/model ") {
		return m.modelCompletions(input)
	}
	if strings.HasPrefix(input, "/voice ") {
		return m.voiceCompletions(input)
	}
	return nil
}

func (m *Model) apiCompletions(input string) []SlashCommand {
	endsWithSpace := strings.HasSuffix(input, " ")
	parts := strings.Fields(input)
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 || (len(parts) == 2 && !endsWithSpace) {
		prefix := ""
		if len(parts) == 2 {
			prefix = parts[1]
		}
		return filterCompletions(prefix, []SlashCommand{
			{Name: "add", Help: i18n.S("добавить API-ключ"), Insert: "/api add "},
			{Name: "key", Help: i18n.S("заменить ключ провайдера"), Insert: "/api key "},
			{Name: "endpoint", Help: i18n.S("свой эндпоинт (base_url)"), Insert: "/api endpoint "},
			{Name: "list", Help: i18n.S("показать сохранённые провайдеры"), Insert: "/api list"},
			{Name: "refresh", Help: i18n.S("опросить модели всех провайдеров"), Insert: "/api refresh"},
			{Name: "use", Help: i18n.S("сделать провайдера активным"), Insert: "/api use "},
			{Name: "remove", Help: i18n.S("удалить провайдера"), Insert: "/api remove "},
		})
	}
	sub := ""
	if len(parts) >= 2 {
		sub = parts[1]
	}
	if (sub == "add" || sub == "key" || sub == "endpoint") && (len(parts) == 2 || (len(parts) == 3 && !endsWithSpace)) {
		prefix := ""
		if len(parts) == 3 {
			prefix = parts[2]
		}
		return providerCompletions(prefix, "/api "+sub+" ")
	}
	if (sub == "use" || sub == "remove" || sub == "delete" || sub == "rm") && (len(parts) == 2 || (len(parts) == 3 && !endsWithSpace)) {
		prefix := ""
		if len(parts) == 3 {
			prefix = parts[2]
		}
		return configuredProviderCompletions(prefix, "/api "+sub+" ", m.Cfg)
	}
	return nil
}

func (m *Model) modelCompletions(input string) []SlashCommand {
	if len(m.modelCatalog) == 0 {
		return []SlashCommand{{
			Name:   "refresh",
			Help:   i18n.S("сначала обновить список моделей"),
			Insert: "/api refresh",
		}}
	}
	prefix := strings.TrimSpace(strings.TrimPrefix(input, "/model"))
	out := make([]SlashCommand, 0, len(m.modelCatalog))
	for i, choice := range m.modelCatalog {
		label := fmt.Sprintf("%d. %s/%s", i+1, choice.Provider, choice.Model)
		insert := fmt.Sprintf("/model %d", i+1)
		if prefix == "" || strings.Contains(strings.ToLower(label), strings.ToLower(prefix)) {
			out = append(out, SlashCommand{Name: label, Help: i18n.S("выбрать модель"), Insert: insert})
		}
	}
	return out
}

func (m *Model) submit(input string) tea.Cmd {
	m.appendMsg(Message{Kind: MsgYou, Text: redactSensitiveInput(input)})

	if strings.HasPrefix(input, "/") {
		return m.handleSlash(input)
	}
	m.turnInput = input
	m.interrupted = false
	return m.startTurn(func(ctx context.Context, events chan agent.Event) {
		m.Ag.Run(ctx, input, events)
	})
}

// retryLast repeats the interrupted request on the current model, reusing the
// user's own wording instead of making them type it again — the usual case is a
// weak local model that hung, followed by /model with a cloud one.
func (m *Model) retryLast(reason string) tea.Cmd {
	if m.Ag.LastInput() == "" || m.thinking {
		return nil
	}
	m.appendMsg(Message{Kind: MsgSys, Text: i18n.F("Повторяю последний запрос на %s/%s%s",
		m.Cfg.Backend.Type, m.Cfg.Backend.Model, reason)})
	m.interrupted = false
	return m.startTurn(func(ctx context.Context, events chan agent.Event) {
		_ = m.Ag.Retry(ctx, events)
	})
}

func (m *Model) startTurn(run func(ctx context.Context, events chan agent.Event)) tea.Cmd {
	m.thinking = true
	m.thinkingSince = time.Now()
	m.thinkingLabel = i18n.S("Allan думает")
	m.turnTokens = m.Ag.Stats.TokensIn + m.Ag.Stats.TokensOut
	m.turnModel = m.Cfg.Backend.Model
	m.beginTurnUsage()
	m.recalcLayout()
	events := make(chan agent.Event, 32)
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRun = cancel
	go run(ctx, events)

	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		ev, ok := <-events
		if !ok {
			return agentDoneMsg{}
		}
		go m.drainEvents(events)
		return agentEventMsg{ev: ev}
	})
}

func redactSensitiveInput(input string) string {
	parts := strings.Fields(input)
	if len(parts) >= 4 && parts[0] == "/api" && (parts[1] == "add" || parts[1] == "set" || parts[1] == "key") {
		parts[3] = "****"
		return strings.Join(parts, " ")
	}
	return input
}

func (m *Model) drainEvents(events <-chan agent.Event) {
	for ev := range events {
		// Forward via program send through channel — handled at run time
		teaProg := globalProgram
		if teaProg != nil {
			teaProg.Send(agentEventMsg{ev: ev})
		}
	}
	if globalProgram != nil {
		globalProgram.Send(agentDoneMsg{})
	}
}

func (m *Model) handleAgentEvent(ev agent.Event) tea.Cmd {
	var cmd tea.Cmd
	switch ev.Kind {
	case "tool_call":
		args, _ := json.Marshal(ev.Args)
		m.appendMsg(Message{
			Kind:   MsgToolBlock,
			Tool:   ev.Tool,
			Args:   string(args),
			Status: "running",
			Text:   "(running…)",
		})
	case "tool_result":
		// Update last tool block
		for i := len(m.messages) - 1; i >= 0; i-- {
			if m.messages[i].Kind == MsgToolBlock && m.messages[i].Tool == ev.Tool && m.messages[i].Status == "running" {
				m.messages[i].Text = ev.Result
				m.messages[i].rendered = ""
				if ev.IsError {
					m.messages[i].Status = "error"
				} else {
					m.messages[i].Status = "done"
				}
				break
			}
		}
	case "reasoning":
		if ev.Text != "" {
			m.lastReasoning = ev.Text
			m.appendMsg(Message{Kind: MsgThink, Text: ev.Text})
		}
	case "final":
		if ev.Text != "" {
			m.appendMsg(Message{Kind: MsgAllan, Text: ev.Text, Meta: m.turnMeta()})
			cmd = m.startVoiceTTS(ev.Text)
		}
	case "warn":
		if strings.Contains(ev.Text, "context canceled") {
			break // the user pressed Esc; "Остановлено" is already shown
		}
		text := humanError(ev.Text)
		if strings.Contains(ev.Text, "402") && m.Cfg.Backend.Type == "ollama" {
			text += "\nЭта облачная модель платная на вашем тарифе Ollama — выберите другую: /model"
		}
		m.appendMsg(Message{Kind: MsgWarn, Text: text})
	case "skill_saved":
		if ev.Skill != nil {
			m.appendMsg(Message{Kind: MsgSys, Text: fmt.Sprintf("Навык сохранён: %q (/skills чтобы посмотреть)", ev.Skill.Name)})
		}
	}
	m.recalcLayout()
	return cmd
}

func (m *Model) handleSlash(input string) tea.Cmd {
	parts := strings.Fields(normalizeSpaces(input))
	if len(parts) == 0 {
		return nil
	}
	cmd := parts[0]
	args := parts[1:]
	switch cmd {
	case "/help":
		m.appendMsg(Message{Kind: MsgSys, Text: helpText()})
	case "/voice":
		return m.handleVoiceSlash(args)
	case "/quit", "/exit":
		return tea.Quit
	case "/compact":
		return m.startCompact()
	case "/usage":
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Считаю расход…")})
		return m.fetchUsage()
	case "/mcp":
		return m.handleMCPSlash(args)
	case "/think":
		return m.handleThinkSlash(args)
	case "/clear":
		m.messages = nil
		m.Ag.ClearHistory()
		m.welcome()
	case "/tools":
		var sb strings.Builder
		for _, t := range m.Ag.Tools.List() {
			sb.WriteString(fmt.Sprintf("• %s — %s\n", t.Name(), t.Description()))
		}
		m.appendMsg(Message{Kind: MsgSys, Text: strings.TrimRight(sb.String(), "\n")})
	case "/config":
		out := fmt.Sprintf("backend=%s model=%s workspace=%s\nmax_tool_calls=%d tool_timeout=%d scratchpad=%v",
			m.Cfg.Backend.Type, m.Cfg.Backend.Model, m.Workspace,
			m.Cfg.Agent.MaxToolCalls, m.Cfg.Agent.ToolTimeout, m.Cfg.Agent.ScratchpadEnabled)
		m.appendMsg(Message{Kind: MsgSys, Text: out})
	case "/plan":
		text := m.Ag.Scratch.Render()
		if text == "" {
			text = "(scratchpad пуст)"
		}
		m.appendMsg(Message{Kind: MsgSys, Text: text})
	case "/memory":
		if m.Ag.Memory == nil {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Память отключена")})
		} else {
			m.appendMsg(Message{Kind: MsgSys, Text: fmt.Sprintf("Память включена\nsession=%s\ndb=%s\nchromadb=%s\ntool_calls=%d\ntokens_in=%d\ntokens_out=%d",
				m.Ag.SessionID, config.Expand(m.Cfg.Memory.DBPath), m.Cfg.Memory.ChromaDBURL,
				m.Ag.Stats.ToolCalls, m.Ag.Stats.TokensIn, m.Ag.Stats.TokensOut)})
		}
	case "/connect":
		m.handleConnect(args)
	case "/resume", "/continue":
		m.handleResume(args)
	case "/lang", "/language":
		m.handleLang(args)
	case "/skills":
		m.handleSkills(args)
	case "/api":
		m.handleAPI(args)
	case "/model":
		m.handleModel(args)
		if len(args) > 0 {
			return m.refreshBalance(true)
		}
	case "/backend":
		if len(args) == 0 {
			m.openProviderPicker()
			return nil
		}
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Смена бэкенда требует перезапуска. Установлено в конфиге: ") + args[0]})
		m.Cfg.Backend.Type = args[0]
		_ = config.Save(m.Cfg)
	default:
		matches := MatchSlash(cmd)
		if len(matches) == 1 {
			expanded := strings.TrimSpace(matches[0].Name + " " + strings.Join(args, " "))
			return m.handleSlash(expanded)
		}
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Неизвестная команда: ") + cmd})
	}
	return nil
}

// handleLang switches the interface language at runtime and remembers it.
func (m *Model) handleLang(args []string) {
	if len(args) == 0 {
		cur := i18n.Get()
		var sb strings.Builder
		sb.WriteString(i18n.S("Язык интерфейса: %s\n"))
		for _, l := range i18n.Order {
			mark := "  "
			if l == cur {
				mark = "• "
			}
			fmt.Fprintf(&sb, "%s%s — /lang %s\n", mark, l.Label(), l)
		}
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.F(strings.TrimRight(sb.String(), "\n"), i18n.Get().Label())})
		return
	}
	lang := i18n.Normalize(args[0])
	if lang == "" {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Язык не найден: %s. Доступны: ru, en, de.")})
		return
	}
	i18n.Set(lang)
	if m.picker == nil {
		m.textarea.Placeholder = i18n.S(inputPlaceholder)
	}
	m.Cfg.TUI.Lang = string(lang)
	if err := config.Save(m.Cfg); err != nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: err.Error()})
	}
	// Перерисовать всё, что уже на экране, на новом языке.
	for i := range m.messages {
		m.messages[i].rendered = ""
	}
	m.refreshContent()
	m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Язык интерфейса: %s")})
}

// handleResume loads a finished session into the current conversation, either
// the one named as an argument or the most recent one.
func (m *Model) handleResume(args []string) {
	if m.Ag.Memory == nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Память отключена, продолжать нечего")})
		return
	}
	ctx := context.Background()
	if len(args) == 0 {
		sessions, err := m.Ag.Memory.SessionIDs(ctx, 8)
		if err != nil || len(sessions) == 0 {
			m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Нет завершённых сессий")})
			return
		}
		var sb strings.Builder
		sb.WriteString("Последние сессии (/resume <id>):\n")
		for i, s := range sessions {
			when := "?"
			if !s.StartedAt.IsZero() {
				when = s.StartedAt.Format("02.01 15:04")
			}
			fmt.Fprintf(&sb, "  %d. %s  %s/%s  сообщений: %d\n", i+1, s.ID, s.Backend, s.Model, s.ToolCalls)
			_ = when
		}
		m.appendMsg(Message{Kind: MsgSys, Text: strings.TrimRight(sb.String(), "\n")})
		return
	}
	id := args[0]
	msgs, err := m.Ag.Memory.SessionMessages(ctx, id, 200)
	if err != nil || len(msgs) == 0 {
		m.appendMsg(Message{Kind: MsgError, Text: i18n.S("Сессия не найдена или пуста: ") + id})
		return
	}
	if err := m.Ag.Memory.ReopenSession(ctx, id, time.Now(), m.Cfg.Backend.Type, m.Cfg.Backend.Model); err != nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Сессия загружена, но не переоткрыта: ") + err.Error()})
	}
	m.Ag.SessionID = id
	m.Restore(msgs)
}

// handleConnect pairs this machine with KEYTRON Prime so the phone and the
// site can reach the agent. Without arguments it only shows the status.
func (m *Model) handleConnect(args []string) {
	base := link.ServerURL("")
	if len(args) == 0 {
		st, token, err := link.Load()
		if err != nil {
			m.appendMsg(Message{Kind: MsgSys, Text: link.Instructions(base)})
			return
		}
		out := link.Summary(st, token)
		if token == "" {
			out += "\n\n" + link.Instructions(base)
		} else {
			out += "\n\nВоркер для телефона и сайта запускается отдельно: allan serve"
		}
		m.appendMsg(Message{Kind: MsgSys, Text: out})
		return
	}
	if args[0] == "reset" || args[0] == "forget" {
		if err := link.Reset(); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Связь с KEYTRON Prime удалена, токен стёрт.")})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, token, err := link.Exchange(ctx, base, args[0], link.Meta{Version: m.Version})
	if err != nil {
		m.appendMsg(Message{Kind: MsgError, Text: i18n.S("Код не принят: ") + err.Error()})
		return
	}
	if err := link.Save(st, token); err != nil {
		m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
		return
	}
	m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Машина связана с ") + st.Server + "\nтокен " + link.MaskToken(token) + " в системном keyring\nзапустите воркер: allan serve"})
}

func (m *Model) handleSkills(args []string) {
	if m.Ag.Skills == nil {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Skills engine не инициализирован")})
		return
	}
	ctx := context.Background()
	if len(args) == 0 {
		skills, err := m.Ag.Skills.List(ctx)
		if err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		if len(skills) == 0 {
			m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Навыков пока нет.")})
			return
		}
		var sb strings.Builder
		for _, s := range skills {
			sb.WriteString(fmt.Sprintf("• %s — %s (used: %d)  [id: %s]\n", s.Name, s.Description, s.UsedCount, s.ID[:8]))
		}
		m.appendMsg(Message{Kind: MsgSys, Text: strings.TrimRight(sb.String(), "\n")})
		return
	}
	switch args[0] {
	case "show":
		if len(args) < 2 {
			m.appendMsg(Message{Kind: MsgWarn, Text: "/skills show <id>"})
			return
		}
		s, err := m.Ag.Skills.Get(ctx, args[1])
		if err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		out := fmt.Sprintf("Name: %s\nDescription: %s\nTrigger: %s\nSolution: %s\nTools: %s\nUsed: %d",
			s.Name, s.Description, s.Trigger, s.Solution, strings.Join(s.ToolSequence, " → "), s.UsedCount)
		m.appendMsg(Message{Kind: MsgSys, Text: out})
	case "delete":
		if len(args) < 2 {
			m.appendMsg(Message{Kind: MsgWarn, Text: "/skills delete <id>"})
			return
		}
		if err := m.Ag.Skills.Delete(ctx, args[1]); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Навык удалён.")})
	case "export":
		out, err := m.Ag.Skills.Export(ctx)
		if err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: out})
	default:
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Подкоманды: show, delete, export")})
	}
}

func (m *Model) handleAPI(args []string) {
	if len(args) == 0 {
		m.appendMsg(Message{Kind: MsgSys, Text: strings.Join([]string{
			"/api list — провайдеры, эндпоинты и где лежат ключи",
			"/api add <provider> <api_key> [base_url] — ключ провайдера (и свой base_url)",
			"/api key <provider> <api_key> — заменить только ключ",
			"/api endpoint <name> <base_url> [openai|anthropic] — свой эндпоинт без ключа или смена base_url",
			"/api use <provider>",
			"/api remove <provider> — удалить провайдер вместе с ключом",
			"/api refresh",
			"",
			"Ключ безопаснее вводить вне TUI: allan key set <provider> (скрытый ввод).",
			"Ключи хранятся в " + m.secretsKind() + ", не в config.toml.",
			"Провайдеры: " + strings.Join(knownCloudProviders(), ", ") + "; локальные: ollama, llamacpp, lmstudio.",
		}, "\n")})
		return
	}
	switch args[0] {
	case "list", "show":
		m.appendMsg(Message{Kind: MsgSys, Text: m.renderProviders()})
	case "add", "set":
		if len(args) < 3 {
			m.appendMsg(Message{Kind: MsgWarn, Text: "/api add <provider> <api_key> [base_url]"})
			return
		}
		name := normalizeProvider(args[1])
		base := ""
		if len(args) >= 4 {
			base = args[3]
		}
		if err := m.saveProvider(name, base, "", args[2], true); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: fmt.Sprintf("Ключ для %s сохранён в %s. Выполните /api refresh или /model, чтобы обновить список моделей.", name, m.secretsKind())})
	case "key":
		if len(args) < 3 {
			m.appendMsg(Message{Kind: MsgWarn, Text: "/api key <provider> <api_key>"})
			return
		}
		name := normalizeProvider(args[1])
		if err := m.saveProvider(name, "", "", args[2], true); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: fmt.Sprintf("Ключ для %s обновлён (%s).", name, m.secretsKind())})
	case "endpoint", "url":
		if len(args) < 3 {
			m.appendMsg(Message{Kind: MsgWarn, Text: "/api endpoint <name> <base_url> [openai|anthropic]"})
			return
		}
		name := normalizeProvider(args[1])
		typ := ""
		if len(args) >= 4 {
			typ = strings.ToLower(args[3])
			if typ != "openai" && typ != "anthropic" {
				m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Тип эндпоинта: openai (OpenAI-совместимый) или anthropic")})
				return
			}
		}
		if err := m.saveProvider(name, args[2], typ, "", false); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: fmt.Sprintf("Эндпоинт %s → %s сохранён. Ключ при необходимости: /api key %s <api_key>", name, args[2], name)})
	case "use":
		if len(args) < 2 {
			m.openProviderPicker()
			return
		}
		name := normalizeProvider(args[1])
		model := m.Cfg.Backend.Model
		if len(m.modelCatalog) == 0 {
			_ = m.refreshModelCatalog(context.Background())
		}
		for _, choice := range m.modelCatalog {
			if choice.Provider == name {
				model = choice.Model
				break
			}
		}
		m.switchBackendModel(name, model)
	case "remove", "delete", "rm":
		if len(args) < 2 {
			m.appendMsg(Message{Kind: MsgWarn, Text: "/api remove <provider>"})
			return
		}
		name := normalizeProvider(args[1])
		delete(m.Cfg.Providers, name)
		if m.Cfg.Secrets != nil {
			if err := m.Cfg.Secrets.Delete(name); err != nil {
				m.appendMsg(Message{Kind: MsgError, Text: i18n.S("ключ не удалён: ") + err.Error()})
			}
		}
		if m.Cfg.Backend.Type == name {
			m.Cfg.Backend.APIKey = ""
		}
		if err := config.Save(m.Cfg); err != nil {
			m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
			return
		}
		m.appendMsg(Message{Kind: MsgSys, Text: i18n.S("Провайдер и его ключ удалены: ") + name})
	case "refresh":
		if err := m.refreshModelCatalog(context.Background()); err != nil {
			m.appendMsg(Message{Kind: MsgWarn, Text: err.Error()})
		}
		m.appendMsg(Message{Kind: MsgSys, Text: m.renderModelCatalog()})
	default:
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Подкоманды /api: list, add, key, endpoint, use, remove, refresh")})
	}
}

// saveProvider creates or updates a provider entry. Empty base/typ keep the
// current value (or the preset default); the key goes to the secret store.
func (m *Model) saveProvider(name, base, typ, key string, setKey bool) error {
	if name == "" {
		return fmt.Errorf("пустое имя провайдера")
	}
	if m.Cfg.Providers == nil {
		m.Cfg.Providers = map[string]config.ProviderConfig{}
	}
	p := m.Cfg.Providers[name]
	if base != "" {
		p.BaseURL = strings.TrimRight(base, "/")
	} else if p.BaseURL == "" {
		p.BaseURL = defaultBaseURL(name)
	}
	if p.BaseURL == "" {
		return fmt.Errorf("%s не входит в список известных провайдеров — укажите base_url: /api add %s <api_key> <base_url>", name, name)
	}
	if typ != "" {
		p.Type = typ
	} else if p.Type == "" {
		p.Type = providerType(name)
	}
	if setKey {
		if m.Cfg.Secrets == nil {
			return fmt.Errorf("хранилище ключей не инициализировано")
		}
		if err := m.Cfg.Secrets.Set(name, key); err != nil {
			return fmt.Errorf("не удалось сохранить ключ в %s: %w", m.Cfg.Secrets.Kind(), err)
		}
		p.APIKey = key
	}
	m.Cfg.Providers[name] = p
	if m.Cfg.Backend.Type == name {
		m.Cfg.Backend.BaseURL = p.BaseURL
		m.Cfg.Backend.APIKey = p.APIKey
	}
	return config.Save(m.Cfg)
}

func (m *Model) secretsKind() string {
	if m.Cfg.Secrets == nil {
		return "не настроено"
	}
	return m.Cfg.Secrets.Kind()
}

func knownCloudProviders() []string {
	out := []string{}
	for name, p := range backend.ProviderPresets {
		if !p.Local {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func (m *Model) handleModel(args []string) {
	if len(args) == 0 {
		m.openModelPicker("")
		return
	}
	choice, ok := m.resolveModelChoice(strings.Join(args, " "))
	if !ok {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Модель не найдена. Сначала выполните /model или /api refresh, затем /model <номер>.")})
		return
	}
	m.switchBackendModel(choice.Provider, choice.Model)
}

func (m *Model) availableProviders() []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		name = normalizeProvider(name)
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	add(m.Cfg.Backend.Type)
	for name := range m.Cfg.Providers {
		add(name)
	}
	for _, name := range []string{"ollama", "llamacpp", "lmstudio"} {
		add(name)
	}
	sort.Strings(out)
	return out
}

func (m *Model) renderModelCatalog() string {
	if len(m.modelCatalog) == 0 {
		return "Модели не найдены. Для API-провайдера добавьте ключ: /api add <provider> <api_key>" + m.hugeCatalogHint()
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Текущая модель: %s/%s\n\n", m.Cfg.Backend.Type, m.Cfg.Backend.Model))
	currentGroup := ""
	for i, choice := range m.modelCatalog {
		if group := groupHeader(choice); group != currentGroup {
			currentGroup = group
			sb.WriteString(currentGroup + ":\n")
		}
		mark := " "
		if choice.Provider == m.Cfg.Backend.Type && choice.Model == m.Cfg.Backend.Model {
			mark = "*"
		}
		sb.WriteString(fmt.Sprintf("%s %2d. %s\n", mark, i+1, choice.Model))
	}
	sb.WriteString("\nВыбор: /model <номер> или /model <provider>/<model>")
	sb.WriteString(m.hugeCatalogHint())
	return strings.TrimRight(sb.String(), "\n")
}

func (m *Model) hugeCatalogHint() string {
	if _, ok := m.Cfg.Providers["featherless"]; !ok {
		return ""
	}
	return "\nfeatherless: каталог ~20 тыс. моделей в список не выводится, выбор по id: /model featherless/<owner>/<model> (список: featherless.ai/models)"
}

func (m *Model) renderProviders() string {
	if len(m.Cfg.Providers) == 0 {
		return "API-провайдеры не настроены. Добавить: /api add <provider> <api_key> [base_url]\nКлючи хранятся в " + m.secretsKind()
	}
	names := make([]string, 0, len(m.Cfg.Providers))
	for name := range m.Cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	var sb strings.Builder
	for _, name := range names {
		p := m.Cfg.Providers[name]
		key := "нет"
		if p.APIKey != "" {
			key = "есть"
		}
		active := ""
		if name == m.Cfg.Backend.Type {
			active = " (active)"
		}
		sb.WriteString(fmt.Sprintf("%s%s: type=%s base_url=%s ключ=%s\n", name, active, p.Type, p.BaseURL, key))
	}
	sb.WriteString("\nКлючи хранятся в " + m.secretsKind())
	return sb.String()
}

func (m *Model) resolveModelChoice(input string) (modelChoice, bool) {
	input = strings.TrimSpace(input)
	if n, err := strconv.Atoi(input); err == nil && n >= 1 && n <= len(m.modelCatalog) {
		return m.modelCatalog[n-1], true
	}
	if strings.Contains(input, "/") {
		parts := strings.SplitN(input, "/", 2)
		return modelChoice{Provider: normalizeProvider(parts[0]), Model: parts[1]}, parts[0] != "" && parts[1] != ""
	}
	if len(m.modelCatalog) == 0 {
		_ = m.refreshModelCatalog(context.Background())
	}
	for _, choice := range m.modelCatalog {
		if choice.Model == input {
			return choice, true
		}
	}
	return modelChoice{Provider: m.Cfg.Backend.Type, Model: input}, input != ""
}

func (m *Model) switchBackendModel(provider, model string) {
	provider = normalizeProvider(provider)
	next, err := backendForProvider(provider, m.Cfg, model)
	if err != nil {
		m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
		return
	}
	m.Cfg.Backend.Type = provider
	m.Cfg.Backend.Model = model
	if p, ok := m.Cfg.Providers[provider]; ok {
		m.Cfg.Backend.BaseURL = p.BaseURL
		m.Cfg.Backend.APIKey = p.APIKey
	} else {
		m.Cfg.Backend.BaseURL = defaultBaseURL(provider)
		if isLocalProvider(provider) {
			m.Cfg.Backend.APIKey = ""
		}
	}
	if err := config.Save(m.Cfg); err != nil {
		m.appendMsg(Message{Kind: MsgError, Text: err.Error()})
		return
	}
	m.Ag.Backend = next
	m.appendMsg(Message{Kind: MsgSys, Text: fmt.Sprintf("Модель сменена: %s/%s", provider, model)})
	m.balanceAt = time.Time{} // the next tick asks for the new model's balance
}

func backendForProvider(provider string, cfg *config.Config, model string) (backend.Backend, error) {
	// Shared with the `allan serve` worker, so /model behaves the same everywhere.
	return backend.ForProvider(provider, cfg, model)
}

func normalizeProvider(name string) string { return backend.NormalizeProvider(name) }
func providerType(name string) string      { return backend.ProviderType(name) }
func defaultBaseURL(name string) string    { return backend.DefaultBaseURL(name) }
func isKnownProvider(name string) bool     { return backend.IsKnownProvider(name) }

// hugeCatalogProvider reports providers whose /models lists tens of thousands
// of entries (Featherless mirrors most of Hugging Face), too many for /model.
func hugeCatalogProvider(name string) bool {
	return normalizeProvider(name) == "featherless"
}

func isLocalProvider(name string) bool { return backend.IsLocalProvider(name) }

func filterCompletions(prefix string, items []SlashCommand) []SlashCommand {
	if prefix == "" {
		return items
	}
	prefix = strings.ToLower(prefix)
	out := make([]SlashCommand, 0, len(items))
	for _, item := range items {
		if strings.HasPrefix(strings.ToLower(item.Name), prefix) {
			out = append(out, item)
		}
	}
	return out
}

func providerCompletions(prefix, commandPrefix string) []SlashCommand {
	names := make([]string, 0, len(backend.ProviderPresets))
	for name, p := range backend.ProviderPresets {
		if !p.Local {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	items := make([]SlashCommand, 0, len(names))
	for _, name := range names {
		p := backend.ProviderPresets[name]
		items = append(items, SlashCommand{Name: name, Help: p.Help + ", " + p.BaseURL, Insert: commandPrefix + name + " "})
	}
	return filterCompletions(prefix, items)
}

func configuredProviderCompletions(prefix, commandPrefix string, cfg *config.Config) []SlashCommand {
	items := []SlashCommand{}
	names := make([]string, 0, len(cfg.Providers)+3)
	for name := range cfg.Providers {
		names = append(names, name)
	}
	names = append(names, "ollama", "llamacpp", "lmstudio")
	sort.Strings(names)
	seen := map[string]bool{}
	for _, name := range names {
		name = normalizeProvider(name)
		if seen[name] {
			continue
		}
		seen[name] = true
		items = append(items, SlashCommand{Name: name, Help: "provider", Insert: commandPrefix + name})
	}
	return filterCompletions(prefix, items)
}

func (m *Model) appendMsg(msg Message) {
	m.messages = append(m.messages, msg)
	if msg.Kind == MsgYou {
		m.viewport.GotoBottom() // own input always brings the chat back down
	}
	m.recalcLayout()
}

func (m *Model) recalcLayout() {
	if m.width < 20 || m.height < 8 {
		return
	}
	m.textarea.SetWidth(maxInt(10, m.width-6))
	m.textarea.SetHeight(m.inputLines())

	headerH := lipgloss.Height(m.renderHeader())
	inputH := lipgloss.Height(m.renderInput())
	voiceH := 0
	if dock := m.renderVoiceDock(); dock != "" {
		voiceH = lipgloss.Height(dock)
	}
	statusH := 1
	popupH := 0
	switch {
	case m.picker != nil:
		popupH = lipgloss.Height(m.renderPicker())
	case m.popupOpen:
		popupH = lipgloss.Height(m.renderPopup())
	}
	m.viewport.Width = m.width
	m.viewport.Height = maxInt(3, m.height-headerH-inputH-voiceH-statusH-popupH)
	m.refreshContent()
}

// refreshContent rebuilds the chat text from cached renders. It follows new
// output only when the view was already at the bottom, so scrolling up to
// read history is not undone by the next keypress or spinner tick.
func (m *Model) refreshContent() {
	w := maxInt(20, m.width-2)
	blocks := make([]string, 0, len(m.messages)+1)
	for i := range m.messages {
		msg := &m.messages[i]
		if msg.Kind == MsgWelcome {
			blocks = append(blocks, m.renderWelcome(w))
			continue
		}
		if msg.rendered == "" || msg.renderedW != w {
			msg.rendered, msg.renderedW = renderMessage(*msg, w), w
		}
		blocks = append(blocks, msg.rendered)
	}
	if m.thinking {
		elapsed := time.Since(m.thinkingSince).Round(time.Second)
		blocks = append(blocks, m.spinner.View()+" "+StyleMuted.Render(fmt.Sprintf("%s… %s · %s · Esc — остановить", m.thinkingLabel, elapsed, m.Cfg.Backend.Model)))
	}
	follow := m.viewport.AtBottom() || m.viewport.TotalLineCount() == 0
	m.viewport.SetContent(indent(strings.Join(blocks, "\n\n"), " "))
	if follow {
		m.viewport.GotoBottom()
	}
}

// inputLines grows the input box with its content, up to 6 lines.
func (m *Model) inputLines() int {
	w := maxInt(10, m.width-6)
	n := 0
	for _, l := range strings.Split(m.textarea.Value(), "\n") {
		n += 1 + lipgloss.Width(l)/w
	}
	return minInt(6, maxInt(1, n))
}

func (m *Model) View() string {
	if m.width == 0 || m.height == 0 {
		return "Загрузка…"
	}
	parts := []string{m.renderHeader(), m.viewport.View()}
	switch {
	case m.picker != nil:
		parts = append(parts, m.renderPicker())
	case m.popupOpen:
		parts = append(parts, m.renderPopup())
	}
	parts = append(parts, m.renderInput())
	if dock := m.renderVoiceDock(); dock != "" {
		parts = append(parts, dock)
	}
	parts = append(parts, m.renderStatus())
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m *Model) currentModel() string {
	return m.Cfg.Backend.Type + "/" + m.Cfg.Backend.Model
}

func (m *Model) renderHeader() string {
	left := " " + StyleBrand.Render("◆ allan") + StyleDim.Render(" v"+m.Version)
	right := StyleMuted.Render(truncate(m.currentModel(), maxInt(10, m.width/2))) + " "
	gap := maxInt(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	line := left + strings.Repeat(" ", gap) + right
	rule := StyleDim.Render(strings.Repeat("─", m.width))
	return line + "\n" + rule
}

func (m *Model) renderWelcome(width int) string {
	keys := "нет"
	if n := m.providersWithKeys(); n > 0 {
		keys = fmt.Sprintf("%d (%s)", n, m.secretsKind())
	}
	row := func(k, v string) string {
		return StyleMuted.Render(padRight(k, 12)) + StyleText.Render(v)
	}
	tip := func(cmd, text string) string {
		return StyleKey.Render(padRight(cmd, 12)) + StyleMuted.Render(text)
	}
	lines := []string{
		StyleBrand.Render(Logo),
		"",
		row("модель", m.currentModel()),
		row("папка", abbrevPath(m.Workspace)),
		row("ключи API", keys),
		"",
		tip("/model", "выбрать модель: ↑↓, поиск, Enter"),
		tip("/voice", "голос и визуализатор (зажать Пробел — говорить)"),
		tip("/api", "ключи провайдеров и свои эндпоинты"),
		tip("/help", "все команды"),
		tip("Tab", "дополнить команду"),
		tip("↑ ↓", "подсказки и история ввода"),
		tip("Esc", "остановить агента"),
		tip("Ctrl+C ×2", "выход"),
	}
	card := StyleWelcome.Render(strings.Join(lines, "\n"))
	if lipgloss.Width(card) > width {
		return strings.Join(lines, "\n")
	}
	return card
}

func (m *Model) providersWithKeys() int {
	n := 0
	for _, p := range m.Cfg.Providers {
		if p.APIKey != "" {
			n++
		}
	}
	return n
}

func (m *Model) renderInput() string {
	style := StyleInput
	switch {
	case m.voice != nil && m.voice.State == VoiceRecording:
		style = StyleInput.BorderForeground(ColorRed)
	case m.voice != nil && m.voice.State == VoiceTranscribing:
		style = StyleInput.BorderForeground(ColorYellow)
	case m.voice != nil && m.voice.State == VoiceSpeaking:
		style = StyleInput.BorderForeground(ColorGreen)
	case m.thinking:
		style = StyleInputBusy
	}
	prompt := StyleBrand.Render("› ")
	return style.Width(maxInt(10, m.width-2)).Render(prompt + m.textarea.View())
}

const popupMaxItems = 8

func (m *Model) renderPopup() string {
	start := 0
	if m.popupSelected >= popupMaxItems {
		start = m.popupSelected - popupMaxItems + 1
	}
	end := minInt(len(m.popupItems), start+popupMaxItems)
	nameW := 0
	for _, c := range m.popupItems[start:end] {
		nameW = maxInt(nameW, lipgloss.Width(c.Name))
	}
	nameW = minInt(nameW, maxInt(10, m.width/2))
	helpW := maxInt(10, m.width-nameW-10)
	lines := make([]string, 0, end-start+1)
	for i := start; i < end; i++ {
		c := m.popupItems[i]
		name := padRight(truncate(c.Name, nameW), nameW)
		help := truncate(c.Help, helpW)
		if i == m.popupSelected {
			lines = append(lines, StylePopupSelected.Render("› "+name)+"  "+StyleText.Render(help))
		} else {
			lines = append(lines, StyleMuted.Render("  "+name)+"  "+StyleDim.Render(help))
		}
	}
	if len(m.popupItems) > popupMaxItems {
		lines = append(lines, StyleDim.Render(fmt.Sprintf("  %d из %d · ↑↓ выбор · Tab вставить", m.popupSelected+1, len(m.popupItems))))
	}
	return StylePopup.Width(maxInt(10, m.width-2)).Render(strings.Join(lines, "\n"))
}

// renderStatus is the line under the input: the current model on the left,
// the money behind it in the middle, the session's counters on the right.
func (m *Model) renderStatus() string {
	left := " " + m.Cfg.Backend.Type + "/" + m.Cfg.Backend.Model
	if m.Cfg.Backend.Type == "keytron" {
		left = " " + m.Cfg.Backend.Model // the balance next to it already says KEYTRON or BYOK
	}
	if lvl := m.Cfg.ThinkFor(m.Cfg.Backend.Type, m.Cfg.Backend.Model); lvl != "" {
		left += " · 💭 " + lvl
	}
	if m.ptyActive {
		target := "shell"
		if m.focus == FocusPTY {
			target = "Allan"
		}
		left += " · ⚙ " + m.ptyCmd + i18n.S(" · Tab: фокус ") + target
	}
	right := fmt.Sprintf(i18n.S("инструменты %d · токены %s · /help "), m.Ag.Stats.ToolCalls, humanTokens(m.Ag.Stats.TokensIn+m.Ag.Stats.TokensOut))
	if m.width < 100 {
		right = fmt.Sprintf(i18n.S("токены %s · /help "), humanTokens(m.Ag.Stats.TokensIn+m.Ag.Stats.TokensOut))
	}
	center := m.statusBalance
	room := m.width - lipgloss.Width(right)
	if center != "" && room-lipgloss.Width(center) < 12 {
		center = "" // a narrow terminal keeps the model readable
	}
	maxLeft := room - 1
	if center != "" {
		maxLeft = room/2 - lipgloss.Width(center)/2 - 1
	}
	if lipgloss.Width(left) > maxLeft {
		left = truncate(left, maxInt(5, maxLeft))
	}
	if center == "" {
		gap := maxInt(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
		return StyleDim.Render(left + strings.Repeat(" ", gap) + right)
	}
	// the balance sits in the middle of the line, not between whatever is left
	at := maxInt(lipgloss.Width(left)+1, (m.width-lipgloss.Width(center))/2)
	gap2 := maxInt(1, m.width-at-lipgloss.Width(center)-lipgloss.Width(right))
	return StyleDim.Render(left+strings.Repeat(" ", at-lipgloss.Width(left))) + StyleText.Render(center) +
		StyleDim.Render(strings.Repeat(" ", gap2)+right)
}

func humanTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return strconv.Itoa(n)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func abbrevPath(p string) string {
	home := homeDir()
	if home != "" && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

func homeDir() string {
	if h, err := osUserHomeDir(); err == nil {
		return h
	}
	return ""
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// openModelPicker lists every model of every reachable provider. With
// provider set, the list is limited to it (used after picking a provider).
func (m *Model) openModelPicker(provider string) {
	if err := m.refreshModelCatalog(context.Background()); err != nil && len(m.modelCatalog) == 0 {
		m.appendMsg(Message{Kind: MsgWarn, Text: err.Error()})
		return
	}
	items := make([]pickItem, 0, len(m.modelCatalog)+1)
	// the site's short list (recent, popular) also lifts the same model
	// offered by a provider called directly
	picks := map[string]bool{}
	for _, c := range m.modelCatalog {
		if c.Info.Pick != "" {
			picks[c.Model] = true
		}
	}
	for _, c := range m.modelCatalog {
		if provider != "" && c.Provider != provider {
			continue
		}
		detail, aux, free := modelDetail(c)
		items = append(items, pickItem{
			Label:   modelLabel(c),
			Group:   groupHeader(c),
			Detail:  detail,
			Current: c.Provider == m.Cfg.Backend.Type && c.Model == m.Cfg.Backend.Model,
			Dim:     aux,
			Free:    free,
			Section: c.Section,
			Folded:  (c.Section == secBYOK || c.Section == secDirect) && c.Info.Pick == "" && !picks[c.Provider+"/"+c.Model],
			Value:   c,
		})
	}
	if status := m.keytronStatus(); provider == "" && status != "" {
		// KEYTRON is always on the list, even when this machine has lost its way there
		row := pickItem{Label: i18n.S("войти в KEYTRON Prime"), Group: sectionTitles[secKeytron], Detail: status, Section: secKeytron, Free: true, Value: keytronLogin{}}
		at := len(items)
		for i, it := range items {
			if it.Section > secKeytron {
				at = i
				break
			}
		}
		items = append(items[:at], append([]pickItem{row}, items[at:]...)...)
	}
	if len(items) == 0 {
		m.appendMsg(Message{Kind: MsgWarn, Text: i18n.S("Модели не найдены. Добавьте ключ: /api add <provider> <api_key>") + m.hugeCatalogHint()})
		return
	}
	title := "Выбор модели"
	if provider != "" {
		title += " · " + provider
	}
	p := newPicker(title, items, func(it pickItem) tea.Cmd {
		if _, ok := it.Value.(keytronLogin); ok {
			m.handleConnect(nil)
			return nil
		}
		c := it.Value.(modelChoice)
		m.switchBackendModel(c.Provider, c.Model)
		return m.refreshBalance(true)
	})
	names := make([]string, 0, len(sectionTitles))
	for _, t := range sectionTitles {
		names = append(names, i18n.S(t))
	}
	p.setSections(names)
	m.openPicker(p)
}

// openProviderPicker lists configured and local providers; picking one
// opens its model list.
func (m *Model) openProviderPicker() {
	items := []pickItem{}
	for _, name := range m.availableProviders() {
		detail := "локальный"
		if p, ok := m.Cfg.Providers[name]; ok {
			detail = p.BaseURL
			if p.APIKey == "" && !isLocalProvider(name) {
				detail += " · без ключа"
			}
		}
		items = append(items, pickItem{Label: name, Detail: detail, Current: name == m.Cfg.Backend.Type, Value: name})
	}
	m.openPicker(newPicker("Выбор провайдера", items, func(it pickItem) tea.Cmd {
		name := it.Value.(string)
		if hugeCatalogProvider(name) {
			m.appendMsg(Message{Kind: MsgSys, Text: m.hugeCatalogHint()})
			return nil
		}
		m.openModelPicker(name)
		return nil
	}))
}

// mouseSeq matches pieces of SGR mouse reports ("\x1b[<65;72;16M"). If the
// terminal splits a report across reads, the tail can arrive as plain key
// runes; those must not end up in the input box.
var mouseSeq = regexp.MustCompile(`^(\x1b)?\[?<?(\d+;\d+;\d+[Mm])+$|^(\[?<\d+;\d+;\d+[Mm])+`)

func isMouseGarbage(msg tea.KeyMsg) bool {
	if msg.Type != tea.KeyRunes || msg.Paste {
		return false
	}
	return mouseSeq.MatchString(string(msg.Runes))
}

var apiErrMessage = regexp.MustCompile(`"message"\s*:\s*"((?:[^"\\]|\\.)*)"`)

// humanError cuts the JSON envelope out of provider errors:
// `backend ollama error 402: {"error":{"message":"..."}}` → `ollama 402: ...`.
func humanError(text string) string {
	if strings.Contains(text, "Client.Timeout exceeded") || strings.Contains(text, "context deadline exceeded") {
		return i18n.S("Модель не ответила за 5 минут. Большие бесплатные модели (например, на NVIDIA) иногда стоят в очереди дольше — повтори запрос или смени модель: /model")
	}
	sub := apiErrMessage.FindStringSubmatch(text)
	if sub == nil {
		return text
	}
	msg := strings.ReplaceAll(sub[1], `\"`, `"`)
	prefix := text
	if i := strings.Index(text, "{"); i > 0 {
		prefix = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text[:i]), ":"))
	}
	prefix = strings.TrimPrefix(prefix, "backend error: ")
	return prefix + ": " + msg
}

// Restore puts a resumed conversation back on screen. Without it --resume
// would load the context for the model while the user stares at an empty
// terminal and thinks the resume did nothing.
func (m *Model) Restore(msgs []memory.ConvMessage) {
	if len(msgs) == 0 {
		return
	}
	m.messages = nil
	for _, msg := range msgs {
		switch msg.Role {
		case "user":
			m.appendMsg(Message{Kind: MsgYou, Text: msg.Content})
		case "assistant":
			m.appendMsg(Message{Kind: MsgAllan, Text: msg.Content})
		}
	}
	m.appendMsg(Message{
		Kind: MsgSys,
		Text: fmt.Sprintf("Продолжена сессия %s — %d сообщений. Всё дальше дописывается в неё же.",
			m.Ag.SessionID, len(msgs)),
	})
	m.refreshContent()
}

// Notice shows a system line under the welcome card (used for startup warnings).
func (m *Model) Notice(text string) {
	m.appendMsg(Message{Kind: MsgWarn, Text: text})
}

type compactDoneMsg struct {
	summary string
	err     error
}

// startCompact summarizes the history in the background with the spinner on.
func (m *Model) startCompact() tea.Cmd {
	if m.thinking {
		return nil
	}
	m.thinking = true
	m.thinkingSince = time.Now()
	m.thinkingLabel = "Сжимаю историю"
	m.turnTokens = m.Ag.Stats.TokensIn + m.Ag.Stats.TokensOut
	m.turnModel = m.Cfg.Backend.Model
	m.beginTurnUsage()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRun = cancel
	m.recalcLayout()
	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		summary, err := m.Ag.Compact(ctx)
		return compactDoneMsg{summary, err}
	})
}

// turnMeta captions a reply with the model that wrote it, time and tokens.
func (m *Model) turnMeta() string {
	parts := []string{m.turnModel}
	if !m.thinkingSince.IsZero() {
		parts = append(parts, time.Since(m.thinkingSince).Round(100*time.Millisecond).String())
	}
	if used := m.Ag.Stats.TokensIn + m.Ag.Stats.TokensOut - m.turnTokens; used > 0 {
		parts = append(parts, humanTokens(used)+" токенов")
	}
	return strings.Join(parts, " · ")
}
