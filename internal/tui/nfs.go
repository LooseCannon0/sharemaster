package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/defaults"
	"github.com/LooseCannon0/sharemaster/internal/exports"
	"github.com/LooseCannon0/sharemaster/internal/nfsconf"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

var nfsButtons = []string{"New export", "Edit", "Delete", "NFS versions"}

const (
	nfsBtnNew = iota
	nfsBtnEdit
	nfsBtnDelete
	nfsBtnVersions
)

func (m *Model) renderNFS(w, h int, focused bool) string {
	if !m.nfsInstalled() {
		return styleTitle.Render("NFS exports") + "\n\n" +
			strings.Join(wrap("The NFS server (nfs-kernel-server) is not installed. "+
				"Installing it from sharemaster arrives in milestone 7.", w), "\n")
	}
	rows := m.nfsRows()
	summary := ""
	if c := m.data.cand.NFS; c != nil {
		v3, v4 := c.Versions()
		summary = "NFSv3 " + onOff(v3) + " · NFSv4 " + onOff(v4)
	}
	clientsW := max(10, (w-2-6-12-3)*2/5)
	pathW := max(8, w-2-clientsW-6-12-3)
	table := func(th int) []string {
		var cells [][]string
		for _, r := range rows {
			access := "mixed"
			if r.simpleOK {
				access = rwro(r.simple.ReadOnly)
			}
			var hosts []string
			for _, c := range r.export.Clients {
				hosts = append(hosts, c.Host)
			}
			note := r.status
			if r.source != "" {
				note = filepath.Base(r.source)
			} else if !r.simpleOK && note == "" {
				note = "view-only"
			}
			cells = append(cells, []string{r.export.Path, strings.Join(hosts, " "), access, note})
		}
		return renderTable([]string{"PATH", "CLIENTS", "ACCESS", "NOTE"},
			[]int{pathW, clientsW, 6, 12}, cells, m.nfs.sel, focused, w, th)
	}
	return listPage("NFS exports", summary, table, m.nfsWarnings(), nfsButtons, m.nfs.btn, focused, w, h)
}

func (m *Model) nfsWarnings() []string {
	var out []string
	for _, p := range m.data.live.Exports.Problems() {
		out = append(out, fmt.Sprintf("/etc/exports line %d is not understood and is left as is: %v", p.Line, p.Err))
	}
	seen := map[string]string{}
	for _, e := range m.data.cand.Exports.Exports() {
		seen[e.Path] = "/etc/exports"
	}
	for _, x := range m.data.extra {
		if src, ok := seen[x.Path]; ok {
			out = append(out, fmt.Sprintf("%s is exported in both %s and %s", x.Path, src, x.Source))
		}
		seen[x.Path] = x.Source
	}
	return out
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func rwro(readOnly bool) string {
	if readOnly {
		return "ro"
	}
	return "rw"
}

func (m *Model) nfsKey(key string) tea.Cmd {
	if !m.nfsInstalled() {
		return nil
	}
	rows := m.nfsRows()
	switch key {
	case "up":
		m.nfs.sel = max(0, m.nfs.sel-1)
	case "down":
		m.nfs.sel = min(len(rows)-1, m.nfs.sel+1)
		m.nfs.clamp(len(rows))
	case "left":
		m.nfs.btn = (m.nfs.btn + len(nfsButtons) - 1) % len(nfsButtons)
	case "right":
		m.nfs.btn = (m.nfs.btn + 1) % len(nfsButtons)
	case "enter", "space":
		var row *nfsRow
		if m.nfs.sel < len(rows) {
			row = &rows[m.nfs.sel]
		}
		switch m.nfs.btn {
		case nfsBtnNew:
			m.openExportForm(nil)
		case nfsBtnEdit:
			m.editExport(row)
		case nfsBtnDelete:
			m.deleteExport(row)
		case nfsBtnVersions:
			m.openVersionsForm()
		}
	}
	return nil
}

func (m *Model) editExport(row *nfsRow) {
	switch {
	case row == nil:
		m.flash = "No export selected"
	case row.status == statusDelete:
		m.flash = "This export is pending deletion. Remove that change on the Apply screen to undo it."
	case row.source != "":
		m.modal = newInfo("View-only export", fmt.Sprintf(
			"This export comes from %s, which sharemaster does not edit.\n\n%s",
			row.source, exports.Format(row.export)))
	case !row.simpleOK:
		m.modal = newInfo("View-only export",
			"This export gives each client different options, which the form cannot show. "+
				"Edit /etc/exports by hand to change it. It can still be deleted here.\n\n"+exports.Format(row.export))
	default:
		m.openExportForm(row)
	}
}

func (m *Model) deleteExport(row *nfsRow) {
	switch {
	case row == nil:
		m.flash = "No export selected"
		return
	case row.source != "":
		m.flash = "Exports from " + row.source + " are view-only"
		return
	case row.status == statusDelete:
		m.flash = "Already pending deletion"
		return
	case row.status == statusNew:
		m.flash = "This export is only pending. Remove its change on the Apply screen instead."
		return
	}
	path := row.export.Path
	m.modal = newConfirm("Delete NFS export?",
		fmt.Sprintf("Stop sharing %s over NFS.\n\nThe folder and its files are not touched.", path),
		"Delete", "Cancel",
		func(m *Model) tea.Cmd {
			m.queue(changes.Change{
				Summary: "Delete NFS export " + path,
				Edit:    func(c *changes.Configs) error { return c.Exports.Delete(path) },
			})
			return nil
		})
}

func (m *Model) openExportForm(row *nfsRow) {
	s, old, title := defaults.NewExport(), "", "New NFS export"
	if row != nil {
		s, old, title = row.simple, row.export.Path, "Edit NFS export "+row.export.Path
	}
	account, many := m.exportAccount(s)
	f := newForm(title,
		textField("path", "Folder", s.Path, "Absolute path of the folder to share, e.g. /srv/media."),
		textField("clients", "Clients", strings.Join(s.Clients, " "),
			"Who may mount it, separated by spaces: an IP (192.168.1.20), a network (192.168.1.0/24), "+
				"a hostname, an @netgroup, or * for everyone."),
		choiceField("who", "Who uses this", whoChoices, whoIndex(many),
			"Specific users: each client user keeps its own user ID, so IDs must match across machines. "+
				"Many devices: every client acts as one shared account, which owns all files."),
		textField("account", "Shared account", account,
			"Linux account every client acts as (all_squash to its user ID). Created at Apply if it does not exist. "+
				"Use the same account for a Samba share of this folder.").showIf(isMany),
		choiceField("access", "Access", []string{"read-write", "read-only"}, b2i(s.ReadOnly), ""),
		choiceField("sync", "Writes", []string{"sync (safe)", "async (faster, can lose data on a crash)"}, b2i(s.Async),
			"sync confirms a write only once it is on disk. async is faster but a server crash or power cut can lose or corrupt data.").adv(),
		choiceField("squash", "User mapping", []string{"root_squash", "no_root_squash", "all_squash"}, int(s.Squash),
			"root_squash: client root acts as nobody (safe). no_root_squash: client root is root here. "+
				"all_squash: every client user acts as nobody, or the anonymous UID/GID below.").adv().showIf(notMany),
		textField("anonuid", "Anonymous UID", s.AnonUID, "User ID that squashed users act as. Empty means nobody (65534).").adv().showIf(notMany),
		textField("anongid", "Anonymous GID", s.AnonGID, "Group ID that squashed users act as. Empty means nogroup (65534).").adv().showIf(notMany),
		textField("other", "Other options", strings.Join(s.Other, ","), "Comma-separated exports(5) options, e.g. no_subtree_check,secure").adv(),
	).button("Save", "save").button("Cancel", "cancel")
	for _, p := range defaults.Presets {
		f.button("Preset: "+p.Name, "preset:"+string(p.ID))
	}
	f.button("Show advanced", "advanced")
	m.openForm(f, formCtx{kind: formExport, oldKey: old})
}

// exportAccount returns the shared account an export maps every client to,
// and whether it is in "many devices" form: all_squash to a regular account
// that exists or is pending. Otherwise it returns the default name.
func (m *Model) exportAccount(s exports.Simple) (string, bool) {
	if s.Squash != exports.SquashAll || s.AnonUID == "" {
		return defaultSharedAccount, false
	}
	uid, err := strconv.Atoi(s.AnonUID)
	if err != nil || uid < accounts.MinID || uid > accounts.MaxID {
		return defaultSharedAccount, false
	}
	if u, ok := m.data.accts.UserByID(uid); ok {
		return u.Name, true
	}
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			if cu, ok := a.(sysops.CreateUser); ok && cu.UID == uid {
				return cu.Name, true
			}
		}
	}
	return defaultSharedAccount, false
}

func exportFromForm(f *form) exports.Simple {
	split := func(s string, seps string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(seps, r) })
	}
	return exports.Simple{
		Path:     f.text("path"),
		Clients:  split(f.text("clients"), " ,\t"),
		ReadOnly: f.choice("access") == 1,
		Async:    f.choice("sync") == 1,
		Squash:   exports.Squash(f.choice("squash")),
		AnonUID:  f.text("anonuid"),
		AnonGID:  f.text("anongid"),
		Other:    split(f.text("other"), ", \t"),
	}
}

func setExportForm(f *form, s exports.Simple) {
	f.setChoice("access", b2i(s.ReadOnly))
	f.setChoice("sync", b2i(s.Async))
	f.setChoice("squash", int(s.Squash))
	f.setText("anonuid", s.AnonUID)
	f.setText("anongid", s.AnonGID)
	f.setText("other", strings.Join(s.Other, ","))
}

func (m *Model) exportPreset(p defaults.Preset) {
	cur := exportFromForm(m.form)
	next := defaults.NFS(p, cur)
	if isMany(m.form) {
		// User mapping is set by the shared account, not the preset.
		next.Squash, next.AnonUID, next.AnonGID = cur.Squash, cur.AnonUID, cur.AnonGID
	}
	m.offerPreset(p, describeChanges(exportFieldDiff(cur, next)), func() { setExportForm(m.form, next) })
}

func exportFieldDiff(a, b exports.Simple) [][3]string {
	var d [][3]string
	add := func(label, x, y string) {
		if x != y {
			d = append(d, [3]string{label, x, y})
		}
	}
	add("Access", accessName(a.ReadOnly), accessName(b.ReadOnly))
	add("Writes", syncName(a.Async), syncName(b.Async))
	sq := []string{"root_squash", "no_root_squash", "all_squash"}
	add("User mapping", sq[a.Squash], sq[b.Squash])
	add("Anonymous UID", a.AnonUID, b.AnonUID)
	add("Anonymous GID", a.AnonGID, b.AnonGID)
	add("Other options", strings.Join(a.Other, ","), strings.Join(b.Other, ","))
	return d
}

func accessName(ro bool) string {
	if ro {
		return "read-only"
	}
	return "read-write"
}

func syncName(async bool) string {
	if async {
		return "async"
	}
	return "sync"
}

func (m *Model) saveExport() tea.Cmd {
	f := m.form
	old := m.formCtx.oldKey
	s := exportFromForm(f)
	var errs []string
	var acct *sharedAccount
	if isMany(f) {
		var err error
		if acct, err = m.resolveAccount(f.text("account"), true); err != nil {
			errs = append(errs, err.Error())
		} else {
			s.Squash = exports.SquashAll
			s.AnonUID, s.AnonGID = strconv.Itoa(acct.uid), strconv.Itoa(acct.gid)
		}
	}
	e := s.Export()

	for _, err := range exports.Check(e) {
		errs = append(errs, err.Error())
	}
	for _, id := range []string{s.AnonUID, s.AnonGID} {
		if id != "" && strings.Trim(id, "0123456789") != "" {
			errs = append(errs, "anonymous UID/GID must be a number")
		}
	}
	if len(errs) == 0 {
		trial := exports.Parse(m.data.cand.Exports.String())
		if err := trial.Put(old, e); err != nil {
			errs = append(errs, err.Error())
		}
		for _, x := range m.data.extra {
			if x.Path == e.Path {
				errs = append(errs, e.Path+" is already exported in "+x.Source)
			}
		}
	}
	if len(errs) > 0 {
		f.errs = errs
		return nil
	}
	f.errs = nil

	summary := "Add NFS export " + e.Path
	if old != "" {
		summary = "Edit NFS export " + old
		if old != e.Path {
			summary += " → " + e.Path
		}
	}
	ps := &pendingSave{
		summary: summary,
		path:    e.Path,
		edit:    func(c *changes.Configs) error { return c.Exports.Put(old, e) },
		folderHint: "NFS clients write as their own user ID (client root acts as nobody). " +
			"Set Owner or Group so those users can write here.",
		account: acct,
	}
	if slices.Contains(s.Clients, "*") {
		m.modal = newConfirm("Share with everyone?",
			"The client * lets any machine that can reach this server mount "+e.Path+
				" ("+accessName(s.ReadOnly)+"). Only do this on a trusted network.",
			"Share with everyone", "Go back",
			func(m *Model) tea.Cmd { m.continueSave(ps); return nil })
		return nil
	}
	m.continueSave(ps)
	return nil
}

func (m *Model) openVersionsForm() {
	if m.data.cand.NFS == nil {
		m.flash = "/etc/nfs.conf not found"
		return
	}
	v3, v4 := m.data.cand.NFS.Versions()
	p := nfsconf.PinnedPorts
	f := newForm("NFS versions",
		toggleField("v3", "NFSv3", v3, fmt.Sprintf(
			"Needed by Windows' NFS client, VMware ESXi and some older NAS devices. While on, its helper "+
				"services use fixed ports so a firewall can allow them: rpcbind 111, mountd %d, statd %d (outgoing %d), lockd %d.",
			p.Mountd, p.Statd, p.StatdOutgoing, p.LockdTCP)),
		toggleField("v4", "NFSv4", v4, "Modern Linux and macOS clients. Uses only port 2049."),
	).button("Save", "save").button("Cancel", "cancel")
	f.note = "Applying a change here restarts the NFS server. Connected clients pause briefly and usually recover by themselves."
	m.openForm(f, formCtx{kind: formVersions})
}

func (m *Model) saveVersions() tea.Cmd {
	v3, v4 := m.form.toggle("v3"), m.form.toggle("v4")
	if !v3 && !v4 {
		m.form.errs = []string{nfsconf.ErrNoVersion.Error()}
		return nil
	}
	if c3, c4 := m.data.cand.NFS.Versions(); c3 == v3 && c4 == v4 {
		m.closeForm()
		m.flash = "No change"
		return nil
	}
	m.queue(changes.Change{
		Summary: fmt.Sprintf("NFS versions: v3 %s, v4 %s", onOff(v3), onOff(v4)),
		Edit: func(c *changes.Configs) error {
			if c.NFS == nil {
				return fmt.Errorf("/etc/nfs.conf not found")
			}
			return c.NFS.SetVersions(v3, v4)
		},
	})
	m.closeForm()
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
