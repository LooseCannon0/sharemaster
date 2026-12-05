package tui

import (
	"strconv"

	"charm.land/lipgloss/v2"
)

type modalKind int

const (
	modalQuit modalKind = iota
)

// confirm is a yes/no dialog. Every destructive or applying action goes
// through one. The safe choice (No) is selected by default.
type confirm struct {
	kind  modalKind
	title string
	body  string
	yes   string
	no    string
	onYes bool // true when the "yes" button is selected
}

func newQuitConfirm(pending int) *confirm {
	return &confirm{
		kind:  modalQuit,
		title: "Quit sharemaster?",
		body: strconv.Itoa(pending) + " pending change(s) have not been applied.\n" +
			"Quitting now discards them.",
		yes: "Quit and discard",
		no:  "Keep editing",
	}
}

// handleKey returns done=true once the user has chosen, with yes reporting
// which choice was made.
func (c *confirm) handleKey(key string) (done, yes bool) {
	switch key {
	case "left", "right", "tab", "shift+tab":
		c.onYes = !c.onYes
	case "enter", "space":
		return true, c.onYes
	case "esc":
		return true, false
	}
	return false, false
}

func (c *confirm) render(screenW int) string {
	yes, no := " "+c.yes+" ", " "+c.no+" "
	if c.onYes {
		yes = styleFocused.Render(yes)
		no = styleTab.Render(no)
	} else {
		no = styleFocused.Render(no)
		yes = styleTab.Render(yes)
	}
	buttons := "[" + no + "]  [" + yes + "]"
	content := lipgloss.JoinVertical(lipgloss.Left,
		styleTitle.Render(c.title), "", c.body, "", buttons)
	return styleModal.MaxWidth(screenW).Render(content)
}
