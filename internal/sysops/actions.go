package sysops

import (
	"fmt"
	"regexp"
	"strconv"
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

// CreateUser creates a Linux account that cannot log in (for Samba users).
type CreateUser struct {
	Name string
}

func (a CreateUser) Describe() string {
	return fmt.Sprintf("Create Linux user %q (no shell login, no home folder)", a.Name)
}
func (CreateUser) Phase() Phase { return Before }

func (a CreateUser) Run(r Runner) error {
	if !ValidUserName(a.Name) {
		return fmt.Errorf("invalid user name %q", a.Name)
	}
	_, err := r.Run("", "useradd", "--no-create-home", "--shell", "/usr/sbin/nologin", "--", a.Name)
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
