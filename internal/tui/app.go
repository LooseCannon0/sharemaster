// Package tui implements the sharemaster terminal user interface.
//
// Keyboard model (no letter hotkeys, so typing can never trigger an action):
//
//	arrows        move within the focused area
//	Tab/Shift+Tab move between areas (tab bar → content → Apply)
//	Enter/Space   activate
//	Esc           go back
//	Ctrl+C        quit (asks first if changes are pending)
package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Env describes the environment the app runs in. It is shown in the header
// and on the Overview tab.
type Env struct {
	DistroLabel string // e.g. "Ubuntu 24.04"
	DevMode     bool   // SHAREMASTER_DEV=1: distro/root checks skipped
	Version     string
}

// Minimum usable terminal size.
const (
	minWidth  = 50
	minHeight = 14
	sideWidth = 28 // side panel width, including its border
	sideMinW  = 72 // hide the side panel below this terminal width
)

type area int

const (
	areaTabs area = iota
	areaContent
	areaApply
	numAreas
)

type tabID int

const (
	tabOverview tabID = iota
	tabNFS
	tabSambaShares
	tabSambaUsers
	tabServices
	tabConnections
	tabBackups
	numTabs
)

var tabNames = [numTabs]string{
	"Overview", "NFS", "Samba Shares", "Samba Users", "Services", "Connections", "Backups",
}

// Model is the root Bubble Tea model.
type Model struct {
	env     Env
	width   int
	height  int
	tab     tabID
	focus   area
	pending int    // number of queued changes (the change queue arrives in milestone 4)
	flash   string // one-off message shown in the footer until the next key press
	modal   *confirm
	quit    bool
}

// New creates the root model.
func New(env Env) Model {
	return Model{env: env}
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

func (m Model) handleKey(key string) (tea.Model, tea.Cmd) {
	m.flash = ""

	if key == "ctrl+c" {
		// A second Ctrl+C while the quit dialog is open quits for real.
		if m.pending == 0 || (m.modal != nil && m.modal.kind == modalQuit) {
			m.quit = true
			return m, tea.Quit
		}
		m.modal = newQuitConfirm(m.pending)
		return m, nil
	}

	if m.modal != nil {
		done, yes := m.modal.handleKey(key)
		if !done {
			return m, nil
		}
		kind := m.modal.kind
		m.modal = nil
		if yes {
			return m.onConfirm(kind)
		}
		return m, nil
	}

	switch key {
	case "tab":
		m.focus = (m.focus + 1) % numAreas
		return m, nil
	case "shift+tab":
		m.focus = (m.focus + numAreas - 1) % numAreas
		return m, nil
	}

	switch m.focus {
	case areaTabs:
		switch key {
		case "left":
			m.tab = (m.tab + numTabs - 1) % numTabs
		case "right":
			m.tab = (m.tab + 1) % numTabs
		case "enter", "space", "down":
			m.focus = areaContent
		}
	case areaContent:
		if key == "esc" {
			m.focus = areaTabs
		}
	case areaApply:
		switch key {
		case "enter", "space":
			if m.pending == 0 {
				m.flash = "Nothing to apply"
			}
		case "esc":
			m.focus = areaTabs
		}
	}
	return m, nil
}

func (m Model) onConfirm(kind modalKind) (tea.Model, tea.Cmd) {
	switch kind {
	case modalQuit:
		m.quit = true
		return m, tea.Quit
	}
	return m, nil
}

// View implements tea.Model.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "sharemaster"
	return v
}

func (m Model) render() string {
	if m.quit {
		return ""
	}
	if m.width == 0 {
		return "" // size not known yet
	}
	if m.width < minWidth || m.height < minHeight {
		msg := "Terminal too small.\nNeed at least " + strconv.Itoa(minWidth) + "x" + strconv.Itoa(minHeight) + "."
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, msg)
	}

	header := m.renderHeader()
	tabs := m.renderTabs()
	footer := m.renderFooter()
	bodyH := m.height - lipgloss.Height(header) - lipgloss.Height(tabs) - lipgloss.Height(footer)
	body := m.renderBody(bodyH)

	screen := lipgloss.JoinVertical(lipgloss.Left, header, tabs, body, footer)
	if m.modal != nil {
		return overlayCenter(screen, m.modal.render(m.width), m.width, m.height)
	}
	return screen
}

func (m Model) renderHeader() string {
	left := " sharemaster ─ " + m.env.DistroLabel
	if m.env.DevMode {
		left += " " + styleDev.Render(" DEV MODE ")
	}
	btn := "[ Apply ]"
	if m.focus == areaApply {
		btn = styleFocused.Render(btn)
	}
	right := "Pending: " + strconv.Itoa(m.pending) + " " + btn + " "
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return styleHeader.Render(fitLine(left+strings.Repeat(" ", gap)+right, m.width))
}

func (m Model) renderTabs() string {
	var lines []string
	line, lineW := "", 0
	for i := range numTabs {
		label := " " + tabNames[i] + " "
		switch {
		case i == m.tab && m.focus == areaTabs:
			label = styleFocused.Render(label)
		case i == m.tab:
			label = styleActiveTab.Render(label)
		default:
			label = styleTab.Render(label)
		}
		w := lipgloss.Width(label) + 1
		if lineW > 0 && lineW+w > m.width {
			lines = append(lines, line)
			line, lineW = "", 0
		}
		line += label + " "
		lineW += w
	}
	lines = append(lines, line)
	return strings.Join(lines, "\n")
}

func (m Model) renderBody(h int) string {
	contentW := m.width
	showSide := m.width >= sideMinW
	if showSide {
		contentW -= sideWidth
	}

	content := panel(m.contentFor(m.tab), contentW, h, m.focus == areaContent)
	if !showSide {
		return content
	}
	side := panel(m.sidePanel(), sideWidth, h, false)
	return lipgloss.JoinHorizontal(lipgloss.Top, content, side)
}

func (m Model) contentFor(t tabID) string {
	title := styleTitle.Render(tabNames[t])
	var body string
	switch t {
	case tabOverview:
		mode := "normal"
		if m.env.DevMode {
			mode = "development (distro and root checks skipped)"
		}
		body = "System:   " + m.env.DistroLabel + "\n" +
			"Version:  " + m.env.Version + "\n" +
			"Mode:     " + mode + "\n\n" +
			styleFaint.Render("Share and service summary arrives in later milestones.")
	case tabNFS:
		body = styleFaint.Render("NFS exports: view, create, edit and delete.\nComing in milestone 5.")
	case tabSambaShares:
		body = styleFaint.Render("Samba shares: view, create, edit and delete.\nComing in milestone 5.")
	case tabSambaUsers:
		body = styleFaint.Render("Samba users: add, set password, enable/disable, delete.\nComing in milestone 6.")
	case tabServices:
		body = styleFaint.Render("Service status and control for nfs-server, rpcbind and smbd.\nComing in milestone 7.")
	case tabConnections:
		body = styleFaint.Render("Connected Samba clients (read-only).\nComing in milestone 8.")
	case tabBackups:
		body = styleFaint.Render("Browse, diff and restore config backups.\nComing in milestone 8.")
	}
	return title + "\n\n" + body
}

func (m Model) sidePanel() string {
	return styleTitle.Render("Status") + "\n\n" +
		styleFaint.Render("Service, firewall and\nhardening status will\nappear here.")
}

func (m Model) renderFooter() string {
	var help string
	switch m.focus {
	case areaTabs:
		help = "←→ switch tab  Enter/Space open  Tab next area  Ctrl+C quit"
	case areaContent:
		help = "↑↓ move  Tab next area  Esc back to tabs  Ctrl+C quit"
	case areaApply:
		help = "Enter/Space apply changes  Tab next area  Esc back  Ctrl+C quit"
	}
	if m.modal != nil {
		help = "←→/Tab choose  Enter/Space confirm  Esc cancel"
	}
	if m.flash != "" {
		help = styleFlash.Render(m.flash) + "  " + help
	}
	return styleFooter.Render(fitLine(" "+help, m.width))
}
