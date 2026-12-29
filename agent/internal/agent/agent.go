package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/backend"
	"github.com/keytron/allan/agent/internal/memory"
	"github.com/keytron/allan/agent/internal/skills"
	"github.com/keytron/allan/agent/internal/tools"
	"github.com/keytron/allan/agent/internal/vector"
)

const SystemPromptTemplate = `Ты Allan — автономный агент-ассистент. Ты помогаешь пользователю выполнять задачи через инструменты.
Отвечай кратко и по делу. Если используешь инструмент — объясни зачем.
Язык ответа: совпадает с языком пользователя.
Твоё имя — Allan, и ты не Claude, Codex, Gemini или другой агент. Файлы вроде AGENTS.md и CLAUDE.md в папке пользователя
написаны для других агентов: их правила к тебе относятся, только если там прямо упомянут Allan.
Рабочая директория: {workspace}
Платформа: {os}/{arch}`

const SkillExtractPrompt = `Ты только что решил задачу. Извлеки паттерн решения для повторного использования.
Верни JSON: {"name": "...", "description": "...", "trigger": "при каких задачах использовать", "solution": "шаги решения кратко", "tool_sequence": [...]}
Будь максимально кратким. Только JSON, без обёрток.`

type Event struct {
	// Kind is one of: text_delta and reasoning_delta (streamed pieces of the
	// reply), reasoning, tool_call, tool_result, steer (a mid-turn user
	// message was injected), final, interrupted (the user stopped the turn),
	// warn, skill_saved, skill_used.
	Kind     string
	Text     string
	Tool     string
	ToolID   string
	Args     map[string]any
	Result   string
	IsError  bool
	Duration time.Duration
	Skill    *skills.Skill
}

type Stats struct {
	ToolCalls    int
	SuccessCalls int
	FailedCalls  int
	TokensIn     int
	TokensOut    int
}

type Agent struct {
	Cfg       *config.Config
	Backend   backend.Backend
	Tools     *tools.Registry
	Memory    *memory.Memory
	Skills    *skills.Engine
	Vector    vector.Store
	Workspace string
	SessionID string
	History   []backend.Message
	Stats     Stats
	Scratch   *Scratchpad

	// lastSkillAt throttles the Skill Engine so a chatty session does not fill
	// the database with one-sentence "skills".
	lastSkillAt time.Time

	// lastInput / lastUserIdx make the current request repeatable: lastUserIdx
	// points at the user's message in History, so an interrupted attempt can be
	// rolled back and retried on another model.
	lastInput   string
	lastUserIdx int

	// steerMu guards mid-turn user follow-ups injected while tools are running.
	steerMu sync.Mutex
	steers  []string
}

// Steer queues a user correction to be injected into the active ReAct loop
// right after the current tool call finishes (works with any model/provider).
func (a *Agent) Steer(msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	a.steerMu.Lock()
	a.steers = append(a.steers, msg)
	a.steerMu.Unlock()
}

func (a *Agent) drainSteers() []string {
	a.steerMu.Lock()
	defer a.steerMu.Unlock()
	if len(a.steers) == 0 {
		return nil
	}
	out := a.steers
	a.steers = nil
	return out
}

// ClearSteers drops any pending steering messages (e.g. on Esc cancel).
func (a *Agent) ClearSteers() {
	a.steerMu.Lock()
	a.steers = nil
	a.steerMu.Unlock()
}

func New(cfg *config.Config, b backend.Backend, reg *tools.Registry, mem *memory.Memory, sk *skills.Engine, vec vector.Store, workspace string) *Agent {
	return &Agent{
		lastUserIdx: -1,
		Cfg:         cfg,
		Backend:     b,
		Tools:       reg,
		Memory:      mem,
		Skills:      sk,
		Vector:      vec,
		Workspace:   workspace,
		SessionID:   uuid.NewString(),
		Scratch:     &Scratchpad{},
	}
}

// AllanLMCoAuthor credits Allan-LM, KEYTRON's own model, in commits it helps to
// write: the noreply address of the keytron-ai GitHub account links the
// co-author to that account's profile.
const AllanLMCoAuthor = "Co-Authored-By: Allan-LM <348449664+keytron-ai@users.noreply.github.com>"

// isAllanLM reports whether the model is Allan-LM under any provider prefix
// ("allan-lm", "keytron/allan-lm-1b", "allan/2/ollama/allan-lm:latest").
func isAllanLM(model string) bool {
	return strings.Contains(strings.ToLower(model), "allan-lm")
}

func (a *Agent) SystemPrompt() string {
	p := SystemPromptTemplate
	p = strings.ReplaceAll(p, "{workspace}", a.Workspace)
	p = strings.ReplaceAll(p, "{os}", runtime.GOOS)
	p = strings.ReplaceAll(p, "{arch}", runtime.GOARCH)
	if a.Cfg != nil && isAllanLM(a.Cfg.Backend.Model) {
		p += "\n\nGit: end every commit message you write with an empty line and then exactly:\n" + AllanLMCoAuthor
	}
	return p
}

// compressHistory replaces older tool_result messages with a brief summary.
func compressHistory(history []backend.Message, keepLastResults int) []backend.Message {
	out := make([]backend.Message, 0, len(history))
	toolResultCount := 0
	for _, m := range history {
		if m.Role == backend.RoleTool {
			toolResultCount++
		}
	}
	skipFirst := toolResultCount - keepLastResults
	skipped := 0
	for _, m := range history {
		if m.Role == backend.RoleTool && skipped < skipFirst {
			out = append(out, backend.Message{
				Role:       m.Role,
				ToolCallID: m.ToolCallID,
				Name:       m.Name,
				Content:    truncateString(m.Content, 200) + "\n[... older tool result compressed ...]",
			})
			skipped++
			continue
		}
		out = append(out, m)
	}
	return out
}

const (
	skippedToolResult = "Не выполнено: достигнут лимит tool calls на один запрос."
	limitNote         = "Лимит вызовов инструментов на этот запрос исчерпан. Ответь по тому, что уже удалось узнать, и скажи, чего не хватило."
)

// closeToolCalls answers every tool call that has no tool message after it.
// OpenAI-compatible APIs reject a history where an assistant tool_calls message
// is not followed by a result for each call id; such gaps appear when the turn
// stops at the tool-call limit or is interrupted between the calls.
func closeToolCalls(history []backend.Message) []backend.Message {
	var out []backend.Message
	for i := 0; i < len(history); i++ {
		m := history[i]
		if out != nil {
			out = append(out, m)
		}
		if m.Role != backend.RoleAssistant || len(m.ToolCalls) == 0 {
			continue
		}
		answered := map[string]bool{}
		j := i + 1
		for ; j < len(history) && history[j].Role == backend.RoleTool; j++ {
			answered[history[j].ToolCallID] = true
		}
		var missing []backend.Message
		for _, tc := range m.ToolCalls {
			if !answered[tc.ID] {
				missing = append(missing, backend.Message{
					Role:       backend.RoleTool,
					Content:    skippedToolResult,
					ToolCallID: tc.ID,
					Name:       tc.Name,
				})
			}
		}
		if len(missing) == 0 {
			continue
		}
		if out == nil {
			out = append(make([]backend.Message, 0, len(history)+len(missing)), history[:i+1]...)
		}
		out = append(out, history[i+1:j]...)
		out = append(out, missing...)
		i = j - 1
	}
	if out == nil {
		return history
	}
	return out
}

func truncateString(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// Run drives one ReAct cycle for the given user input. Events are pushed to the channel.
func (a *Agent) Run(ctx context.Context, userInput string, events chan<- Event) {
	a.run(ctx, userInput, "", events, true)
}

// RunPrefaced runs a turn in which the model gets a note right after the
// user's message, for example search results fetched before the turn. The
// note reaches the model, but it is neither typed nor stored as the user's
// words.
func (a *Agent) RunPrefaced(ctx context.Context, userInput, note string, events chan<- Event) {
	a.run(ctx, userInput, note, events, true)
}

// Retry repeats the last request, e.g. after the model was switched because the
// previous one hung or ran out of quota. The interrupted attempt is dropped from
// the history first, so the model never sees the request twice.
func (a *Agent) Retry(ctx context.Context, events chan<- Event) error {
	if a.lastInput == "" {
		return errors.New("нечего повторять: в этой сессии ещё не было запроса")
	}
	if a.lastUserIdx >= 0 && a.lastUserIdx <= len(a.History) {
		a.History = a.History[:a.lastUserIdx]
	}
	a.run(ctx, a.lastInput, "", events, false)
	return nil
}

// LastInput is the last request the user sent, empty before the first turn.
func (a *Agent) LastInput() string { return a.lastInput }

// InterruptedNote marks an answer the user cut short, so the model knows why
// its own text breaks off and waits for instructions instead of finishing
// the sentence unasked.
const InterruptedNote = "[Ответ прерван пользователем. Не продолжай его сам: жди следующего указания.]"

const (
	emptyReplyNote  = "Модель вернула пустой ответ. Повторите запрос или выберите другую модель: /model"
	invalidArgsNote = "Error: аргументы вызова — не JSON-объект, инструмент не запускался. " +
		"Вызови его ещё раз, собрав arguments по схеме инструмента.\nПолучено: "
)

func (a *Agent) remember(ctx context.Context, role, content string) {
	if a.Memory != nil {
		_ = a.Memory.AppendMessage(ctx, a.SessionID, role, content)
	}
}

// chatStream calls the model and streams what it writes as text_delta and
// reasoning_delta events. partial is the text produced before an error or
// the user's Esc cut the call short.
func (a *Agent) chatStream(ctx context.Context, msgs []backend.Message, defs []backend.ToolDef, events chan<- Event) (resp *backend.Response, partial string, err error) {
	s, ok := a.Backend.(backend.Streamer)
	if !ok {
		resp, err = a.Backend.Chat(ctx, msgs, defs)
		return resp, "", err
	}
	var text strings.Builder
	resp, err = s.StreamChat(ctx, msgs, defs, func(d backend.Delta) {
		if d.Text != "" {
			text.WriteString(d.Text)
			events <- Event{Kind: "text_delta", Text: d.Text}
		}
		if d.Reasoning != "" {
			events <- Event{Kind: "reasoning_delta", Text: d.Reasoning}
		}
	})
	return resp, text.String(), err
}

// keepInterrupted stores an answer the user cut short: the part that was
// already written stays in the history, followed by InterruptedNote.
func (a *Agent) keepInterrupted(partial string) {
	content := strings.TrimSpace(partial)
	if content == "" {
		content = InterruptedNote
	} else {
		content += "\n\n" + InterruptedNote
	}
	a.History = append(a.History, backend.Message{Role: backend.RoleAssistant, Content: content})
	// the turn's own context is already cancelled, but the note belongs in the session log
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a.remember(ctx, "assistant", content)
}

func (a *Agent) run(ctx context.Context, userInput, note string, events chan<- Event, appendUser bool) {
	defer close(events)
	startTime := time.Now()
	startToolCalls := a.Stats.ToolCalls

	if appendUser {
		content := userInput
		if note != "" {
			content += "\n\n" + note
		}
		a.lastUserIdx = len(a.History)
		a.History = append(a.History, backend.Message{Role: backend.RoleUser, Content: content})
		a.remember(ctx, "user", userInput)
	}
	a.lastInput = userInput

	maxCalls := a.Cfg.Agent.MaxToolCalls
	if maxCalls <= 0 {
		maxCalls = config.DefaultMaxToolCalls
	}
	toolTimeout := time.Duration(a.Cfg.Agent.ToolTimeout) * time.Second
	if toolTimeout <= 0 {
		toolTimeout = 30 * time.Second
	}

	usedTools := []string{}
	// request stays the user's own words even when the turn continues with
	// steering messages: /retry and the skill extractor want the whole task.
	request := userInput

	keep := a.Cfg.Agent.ScratchpadKeepLastResult
	if keep <= 0 {
		keep = 2
	}
	// modelMessages is what the model sees on a step: the system prompt with
	// memories and skills, then the history.
	modelMessages := func(input string) []backend.Message {
		hist := a.History
		if a.Cfg.Agent.ScratchpadEnabled {
			hist = compressHistory(hist, keep)
		}
		hist = closeToolCalls(hist)
		msgs := make([]backend.Message, 0, len(hist)+1)
		msgs = append(msgs, backend.Message{Role: backend.RoleSystem, Content: a.systemWithSkills(ctx, input)})
		return append(msgs, hist...)
	}

	for i := 0; i < maxCalls+1; i++ {
		msgs := modelMessages(userInput)
		// набор пересобирается на каждом шаге: load_tools открывает новые инструменты
		defs := a.Tools.ToolDefs()
		chatStarted := time.Now()
		resp, partial, err := a.chatStream(ctx, msgs, defs, events)
		if err != nil {
			if ctx.Err() != nil {
				// the user stopped the turn: what was already written stays
				// on screen and in the history
				a.keepInterrupted(partial)
				events <- Event{Kind: "interrupted", Text: partial}
				return
			}
			events <- Event{Kind: "warn", Text: fmt.Sprintf("backend error: %v", err)}
			return
		}
		chatDur := time.Since(chatStarted)
		a.Stats.TokensIn += resp.TokensIn
		a.Stats.TokensOut += resp.TokensOut
		if resp.Reasoning != "" {
			events <- Event{Kind: "reasoning", Text: resp.Reasoning, Duration: chatDur}
		}

		assistantMsg := backend.Message{
			Role:      backend.RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		}
		a.History = append(a.History, assistantMsg)

		if resp.Content != "" {
			a.remember(ctx, "assistant", resp.Content)
		}

		if len(resp.ToolCalls) == 0 {
			answered := resp.Content != ""
			if !answered {
				// an empty assistant message is of no use to anyone, and some
				// providers refuse it in the next request
				a.History = a.History[:len(a.History)-1]
				events <- Event{Kind: "warn", Text: emptyReplyNote}
			} else {
				events <- Event{Kind: "final", Text: resp.Content}
			}
			// A message typed while the answer was being written is answered
			// right away, in the same turn, instead of waiting for the next one.
			if steers := a.drainSteers(); len(steers) > 0 {
				joined := strings.Join(steers, "\n")
				a.History = append(a.History, backend.Message{Role: backend.RoleUser, Content: joined})
				a.remember(ctx, "user", joined)
				userInput = joined
				events <- Event{Kind: "steer", Text: joined}
				continue
			}
			if answered {
				a.maybeSaveSkill(ctx, request, startTime, startToolCalls, usedTools, events)
			}
			return
		}

		if i >= maxCalls {
			events <- Event{Kind: "warn", Text: fmt.Sprintf("Превышен лимит tool calls (%d)", maxCalls)}
			// Every tool call must get an answer, or the next request fails with
			// "assistant message with 'tool_calls' must be followed by tool messages".
			msgs = append(modelMessages(userInput), backend.Message{Role: backend.RoleUser, Content: limitNote})
			final, partial, err := a.chatStream(ctx, msgs, nil, events)
			if err != nil {
				if ctx.Err() != nil {
					a.keepInterrupted(partial)
					events <- Event{Kind: "interrupted", Text: partial}
					return
				}
				events <- Event{Kind: "warn", Text: fmt.Sprintf("backend error: %v", err)}
				return
			}
			if final.Content == "" {
				return
			}
			a.Stats.TokensIn += final.TokensIn
			a.Stats.TokensOut += final.TokensOut
			if final.Reasoning != "" {
				events <- Event{Kind: "reasoning", Text: final.Reasoning}
			}
			a.History = append(a.History, backend.Message{Role: backend.RoleAssistant, Content: final.Content})
			a.remember(ctx, "assistant", final.Content)
			events <- Event{Kind: "final", Text: final.Content}
			return
		}

		for _, tc := range resp.ToolCalls {
			a.Stats.ToolCalls++
			usedTools = append(usedTools, tc.Name)
			events <- Event{Kind: "tool_call", Tool: tc.Name, ToolID: tc.ID, Args: tc.Arguments}

			tStarted := time.Now()
			var out string
			var err error
			if tc.RawArgs != "" {
				// the model wrote arguments that are not a JSON object: say so
				// instead of running the tool empty-handed
				err = errors.New("arguments are not a JSON object")
				out = invalidArgsNote + truncateString(tc.RawArgs, 500)
			} else {
				tctx, cancel := context.WithTimeout(ctx, toolTimeout)
				out, err = a.Tools.Run(tctx, tc.Name, tc.Arguments)
				cancel()
			}
			tDur := time.Since(tStarted)
			if err != nil {
				a.Stats.FailedCalls++
				a.Scratch.RecordStep(tc.Name, false, err.Error())
				if tc.RawArgs == "" {
					out = fmt.Sprintf("Error: %v\n%s", err, out)
				}
				events <- Event{Kind: "tool_result", Tool: tc.Name, ToolID: tc.ID, Result: out, IsError: true, Duration: tDur}
			} else {
				a.Stats.SuccessCalls++
				a.Scratch.RecordStep(tc.Name, true, "")
				events <- Event{Kind: "tool_result", Tool: tc.Name, ToolID: tc.ID, Result: out, Duration: tDur}
			}

			a.History = append(a.History, backend.Message{
				Role:       backend.RoleTool,
				Content:    out,
				ToolCallID: tc.ID,
				Name:       tc.Name,
			})
			if a.Memory != nil {
				_ = a.Memory.AppendMessage(ctx, a.SessionID, "tool", fmt.Sprintf("%s: %s", tc.Name, truncateString(out, 500)))
			}
		}

		// Esc while a tool was running: the rest of the batch was cancelled
		// and answered with errors, there is nothing to continue with.
		if ctx.Err() != nil {
			events <- Event{Kind: "interrupted"}
			return
		}

		// Inject any user steering messages typed while tools were executing.
		if steers := a.drainSteers(); len(steers) > 0 {
			joined := strings.Join(steers, "\n")
			a.History = append(a.History, backend.Message{Role: backend.RoleUser, Content: joined})
			a.remember(ctx, "user", joined)
			userInput = joined
			events <- Event{Kind: "steer", Text: joined}
		}
	}
}

func (a *Agent) systemWithSkills(ctx context.Context, userInput string) string {
	system := a.SystemPrompt()
	if a.Memory != nil && userInput != "" {
		if facts, err := a.Memory.SearchFacts(ctx, userInput, 5); err == nil && len(facts) > 0 {
			var sb strings.Builder
			sb.WriteString("\n\nЗапомненные факты из памяти:\n")
			for _, f := range facts {
				sb.WriteString("- " + f + "\n")
			}
			system += sb.String()
		}
	}
	if a.Skills != nil && userInput != "" {
		matches, err := a.Skills.Search(ctx, userInput, 3, float32(a.Cfg.Agent.SkillSimilarityThreshold))
		if err == nil && len(matches) > 0 {
			var sb strings.Builder
			sb.WriteString("\n\nПохожие задачи решались так:\n")
			for _, s := range matches {
				sb.WriteString(fmt.Sprintf("[Навык: %s] — %s\n", s.Name, s.Solution))
			}
			system += sb.String()
		}
	}
	if a.Tools != nil && len(a.Tools.Deferred()) > 0 {
		system += "\n\nЕсть ещё инструменты MCP-серверов, их схемы не показаны ради экономии контекста: каталог в описании load_tools. Нужен такой — сначала load_tools, потом вызывай его."
	}
	if a.Cfg.Agent.ScratchpadEnabled {
		sp := a.Scratch.Render()
		if sp != "" {
			system += "\n\n" + sp
		}
	}
	return system
}

// maybeSaveSkill turns a solved task into a reusable skill.
//
// The gate matters: a greeting, "thanks" or any other small talk is not a
// pattern worth storing, and neither is a turn that only read one file. A skill
// is only saved when the turn really used tools, the request was substantial,
// the same skill does not already exist, and the cooldown since the last one
// has passed.
func (a *Agent) maybeSaveSkill(ctx context.Context, userInput string, started time.Time, startTC int, usedTools []string, events chan<- Event) {
	if a.Skills == nil || !a.Cfg.Agent.SkillEnabled {
		return
	}
	tcCount := a.Stats.ToolCalls - startTC
	minTC := a.Cfg.Agent.SkillMinToolCalls
	if minTC <= 0 {
		minTC = 3
	}
	if tcCount < minTC {
		return
	}
	if isTrivialRequest(userInput) {
		return
	}
	cooldown := time.Duration(a.Cfg.Agent.SkillCooldown) * time.Second
	if cooldown <= 0 {
		cooldown = 5 * time.Minute
	}
	if !a.lastSkillAt.IsZero() && time.Since(a.lastSkillAt) < cooldown {
		return
	}
	dur := time.Since(started)

	prompt := []backend.Message{
		{Role: backend.RoleSystem, Content: SkillExtractPrompt},
		{Role: backend.RoleUser, Content: fmt.Sprintf(
			"Задача пользователя: %s\nИспользованные тулзы: %s\nПродолжительность: %s\nКоличество tool calls: %d",
			userInput, strings.Join(usedTools, " → "), dur.Round(time.Second), tcCount)},
	}
	resp, err := a.Backend.Chat(ctx, prompt, nil)
	if err != nil || resp.Content == "" {
		return
	}
	a.Stats.TokensIn += resp.TokensIn
	a.Stats.TokensOut += resp.TokensOut
	jsonStr := extractJSON(resp.Content)
	var raw struct {
		Name         string   `json:"name"`
		Description  string   `json:"description"`
		Trigger      string   `json:"trigger"`
		Solution     string   `json:"solution"`
		ToolSequence []string `json:"tool_sequence"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return
	}
	if raw.Name == "" {
		return
	}
	// A skill is only worth keeping if it says something new.
	if existing, err := a.Skills.List(ctx); err == nil {
		for _, s := range existing {
			if strings.EqualFold(s.Name, raw.Name) {
				return
			}
		}
	}
	skill := &skills.Skill{
		Name:         raw.Name,
		Description:  raw.Description,
		Trigger:      raw.Trigger,
		Solution:     raw.Solution,
		ToolSequence: raw.ToolSequence,
	}
	if err := a.Skills.Save(ctx, skill); err == nil {
		a.lastSkillAt = time.Now()
		events <- Event{Kind: "skill_saved", Skill: skill}
	}
}

// trivialPrefixes are the openings that never justify a stored skill.
var trivialPrefixes = []string{
	"привет", "здравствуй", "здравствуйте", "добрый день", "доброе утро", "добрый вечер",
	"пока", "до свидания", "спасибо", "благодарю", "ок", "окей", "ага", "угу", "да", "нет",
	"кто ты", "что ты умеешь", "что ты можешь", "как дела", "hello", "hi", "hey", "thanks",
}

// isTrivialRequest filters out small talk and one-liners that only need an answer.
func isTrivialRequest(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	if low == "" {
		return true
	}
	for _, p := range trivialPrefixes {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	// Very short requests rarely contain a reusable multi-step pattern.
	return len([]rune(low)) < 12
}

func extractJSON(s string) string {
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end < 0 || end < start {
		return s
	}
	return s[start : end+1]
}

func (a *Agent) ClearHistory() {
	a.History = nil
	if a.Tools != nil {
		a.Tools.ResetLoaded()
	}
	a.Scratch = &Scratchpad{}
	a.lastInput = ""
	a.lastUserIdx = -1
}
