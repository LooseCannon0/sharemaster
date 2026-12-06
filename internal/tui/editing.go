package tui

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/defaults"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

type formKind int

const (
	formExport formKind = iota
	formShare
	formVersions
	formFolder
	formPassword    // shared account password ("many devices")
	formUser        // add Samba user
	formSetPassword // change a Samba user's password
)

// formCtx says what the open form edits.
type formCtx struct {
	kind   formKind
	oldKey string // original path or share name; "" for new
}

// pendingSave is a validated edit waiting for the follow-up steps (shared
// account password, folder) before it is queued.
type pendingSave struct {
	summary    string
	path       string
	edit       func(*changes.Configs) error
	folderHint string

	account  *sharedAccount  // "many devices" mode
	samba    bool            // the account signs in to Samba, so it needs a Samba password
	password string          // from the password step
	reuse    []sysops.Action // pending actions this change relies on, copied in
	folder   sysops.Action   // MakeDir or SetOwner from the folder step
	folderOK bool            // folder step done (or skipped)
}

// formStack lets the folder step sit on top of the share form, so "Back"
// returns to the share form unchanged.
type formFrame struct {
	form *form
	ctx  formCtx
}

func (m *Model) openForm(f *form, ctx formCtx) {
	m.form, m.formCtx = f, ctx
	m.page = pageForm
}

func (m *Model) closeForm() {
	if n := len(m.formStack); n > 0 {
		top := m.formStack[n-1]
		m.formStack = m.formStack[:n-1]
		m.form, m.formCtx = top.form, top.ctx
		return
	}
	m.form = nil
	m.page = pageMain
	m.focus = areaContent
}

// closeAllForms leaves the form page entirely.
func (m *Model) closeAllForms() {
	m.formStack = nil
	m.closeForm()
}

func (m *Model) formKey(msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() == "esc" {
		m.cancelForm()
		return nil
	}
	action, cmd := m.form.update(msg)
	switch {
	case action == "":
		return cmd
	case action == "cancel":
		m.cancelForm()
	case action == "advanced":
		m.form.setAdvanced(!m.form.advanced)
	case strings.HasPrefix(action, "preset:"):
		p := defaults.Preset(strings.TrimPrefix(action, "preset:"))
		if m.formCtx.kind == formExport {
			m.exportPreset(p)
		} else {
			m.sharePreset(p)
		}
	case action == "save":
		switch m.formCtx.kind {
		case formExport:
			return m.saveExport()
		case formShare:
			return m.saveShare()
		case formVersions:
			return m.saveVersions()
		case formFolder:
			return m.saveFolder()
		case formPassword:
			return m.savePassword()
		case formUser:
			return m.saveUser()
		case formSetPassword:
			return m.saveSetPassword()
		}
	}
	return cmd
}

func (m *Model) cancelForm() {
	if m.formCtx.kind != formFolder && m.formCtx.kind != formPassword && m.form.dirty() {
		m.modal = newConfirm("Discard changes?", "The changes in this form have not been saved.",
			"Discard", "Keep editing",
			func(m *Model) tea.Cmd { m.closeAllForms(); return nil })
		return
	}
	m.closeForm()
}

// queue adds a change and refreshes the screens.
func (m *Model) queue(c changes.Change) {
	m.q.Add(c)
	m.reload()
	m.flash = "Queued: " + c.Summary + ". Use Apply to make it live."
}

// continueSave runs after validation (and any extra confirmation). It walks
// through the follow-up steps that still apply, then queues the change:
//
//   - many devices + Samba: ask for the shared account's Samba password if it
//     has none yet
//   - missing folder: many devices creates it owned by the shared account;
//     specific users asks for owner, group and mode
//   - many devices + existing folder owned by someone else: offer to hand it
//     to the shared account
func (m *Model) continueSave(ps *pendingSave) {
	if a := ps.account; a != nil && ps.samba && ps.password == "" {
		if pw, ok := m.queuedPassword(a.name); ok {
			ps.reuse = appendNew(ps.reuse, pw)
		} else if _, ok := m.sambaUser(a.name); !ok {
			m.openPasswordForm(ps)
			return
		}
	}
	if !ps.folderOK {
		if act, ok := m.queuedFolder(ps.path); ok {
			ps.reuse = appendNew(ps.reuse, act)
			ps.folderOK = true
		}
	}
	if !ps.folderOK {
		exists, uid, gid := true, 0, 0
		if m.env.Folder != nil {
			uid, gid, exists = m.env.Folder(ps.path)
		}
		a := ps.account
		switch {
		case !exists && a != nil:
			ps.folder = sysops.MakeDir{Path: ps.path, Owner: a.name, Group: a.group, Mode: defaults.FolderMode}
		case !exists:
			m.openFolderForm(ps)
			return
		case a != nil && m.env.Folder != nil && (uid != a.uid || gid != a.gid):
			m.offerOwner(ps, uid, gid)
			return
		}
		ps.folderOK = true
	}
	m.commitSave(ps)
}

func (m *Model) commitSave(ps *pendingSave) {
	c := changes.Change{Summary: ps.summary, Edit: ps.edit}
	if a := ps.account; a != nil && a.create != nil {
		c.Actions = append(c.Actions, *a.create)
	}
	c.Actions = append(c.Actions, ps.reuse...)
	if ps.folder != nil {
		c.Actions = append(c.Actions, ps.folder)
	}
	if ps.password != "" {
		c.Actions = append(c.Actions, sysops.SambaPassword{Name: ps.account.name, Password: ps.password})
	}
	m.closeAllForms()
	m.waiting = nil
	m.queue(c)
}

// appendNew appends a unless an equal action is already in list.
func appendNew(list []sysops.Action, a sysops.Action) []sysops.Action {
	for _, b := range list {
		if reflect.DeepEqual(a, b) {
			return list
		}
	}
	return append(list, a)
}

// offerOwner asks whether to hand an existing folder to the shared account.
func (m *Model) offerOwner(ps *pendingSave, uid, gid int) {
	a := ps.account
	owner := m.userName(uid) + ":" + m.groupName(gid)
	set := sysops.SetOwner{Path: ps.path, Owner: a.name, Group: a.group, Mode: defaults.FolderMode}
	c := newConfirm("Give the folder to "+a.name+"?",
		fmt.Sprintf("%s belongs to %s. Devices act as %s, so they may only be able to read it.\n\n"+
			"Change owner: at Apply, %s and everything in it get owner %s:%s, and the folder gets mode %s.\n\n"+
			"Leave as is: the share is added without touching the folder.",
			ps.path, owner, a.name, ps.path, a.name, a.group, defaults.FolderMode),
		"Change owner", "Leave as is",
		func(m *Model) tea.Cmd {
			ps.folder, ps.folderOK = set, true
			m.continueSave(ps)
			return nil
		})
	c.onNo = func(m *Model) tea.Cmd {
		ps.folderOK = true
		m.continueSave(ps)
		return nil
	}
	m.modal = c
}

func (m *Model) userName(uid int) string {
	if u, ok := m.data.accts.UserByID(uid); ok {
		return u.Name
	}
	return strconv.Itoa(uid)
}

func (m *Model) groupName(gid int) string {
	if g, ok := m.data.accts.GroupByID(gid); ok {
		return g.Name
	}
	return strconv.Itoa(gid)
}

// queuedFolder returns a pending action that creates path or changes its
// owner.
func (m *Model) queuedFolder(path string) (sysops.Action, bool) {
	path = filepath.Clean(path)
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			switch x := a.(type) {
			case sysops.MakeDir:
				if filepath.Clean(x.Path) == path {
					return a, true
				}
			case sysops.SetOwner:
				if filepath.Clean(x.Path) == path {
					return a, true
				}
			}
		}
	}
	return nil, false
}

// queuedPassword returns the last pending Samba password change for name.
func (m *Model) queuedPassword(name string) (sysops.Action, bool) {
	var found sysops.Action
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			if pw, ok := a.(sysops.SambaPassword); ok && pw.Name == name {
				found = a
			}
		}
	}
	return found, found != nil
}

// queuedUser returns a pending action that creates the Linux user name.
func (m *Model) queuedUser(name string) (sysops.CreateUser, bool) {
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			if cu, ok := a.(sysops.CreateUser); ok && cu.Name == name {
				return cu, true
			}
		}
	}
	return sysops.CreateUser{}, false
}

func (m *Model) openFolderForm(ps *pendingSave) {
	m.formStack = append(m.formStack, formFrame{form: m.form, ctx: m.formCtx})
	f := newForm("Create folder?",
		textField("owner", "Owner", "", "Linux user that owns the folder. Empty means root."),
		textField("group", "Group", "", "Linux group of the folder. Empty means root's group."),
		textField("mode", "Mode", defaults.FolderMode, "Octal permissions, e.g. 2775: owner and group can write, others can read; new files keep the folder's group."),
	).button("Create at Apply", "save").button("Back", "cancel")
	f.note = ps.path + " does not exist. sharemaster can create it when you apply. " + ps.folderHint
	m.waiting = ps
	m.openForm(f, formCtx{kind: formFolder})
}

func (m *Model) saveFolder() tea.Cmd {
	f := m.form
	ps := m.waiting
	mk := sysops.MakeDir{Path: ps.path, Owner: f.text("owner"), Group: f.text("group"), Mode: f.text("mode")}
	var errs []string
	if err := mk.Check(); err != nil {
		errs = append(errs, err.Error())
	}
	if mk.Owner != "" && !m.userKnown(mk.Owner) {
		errs = append(errs, fmt.Sprintf("no Linux user named %q", mk.Owner))
	}
	if mk.Group != "" && !m.groupKnown(mk.Group) {
		errs = append(errs, fmt.Sprintf("no Linux group named %q", mk.Group))
	}
	if len(errs) > 0 {
		f.errs = errs
		return nil
	}
	// Creating the folder may rely on a pending new user or group.
	for _, name := range []string{mk.Owner, mk.Group} {
		if _, ok := m.data.accts.User(name); name != "" && !ok {
			if cu, ok := m.queuedUser(name); ok {
				ps.reuse = appendNew(ps.reuse, cu)
			}
		}
	}
	ps.folder, ps.folderOK = mk, true
	m.continueSave(ps)
	return nil
}

// userKnown reports whether a Linux user exists or is about to be created by
// a pending change.
func (m *Model) userKnown(name string) bool {
	if _, ok := m.data.accts.User(name); ok {
		return true
	}
	_, ok := m.queuedUser(name)
	return ok
}

// groupKnown reports whether a Linux group exists or is about to be created
// along with a pending new user of the same name.
func (m *Model) groupKnown(name string) bool {
	if _, ok := m.data.accts.Group(name); ok {
		return true
	}
	cu, ok := m.queuedUser(name)
	return ok && cu.Group == ""
}

// offerPreset asks before overwriting form fields with a preset.
func (m *Model) offerPreset(p defaults.Preset, changesText string, apply func()) {
	name := string(p)
	for _, info := range defaults.Presets {
		if info.ID == p {
			name = info.Name
		}
	}
	if changesText == "" {
		m.flash = "The form already matches the " + name + " preset"
		return
	}
	m.modal = newConfirm("Use the "+name+" preset?",
		"These fields will change (nothing is saved until you press Save):\n\n"+changesText,
		"Use preset", "Cancel",
		func(m *Model) tea.Cmd { apply(); return nil })
}

// describeChanges renders [label, from, to] triples.
func describeChanges(d [][3]string) string {
	var b strings.Builder
	for _, c := range d {
		from, to := c[1], c[2]
		if from == "" {
			from = "(empty)"
		}
		if to == "" {
			to = "(empty)"
		}
		fmt.Fprintf(&b, "%s: %s → %s\n", c[0], from, to)
	}
	return strings.TrimRight(b.String(), "\n")
}
