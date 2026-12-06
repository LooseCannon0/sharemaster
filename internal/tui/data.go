package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/exports"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// snapshot is the system as the screens show it: the live files with every
// pending change applied.
type snapshot struct {
	live, cand *changes.Configs
	extra      []exports.Sourced // /etc/exports.d, view-only
	problems   []string          // pending changes that no longer apply
	err        error

	accts      *accounts.DB // Linux users and groups (live, not pending)
	sambaUsers []string     // Samba password database (live)
}

func (m *Model) reload() {
	s := &snapshot{}
	s.live, s.cand, s.problems, s.err = changes.Replay(m.q, m.env.Changes.Paths)
	if s.err == nil && m.env.Changes.Paths.ExportsDir != "" {
		s.extra, _ = exports.LoadDir(m.env.Changes.Paths.ExportsDir)
	}
	if acc, err := accounts.Load(m.env.Changes.Paths.Passwd, m.env.Changes.Paths.Group); err == nil {
		s.accts = acc
	} else {
		s.accts = &accounts.DB{}
		s.problems = append(s.problems, "cannot read users and groups: "+err.Error())
	}
	if m.env.SambaUsers != nil {
		s.sambaUsers, _ = m.env.SambaUsers() // fails when Samba is not installed: no users
	}
	m.data = s
	m.nfs.clamp(len(m.nfsRows()))
	m.smb.clamp(len(m.smbRows()))
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func (m *Model) nfsInstalled() bool {
	return m.data.err == nil && fileExists(m.env.Changes.Paths.Exports)
}

func (m *Model) sambaInstalled() bool {
	return m.data.err == nil && m.data.live != nil && m.data.live.Samba != nil
}

// Row status shown in the list's last column.
const (
	statusNew     = "new"
	statusChanged = "changed"
	statusDelete  = "delete"
)

type nfsRow struct {
	export   exports.Export
	simple   exports.Simple
	simpleOK bool   // one option set for all clients: editable in the form
	source   string // "" for /etc/exports, else the exports.d file
	status   string
}

func (r nfsRow) editable() bool { return r.source == "" && r.simpleOK && r.status != statusDelete }

func (m *Model) nfsRows() []nfsRow {
	if m.data == nil || m.data.err != nil {
		return nil
	}
	live, cand := m.data.live.Exports, m.data.cand.Exports
	var rows []nfsRow
	mk := func(e exports.Export, source, status string) nfsRow {
		s, ok := exports.ToSimple(e)
		return nfsRow{export: e, simple: s, simpleOK: ok, source: source, status: status}
	}
	for _, e := range cand.Exports() {
		status := ""
		if old, ok := live.Get(e.Path); !ok {
			status = statusNew
		} else if exports.Format(old) != exports.Format(e) {
			status = statusChanged
		}
		rows = append(rows, mk(e, "", status))
	}
	for _, e := range live.Exports() {
		if _, ok := cand.Get(e.Path); !ok {
			rows = append(rows, mk(e, "", statusDelete))
		}
	}
	for _, x := range m.data.extra {
		rows = append(rows, mk(x.Export, x.Source, ""))
	}
	return rows
}

type smbRow struct {
	share  sambaconf.Share
	status string
}

func (r smbRow) editable() bool { return !r.share.System && r.status != statusDelete }

func (m *Model) smbRows() []smbRow {
	if m.data == nil || m.data.err != nil || m.data.live == nil || m.data.live.Samba == nil || m.data.cand.Samba == nil {
		return nil
	}
	live, cand := m.data.live.Samba, m.data.cand.Samba
	var rows []smbRow
	for _, s := range cand.Shares() {
		status := ""
		if old, ok := live.Share(s.Name); !ok {
			status = statusNew
		} else if !reflect.DeepEqual(old, s) {
			status = statusChanged
		}
		rows = append(rows, smbRow{share: s, status: status})
	}
	for _, s := range live.Shares() {
		if _, ok := cand.Share(s.Name); !ok {
			rows = append(rows, smbRow{share: s, status: statusDelete})
		}
	}
	return rows
}

// folderQueued reports whether a pending change already creates path.
func (m *Model) folderQueued(path string) bool {
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			if md, ok := a.(sysops.MakeDir); ok && filepath.Clean(md.Path) == filepath.Clean(path) {
				return true
			}
		}
	}
	return false
}

// listState is the cursor position on a list screen.
type listState struct {
	sel int // selected row
	btn int // selected button
}

func (l *listState) clamp(n int) {
	l.sel = max(0, min(l.sel, n-1))
}

// renderTable draws a table with a header, keeping the selected row visible.
// widths gives each column's width; the last column takes what is left.
func renderTable(headers []string, widths []int, rows [][]string, sel int, focused bool, w, h int) []string {
	cell := func(s string, cw int) string {
		return padRight(ansi.Truncate(s, cw, "…"), cw)
	}
	line := func(cols []string) string {
		var b strings.Builder
		used := 0
		for i, c := range cols {
			cw := w - 2 - used
			if i < len(widths) && i < len(cols)-1 {
				cw = widths[i]
			}
			cw = max(1, cw)
			b.WriteString(cell(c, cw))
			if i < len(cols)-1 {
				b.WriteString(" ")
			}
			used += cw + 1
		}
		return b.String()
	}

	out := []string{"  " + styleFaint.Render(line(headers))}
	if len(rows) == 0 {
		return append(out, "  "+styleFaint.Render("(none)"))
	}
	bodyH := max(1, h-1)
	start := 0
	if sel >= bodyH {
		start = sel - bodyH + 1
	}
	for i := start; i < len(rows) && i < start+bodyH; i++ {
		text := line(rows[i])
		switch {
		case i == sel && focused:
			out = append(out, styleFocused.Render("› "+text))
		case i == sel:
			out = append(out, styleTitle.Render("› "+text))
		default:
			out = append(out, "  "+text)
		}
	}
	return out
}

// listPage lays out a title, table, warnings and buttons in w x h.
func listPage(title, summary string, table func(h int) []string, warnings []string, buttons []string, btn int, focused bool, w, h int) string {
	head := []string{styleTitle.Render(title)}
	if summary != "" {
		head = append(head, styleFaint.Render(summary))
	}
	head = append(head, "")
	var warn []string
	for _, wl := range warnings {
		warn = append(warn, wrap(styleWarn.Render("! "+wl), w)...)
	}
	btns := buttonRow(buttons, btn, focused, w)
	tableH := h - len(head) - len(warn) - len(btns) - 1
	if len(warn) > 0 {
		tableH--
	}
	lines := append(head, table(max(2, tableH))...)
	for len(lines) < len(head)+max(2, tableH) {
		lines = append(lines, "")
	}
	if len(warn) > 0 {
		lines = append(lines, "")
		lines = append(lines, warn...)
	}
	lines = append(lines, "")
	lines = append(lines, btns...)
	return strings.Join(lines, "\n")
}
