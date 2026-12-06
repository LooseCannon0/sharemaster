package devdata

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// System stands in for the real machine in dev mode and tests. It answers
// the read-only queries sharemaster makes (pdbedit; dpkg-query and systemctl
// show on Ubuntu; apk info, rc-status, rc-update show and rc-service status
// on Alpine) like a fresh server with Samba and the NFS server installed and
// running, records every other command instead of running it, and updates
// its answers to match (a stopped service shows as stopped, a user added
// with useradd or adduser appears in the sample passwd file).
type System struct {
	sysops.Recorder
	Etc string // sample /etc from Install

	mu           sync.Mutex
	SambaUsers   map[string]bool   // name → disabled
	NotInstalled map[string]bool   // package names
	Stopped      map[string]bool   // systemd units or OpenRC services
	BootDisabled map[string]bool   // systemd units or OpenRC services
	Folders      map[string][2]int // folders made by mkdir/chown: path → uid, gid
}

// openrcServices are the OpenRC services the fake rc-status lists.
var openrcServices = []string{"networking", "rpcbind", "rpc.statd", "nfs", "samba"}

// NewSystem returns a System using the sample files in etc. On Ubuntu it has
// one Samba user, "ubuntu" (the stock passwd has that user).
func NewSystem(etc string, family platform.Family) *System {
	users := map[string]bool{"ubuntu": false}
	if family == platform.Alpine {
		users = map[string]bool{}
	}
	return &System{
		Etc:          etc,
		SambaUsers:   users,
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
	case "apk":
		if len(args) > 0 && args[0] == "info" {
			defer s.mu.Unlock()
			return s.apkInfo(args)
		}
	case "rc-status":
		defer s.mu.Unlock()
		return s.rcStatus(), nil
	case "rc-update":
		if len(args) > 0 && args[0] == "show" {
			defer s.mu.Unlock()
			return s.rcUpdate(), nil
		}
	case "rc-service":
		if len(args) == 2 && args[1] == "status" {
			defer s.mu.Unlock()
			if s.Stopped[args[0]] {
				return " * status: stopped\n", fmt.Errorf("rc-service: exit status 3")
			}
			return " * status: started\n", nil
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

func (s *System) apkInfo(args []string) (string, error) {
	var b strings.Builder
	var err error
	for _, a := range args[1:] {
		switch {
		case strings.HasPrefix(a, "-"):
		case s.NotInstalled[a]:
			err = fmt.Errorf("apk: exit status 1")
		default:
			b.WriteString(a + "\n")
		}
	}
	return b.String(), err
}

func (s *System) rcStatus() string {
	var b strings.Builder
	for _, u := range openrcServices {
		state := "started"
		if s.Stopped[u] {
			state = "stopped"
		}
		fmt.Fprintf(&b, " %-65s [  %s  ]\n", u, state)
	}
	return b.String()
}

func (s *System) rcUpdate() string {
	var b strings.Builder
	for _, u := range openrcServices {
		level := "default"
		if s.BootDisabled[u] {
			level = ""
		}
		fmt.Fprintf(&b, "%25s | %s\n", u, level)
	}
	return b.String()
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
	case "rc-service": // rc-service [--ifstarted] name verb
		if len(args) < 2 {
			return nil
		}
		name := args[len(args)-2]
		if last != "reload" && !(args[0] == "--ifstarted" && s.Stopped[name]) {
			s.Stopped[name] = last == "stop"
		}
	case "rc-update": // rc-update add|del name runlevel...
		if len(args) >= 2 {
			s.BootDisabled[args[1]] = args[0] == "del"
		}
	case "env", "apk": // env DEBIAN_FRONTEND=noninteractive apt-get install ... pkg; apk add ... pkg
		delete(s.NotInstalled, last)
	case "addgroup": // addgroup -g N -- name (or addgroup -- user group: nothing to record)
		if gid := flag(args, "-g"); gid != "" {
			return s.appendLine("group", fmt.Sprintf("%s:x:%s:", last, gid))
		}
	case "adduser": // adduser -D -H -s shell -u N -G group -- name
		gid := s.lookupGID(flag(args, "-G"))
		return s.appendLine("passwd", fmt.Sprintf("%s:x:%s:%s::/home/%s:/sbin/nologin", last, flag(args, "-u"), gid, last))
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
