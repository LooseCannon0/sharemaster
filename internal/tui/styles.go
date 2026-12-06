package tui

import (
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Colors use the basic 16-color palette so they follow the user's terminal
// theme (light or dark) and work over plain SSH consoles.
var (
	styleHeader    = lipgloss.NewStyle().Bold(true).Reverse(true)
	styleFooter    = lipgloss.NewStyle().Faint(true)
	styleFocused   = lipgloss.NewStyle().Bold(true).Reverse(true).Foreground(lipgloss.Cyan)
	styleActiveTab = lipgloss.NewStyle().Bold(true).Underline(true)
	styleTab       = lipgloss.NewStyle()
	styleTitle     = lipgloss.NewStyle().Bold(true)
	styleFaint     = lipgloss.NewStyle().Faint(true)
	styleFlash     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Yellow)
	styleDev       = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Black).Background(lipgloss.Yellow)
	styleError     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Red)
	styleWarn      = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	styleOK        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Green)
	styleAdd       = lipgloss.NewStyle().Foreground(lipgloss.Green)
	styleDel       = lipgloss.NewStyle().Foreground(lipgloss.Red)

	styleBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.BrightBlack)
	styleBoxFocused = styleBox.BorderForeground(lipgloss.Cyan)

	styleModal = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Yellow).
			Padding(1, 2)
)

// panel draws text in a bordered box of exactly w x h cells. Text that does
// not fit is cut off; the border always stays intact.
func panel(text string, w, h int, focused bool) string {
	inner := lipgloss.NewStyle().Padding(0, 1).
		Width(w - 2).Height(h - 2).MaxHeight(h - 2).
		Render(text)
	box := styleBox
	if focused {
		box = styleBoxFocused
	}
	return box.Render(inner)
}

// fitLine truncates s to at most w cells and pads it to exactly w.
func fitLine(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	if pad := w - lipgloss.Width(s); pad > 0 {
		s += spaces(pad)
	}
	return s
}

func spaces(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}

// overlayCenter draws top centered over base.
func overlayCenter(base, top string, w, h int) string {
	x := max(0, (w-lipgloss.Width(top))/2)
	y := max(0, (h-lipgloss.Height(top))/2)
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(top).X(x).Y(y).Z(1),
	).Render()
}
