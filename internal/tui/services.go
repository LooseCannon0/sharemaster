package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/services"
)

// Service actions and package installs run right away (after a
// confirmation), not through the Apply queue: they change no config file.

var svcButtons = []string{"Start", "Stop", "Restart", "Start at boot", "Don't start at boot", "Install", "Refresh"}

var svcVerbs = []services.Verb{services.Start, services.Stop, services.Restart, services.Enable, services.Disable}

const (
	svcBtnInstall = 5
	svcBtnRefresh = 6
)

// svcDoneMsg reports a finished service action or install.
type svcDoneMsg struct {
	done     string // e.g. "Samba restarted"
	err      error
	recorded []string // dev mode
	install  bool     // config files may have appeared: reload them
}

func (m *Model) svcMgr() services.Manager {
	return services.Manager{Family: m.env.Changes.Family, Run: m.env.Changes.Run}
}

// refreshServices reads the service states.
func (m *Model) refreshServices() {
	if m.env.Changes.Run == nil {
		return
	}
	m.svc, m.svcErr = m.svcMgr().Query()
}

// installed reports whether a service's package is installed. Without
// service information (no runner) it trusts the config files.
func (m *Model) installed(k services.Key) bool {
	for _, s := range m.svc {
		if s.Key == k {
			return s.Installed
		}
	}
	return m.svc == nil
}

func (m *Model) renderServices(w, h int, focused bool) string {
	table := func(th int) []string {
		var cells [][]string
		for _, s := range m.svc {
			boot := s.Boot
			if !s.Installed {
				boot = ""
			}
			cells = append(cells, []string{s.Name, s.State(), boot, s.Package})
		}
		return renderTable([]string{"SERVICE", "STATE", "AT BOOT", "PACKAGE"},
			[]int{12, 14, 10}, cells, m.svcList.sel, focused, w, th)
	}
	var notes []string
	if m.svcErr != nil {
		notes = append(notes, "Could not read every service state: "+m.svcErr.Error())
	}
	summary := ""
	if s, ok := m.selectedService(); ok {
		summary = s.Name + ": " + s.About
	}
	return listPage("Services", summary, table, notes, svcButtons, m.svcList.btn, focused, w, h)
}

func (m *Model) selectedService() (services.Status, bool) {
	if m.svcList.sel < len(m.svc) {
		return m.svc[m.svcList.sel], true
	}
	return services.Status{}, false
}

func (m *Model) servicesKey(key string) tea.Cmd {
	switch key {
	case "up":
		m.svcList.sel = max(0, m.svcList.sel-1)
	case "down":
		m.svcList.sel = min(len(m.svc)-1, m.svcList.sel+1)
		m.svcList.clamp(len(m.svc))
	case "left":
		m.svcList.btn = (m.svcList.btn + len(svcButtons) - 1) % len(svcButtons)
	case "right":
		m.svcList.btn = (m.svcList.btn + 1) % len(svcButtons)
	case "enter", "space":
		if m.svcList.btn == svcBtnRefresh {
			m.refreshServices()
			m.flash = "Service states refreshed"
			return nil
		}
		s, ok := m.selectedService()
		switch {
		case !ok:
			m.flash = "No service selected"
		case m.svcList.btn == svcBtnInstall:
			if s.Installed {
				m.flash = s.Package + " is already installed"
			} else {
				m.confirmInstall(s.Key)
			}
		case !s.Installed:
			m.flash = s.Name + " is not installed. Use Install first."
		default:
			m.confirmService(s, svcVerbs[m.svcList.btn])
		}
	}
	return nil
}

// verbText is the wording for each service action; %s is the service name.
var verbText = map[services.Verb]struct{ title, yes, busy, done string }{
	services.Start:   {"Start %s?", "Start", "Starting %s…", "%s started"},
	services.Stop:    {"Stop %s?", "Stop", "Stopping %s…", "%s stopped"},
	services.Restart: {"Restart %s?", "Restart", "Restarting %s…", "%s restarted"},
	services.Enable:  {"Start %s at boot?", "Start at boot", "Updating %s…", "%s will start at boot"},
	services.Disable: {"Don't start %s at boot?", "Don't start at boot", "Updating %s…", "%s will not start at boot"},
}

func (m *Model) confirmService(s services.Status, v services.Verb) {
	var effect string
	switch v {
	case services.Start:
		if s.Running() {
			m.flash = s.Name + " is already running"
			return
		}
		effect = "Clients can connect again once it is running."
	case services.Stop:
		if !s.Running() {
			m.flash = s.Name + " is not running"
			return
		}
		effect = "Clients lose access to the shares until it is started again."
		if s.StopNote != "" {
			effect = s.StopNote
		}
	case services.Restart:
		effect = "Connected clients are cut off for a moment and usually reconnect by themselves."
	case services.Enable:
		if s.Boot == "enabled" {
			m.flash = s.Name + " already starts at boot"
			return
		}
		effect = "This does not start it now."
	case services.Disable:
		if s.Boot != "enabled" {
			m.flash = s.Name + " does not start at boot"
			return
		}
		effect = "It keeps running until it is stopped or the server restarts."
	}
	t := verbText[v]
	var cmds []string
	for _, c := range m.svcMgr().Commands(s, v) {
		cmds = append(cmds, strings.Join(c, " "))
	}
	body := "Runs: " + strings.Join(cmds, "; ") + "\n\n" + effect
	m.modal = newConfirm(fmt.Sprintf(t.title, s.Name), body, t.yes, "Cancel",
		func(m *Model) tea.Cmd {
			return m.runSystem(fmt.Sprintf(t.busy, s.Name), false, fmt.Sprintf(t.done, s.Name),
				func() error { return m.svcMgr().Control(s, v) })
		})
}

func (m *Model) confirmInstall(k services.Key) {
	s := m.svcMgr().Find(k)
	runs := "apt-get update, then apt-get install " + s.Package
	from := "the Ubuntu archive"
	distro := "Ubuntu"
	if m.env.Changes.Family == platform.Alpine {
		runs = fmt.Sprintf("apk add %s, then rc-update add %s default and rc-service %s start", s.Package, s.Unit, s.Unit)
		from = "the Alpine repositories"
		distro = "Alpine"
	}
	m.modal = newConfirm("Install "+s.Package+"?",
		"Runs: "+runs+"\n\n"+
			"This downloads packages from "+from+" and can take a few minutes. "+
			s.Name+" starts now and at every boot, with "+distro+"'s default settings; "+
			"sharemaster's changes still go through Apply.",
		"Install", "Cancel",
		func(m *Model) tea.Cmd {
			return m.runSystem("Installing "+s.Package+" (this can take a few minutes)…", true,
				s.Package+" installed", func() error { return m.svcMgr().Install(k) })
		})
}

// runSystem runs fn in the background while the screen shows busy.
func (m *Model) runSystem(busy string, install bool, done string, fn func() error) tea.Cmd {
	m.busy = busy
	recorded := recordSince(m.env.Changes.Run)
	return func() tea.Msg {
		err := fn()
		return svcDoneMsg{done: done, err: err, recorded: recorded(), install: install}
	}
}

func (m *Model) svcDone(msg svcDoneMsg) {
	m.busy = ""
	m.refreshServices()
	if msg.install {
		m.reload()
	}
	if msg.err != nil {
		m.modal = newInfo("That did not work", msg.err.Error())
		return
	}
	m.flash = msg.done
	if len(msg.recorded) > 0 {
		m.flash += " (dev mode, recorded: " + strings.Join(msg.recorded, "; ") + ")"
	}
}

// notInstalled is shown on the NFS and Samba tabs before the package is
// installed: a short note and an Install button.
func (m *Model) notInstalled(title string, k services.Key, w int, focused bool) string {
	s := m.svcMgr().Find(k)
	lines := []string{styleTitle.Render(title), ""}
	lines = append(lines, wrap(s.Name+" is not installed (package "+s.Package+"). Install it to get started.", w)...)
	lines = append(lines, "")
	lines = append(lines, buttonRow([]string{"Install " + s.Package}, 0, focused, w)...)
	return strings.Join(lines, "\n")
}

func (m *Model) notInstalledKey(key string, k services.Key) tea.Cmd {
	if key == "enter" || key == "space" {
		m.confirmInstall(k)
	}
	return nil
}
