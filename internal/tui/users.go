package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/services"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// Samba users live in Samba's password database, not a config file. Every
// change is still queued and runs at Apply (after the config files), and
// passwords stay in memory only until then.

var userButtons = []string{"Add user", "Set password", "Enable/disable", "Delete"}

const (
	userBtnAdd = iota
	userBtnPassword
	userBtnToggle
	userBtnDelete
)

// userRow is a Samba user as it will be after Apply.
type userRow struct {
	name     string
	disabled bool
	status   string // statusNew, statusDelete, "password", "enable", "disable" or ""
}

func (m *Model) userRows() []userRow {
	var rows []userRow
	idx := map[string]int{}
	for _, u := range m.data.sambaUsers {
		idx[u.Name] = len(rows)
		rows = append(rows, userRow{name: u.Name, disabled: u.Disabled})
	}
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			var name, status string
			disabled := -1
			switch x := a.(type) {
			case sysops.SambaPassword:
				name, status = x.Name, "password"
			case sysops.SambaEnable:
				name, status, disabled = x.Name, "enable", 0
				if !x.Enable {
					status, disabled = "disable", 1
				}
			case sysops.SambaDelete:
				name, status = x.Name, statusDelete
			default:
				continue
			}
			i, ok := idx[name]
			if !ok {
				idx[name] = len(rows)
				rows = append(rows, userRow{name: name, status: statusNew})
				continue
			}
			if disabled >= 0 {
				rows[i].disabled = disabled == 1
			}
			if rows[i].status != statusNew {
				rows[i].status = status
			}
		}
	}
	return rows
}

// linuxAccount describes the Linux account behind a Samba user.
func (m *Model) linuxAccount(name string) string {
	if u, ok := m.data.accts.User(name); ok {
		return "UID " + strconv.Itoa(u.UID)
	}
	if cu, ok := m.queuedUser(name); ok {
		return "new, UID " + strconv.Itoa(cu.UID)
	}
	return "missing"
}

func (m *Model) renderUsers(w, h int, focused bool) string {
	if !m.sambaInstalled() {
		return m.notInstalled("Samba users", services.Samba, w, focused)
	}
	rows := m.userRows()
	nameW := max(8, (w-2-14-9-9-3)*2/3)
	table := func(th int) []string {
		var cells [][]string
		for _, r := range rows {
			state := "enabled"
			if r.disabled {
				state = "disabled"
			}
			cells = append(cells, []string{r.name, m.linuxAccount(r.name), state, r.status})
		}
		return renderTable([]string{"USER", "LINUX ACCOUNT", "STATE", "NOTE"},
			[]int{nameW, 14, 9, 9}, cells, m.users.sel, focused, w, th)
	}
	return listPage("Samba users", "Users who can sign in to Samba shares", table, nil,
		userButtons, m.users.btn, focused, w, h)
}

func (m *Model) usersKey(key string) tea.Cmd {
	if !m.sambaInstalled() {
		return m.notInstalledKey(key, services.Samba)
	}
	rows := m.userRows()
	switch key {
	case "up":
		m.users.sel = max(0, m.users.sel-1)
	case "down":
		m.users.sel = min(len(rows)-1, m.users.sel+1)
		m.users.clamp(len(rows))
	case "left":
		m.users.btn = (m.users.btn + len(userButtons) - 1) % len(userButtons)
	case "right":
		m.users.btn = (m.users.btn + 1) % len(userButtons)
	case "enter", "space":
		var row *userRow
		if m.users.sel < len(rows) {
			row = &rows[m.users.sel]
		}
		if m.users.btn == userBtnAdd {
			m.openUserForm()
			return nil
		}
		switch {
		case row == nil:
			m.flash = "No user selected"
		case row.status == statusDelete:
			m.flash = "This user is pending deletion. Remove that change on the Apply screen to undo it."
		case m.users.btn == userBtnPassword:
			m.openSetPasswordForm(row.name)
		case row.status == statusNew:
			m.flash = "This user is only pending. Change or remove it on the Apply screen."
		case m.users.btn == userBtnToggle:
			m.toggleUser(*row)
		case m.users.btn == userBtnDelete:
			m.deleteUser(row.name)
		}
	}
	return nil
}

// groupChoices are the groups a new account can join: regular groups that
// are not some user's own group, plus "users".
func (m *Model) groupChoices() []string {
	db := m.data.accts
	var out []string
	for _, g := range db.Groups {
		if g.Name == "users" {
			out = append(out, g.Name)
			continue
		}
		if g.GID < accounts.MinID || g.GID > accounts.MaxID {
			continue
		}
		if u, ok := db.User(g.Name); ok && u.GID == g.GID {
			continue // a user's own group
		}
		out = append(out, g.Name)
	}
	slices.Sort(out)
	return out
}

func (m *Model) openUserForm() {
	db := m.data.accts
	isNew := func(f *form) bool {
		_, ok := db.User(f.text("name"))
		return f.text("name") != "" && !ok
	}
	f := newForm("Add Samba user",
		textField("name", "User name", "",
			"An existing Linux user, or a new name. For a new name sharemaster creates a Linux account "+
				"that can only be used for shares, not to log in to the server."),
		checksField("groups", "Groups", m.groupChoices(),
			"Groups the new account joins, e.g. the group that owns a share folder. ←→ move, Space ticks.").showIf(isNew),
		secretField("pw", "Password", "The password for Samba shares. Use at least 8 characters."),
		secretField("pw2", "Repeat password", ""),
	).button("Save", "save").button("Cancel", "cancel")
	m.openForm(f, formCtx{kind: formUser})
}

func (m *Model) saveUser() tea.Cmd {
	f := m.form
	name := f.text("name")
	var errs []string
	var actions []sysops.Action
	switch {
	case !sysops.ValidUserName(name):
		errs = append(errs, "user name: use lowercase letters, digits, _ and -, starting with a letter (up to 32)")
	case slices.ContainsFunc(m.userRows(), func(r userRow) bool { return r.name == name }):
		errs = append(errs, name+" is already a Samba user (or pending). Use Set password instead.")
	default:
		if u, ok := m.data.accts.User(name); ok {
			if u.UID < accounts.MinID || u.UID > accounts.MaxID {
				errs = append(errs, fmt.Sprintf("%s is a system account (UID %d) and cannot be a Samba user", name, u.UID))
			}
		} else if cu, ok := m.queuedUser(name); ok {
			actions = append(actions, cu)
		} else if cu, err := m.newUser(name, f.get("groups").ticked()); err != nil {
			errs = append(errs, err.Error())
		} else {
			actions = append(actions, cu)
		}
	}
	pw, err := passwordFromForm(f)
	if err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		f.errs = errs
		return nil
	}
	m.closeForm()
	m.queue(changes.Change{
		Summary: "Add Samba user " + name,
		Actions: append(actions, sysops.SambaPassword{Name: name, Password: pw}),
	})
	return nil
}

// passwordFromForm checks the "pw" and "pw2" fields.
func passwordFromForm(f *form) (string, error) {
	pw, pw2 := f.get("pw").input.Value(), f.get("pw2").input.Value()
	switch {
	case pw == "":
		return "", fmt.Errorf("enter a password")
	case pw != pw2:
		f.setText("pw2", "")
		return "", fmt.Errorf("the passwords do not match")
	case strings.ContainsAny(pw, "\r\n"):
		return "", fmt.Errorf("the password cannot contain line breaks")
	}
	return pw, nil
}

func (m *Model) openSetPasswordForm(name string) {
	f := newForm("Set Samba password for "+name,
		secretField("pw", "New password", "Use at least 8 characters. Devices that saved the old password will ask again."),
		secretField("pw2", "Repeat password", ""),
	).button("Save", "save").button("Cancel", "cancel")
	m.openForm(f, formCtx{kind: formSetPassword, oldKey: name})
}

func (m *Model) saveSetPassword() tea.Cmd {
	name := m.formCtx.oldKey
	pw, err := passwordFromForm(m.form)
	if err != nil {
		m.form.errs = []string{err.Error()}
		return nil
	}
	m.closeForm()
	m.queue(changes.Change{
		Summary: "Set Samba password for " + name,
		Actions: []sysops.Action{sysops.SambaPassword{Name: name, Password: pw}},
	})
	return nil
}

func (m *Model) toggleUser(r userRow) {
	act := sysops.SambaEnable{Name: r.name, Enable: r.disabled}
	title, body := "Disable "+r.name+"?", r.name+" can no longer connect to any share. The password and files are kept."
	if act.Enable {
		title, body = "Enable "+r.name+"?", r.name+" can connect to shares again with the same password."
	}
	m.modal = newConfirm(title, body+m.shareMentions(r.name), strings.Fields(title)[0], "Cancel",
		func(m *Model) tea.Cmd {
			m.queue(changes.Change{Summary: act.Describe(), Actions: []sysops.Action{act}})
			return nil
		})
}

func (m *Model) deleteUser(name string) {
	act := sysops.SambaDelete{Name: name}
	m.modal = newConfirm("Delete Samba user "+name+"?",
		name+" is removed from Samba and can no longer connect to any share.\n\n"+
			"The Linux account "+name+" and its files are kept."+m.shareMentions(name),
		"Delete", "Cancel",
		func(m *Model) tea.Cmd {
			m.queue(changes.Change{Summary: "Delete Samba user " + name, Actions: []sysops.Action{act}})
			return nil
		})
}

// shareMentions lists the shares that name a user, for confirm dialogs.
func (m *Model) shareMentions(name string) string {
	var names []string
	for _, r := range m.smbRows() {
		s := r.share
		fields := strings.Fields(s.ValidUsers + " " + s.WriteList + " " + s.ForceUser)
		if !s.System && slices.Contains(fields, name) {
			names = append(names, "["+s.Name+"]")
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "\n\nShares that name " + name + ": " + strings.Join(names, ", ")
}
