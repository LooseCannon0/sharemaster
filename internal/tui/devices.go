package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// "Many devices" mode: phones, TVs and computers all use one shared Linux
// account (default "nas"). Samba shares let only that account in and force
// every connection to act as it; NFS exports map every client to its UID and
// GID (all_squash). New folders are created owned by it, so there is no
// owner/group/mode step, and files written over NFS and Samba match.

// Choices of the "Who uses this" form field.
const (
	whoSpecific = iota
	whoMany
)

var whoChoices = []string{"Specific users", "Many devices (one shared login)"}

const defaultSharedAccount = "nas"

func isMany(f *form) bool    { return f.choice("who") == whoMany }
func notMany(f *form) bool   { return !isMany(f) }
func whoIndex(many bool) int { return b2i(many) }

// sharedAccount is the resolved account for "many devices" mode.
type sharedAccount struct {
	name   string
	uid    int
	gid    int
	group  string             // primary group name
	create *sysops.CreateUser // set when the Linux user must be created
}

// resolveAccount looks up the shared account, planning to create it (with a
// fixed UID and a same-name group) if it neither exists nor is pending.
// needID says the caller needs its UID/GID (NFS).
func (m *Model) resolveAccount(name string, needID bool) (*sharedAccount, error) {
	db := m.data.accts
	if !sysops.ValidUserName(name) {
		return nil, fmt.Errorf("shared account %q is not a valid user name: use lowercase letters, digits, _ and -, starting with a letter", name)
	}
	if u, ok := db.User(name); ok {
		if u.UID < accounts.MinID || u.UID > accounts.MaxID {
			return nil, fmt.Errorf("%q is a system account (UID %d); pick a regular account or a new name", name, u.UID)
		}
		return &sharedAccount{name: name, uid: u.UID, gid: u.GID, group: m.groupName(u.GID)}, nil
	}
	if cu, ok := m.queuedUser(name); ok {
		if cu.UID == 0 {
			if needID {
				return nil, fmt.Errorf("account %q is pending without a fixed user ID; apply that change first", name)
			}
			return &sharedAccount{name: name, group: name, create: &cu}, nil
		}
		a := &sharedAccount{name: name, uid: cu.UID, gid: cu.UID, group: name, create: &cu}
		if cu.Group != "" {
			g, _ := db.Group(cu.Group)
			a.gid, a.group = g.GID, cu.Group
		}
		return a, nil
	}

	var taken []int
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			if cu, ok := a.(sysops.CreateUser); ok && cu.UID != 0 {
				taken = append(taken, cu.UID)
			}
		}
	}
	id, err := db.FreeID(taken...)
	if err != nil {
		return nil, err
	}
	cu := sysops.CreateUser{Name: name, UID: id}
	a := &sharedAccount{name: name, uid: id, gid: id, group: name, create: &cu}
	if g, ok := db.Group(name); ok {
		// A group of that name exists already: use it as the primary group.
		cu.Group = name
		a.gid = g.GID
	}
	return a, nil
}

// accountNote describes what happens to the shared account, for flash
// messages and form notes.
func (a *sharedAccount) note() string {
	if a.create != nil {
		return fmt.Sprintf("Account %s (UID %d) will be created at Apply.", a.name, a.uid)
	}
	return fmt.Sprintf("Using existing account %s (UID %d).", a.name, a.uid)
}

func (m *Model) openPasswordForm(ps *pendingSave) {
	m.formStack = append(m.formStack, formFrame{form: m.form, ctx: m.formCtx})
	name := ps.account.name
	f := newForm("Password for "+name,
		secretField("pw", "Password", "Every device signs in with user name "+name+" and this password. Use at least 8 characters."),
		secretField("pw2", "Repeat password", ""),
	).button("Set at Apply", "save").button("Back", "cancel")
	what := "is not a Samba user yet"
	if ps.account.create != nil {
		what = "is a new account"
	}
	f.note = name + " " + what + ". Set the password devices will use. " +
		"The account cannot log in to the server itself."
	m.waiting = ps
	m.openForm(f, formCtx{kind: formPassword})
}

func (m *Model) savePassword() tea.Cmd {
	f := m.form
	pw, pw2 := f.get("pw").input.Value(), f.get("pw2").input.Value()
	switch {
	case pw == "":
		f.errs = []string{"enter a password"}
		return nil
	case pw != pw2:
		f.errs = []string{"the passwords do not match"}
		f.setText("pw2", "")
		f.focusField("pw2")
		return nil
	case strings.ContainsAny(pw, "\r\n"):
		f.errs = []string{"the password cannot contain line breaks"}
		return nil
	}
	ps := m.waiting
	ps.password = pw
	m.continueSave(ps)
	return nil
}
