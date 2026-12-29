package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/keytron/allan/agent/internal/backend"
)

const compactPrompt = `Сожми разговор пользователя с агентом Allan в сводку для продолжения работы.
Сохрани: цель пользователя, принятые решения, изменённые файлы и команды, найденные факты,
что осталось сделать. Убери повторы, приветствия и сырой вывод инструментов.
Пиши на языке разговора, списком, не длиннее 300 слов.`

// compactKeepTail is how many latest messages stay verbatim after /compact,
// so the model still sees the exact last exchange.
const compactKeepTail = 2

// CompactResult holds the summary and before/after metrics for TUI visualization.
type CompactResult struct {
	Summary       string
	BeforeMsgs    int
	AfterMsgs     int
	CompactedMsgs int
	KeptTail      int
	BeforeTokens  int // estimated (~4 runes per token)
	AfterTokens   int
	UsedMorph     bool
	Duration      time.Duration
}

// EstimateHistoryTokens gives a fast ~4-rune-per-token estimate of a message slice.
func EstimateHistoryTokens(hist []backend.Message) int {
	runes := 0
	for _, m := range hist {
		runes += len([]rune(m.Content))
		for _, tc := range m.ToolCalls {
			runes += len(tc.Name) + 16
			for k, v := range tc.Arguments {
				runes += len(k) + len(fmt.Sprint(v))
			}
		}
	}
	if runes == 0 {
		return 0
	}
	return runes/4 + 1
}

// Compact replaces the conversation history with a model-written summary and
// returns it. Token counts of the summary call are added to Stats.
func (a *Agent) Compact(ctx context.Context) (string, error) {
	res, err := a.CompactDetailed(ctx)
	if err != nil {
		return "", err
	}
	return res.Summary, nil
}

// CompactDetailed compacts history and returns before/after metrics.
// If optional Morph Compact is enabled in config and a Morph key is available,
// it compresses via Morph's /v1/compact first and falls back to the active LLM.
func (a *Agent) CompactDetailed(ctx context.Context) (*CompactResult, error) {
	if len(a.History) <= compactKeepTail {
		return nil, fmt.Errorf("история слишком короткая, сжимать нечего")
	}
	started := time.Now()
	beforeMsgs := len(a.History)
	beforeToks := EstimateHistoryTokens(a.History)

	head := a.History[:len(a.History)-compactKeepTail]
	tail := append([]backend.Message(nil), a.History[len(a.History)-compactKeepTail:]...)
	// Do not start the kept tail with orphaned tool results.
	for len(tail) > 0 && tail[0].Role == backend.RoleTool {
		head = append(head, tail[0])
		tail = tail[1:]
	}

	var sb strings.Builder
	for _, m := range head {
		text := m.Content
		if m.Role == backend.RoleTool && len([]rune(text)) > 1500 {
			text = truncateString(text, 1500) + "…"
		}
		for _, tc := range m.ToolCalls {
			text += fmt.Sprintf("\n[вызов %s %v]", tc.Name, tc.Arguments)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		fmt.Fprintf(&sb, "### %s\n%s\n\n", m.Role, text)
	}

	var summary string
	var usedMorph bool
	if a.Cfg != nil && a.Cfg.Tools.Morph.Compact {
		if mc := backend.NewMorphClientFromConfig(a.Cfg); mc != nil {
			if out, err := mc.Compact(ctx, sb.String(), a.lastInput, 0.35); err == nil && strings.TrimSpace(out) != "" {
				summary = strings.TrimSpace(out)
				usedMorph = true
			}
		}
	}

	if summary == "" {
		resp, err := a.Backend.Chat(ctx, []backend.Message{
			{Role: backend.RoleSystem, Content: compactPrompt},
			{Role: backend.RoleUser, Content: sb.String()},
		}, nil)
		if err != nil {
			return nil, err
		}
		a.Stats.TokensIn += resp.TokensIn
		a.Stats.TokensOut += resp.TokensOut
		summary = strings.TrimSpace(resp.Content)
		if summary == "" {
			return nil, fmt.Errorf("модель вернула пустую сводку")
		}
	}

	a.History = append([]backend.Message{
		{Role: backend.RoleUser, Content: "Сводка предыдущей части разговора (сжата командой /compact):\n\n" + summary},
		{Role: backend.RoleAssistant, Content: "Понял, продолжаю с учётом сводки."},
	}, tail...)
	a.Scratch = &Scratchpad{}

	if a.Memory != nil {
		_ = a.Memory.AppendMessage(ctx, a.SessionID, "system", "[compact]\n"+summary)
	}

	return &CompactResult{
		Summary:       summary,
		BeforeMsgs:    beforeMsgs,
		AfterMsgs:     len(a.History),
		CompactedMsgs: len(head),
		KeptTail:      len(tail),
		BeforeTokens:  beforeToks,
		AfterTokens:   EstimateHistoryTokens(a.History),
		UsedMorph:     usedMorph,
		Duration:      time.Since(started),
	}, nil
}
