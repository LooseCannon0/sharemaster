// Package tui implements the sharemaster terminal user interface.
//
// Keyboard model (no letter hotkeys, so typing can never trigger an action):
//
//	arrows        move within the focused area
//	Tab/Shift+Tab move between areas (tab bar → content → Apply), or
//	              between fields in a form
//	Enter/Space   activate
//	Esc           go back
//	Ctrl+C        quit (asks first if changes are pending)
package tui

import (
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/services"
)

// Env describes the environment the app runs in.
type Env struct {
	DistroLabel string // e.g. "Ubuntu 24.04"
	DevMode     bool   // SHAREMASTER_DEV=1: distro/root checks skipped, commands recorded
	Version     string
	Changes     changes.Env // Changes.Run also answers the read-only queries (pdbedit, systemctl show, ...)
	// Folder reports whether a folder exists and which UID and GID own it.
	// nil means "assume every folder exists" (no folder steps).
	Folder func(path string) (uid, gid int, ok bool)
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

type page int

const (
	pageMain page = iota
	pageForm
	pageApply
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
	env    Env
	width  int
	height int
	tab    tabID
	focus  area
	page   page
	flash  string // one-off message shown in the footer until the next key press
	modal  *confirm
	quit   bool

	q       *changes.Queue
	data    *snapshot
	nfs     listState
	smb     listState
	users   listState
	svcList listState

	svc    []services.Status
	svcErr error
	busy   string // a service action or install is running; shown in the footer

	form      *form
	formCtx   formCtx
	formStack []formFrame
	waiting   *pendingSave // waiting for the folder or password step

	apply *applyView
}

// New creates the root model and loads the config files.
func New(env Env) Model {
	m := Model{env: env, q: &changes.Queue{}}
	m.refreshServices()
	m.reload()
	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case applyDoneMsg:
		m.applyDone(msg)
		m.refreshServices()
	case svcDoneMsg:
		m.svcDone(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return nil
}

func (m *Model) pending() int { return m.q.Len() }

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if m.busy != "" || (m.apply != nil && m.apply.running) {
		return nil // never quit or start something else halfway through
	}
	m.flash = ""

	if key == "ctrl+c" {
		// A second Ctrl+C while the quit dialog is open quits for real.
		if m.pending() == 0 || (m.modal != nil && m.modal.isQuit) {
			m.quit = true
			return tea.Quit
		}
		m.modal = newQuitConfirm(m.pending())
		return nil
	}

	if m.modal != nil {
		done, yes := m.modal.handleKey(key)
		if !done {
			return nil
		}
		c := m.modal
		m.modal = nil
		switch {
		case yes && c.action != nil:
			return c.action(m)
		case !yes && !c.esc && c.onNo != nil:
			return c.onNo(m)
		}
		return nil
	}

	switch m.page {
	case pageForm:
		return m.formKey(msg)
	case pageApply:
		return m.applyKey(key)
	}

	switch key {
	case "tab":
		m.focus = (m.focus + 1) % numAreas
		return nil
	case "shift+tab":
		m.focus = (m.focus + numAreas - 1) % numAreas
		return nil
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
			return nil
		}
		switch m.tab {
		case tabNFS:
			return m.nfsKey(key)
		case tabSambaShares:
			return m.smbKey(key)
		case tabSambaUsers:
			return m.usersKey(key)
		case tabServices:
			return m.servicesKey(key)
		}
	case areaApply:
		switch key {
		case "enter", "space":
			m.openApply()
		case "esc":
			m.focus = areaTabs
		}
	}
	return nil
}

// View implements tea.Model.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "sharemaster"
	return v
}

func (m Model) render() string {
	if m.quit || m.width == 0 {
		return ""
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
		return overlayCenter(screen, m.modal.render(m.width, m.height), m.width, m.height)
	}
	return screen
}

func (m Model) renderHeader() string {
	left := " sharemaster ─ " + m.env.DistroLabel
	if m.env.DevMode {
		left += " " + styleDev.Render(" DEV MODE ")
	}
	btn := "[ Apply ]"
	if m.focus == areaApply && m.page == pageMain {
		btn = styleFocused.Render(btn)
	}
	right := "Pending: " + strconv.Itoa(m.q.Len()) + " " + btn + " "
	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	return styleHeader.Render(fitLine(left+strings.Repeat(" ", gap)+right, m.width))
}

func (m Model) renderTabs() string {
	var lines []string
	line, lineW := "", 0
	for i := range numTabs {
		label := " " + tabNames[i] + " "
		switch {
		case i == m.tab && m.focus == areaTabs && m.page == pageMain:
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
	innerW, innerH := contentW-4, h-2 // border and padding

	var text string
	focused := m.focus == areaContent || m.page != pageMain
	switch m.page {
	case pageForm:
		text = m.form.render(innerW, innerH)
	case pageApply:
		text = m.renderApply(innerW, innerH)
	default:
		text = m.contentFor(m.tab, innerW, innerH)
	}
	content := panel(text, contentW, h, focused)
	if !showSide {
		return content
	}
	side := panel(m.sidePanel(), sideWidth, h, false)
	return lipgloss.JoinHorizontal(lipgloss.Top, content, side)
}

func (m Model) contentFor(t tabID, w, h int) string {
	focused := m.focus == areaContent
	switch t {
	case tabNFS:
		return m.renderNFS(w, h, focused)
	case tabSambaShares:
		return m.renderSamba(w, h, focused)
	case tabSambaUsers:
		return m.renderUsers(w, h, focused)
	case tabServices:
		return m.renderServices(w, h, focused)
	}
	title := styleTitle.Render(tabNames[t])
	var body string
	switch t {
	case tabOverview:
		body = m.overview()
	case tabConnections:
		body = styleFaint.Render("Connected Samba clients (read-only).\nComing in milestone 8.")
	case tabBackups:
		body = styleFaint.Render("Browse, diff and restore config backups.\nComing in milestone 8.")
	}
	return title + "\n\n" + body
}

func (m Model) overview() string {
	var b strings.Builder
	b.WriteString("System:   " + m.env.DistroLabel + "\n")
	b.WriteString("Version:  " + m.env.Version + "\n")
	if m.env.DevMode {
		b.WriteString("Mode:     development. Sample config files are in " +
			filepath.Dir(m.env.Changes.Paths.Exports) + "; commands are recorded, not run.\n")
	}
	b.WriteString("\n")
	if m.data.err != nil {
		b.WriteString(styleError.Render("! Cannot read config files: " + m.data.err.Error()))
		return b.String()
	}
	if m.nfsInstalled() {
		b.WriteString("NFS exports:   " + strconv.Itoa(len(m.nfsRows())) + "\n")
	} else {
		b.WriteString("NFS server:    not installed\n")
	}
	if m.sambaInstalled() {
		n := 0
		for _, r := range m.smbRows() {
			if !r.share.System {
				n++
			}
		}
		b.WriteString("Samba shares:  " + strconv.Itoa(n) + "\n")
		b.WriteString("Samba users:   " + strconv.Itoa(len(m.userRows())) + "\n")
	} else {
		b.WriteString("Samba:         not installed\n")
	}
	b.WriteString("Pending:       " + strconv.Itoa(m.q.Len()) + " change(s)\n")
	for _, p := range m.data.problems {
		b.WriteString("\n" + styleError.Render("! "+p))
	}
	return b.String()
}

func (m Model) sidePanel() string {
	lines := []string{styleTitle.Render("Status"), ""}
	for _, st := range m.svc {
		switch {
		case !st.Installed:
			lines = append(lines, styleFaint.Render("○ "+st.Name), styleFaint.Render("  not installed"))
		case st.Running():
			lines = append(lines, styleOK.Render("●")+" "+padRight(st.Name, 11)+" "+st.State())
		default:
			lines = append(lines, styleError.Render("●")+" "+padRight(st.Name, 11)+" "+st.State())
		}
	}
	if len(m.svc) == 0 {
		lines = append(lines, styleFaint.Render("Service state unknown"))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderFooter() string {
	var help string
	switch {
	case m.busy != "":
		help = m.busy
	case m.modal != nil:
		help = "←→ choose  Enter/Space confirm  Esc cancel"
	case m.page == pageForm:
		help = "↑↓/Tab move  ←→/Space change  Enter next/press  Esc cancel"
	case m.page == pageApply:
		help = "↑↓ select change  PgUp/PgDn scroll  ←→ choose button  Enter press  Esc back"
	case m.focus == areaTabs:
		help = "←→ switch tab  Enter/Space open  Tab next area  Ctrl+C quit"
	case m.focus == areaContent:
		help = "↑↓ select  ←→ choose button  Enter press  Tab next area  Esc back  Ctrl+C quit"
	case m.focus == areaApply:
		help = "Enter/Space review and apply  Tab next area  Esc back  Ctrl+C quit"
	}
	if m.flash != "" {
		help = styleFlash.Render(m.flash) + "  " + help
	}
	return styleFooter.Render(fitLine(" "+help, m.width))
}
