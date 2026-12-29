package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/keytron/allan/agent/internal/i18n"
)

// overlay is a scrollable modal panel for informational slash commands
// (/usage, /help, /tools, /memory, /config, /plan, /skills, /mcp list) so
// browsing them never clutters the conversation transcript.
type overlay struct {
	id        string
	title     string
	body      string
	scroll    int
	onRefresh func() tea.Cmd
}

func (m *Model) openOverlay(id, title, body string, onRefresh func() tea.Cmd) {
	m.overlay = &overlay{
		id:        id,
		title:     title,
		body:      body,
		onRefresh: onRefresh,
	}
	m.picker = nil
	m.popupOpen = false
	m.recalcLayout()
}

func (m *Model) closeOverlay() {
	m.overlay = nil
	m.recalcLayout()
}

func (m *Model) overlayMaxRows() int {
	return maxInt(6, minInt(22, m.height-10))
}

func (m *Model) overlayKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	o := m.overlay
	if o == nil {
		return nil, false
	}
	maxScroll := m.overlayMaxScroll()
	switch msg.Type {
	case tea.KeyEsc, tea.KeyEnter, tea.KeyCtrlC:
		m.closeOverlay()
		return nil, true
	case tea.KeyUp:
		if o.scroll > 0 {
			o.scroll--
		}
		return nil, true
	case tea.KeyDown:
		if o.scroll < maxScroll {
			o.scroll++
		}
		return nil, true
	case tea.KeyPgUp:
		o.scroll = maxInt(0, o.scroll-m.overlayMaxRows())
		return nil, true
	case tea.KeyPgDown:
		o.scroll = minInt(maxScroll, o.scroll+m.overlayMaxRows())
		return nil, true
	case tea.KeyHome:
		o.scroll = 0
		return nil, true
	case tea.KeyEnd:
		o.scroll = maxScroll
		return nil, true
	case tea.KeyRunes:
		if len(msg.Runes) == 1 {
			switch msg.Runes[0] {
			case 'q', 'Q':
				m.closeOverlay()
				return nil, true
			case 'j':
				if o.scroll < maxScroll {
					o.scroll++
				}
				return nil, true
			case 'k':
				if o.scroll > 0 {
					o.scroll--
				}
				return nil, true
			case 'r', 'R':
				if o.onRefresh != nil {
					return o.onRefresh(), true
				}
			}
		}
	}
	return nil, true
}

func (m *Model) overlayMaxScroll() int {
	if m.overlay == nil {
		return 0
	}
	lines := strings.Split(strings.TrimRight(m.overlay.body, "\n"), "\n")
	return maxInt(0, len(lines)-m.overlayMaxRows())
}

func (m *Model) renderOverlay() string {
	o := m.overlay
	if o == nil {
		return ""
	}
	width := maxInt(24, m.width-2)
	inner := width - 4
	maxRows := m.overlayMaxRows()

	rawLines := strings.Split(strings.TrimRight(o.body, "\n"), "\n")
	maxScroll := maxInt(0, len(rawLines)-maxRows)
	if o.scroll > maxScroll {
		o.scroll = maxScroll
	}
	start := o.scroll
	end := minInt(len(rawLines), start+maxRows)

	out := make([]string, 0, (end-start)+4)
	titleLine := StyleBrand.Render(o.title)
	if maxScroll > 0 {
		titleLine += "  " + StyleDim.Render(fmt.Sprintf("%d–%d/%d", start+1, end, len(rawLines)))
	}
	out = append(out, titleLine, StyleDim.Render(strings.Repeat("─", maxInt(10, inner))))
	for _, l := range rawLines[start:end] {
		out = append(out, l)
	}
	hint := i18n.S("Esc / Enter / q — закрыть")
	if maxScroll > 0 {
		hint = i18n.S("↑↓ / колесо — прокрутка · ") + hint
	}
	if o.onRefresh != nil {
		hint = i18n.S("r — обновить · ") + hint
	}
	out = append(out, "", StyleDim.Render(truncate(hint, inner)))
	return StylePopup.Width(width).Render(strings.Join(out, "\n"))
}

func (m *Model) overlayScroll(delta int) {
	if m.overlay == nil {
		return
	}
	m.overlay.scroll = minInt(m.overlayMaxScroll(), maxInt(0, m.overlay.scroll+delta))
}

func overlayBar(ratio float64, width int) string {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	return StyleBrand.Render(strings.Repeat("█", filled)) + StyleDim.Render(strings.Repeat("░", width-filled))
}

// overlayWidth returns usable inner text width for formatting overlay content.
func (m *Model) overlayWidth() int {
	return maxInt(36, m.width-8)
}

var _ = lipgloss.Width
