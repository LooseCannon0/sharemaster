package devdata

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// System stands in for the real machine in dev mode and tests. It answers
// the read-only queries sharemaster makes (pdbedit, dpkg-query, systemctl
// show) like a fresh Ubuntu server with Samba and the NFS server installed
// and running, records every other command instead of running it, and
// updates its answers to match (a stopped service shows as stopped, a user
// added with useradd appears in the sample passwd file).
type System struct {
	sysops.Recorder
	Etc string // sample /etc from Install

	mu           sync.Mutex
	SambaUsers   map[string]bool   // name → disabled
	NotInstalled map[string]bool   // package names
	Stopped      map[string]bool   // unit names
	BootDisabled map[string]bool   // unit names
	Folders      map[string][2]int // folders made by mkdir/chown: path → uid, gid
}

// NewSystem returns a System using the sample files in etc, with one Samba
// user, "ubuntu".
func NewSystem(etc string) *System {
	return &System{
		Etc:          etc,
		SambaUsers:   map[string]bool{"ubuntu": false},
		NotInstalled: map[string]bool{},
		Stopped:      map[string]bool{},
		BootDisabled: map[string]bool{},
		Folders:      map[string][2]int{},
	}
}

// Run implements sysops.Runner.
func (s *System) Run(stdin, name string, args ...string) (string, error) {
	s.mu.Lock()
	switch name {
	case "pdbedit":
		defer s.mu.Unlock()
		return s.pdbedit(), nil
	case "dpkg-query":
		defer s.mu.Unlock()
		return s.dpkg(args), nil
	case "systemctl":
		if len(args) > 0 && args[0] == "show" {
			defer s.mu.Unlock()
			return s.show(args), nil
		}
	}
	s.mu.Unlock()

	out, err := s.Recorder.Run(stdin, name, args...)
	if err == nil {
		s.mu.Lock()
		err = s.apply(name, args)
		s.mu.Unlock()
	}
	return out, err
}

func (s *System) pdbedit() string {
	var names []string
	for n := range s.SambaUsers {
		names = append(names, n)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, n := range names {
		flags := "[U          ]"
		if s.SambaUsers[n] {
			flags = "[DU         ]"
		}
		fmt.Fprintf(&b, "---------------\nUnix username:        %s\nAccount Flags:        %s\n", n, flags)
	}
	return b.String()
}

func (s *System) dpkg(args []string) string {
	var b strings.Builder
	for _, a := range args {
		if strings.HasPrefix(a, "-") || strings.Contains(a, "$") || s.NotInstalled[a] {
			continue
		}
		fmt.Fprintf(&b, "%s ii \n", a)
	}
	return b.String()
}

func (s *System) show(args []string) string {
	var blocks []string
	for _, u := range args {
		if !strings.Contains(u, ".") || strings.Contains(u, ",") {
			continue
		}
		active, sub, boot := "active", "running", "enabled"
		if s.Stopped[u] {
			active, sub = "inactive", "dead"
		}
		if s.BootDisabled[u] {
			boot = "disabled"
		}
		blocks = append(blocks, fmt.Sprintf("Id=%s\nActiveState=%s\nSubState=%s\nUnitFileState=%s\n", u, active, sub, boot))
	}
	return strings.Join(blocks, "\n")
}

// apply updates the fake state after a recorded command.
func (s *System) apply(name string, args []string) error {
	last := ""
	if len(args) > 0 {
		last = args[len(args)-1]
	}
	switch name {
	case "systemctl":
		if len(args) == 0 {
			return nil
		}
		for _, u := range args[1:] {
			switch args[0] {
			case "start", "restart":
				s.Stopped[u] = false
			case "stop":
				s.Stopped[u] = true
			case "enable":
				s.BootDisabled[u] = false
			case "disable":
				s.BootDisabled[u] = true
			}
		}
	case "smbpasswd":
		switch {
		case slices.Contains(args, "-a"):
			if _, ok := s.SambaUsers[last]; !ok {
				s.SambaUsers[last] = false
			}
		case slices.Contains(args, "-e"):
			s.SambaUsers[last] = false
		case slices.Contains(args, "-d"):
			s.SambaUsers[last] = true
		case slices.Contains(args, "-x"):
			delete(s.SambaUsers, last)
		}
	case "env": // env DEBIAN_FRONTEND=noninteractive apt-get install -y -q pkg
		delete(s.NotInstalled, last)
	case "groupadd": // groupadd --gid N -- name
		return s.appendLine("group", fmt.Sprintf("%s:x:%s:", last, flag(args, "--gid")))
	case "useradd": // useradd ... --uid N --gid G -- name
		gid := flag(args, "--gid")
		if _, err := strconv.Atoi(gid); err != nil {
			gid = s.lookupGID(gid)
		}
		return s.appendLine("passwd", fmt.Sprintf("%s:x:%s:%s::/nonexistent:/usr/sbin/nologin", last, flag(args, "--uid"), gid))
	case "mkdir":
		s.Folders[filepath.Clean(last)] = [2]int{0, 0}
	case "chown": // chown [-R] -- user:group path
		owner := args[len(args)-2]
		u, g, _ := strings.Cut(owner, ":")
		s.Folders[filepath.Clean(last)] = [2]int{s.lookupID("passwd", u), s.lookupID("group", g)}
	}
	return nil
}

func flag(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func (s *System) appendLine(file, line string) error {
	f, err := os.OpenFile(filepath.Join(s.Etc, file), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line + "\n")
	return err
}

// lookupID returns the numeric ID of a user or group in the sample files.
func (s *System) lookupID(file, name string) int {
	data, _ := os.ReadFile(filepath.Join(s.Etc, file))
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) > 2 && f[0] == name {
			id, _ := strconv.Atoi(f[2])
			return id
		}
	}
	return 0
}

func (s *System) lookupGID(group string) string { return strconv.Itoa(s.lookupID("group", group)) }

// Folder reports the owner of a folder: ones made by recorded commands
// first, then the real file system.
func (s *System) Folder(path string) (uid, gid int, ok bool) {
	s.mu.Lock()
	ids, made := s.Folders[filepath.Clean(path)]
	s.mu.Unlock()
	if made {
		return ids[0], ids[1], true
	}
	return sysops.FolderOwner(path)
}
