package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/defaults"
	"github.com/LooseCannon0/sharemaster/internal/ini"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
)

var smbButtons = []string{"New share", "Edit", "Delete"}

const (
	smbBtnNew = iota
	smbBtnEdit
	smbBtnDelete
)

var errNoSamba = errors.New("Samba is not installed (/etc/samba/smb.conf not found)")

func (m *Model) renderSamba(w, h int, focused bool) string {
	if !m.sambaInstalled() {
		return styleTitle.Render("Samba shares") + "\n\n" +
			strings.Join(wrap("Samba is not installed. Installing it from sharemaster arrives in milestone 7.", w), "\n")
	}
	rows := m.smbRows()
	nameW := max(8, (w-2-6-6-10-4)/3)
	pathW := max(8, w-2-nameW-6-6-10-4)
	table := func(th int) []string {
		var cells [][]string
		for _, r := range rows {
			s := r.share
			note := r.status
			if s.System && note == "" {
				note = "system"
			}
			guest := "no"
			if s.GuestOK {
				guest = "yes"
			}
			cells = append(cells, []string{s.Name, s.Path, rwro(s.ReadOnly), guest, note})
		}
		return renderTable([]string{"NAME", "PATH", "ACCESS", "GUEST", "NOTE"},
			[]int{nameW, pathW, 6, 6, 10}, cells, m.smb.sel, focused, w, th)
	}
	wg, _ := m.data.cand.Samba.GlobalValue("workgroup")
	return listPage("Samba shares", "Workgroup "+wg, table, nil, smbButtons, m.smb.btn, focused, w, h)
}

func (m *Model) smbKey(key string) tea.Cmd {
	if !m.sambaInstalled() {
		return nil
	}
	rows := m.smbRows()
	switch key {
	case "up":
		m.smb.sel = max(0, m.smb.sel-1)
	case "down":
		m.smb.sel = min(len(rows)-1, m.smb.sel+1)
		m.smb.clamp(len(rows))
	case "left":
		m.smb.btn = (m.smb.btn + len(smbButtons) - 1) % len(smbButtons)
	case "right":
		m.smb.btn = (m.smb.btn + 1) % len(smbButtons)
	case "enter", "space":
		var row *smbRow
		if m.smb.sel < len(rows) {
			row = &rows[m.smb.sel]
		}
		switch m.smb.btn {
		case smbBtnNew:
			m.openShareForm(nil)
		case smbBtnEdit:
			m.editShare(row)
		case smbBtnDelete:
			m.deleteShare(row)
		}
	}
	return nil
}

func (m *Model) editShare(row *smbRow) {
	switch {
	case row == nil:
		m.flash = "No share selected"
	case row.status == statusDelete:
		m.flash = "This share is pending deletion. Remove that change on the Apply screen to undo it."
	case row.share.System:
		var b strings.Builder
		fmt.Fprintf(&b, "[%s] is one of Samba's system sections. sharemaster shows it but does not change it.\n", row.share.Name)
		for _, p := range m.data.cand.Samba.Params(row.share.Name) {
			fmt.Fprintf(&b, "\n%s = %s", p.Key, p.Value)
		}
		m.modal = newInfo("System section", b.String())
	default:
		m.openShareForm(row)
	}
}

func (m *Model) deleteShare(row *smbRow) {
	switch {
	case row == nil:
		m.flash = "No share selected"
		return
	case row.share.System:
		m.flash = "System sections cannot be deleted"
		return
	case row.status == statusDelete:
		m.flash = "Already pending deletion"
		return
	case row.status == statusNew:
		m.flash = "This share is only pending. Remove its change on the Apply screen instead."
		return
	}
	name, path := row.share.Name, row.share.Path
	m.modal = newConfirm("Delete Samba share?",
		fmt.Sprintf("Stop sharing [%s].\n\nThe folder %s and its files are not touched.", name, path),
		"Delete", "Cancel",
		func(m *Model) tea.Cmd {
			m.queue(changes.Change{
				Summary: "Delete Samba share [" + name + "]",
				Edit: func(c *changes.Configs) error {
					if c.Samba == nil {
						return errNoSamba
					}
					return c.Samba.DeleteShare(name)
				},
			})
			return nil
		})
}

func (m *Model) openShareForm(row *smbRow) {
	s, old, title := defaults.NewShare(), "", "New Samba share"
	if row != nil {
		s, old, title = row.share, row.share.Name, "Edit Samba share ["+row.share.Name+"]"
	}
	account, many := m.shareAccount(s)
	f := newForm(title,
		textField("name", "Share name", s.Name, `What clients see, as in \\server\name. Up to 80 characters.`),
		textField("path", "Folder", s.Path, "Absolute path of the folder to share, e.g. /srv/media."),
		choiceField("who", "Who uses this", whoChoices, whoIndex(many),
			"Specific users: each person signs in with their own account. "+
				"Many devices: phones, TVs and computers all sign in with one shared account, which owns all files."),
		textField("account", "Shared account", account,
			"User name every device signs in with. Created at Apply if it does not exist; "+
				"you set its password next if it has none.").showIf(isMany),
		textField("comment", "Comment", s.Comment, "Optional description shown to clients."),
		choiceField("access", "Access", []string{"read-write", "read-only"}, b2i(s.ReadOnly),
			"With read-only, users in the write list (advanced) can still add and change files."),
		toggleField("browseable", "Visible", s.Browseable, "Show the share when clients browse the server."),
		toggleField("guest", "Guest access", s.GuestOK,
			"Allow access without a password. Anyone on the network gets in. Windows 11 refuses guest shares by default.").showIf(notMany),
		textField("valid", "Allowed users", s.ValidUsers,
			"Users and @groups allowed to connect, separated by spaces, e.g. alice @family. Required unless guest access is on.").showIf(notMany),
		textField("write", "Write list", s.WriteList,
			"Users and @groups who may write even when Access is read-only.").adv(),
		textField("cmask", "Create mask", s.CreateMask, "Highest permissions for new files, e.g. 0664.").adv(),
		textField("dmask", "Directory mask", s.DirectoryMask, "Highest permissions for new folders, e.g. 2775.").adv(),
		textField("fuser", "Force user", s.ForceUser, "Every connection acts as this Linux user. Usually empty.").adv().showIf(notMany),
		textField("fgroup", "Force group", s.ForceGroup, "Every connection acts with this Linux group. Usually empty.").adv().showIf(notMany),
		textField("extra", "Other parameters", formatExtra(s.Extra),
			"Any other smb.conf share parameters as key = value, separated by ; e.g. veto files = /.DS_Store/").adv(),
	).button("Save", "save").button("Cancel", "cancel")
	for _, p := range defaults.Presets {
		f.button("Preset: "+p.Name, "preset:"+string(p.ID))
	}
	f.button("Show advanced", "advanced")
	if s.WriteList != "" || len(s.Extra) > 0 || (!many && (s.ForceUser != "" || s.ForceGroup != "")) {
		f.setAdvanced(true)
		f.focus = 0
		f.refocus()
	}
	m.openForm(f, formCtx{kind: formShare, oldKey: old})
}

// shareAccount returns the shared account of a share in "many devices" form:
// no guests, every connection forced to a regular account that exists or is
// pending, and only that account (plus write list entries) allowed in.
// Otherwise it returns the default name.
func (m *Model) shareAccount(s sambaconf.Share) (string, bool) {
	name := s.ForceUser
	if s.GuestOK || name == "" {
		return defaultSharedAccount, false
	}
	if u, ok := m.data.accts.User(name); !ok || u.UID < accounts.MinID || u.UID > accounts.MaxID {
		if _, ok := m.queuedUser(name); !ok {
			return defaultSharedAccount, false
		}
	}
	valid := strings.Fields(s.ValidUsers)
	if !slices.Contains(valid, name) {
		return defaultSharedAccount, false
	}
	writers := strings.Fields(s.WriteList)
	for _, v := range valid {
		if v != name && !slices.Contains(writers, v) {
			return defaultSharedAccount, false
		}
	}
	return name, true
}

// manyDevicesShare sets the fields "many devices" mode controls.
func manyDevicesShare(s *sambaconf.Share, a *sharedAccount) {
	s.GuestOK = false
	s.ForceUser, s.ForceGroup = a.name, a.group
	valid := []string{a.name}
	for _, w := range strings.Fields(s.WriteList) {
		if !slices.Contains(valid, w) {
			valid = append(valid, w)
		}
	}
	s.ValidUsers = strings.Join(valid, " ")
}

func formatExtra(ps []ini.Param) string {
	var parts []string
	for _, p := range ps {
		parts = append(parts, p.Key+" = "+p.Value)
	}
	return strings.Join(parts, "; ")
}

func parseExtra(s string) ([]ini.Param, error) {
	var out []ini.Param
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("other parameters: %q is not key = value", part)
		}
		out = append(out, ini.Param{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
	}
	return out, nil
}

func shareFromForm(f *form) (sambaconf.Share, error) {
	extra, err := parseExtra(f.text("extra"))
	return sambaconf.Share{
		Name:          f.text("name"),
		Path:          f.text("path"),
		Comment:       f.text("comment"),
		ReadOnly:      f.choice("access") == 1,
		Browseable:    f.toggle("browseable"),
		GuestOK:       f.toggle("guest"),
		ValidUsers:    f.text("valid"),
		WriteList:     f.text("write"),
		CreateMask:    f.text("cmask"),
		DirectoryMask: f.text("dmask"),
		ForceUser:     f.text("fuser"),
		ForceGroup:    f.text("fgroup"),
		Extra:         extra,
	}, err
}

func setShareForm(f *form, s sambaconf.Share) {
	f.setChoice("access", b2i(s.ReadOnly))
	f.setToggle("browseable", s.Browseable)
	f.setToggle("guest", s.GuestOK)
	f.setText("cmask", s.CreateMask)
	f.setText("dmask", s.DirectoryMask)
}

func (m *Model) sharePreset(p defaults.Preset) {
	cur, _ := shareFromForm(m.form)
	next := defaults.Samba(p, cur)
	many := isMany(m.form)
	if many {
		next.GuestOK = cur.GuestOK // not used by the shared account
	}
	d := shareFieldDiff(cur, next)
	if p == defaults.Media && next.WriteList == "" {
		msg := "(still empty: set it under Advanced so someone can add files)"
		if many {
			msg = "(still empty: devices can only read. Add your own Samba user under Advanced to add files)"
		}
		d = append(d, [3]string{"Write list", "", msg})
	}
	m.offerPreset(p, describeChanges(d), func() {
		setShareForm(m.form, next)
		if p == defaults.Media && next.WriteList == "" {
			m.form.focusField("write")
		}
	})
}

func shareFieldDiff(a, b sambaconf.Share) [][3]string {
	var d [][3]string
	add := func(label, x, y string) {
		if x != y {
			d = append(d, [3]string{label, x, y})
		}
	}
	add("Access", accessName(a.ReadOnly), accessName(b.ReadOnly))
	add("Visible", sambaconf.FormatBool(a.Browseable), sambaconf.FormatBool(b.Browseable))
	add("Guest access", sambaconf.FormatBool(a.GuestOK), sambaconf.FormatBool(b.GuestOK))
	add("Create mask", a.CreateMask, b.CreateMask)
	add("Directory mask", a.DirectoryMask, b.DirectoryMask)
	return d
}

var maskRe = regexp.MustCompile(`^[0-7]{3,4}$`)

func (m *Model) saveShare() tea.Cmd {
	f := m.form
	old := m.formCtx.oldKey
	s, err := shareFromForm(f)

	var errs []string
	if err != nil {
		errs = append(errs, err.Error())
	}
	var acct *sharedAccount
	if isMany(f) {
		var err error
		if acct, err = m.resolveAccount(f.text("account"), false); err != nil {
			errs = append(errs, err.Error())
		} else {
			manyDevicesShare(&s, acct)
		}
	}
	if err := sambaconf.CheckShareName(s.Name); err != nil {
		errs = append(errs, err.Error())
	}
	switch {
	case s.Path == "":
		errs = append(errs, "folder is required")
	case !filepath.IsAbs(s.Path):
		errs = append(errs, "folder must be an absolute path")
	case filepath.Clean(s.Path) != s.Path:
		errs = append(errs, "folder path is not clean; use "+filepath.Clean(s.Path))
	}
	if acct == nil && !isMany(f) && !s.GuestOK && s.ValidUsers == "" {
		errs = append(errs, "allowed users is required unless guest access is on")
	}
	for label, v := range map[string]string{"create mask": s.CreateMask, "directory mask": s.DirectoryMask} {
		if v != "" && !maskRe.MatchString(v) {
			errs = append(errs, label+" must be octal, e.g. 0664")
		}
	}
	if len(errs) == 0 {
		trial := sambaconf.Parse(m.data.cand.Samba.String())
		if err := trial.PutShare(old, s); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		f.errs = errs
		return nil
	}
	f.errs = nil

	summary := "Add Samba share [" + s.Name + "]"
	if old != "" {
		summary = "Edit Samba share [" + old + "]"
		if old != s.Name {
			summary += " → [" + s.Name + "]"
		}
	}
	ps := &pendingSave{
		summary: summary,
		path:    s.Path,
		edit: func(c *changes.Configs) error {
			if c.Samba == nil {
				return errNoSamba
			}
			return c.Samba.PutShare(old, s)
		},
		folderHint: "Samba users need write permission on the folder: set Group to a group they are in " +
			"(Mode 2775 lets the group write), or Owner to the user.",
		account: acct,
		samba:   true,
	}
	if s.GuestOK {
		what := "read and change"
		if s.ReadOnly {
			what = "read"
		}
		m.modal = newConfirm("Allow guest access?",
			"Anyone who can reach this server can "+what+" files in ["+s.Name+"] without a password.",
			"Allow guests", "Go back",
			func(m *Model) tea.Cmd { m.continueSave(ps); return nil })
		return nil
	}
	m.continueSave(ps)
	return nil
}
