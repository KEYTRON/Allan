package tui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/keytron/allan/agent/internal/i18n"
)

type MsgKind int

const (
	MsgYou MsgKind = iota
	MsgAllan
	MsgTool
	MsgSys
	MsgWarn
	MsgError
	MsgToolBlock
	MsgWelcome // start card, rendered from live state
	MsgThink   // рассуждения модели: сворачиваются/разворачиваются по Ctrl+O или /inspect
	MsgCompact // карточка сжатия контекста (/compact)
)

const (
	// thinkLines — сколько строк рассуждений видно в свёрнутом виде.
	thinkLines = 3
	// toolOutputLines — сколько строк вывода инструмента видно в свёрнутом виде.
	toolOutputLines = 5
	// compactPreviewLines — сколько строк сводки видно в свёрнутой карточке /compact.
	compactPreviewLines = 4
	// maxExpandedLines — защита терминала от мегабайтного вывода инструмента.
	maxExpandedLines = 400
)

// CompactInfo carries before/after metrics for the MsgCompact card.
type CompactInfo struct {
	BeforeMsgs    int
	AfterMsgs     int
	CompactedMsgs int
	KeptTail      int
	BeforeTokens  int
	AfterTokens   int
	UsedMorph     bool
	Duration      time.Duration
}

type Message struct {
	Kind     MsgKind
	Text     string
	Tool     string
	Args     string
	Status   string        // "running" | "done" | "error"
	Duration time.Duration // execution time for tool calls / reasoning
	Meta     string        // caption under a reply: model · time · tokens
	Expanded bool          // user toggled expand/collapse (Ctrl+O or /inspect)
	Compact  *CompactInfo  // metrics for MsgCompact
	// Streaming marks the block the model is writing into right now: it is
	// repainted as pieces arrive, and Started feeds its live timer.
	Streaming bool
	Started   time.Time
	// Stopped marks a reply the user cut short with Esc.
	Stopped bool

	// cache of the last render; cleared whenever the message changes
	rendered  string
	renderedW int
}

func (m Message) Expandable() bool {
	return m.Kind == MsgThink || m.Kind == MsgToolBlock || m.Kind == MsgCompact
}

func renderMessage(m Message, width int) string {
	switch m.Kind {
	case MsgYou:
		return StyleUserBar.Width(width - 1).Render(wrap(m.Text, width-3))
	case MsgAllan:
		text := m.Text
		if m.Stopped {
			// the note is for the model, the marker on screen says the same
			text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), interruptedNote))
		}
		out := prefixed(StyleDotAllan.Render("●"), renderMarkdown(text, width-2), width)
		if text == "" && m.Stopped {
			out = ""
		}
		if m.Stopped {
			if out != "" {
				out += "\n"
			}
			out += "  " + StyleWarn.Render("⏹ "+i18n.S("остановлено — Esc"))
		}
		if m.Meta != "" {
			out += "\n  " + StyleDim.Render(m.Meta)
		}
		return out
	case MsgToolBlock:
		return renderToolBlock(m, width)
	case MsgThink:
		return renderThink(m, width)
	case MsgCompact:
		return renderCompact(m, width)
	case MsgWarn:
		return prefixed(StyleWarn.Render("▲"), StyleWarn.Render(wrap(m.Text, width-2)), width)
	case MsgError:
		return prefixed(StyleError.Render("✗"), StyleError.Render(wrap(m.Text, width-2)), width)
	default: // MsgSys, MsgTool
		return indent(StyleMuted.Render(wrap(m.Text, width-2)), "  ")
	}
}

// prefixed puts a one-cell marker before the first line and aligns the rest under it.
func prefixed(marker, body string, width int) string {
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		if i == 0 {
			lines[i] = marker + " " + l
		} else {
			lines[i] = "  " + l
		}
	}
	return strings.Join(lines, "\n")
}

func indent(s, pad string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = pad + l
	}
	return strings.Join(lines, "\n")
}

func formatDurationShort(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return d.Round(100 * time.Millisecond).String()
}

func renderToolBlock(m Message, width int) string {
	var status string
	switch m.Status {
	case "done":
		status = StyleOK.Render("✓")
	case "error":
		status = StyleError.Render("✗")
	default:
		status = StyleWarn.Render("…")
	}
	chevron := "▸"
	if m.Expanded {
		chevron = "▾"
	}
	call := StyleDim.Render(chevron) + " " + StyleDotTool.Render("⏺") + " " + StyleText.Bold(true).Render(m.Tool)
	if !m.Expanded {
		if args := toolArgsSummary(m.Args); args != "" {
			call += StyleMuted.Render("(" + xansi.Truncate(args, maxInt(10, width-len(m.Tool)-14), "…") + ")")
		}
	}
	call += " " + status
	if ds := formatDurationShort(m.Duration); ds != "" {
		call += " " + StyleDim.Render(ds)
	}

	body := strings.TrimRight(m.Text, "\n")
	switch {
	case m.Status == "running":
		if m.Expanded {
			if pretty := formatToolArgsPretty(m.Args, width-6); pretty != "" {
				return call + "\n" + pretty
			}
		}
		return call
	case body == "":
		body = i18n.S("(нет вывода)")
	}

	rawLines := strings.Split(body, "\n")
	if m.Expanded {
		var out []string
		if pretty := formatToolArgsPretty(m.Args, width-6); pretty != "" {
			out = append(out, pretty)
		}
		wrapped := strings.Split(wrap(body, maxInt(10, width-6)), "\n")
		clipped := 0
		if len(wrapped) > maxExpandedLines {
			clipped = len(wrapped) - maxExpandedLines
			wrapped = wrapped[:maxExpandedLines]
		}
		out = append(out, StyleDim.Render("  ┌ "+i18n.F("вывод (%d строк) · Ctrl+O — свернуть", len(rawLines))))
		for _, l := range wrapped {
			out = append(out, StyleDim.Render("  │ ")+StyleText.Render(l))
		}
		if clipped > 0 {
			out = append(out, StyleDim.Render("  │ "+i18n.F("… ещё %d строк скрыто для защиты терминала", clipped)))
		}
		out = append(out, StyleDim.Render("  └"))
		return call + "\n" + strings.Join(out, "\n")
	}

	extra := 0
	lines := rawLines
	if len(lines) > toolOutputLines {
		extra = len(lines) - toolOutputLines
		lines = lines[:toolOutputLines]
	}
	out := make([]string, 0, len(lines)+1)
	for i, l := range lines {
		lead := "    "
		if i == 0 {
			lead = "  ⎿ "
		}
		out = append(out, StyleDim.Render(lead)+StyleMuted.Render(xansi.Truncate(l, maxInt(10, width-6), "…")))
	}
	if extra > 0 {
		out = append(out, StyleDim.Render(fmt.Sprintf(i18n.S("    … ещё %d строк · Ctrl+O — развернуть"), extra)))
	}
	return call + "\n" + strings.Join(out, "\n")
}

// formatToolArgsPretty renders JSON arguments cleanly when a tool block is expanded.
func formatToolArgsPretty(raw string, width int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil || len(args) == 0 {
		return StyleDim.Render("  │ ") + StyleMuted.Render(wrap(raw, maxInt(10, width)))
	}
	var out []string
	out = append(out, StyleDim.Render("  ┌ "+i18n.S("аргументы")))
	for _, k := range sortedMapKeys(args) {
		val := fmt.Sprint(args[k])
		if b, err := json.MarshalIndent(args[k], "", "  "); err == nil && (strings.HasPrefix(string(b), "{") || strings.HasPrefix(string(b), "[")) {
			val = string(b)
		}
		for i, l := range strings.Split(wrap(val, maxInt(10, width-len(k)-4)), "\n") {
			if i == 0 {
				out = append(out, StyleDim.Render("  │ ")+StyleKey.Render(k+": ")+StyleMuted.Render(l))
			} else {
				out = append(out, StyleDim.Render("  │ ")+strings.Repeat(" ", len(k)+2)+StyleMuted.Render(l))
			}
		}
	}
	return strings.Join(out, "\n")
}

// toolArgsSummary turns {"command":"ls -la"} into `ls -la`: a single argument
// is shown bare, several as key=value pairs.
func toolArgsSummary(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil || len(args) == 0 {
		return raw
	}
	if len(args) == 1 {
		for _, v := range args {
			return oneLine(fmt.Sprint(v))
		}
	}
	parts := make([]string, 0, len(args))
	for _, k := range sortedMapKeys(args) {
		parts = append(parts, k+"="+oneLine(fmt.Sprint(args[k])))
	}
	return strings.Join(parts, ", ")
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var (
	mdMu       sync.Mutex
	mdWidth    int
	mdRenderer *glamour.TermRenderer
)

// renderMarkdown renders assistant replies (code blocks, lists, headings).
// Falls back to plain wrapping if glamour fails.
func renderMarkdown(s string, width int) string {
	width = maxInt(20, width)
	mdMu.Lock()
	defer mdMu.Unlock()
	if mdRenderer == nil || mdWidth != width {
		r, err := glamour.NewTermRenderer(
			glamour.WithStyles(markdownStyle()),
			glamour.WithWordWrap(width),
			glamour.WithEmoji(),
		)
		if err != nil {
			return wrap(s, width)
		}
		mdRenderer, mdWidth = r, width
	}
	out, err := mdRenderer.Render(s)
	if err != nil {
		return wrap(s, width)
	}
	return trimBlankEdges(out)
}

// markdownStyle is glamour's dark theme without the document margin, so
// replies line up with the "●" marker instead of floating two columns right.
func markdownStyle() ansi.StyleConfig {
	st := styles.DarkStyleConfig
	zero := uint(0)
	st.Document.Margin = &zero
	st.Document.BlockPrefix = ""
	st.Document.BlockSuffix = ""
	return st
}

// trimBlankEdges drops the empty lines glamour adds around a document.
func trimBlankEdges(s string) string {
	lines := strings.Split(s, "\n")
	for len(lines) > 0 && strings.TrimSpace(xansi.Strip(lines[0])) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(xansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// wrap word-wraps by display width (runes, wide chars), so Cyrillic and
// emoji wrap at the real edge and are never cut mid-character.
func wrap(s string, width int) string {
	if width <= 0 {
		return s
	}
	return xansi.Wrap(s, width, "")
}

func truncate(s string, n int) string {
	if n <= 0 {
		return s
	}
	return xansi.Truncate(s, n, "…")
}

func padRight(s string, width int) string {
	return s + strings.Repeat(" ", maxInt(0, width-lipgloss.Width(s)))
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// renderThink draws a model reasoning block, collapsed by default and
// expandable via Ctrl+O or /inspect. While the reasoning is still streaming
// the collapsed block follows its tail, like tail -f.
func renderThink(m Message, width int) string {
	wrapped := strings.Split(wrap(strings.TrimSpace(m.Text), maxInt(10, width-6)), "\n")
	var lines []string
	for _, l := range wrapped {
		if m.Expanded || strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	chevron := "▸"
	actionHint := i18n.S("Ctrl+O — развернуть")
	if m.Expanded {
		chevron = "▾"
		actionHint = i18n.S("Ctrl+O — свернуть")
	}
	metaParts := []string{i18n.F("%d строк", len(lines))}
	if m.Streaming && !m.Started.IsZero() {
		metaParts = append(metaParts, time.Since(m.Started).Round(time.Second).String())
	} else if ds := formatDurationShort(m.Duration); ds != "" {
		metaParts = append(metaParts, ds)
	}
	if (len(lines) > thinkLines || m.Expanded) && !m.Streaming {
		metaParts = append(metaParts, actionHint)
	}
	head := StyleThinkBar.Render(chevron) + " " + StyleThinkHead.Render("✻ "+i18n.S("Размышления")) +
		" " + StyleDim.Render("("+strings.Join(metaParts, " · ")+")")

	if m.Expanded {
		clipped := 0
		if len(lines) > maxExpandedLines {
			clipped = len(lines) - maxExpandedLines
			lines = lines[:maxExpandedLines]
		}
		out := make([]string, 0, len(lines)+2)
		out = append(out, head)
		for _, l := range lines {
			out = append(out, StyleThinkBar.Render("  │ ")+StyleMuted.Render(l))
		}
		if clipped > 0 {
			out = append(out, StyleDim.Render("  │ "+i18n.F("… ещё %d строк скрыто для защиты терминала", clipped)))
		}
		return strings.Join(out, "\n")
	}

	extra := 0
	if m.Streaming {
		// live view: the newest lines, no "expand" bookkeeping
		if n := len(lines) - thinkLines; n > 0 {
			lines = lines[n:]
		}
		out := []string{head}
		for _, l := range lines {
			out = append(out, StyleDim.Render("  │ "+xansi.Truncate(l, maxInt(10, width-6), "…")))
		}
		return strings.Join(out, "\n")
	}
	if len(lines) > thinkLines {
		extra = len(lines) - thinkLines
		lines = lines[:thinkLines]
	}
	out := []string{head}
	for _, l := range lines {
		out = append(out, StyleDim.Render("  │ "+xansi.Truncate(l, maxInt(10, width-6), "…")))
	}
	if extra > 0 {
		out = append(out, StyleDim.Render(fmt.Sprintf(i18n.S("  │ … ещё %d строк · Ctrl+O — развернуть"), extra)))
	}
	return strings.Join(out, "\n")
}

// renderCompact draws the /compact summary card with before/after metrics,
// compression bar, and collapsible summary body.
func renderCompact(m Message, width int) string {
	inner := maxInt(20, width-6)
	chevron := "▸"
	hint := i18n.S("Ctrl+O — развернуть")
	if m.Expanded {
		chevron = "▾"
		hint = i18n.S("Ctrl+O — свернуть")
	}
	title := StyleBrand.Render(chevron + " ⚡ " + i18n.S("Контекст сжат"))
	if m.Compact != nil {
		if m.Compact.UsedMorph {
			title += " " + StyleOK.Render("· Morph")
		}
		if ds := formatDurationShort(m.Compact.Duration); ds != "" {
			title += " " + StyleDim.Render("· "+ds)
		}
	}
	title += "  " + StyleDim.Render(hint)

	lines := []string{title}
	if c := m.Compact; c != nil && c.BeforeTokens > 0 {
		pct := 0
		if c.BeforeTokens > c.AfterTokens {
			pct = (c.BeforeTokens - c.AfterTokens) * 100 / c.BeforeTokens
		}
		ratio := float64(c.AfterTokens) / float64(c.BeforeTokens)
		if ratio > 1 {
			ratio = 1
		}
		const barW = 14
		filled := int(ratio*barW + 0.5)
		if filled < 1 && c.AfterTokens > 0 {
			filled = 1
		}
		bar := StyleOK.Render(strings.Repeat("█", filled)) + StyleDim.Render(strings.Repeat("░", maxInt(0, barW-filled)))
		stats := i18n.F("сообщений: %d → %d · токены: ~%s → ~%s (−%d%%)",
			c.BeforeMsgs, c.AfterMsgs, humanTokens(c.BeforeTokens), humanTokens(c.AfterTokens), pct)
		lines = append(lines, bar+"  "+StyleMuted.Render(stats))
	}
	if m.Meta != "" {
		lines = append(lines, StyleDim.Render(m.Meta))
	}

	summary := strings.TrimSpace(m.Text)
	if summary != "" {
		lines = append(lines, "")
		if m.Expanded {
			lines = append(lines, renderMarkdown(summary, inner))
		} else {
			sumLines := strings.Split(wrap(summary, inner), "\n")
			extra := 0
			if len(sumLines) > compactPreviewLines {
				extra = len(sumLines) - compactPreviewLines
				sumLines = sumLines[:compactPreviewLines]
			}
			for _, l := range sumLines {
				lines = append(lines, StyleText.Render(l))
			}
			if extra > 0 {
				lines = append(lines, StyleDim.Render(fmt.Sprintf(i18n.S("… ещё %d строк · Ctrl+O — развернуть"), extra)))
			}
		}
	}
	return StyleCompactBox.Width(maxInt(20, width-2)).Render(strings.Join(lines, "\n"))
}
