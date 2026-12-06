package sysops

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Phase says when an action runs relative to the config file writes.
type Phase int

const (
	// Before config files are written: creating users and folders that the
	// new config refers to.
	Before Phase = iota
	// After config files are written and reloaded: Samba password database
	// changes, which need the user to exist in the live config.
	After
)

// Action is a system change that is not a config file edit.
type Action interface {
	// Describe is shown in the pending list and Apply preview. It must never
	// include secrets such as passwords.
	Describe() string
	Phase() Phase
	Run(r Runner) error
}

var (
	userRe  = regexp.MustCompile(`^[a-z_][a-z0-9_-]*\$?$`)
	modeRe  = regexp.MustCompile(`^[0-7]{3,4}$`)
	ownerRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\$?$`)
)

// ValidUserName reports whether name is acceptable to useradd on Ubuntu with
// its default settings.
func ValidUserName(name string) bool {
	return len(name) <= 32 && userRe.MatchString(name)
}

// CreateUser creates a Linux account that cannot log in (for Samba users and
// shared accounts).
//
// With UID set, the account gets exactly that UID. Its primary group is then
// a new group of the same name with GID = UID (created first with groupadd),
// unless Group names an existing group to use instead. With UID 0, useradd
// picks the IDs and creates a same-name group (Ubuntu's USERGROUPS_ENAB).
type CreateUser struct {
	Name   string
	UID    int
	Group  string   // existing primary group (only with UID)
	Groups []string // supplementary groups
}

func (a CreateUser) Describe() string {
	var parts []string
	switch {
	case a.UID != 0 && a.Group != "":
		parts = append(parts, fmt.Sprintf("UID %d, group %s", a.UID, a.Group))
	case a.UID != 0:
		parts = append(parts, fmt.Sprintf("UID %d, new group %s with GID %d", a.UID, a.Name, a.UID))
	}
	parts = append(parts, "no shell login, no home folder")
	s := fmt.Sprintf("Create Linux user %q (%s)", a.Name, strings.Join(parts, ", "))
	if len(a.Groups) > 0 {
		s += ", member of " + strings.Join(a.Groups, ", ")
	}
	return s
}
func (CreateUser) Phase() Phase { return Before }

// Check validates the fields without touching the system.
func (a CreateUser) Check() error {
	if !ValidUserName(a.Name) {
		return fmt.Errorf("invalid user name %q: use lowercase letters, digits, _ and -, starting with a letter", a.Name)
	}
	if a.UID < 0 || (a.UID == 0 && a.Group != "") {
		return fmt.Errorf("invalid UID %d for %q", a.UID, a.Name)
	}
	for _, g := range append([]string{a.Group}, a.Groups...) {
		if g != "" && !ownerRe.MatchString(g) {
			return fmt.Errorf("invalid group name %q", g)
		}
	}
	return nil
}

func (a CreateUser) Run(r Runner) error {
	if err := a.Check(); err != nil {
		return err
	}
	args := []string{"--no-create-home", "--shell", "/usr/sbin/nologin"}
	newGroup := false
	if a.UID != 0 {
		args = append(args, "--uid", strconv.Itoa(a.UID))
		if a.Group != "" {
			args = append(args, "--gid", a.Group)
		} else {
			if _, err := r.Run("", "groupadd", "--gid", strconv.Itoa(a.UID), "--", a.Name); err != nil {
				return err
			}
			newGroup = true
			args = append(args, "--gid", strconv.Itoa(a.UID))
		}
	}
	if len(a.Groups) > 0 {
		args = append(args, "--groups", strings.Join(a.Groups, ","))
	}
	args = append(args, "--", a.Name)
	if _, err := r.Run("", "useradd", args...); err != nil {
		if newGroup {
			r.Run("", "groupdel", "--", a.Name) // best effort: do not leave the group behind
		}
		return err
	}
	return nil
}

// SetOwner changes the owner and group of an existing folder and everything
// in it, and optionally the folder's own mode.
type SetOwner struct {
	Path  string
	Owner string
	Group string
	Mode  string // octal, applied to the folder only; "" leaves it
}

func (a SetOwner) Describe() string {
	s := fmt.Sprintf("Change owner of %s and everything in it to %s:%s", a.Path, a.Owner, a.Group)
	if a.Mode != "" {
		s += ", folder mode " + a.Mode
	}
	return s
}
func (SetOwner) Phase() Phase { return Before }

// Check validates the fields without touching the system.
func (a SetOwner) Check() error {
	if a.Owner == "" || a.Group == "" {
		return fmt.Errorf("owner and group are required")
	}
	return MakeDir{Path: a.Path, Owner: a.Owner, Group: a.Group, Mode: a.Mode}.Check()
}

func (a SetOwner) Run(r Runner) error {
	if err := a.Check(); err != nil {
		return err
	}
	if _, err := r.Run("", "chown", "-R", "--", a.Owner+":"+a.Group, a.Path); err != nil {
		return err
	}
	if a.Mode != "" {
		if _, err := r.Run("", "chmod", "--", a.Mode, a.Path); err != nil {
			return err
		}
	}
	return nil
}

// SambaPassword adds a user to Samba's password database, or changes the
// password of one already there. The Linux user must exist. The password goes
// to smbpasswd on stdin and never appears in Describe or command lines.
type SambaPassword struct {
	Name     string
	Password string
}

func (a SambaPassword) Describe() string {
	return fmt.Sprintf("Set Samba password for %q", a.Name)
}
func (SambaPassword) Phase() Phase { return After }

func (a SambaPassword) Run(r Runner) error {
	if !ValidUserName(a.Name) {
		return fmt.Errorf("invalid user name %q", a.Name)
	}
	if a.Password == "" || strings.ContainsAny(a.Password, "\r\n") {
		return fmt.Errorf("invalid password for %q", a.Name)
	}
	_, err := r.Run(a.Password+"\n"+a.Password+"\n", "smbpasswd", "-s", "-a", "--", a.Name)
	return err
}

// MakeDir creates a folder and optionally sets its owner, group and mode.
// Empty Owner/Group/Mode leave that attribute alone.
type MakeDir struct {
	Path  string
	Owner string
	Group string
	Mode  string // octal, e.g. "2775"
}

func (a MakeDir) Describe() string {
	s := fmt.Sprintf("Create folder %s", a.Path)
	if a.Owner != "" || a.Group != "" {
		s += fmt.Sprintf(", owner %s:%s", orDash(a.Owner), orDash(a.Group))
	}
	if a.Mode != "" {
		s += ", mode " + a.Mode
	}
	return s
}
func (MakeDir) Phase() Phase { return Before }

func (a MakeDir) Run(r Runner) error {
	if err := a.Check(); err != nil {
		return err
	}
	if _, err := r.Run("", "mkdir", "-p", "--", a.Path); err != nil {
		return err
	}
	if a.Owner != "" || a.Group != "" {
		spec := a.Owner
		if a.Group != "" {
			spec += ":" + a.Group
		}
		if _, err := r.Run("", "chown", "--", spec, a.Path); err != nil {
			return err
		}
	}
	if a.Mode != "" {
		if _, err := r.Run("", "chmod", "--", a.Mode, a.Path); err != nil {
			return err
		}
	}
	return nil
}

// Check validates the fields without touching the system.
func (a MakeDir) Check() error {
	if len(a.Path) == 0 || a.Path[0] != '/' {
		return fmt.Errorf("folder path %q must be absolute", a.Path)
	}
	if a.Mode != "" {
		if !modeRe.MatchString(a.Mode) {
			return fmt.Errorf("mode %q must be octal, e.g. 0775", a.Mode)
		}
		if _, err := strconv.ParseUint(a.Mode, 8, 32); err != nil {
			return fmt.Errorf("mode %q: %v", a.Mode, err)
		}
	}
	for _, o := range []string{a.Owner, a.Group} {
		if o != "" && !ownerRe.MatchString(o) {
			return fmt.Errorf("invalid owner or group %q", o)
		}
	}
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
