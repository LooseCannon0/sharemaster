package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// confirm is a dialog over the screen. Every destructive or applying action
// goes through one. The safe choice is selected by default. With no "no"
// label it is a plain message with a single button.
type confirm struct {
	title  string
	body   string
	yes    string
	no     string
	onYes  bool // the "yes" button is selected
	isQuit bool
	action func(m *Model) tea.Cmd // run when "yes" is chosen
	onNo   func(m *Model) tea.Cmd // run when the "no" button is chosen (not on Esc)
	esc    bool                   // closed with Esc
}

func newConfirm(title, body, yes, no string, action func(m *Model) tea.Cmd) *confirm {
	return &confirm{title: title, body: body, yes: yes, no: no, action: action}
}

func newInfo(title, body string) *confirm {
	return &confirm{title: title, body: body, yes: "OK", onYes: true}
}

func newQuitConfirm(pending int) *confirm {
	c := newConfirm("Quit sharemaster?",
		strconv.Itoa(pending)+" pending change(s) have not been applied.\nQuitting now discards them.",
		"Quit and discard", "Keep editing",
		func(m *Model) tea.Cmd { m.quit = true; return tea.Quit })
	c.isQuit = true
	return c
}

// handleKey returns done=true once the user has chosen, with yes reporting
// which choice was made.
func (c *confirm) handleKey(key string) (done, yes bool) {
	if c.no == "" {
		switch key {
		case "enter", "space", "esc":
			return true, false
		}
		return false, false
	}
	switch key {
	case "left", "right", "tab", "shift+tab":
		c.onYes = !c.onYes
	case "enter", "space":
		return true, c.onYes
	case "esc":
		c.esc = true
		return true, false
	}
	return false, false
}

func (c *confirm) render(screenW, screenH int) string {
	bodyW := min(66, max(20, screenW-10))
	// Border, padding, title, buttons and spacing take 8 lines.
	body := strings.Split(lipgloss.NewStyle().Width(bodyW).Render(c.body), "\n")
	if maxLines := max(1, screenH-8); len(body) > maxLines {
		body = append(body[:maxLines-1], "…")
	}
	var buttons string
	if c.no == "" {
		buttons = "[" + styleFocused.Render(" "+c.yes+" ") + "]"
	} else {
		yes, no := " "+c.yes+" ", " "+c.no+" "
		if c.onYes {
			yes = styleFocused.Render(yes)
		} else {
			no = styleFocused.Render(no)
		}
		buttons = "[" + no + "]  [" + yes + "]"
	}
	content := lipgloss.JoinVertical(lipgloss.Left,
		styleTitle.Render(c.title), "",
		strings.Join(body, "\n"), "",
		buttons)
	return styleModal.MaxWidth(screenW).Render(content)
}
