// Package accounts reads Linux users and groups from /etc/passwd and
// /etc/group, and lists Samba users. Reading the files directly (rather than
// through os/user) lets dev mode and tests use sample files.
package accounts

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// Default file locations.
const (
	DefaultPasswd = "/etc/passwd"
	DefaultGroup  = "/etc/group"
)

// Range of IDs for regular accounts on Ubuntu (UID_MIN/UID_MAX in
// /etc/login.defs). Alpine's busybox adduser also starts regular accounts
// at 1000.
const (
	MinID = 1000
	MaxID = 59999
)

// User is one /etc/passwd entry.
type User struct {
	Name string
	UID  int
	GID  int // primary group
}

// Group is one /etc/group entry.
type Group struct {
	Name    string
	GID     int
	Members []string // supplementary members
}

// DB is a snapshot of the users and groups.
type DB struct {
	Users  []User
	Groups []Group
}

// Load reads passwd and group files. A missing file counts as empty.
func Load(passwdPath, groupPath string) (*DB, error) {
	db := &DB{}
	err := eachLine(passwdPath, func(f []string) {
		if len(f) < 4 {
			return
		}
		uid, err1 := strconv.Atoi(f[2])
		gid, err2 := strconv.Atoi(f[3])
		if err1 == nil && err2 == nil {
			db.Users = append(db.Users, User{Name: f[0], UID: uid, GID: gid})
		}
	})
	if err != nil {
		return nil, err
	}
	err = eachLine(groupPath, func(f []string) {
		if len(f) < 3 {
			return
		}
		gid, err := strconv.Atoi(f[2])
		if err != nil {
			return
		}
		g := Group{Name: f[0], GID: gid}
		if len(f) > 3 && f[3] != "" {
			g.Members = strings.Split(f[3], ",")
		}
		db.Groups = append(db.Groups, g)
	})
	if err != nil {
		return nil, err
	}
	return db, nil
}

func eachLine(path string, fn func(fields []string)) error {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' || line[0] == '+' || line[0] == '-' {
			continue
		}
		fn(strings.Split(line, ":"))
	}
	return sc.Err()
}

// User looks up a user by name.
func (d *DB) User(name string) (User, bool) {
	for _, u := range d.Users {
		if u.Name == name {
			return u, true
		}
	}
	return User{}, false
}

// UserByID looks up a user by UID.
func (d *DB) UserByID(uid int) (User, bool) {
	for _, u := range d.Users {
		if u.UID == uid {
			return u, true
		}
	}
	return User{}, false
}

// Group looks up a group by name.
func (d *DB) Group(name string) (Group, bool) {
	for _, g := range d.Groups {
		if g.Name == name {
			return g, true
		}
	}
	return Group{}, false
}

// GroupByID looks up a group by GID.
func (d *DB) GroupByID(gid int) (Group, bool) {
	for _, g := range d.Groups {
		if g.GID == gid {
			return g, true
		}
	}
	return Group{}, false
}

// FreeID returns the lowest ID in [MinID, MaxID] that is used neither as a
// UID nor as a GID, nor listed in taken (IDs already planned for new
// accounts). Using the same number for both keeps the account and its group
// easy to match up.
func (d *DB) FreeID(taken ...int) (int, error) {
	used := map[int]bool{}
	for _, u := range d.Users {
		used[u.UID] = true
	}
	for _, g := range d.Groups {
		used[g.GID] = true
	}
	for _, id := range taken {
		used[id] = true
	}
	for id := MinID; id <= MaxID; id++ {
		if !used[id] {
			return id, nil
		}
	}
	return 0, fmt.Errorf("no free user ID between %d and %d", MinID, MaxID)
}

// SambaUser is an entry in Samba's password database.
type SambaUser struct {
	Name     string
	Disabled bool
}

// SambaUsers lists Samba's password database with `pdbedit -L -v`.
func SambaUsers(r sysops.Runner) ([]SambaUser, error) {
	out, err := r.Run("", "pdbedit", "-L", "-v")
	if err != nil {
		return nil, err
	}
	return ParsePdbedit(out), nil
}

// ParsePdbedit parses `pdbedit -L -v` output: blocks separated by dashes,
// with "Unix username:" and "Account Flags:" lines. Flag D means disabled.
func ParsePdbedit(out string) []SambaUser {
	var users []SambaUser
	for _, line := range strings.Split(out, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch strings.TrimSpace(key) {
		case "Unix username":
			users = append(users, SambaUser{Name: val})
		case "Account Flags":
			if n := len(users); n > 0 {
				flags := strings.Trim(val, "[]")
				users[n-1].Disabled = strings.Contains(flags, "D")
			}
		}
	}
	return users
}
