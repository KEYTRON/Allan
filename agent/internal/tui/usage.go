package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/keytron/allan/agent/internal/agent"
	"github.com/keytron/allan/agent/internal/backend"
	"github.com/keytron/allan/agent/internal/i18n"
)

// modelUsage is what one model spent in this session, counted on this machine.
type modelUsage struct {
	Turns     int
	TokensIn  int
	TokensOut int
}

// beginTurnUsage remembers the counters before a turn so the turn's tokens
// can be put on the model that answered it.
func (m *Model) beginTurnUsage() {
	m.turnIn, m.turnOut = m.Ag.Stats.TokensIn, m.Ag.Stats.TokensOut
	m.turnProvider = m.Cfg.Backend.Type
}

func (m *Model) endTurnUsage() {
	if m.sessionUsage == nil {
		m.sessionUsage = map[string]*modelUsage{}
	}
	key := m.turnProvider + "/" + m.turnModel
	u := m.sessionUsage[key]
	if u == nil {
		u = &modelUsage{}
		m.sessionUsage[key] = u
	}
	u.Turns++
	u.TokensIn += m.Ag.Stats.TokensIn - m.turnIn
	u.TokensOut += m.Ag.Stats.TokensOut - m.turnOut
	m.turnIn, m.turnOut = m.Ag.Stats.TokensIn, m.Ag.Stats.TokensOut
}

// siteUsage is the reply of KEYTRON Prime's GET /usage.
type siteUsage struct {
	Periods map[string]struct {
		Totals  usageRow   `json:"totals"`
		ByModel []usageRow `json:"by_model"`
	} `json:"periods"`
	Balance struct {
		Site struct {
			AvailableUSD float64 `json:"available_usd"`
			Plan         *string `json:"plan"`
			Unlimited    bool    `json:"unlimited"`
		} `json:"site"`
		Providers []struct {
			Slug      string  `json:"slug"`
			Name      string  `json:"name"`
			Amount    float64 `json:"amount"`
			Currency  string  `json:"currency"`
			Note      string  `json:"note"`
			Available *bool   `json:"available"`
		} `json:"providers"`
	} `json:"balance"`
}

type usageRow struct {
	Model            string   `json:"model"`
	Requests         int      `json:"requests"`
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	CostUSD          *float64 `json:"cost_usd"`
	ChargedUSD       float64  `json:"charged_usd"`
}

type directBalance struct {
	provider string
	balance  *backend.Balance
	err      error
}

type usageMsg struct {
	site     *siteUsage
	siteErr  error
	balances []directBalance
}

// fetchUsage asks KEYTRON Prime for the month, the year and this session, and
// every directly configured provider that reports a balance, all at once.
func (m *Model) fetchUsage() tea.Cmd {
	keytron, hasKeytron := m.Cfg.Providers["keytron"]
	since := m.startedAt
	type direct struct{ name, key string }
	var directs []direct
	for name, p := range m.Cfg.Providers {
		if name != "keytron" && p.APIKey != "" && backend.BalanceSupported(name) {
			directs = append(directs, direct{name, p.APIKey})
		}
	}
	sort.Slice(directs, func(i, j int) bool { return directs[i].name < directs[j].name })
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out := usageMsg{balances: make([]directBalance, len(directs))}
		var wg sync.WaitGroup
		for i, d := range directs {
			wg.Add(1)
			go func(i int, d direct) {
				defer wg.Done()
				b, err := backend.ProviderBalance(ctx, d.name, d.key)
				out.balances[i] = directBalance{d.name, b, err}
			}(i, d)
		}
		if hasKeytron && keytron.APIKey != "" {
			out.site, out.siteErr = getSiteUsage(ctx, keytron.BaseURL, keytron.APIKey, since)
		}
		wg.Wait()
		return out
	}
}

func getSiteUsage(ctx context.Context, base, key string, since time.Time) (*siteUsage, error) {
	u := strings.TrimRight(base, "/") + "/usage?since=" + url.QueryEscape(since.Format(time.RFC3339))
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out siteUsage
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// openUsageOverlay opens the /usage panel right away with local session &
// context stats, then fills in KEYTRON Prime periods and provider balances
// asynchronously without leaving messages in the chat transcript.
func (m *Model) openUsageOverlay() tea.Cmd {
	m.openOverlay("usage", i18n.S("Расход и контекст"), m.renderUsagePanel(nil), func() tea.Cmd {
		if m.overlay != nil && m.overlay.id == "usage" {
			m.overlay.body = m.renderUsagePanel(nil)
		}
		return m.fetchUsage()
	})
	return m.fetchUsage()
}

// renderUsage is kept for tests and renders the full report with adaptive width.
func (m *Model) renderUsage(msg usageMsg) string {
	return m.renderUsagePanel(&msg)
}

func (m *Model) renderUsagePanel(msg *usageMsg) string {
	w := m.overlayWidth()
	nameCol := maxInt(18, minInt(38, w-36))
	var sb strings.Builder

	// 1. Current session
	dur := time.Since(m.startedAt).Round(time.Second)
	if dur >= time.Minute {
		dur = dur.Round(time.Minute)
	}
	sb.WriteString(StyleText.Bold(true).Render(i18n.F("Сессия · с %s (%s)", m.startedAt.Format("15:04"), dur)) + "\n")
	keys := make([]string, 0, len(m.sessionUsage))
	turns := 0
	maxTok := 0
	for k, u := range m.sessionUsage {
		keys = append(keys, k)
		turns += u.Turns
		if tot := u.TokensIn + u.TokensOut; tot > maxTok {
			maxTok = tot
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := m.sessionUsage[keys[i]], m.sessionUsage[keys[j]]
		return a.TokensIn+a.TokensOut > b.TokensIn+b.TokensOut
	})
	sb.WriteString("  " + StyleMuted.Render(i18n.F("ходов %d · токены %s → %s · инструменты %d",
		turns, humanTokens(m.Ag.Stats.TokensIn), humanTokens(m.Ag.Stats.TokensOut), m.Ag.Stats.ToolCalls)) + "\n")
	for _, k := range keys {
		u := m.sessionUsage[k]
		bar := ""
		if maxTok > 0 && w >= 68 {
			bar = " " + overlayBar(float64(u.TokensIn+u.TokensOut)/float64(maxTok), 8)
		}
		sb.WriteString(fmt.Sprintf("  %s%s  %s\n",
			StyleText.Render(padRight(truncate(k, nameCol), nameCol)),
			bar,
			StyleDim.Render(fmt.Sprintf("%d · %s → %s", u.Turns, humanTokens(u.TokensIn), humanTokens(u.TokensOut))),
		))
	}

	// 2. Context window & /compact readiness
	histMsgs := len(m.Ag.History)
	histToks := agent.EstimateHistoryTokens(m.Ag.History)
	sb.WriteString("\n" + StyleText.Bold(true).Render(i18n.S("Контекст диалога")) + "\n")
	ctxLine := i18n.F("  сообщений в истории: %d · оценка: ~%s ток.", histMsgs, humanTokens(histToks))
	if histMsgs > 2 {
		ctxLine += "  " + StyleOK.Render(i18n.S("· /compact готов"))
	} else {
		ctxLine += "  " + StyleDim.Render(i18n.S("· для /compact нужно от 3 сообщений"))
	}
	sb.WriteString(StyleMuted.Render(ctxLine) + "\n")

	// Still loading remote stats?
	if msg == nil {
		sb.WriteString("\n" + StyleDim.Render(i18n.S("◌ Загружаю статистику KEYTRON Prime и балансы провайдеров…")))
		return sb.String()
	}

	// 3. KEYTRON Prime periods
	sb.WriteString("\n" + StyleText.Bold(true).Render("KEYTRON Prime") + "\n")
	switch {
	case msg.site != nil:
		if s, ok := msg.site.Periods["session"]; ok && s.Totals.Requests > 0 {
			sb.WriteString("  " + StyleMuted.Render(i18n.F("эта сессия: %s", usageLine(s.Totals))) + "\n")
		}
		for _, p := range [][2]string{{"today", "Сегодня"}, {"month", "Этот месяц"}, {"year", "Этот год"}} {
			r := msg.site.Periods[p[0]]
			label := padRight(i18n.S(p[1]), 13)
			sb.WriteString("  " + StyleKey.Render(label) + " " + StyleText.Render(usageLine(r.Totals)) + "\n")
			if p[0] == "month" && len(r.ByModel) > 0 {
				for _, row := range r.ByModel[:minInt(5, len(r.ByModel))] {
					sb.WriteString("    " + StyleMuted.Render(padRight(truncate(row.Model, nameCol), nameCol)) + "  " + StyleDim.Render(usageLine(row)) + "\n")
				}
			}
		}
	case msg.siteErr != nil:
		sb.WriteString("  " + StyleWarn.Render(i18n.F("не ответил: %v", msg.siteErr)) + "\n")
	default:
		sb.WriteString("  " + StyleDim.Render(i18n.F("не подключено (%s)", m.keytronStatus())) + "\n")
	}

	// 4. Balances
	sb.WriteString("\n" + StyleText.Bold(true).Render(i18n.S("Балансы")) + "\n")
	balCol := maxInt(16, minInt(28, w-26))
	anyBal := false
	if msg.site != nil {
		anyBal = true
		b := msg.site.Balance
		site := fmt.Sprintf("$%.2f", b.Site.AvailableUSD)
		if b.Site.Unlimited {
			site = i18n.S("без ограничений")
		}
		if b.Site.Plan != nil {
			site += " · " + *b.Site.Plan
		}
		sb.WriteString("  " + StyleText.Render(padRight("KEYTRON Prime", balCol)) + "  " + StyleOK.Render(site) + "\n")
		for _, p := range b.Providers {
			line := money(p.Amount, p.Currency)
			if p.Note != "" {
				line += " · " + p.Note
			}
			valStyle := StyleText
			if p.Available != nil && !*p.Available {
				line += " · " + i18n.S("нет средств")
				valStyle = StyleError
			}
			title := "BYOK " + p.Name
			if p.Name == "" {
				title = "BYOK " + providerTitle(p.Slug)
			}
			sb.WriteString("  " + StyleMuted.Render(padRight(truncate(title, balCol), balCol)) + "  " + valStyle.Render(line) + "\n")
		}
	}
	for _, d := range msg.balances {
		var line string
		valStyle := StyleOK
		switch {
		case d.err != nil:
			line = i18n.S("не ответил: ") + d.err.Error()
			valStyle = StyleWarn
		case d.balance == nil:
			continue
		default:
			line = money(d.balance.Amount, d.balance.Currency)
			if d.balance.Note != "" {
				line += " · " + i18n.S(d.balance.Note)
			}
		}
		anyBal = true
		label := providerTitle(d.provider) + i18n.S(" (ключ Allan)")
		sb.WriteString("  " + StyleMuted.Render(padRight(truncate(label, balCol), balCol)) + "  " + valStyle.Render(line) + "\n")
	}
	if !anyBal {
		sb.WriteString("  " + StyleDim.Render(i18n.S("балансы не найдены")) + "\n")
	}
	sb.WriteString("\n" + StyleDim.Render(wrap(i18n.S("Остаток сообщают DeepSeek, OpenRouter и ElevenLabs; у остальных — только в их кабинетах."), w)))
	return sb.String()
}

func usageLine(r usageRow) string {
	cost := "—"
	if r.CostUSD != nil {
		cost = fmt.Sprintf("$%.4f", *r.CostUSD)
	}
	s := fmt.Sprintf(i18n.S("%s · %d запр. · %s ток."), cost, r.Requests, humanTokens(r.PromptTokens+r.CompletionTokens))
	if r.ChargedUSD > 0 {
		s += fmt.Sprintf(i18n.S(" · списано $%.4f"), r.ChargedUSD)
	}
	return s
}

func money(v float64, currency string) string {
	switch currency {
	case "USD", "":
		return fmt.Sprintf("$%.2f", v)
	default:
		return fmt.Sprintf("%.2f %s", v, currency)
	}
}
