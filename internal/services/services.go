// Package services reads and controls the services and packages sharemaster
// depends on: with systemd and apt on Ubuntu, OpenRC and apk on Alpine.
package services

import (
	"strings"

	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// Key names a service the same way on every distro.
type Key string

const (
	NFS     Key = "nfs"
	RPCBind Key = "rpcbind"
	Samba   Key = "samba"
)

// Service is one row of the Services screen.
type Service struct {
	Key      Key
	Name     string   // shown to the user
	Unit     string   // systemd unit or OpenRC service whose state is shown
	Units    []string // controlled together (rpcbind has a socket on Ubuntu)
	Package  string   // package that provides it
	About    string
	StopNote string // what stopping it means, when not just "clients lose access"
}

var ubuntuList = []Service{
	{Key: NFS, Name: "NFS server", Unit: "nfs-server.service", Units: []string{"nfs-server.service"},
		Package: "nfs-kernel-server", About: "Serves the NFS exports."},
	{Key: RPCBind, Name: "rpcbind", Unit: "rpcbind.service", Units: []string{"rpcbind.socket", "rpcbind.service"},
		Package: "rpcbind", About: "Needed by NFSv3 clients to find the NFS ports.",
		StopNote: "NFSv3 clients cannot mount while rpcbind is stopped. NFSv4 is not affected."},
	{Key: Samba, Name: "Samba", Unit: "smbd.service", Units: []string{"smbd.service"},
		Package: "samba", About: "Serves the Samba shares."},
}

var alpineList = []Service{
	{Key: NFS, Name: "NFS server", Unit: "nfs", Units: []string{"nfs"},
		Package: "nfs-utils", About: "Serves the NFS exports."},
	{Key: RPCBind, Name: "rpcbind", Unit: "rpcbind", Units: []string{"rpcbind"},
		Package: "rpcbind", About: "The NFS server needs it to start; NFSv3 clients use it to find the NFS ports.",
		StopNote: "The NFS server needs rpcbind, so stopping rpcbind stops the NFS server too."},
	{Key: Samba, Name: "Samba", Unit: "samba", Units: []string{"samba"},
		Package: "samba", About: "Serves the Samba shares (smbd and nmbd)."},
}

// Manager reads and controls the services on one system.
type Manager struct {
	Family platform.Family
	Run    sysops.Runner
}

func (m Manager) alpine() bool { return m.Family == platform.Alpine }

// List is every service sharemaster shows, in display order.
func (m Manager) List() []Service {
	if m.alpine() {
		return alpineList
	}
	return ubuntuList
}

// Find returns the service with key k.
func (m Manager) Find(k Key) Service {
	for _, s := range m.List() {
		if s.Key == k {
			return s
		}
	}
	return Service{}
}

// Status is the state of one service.
type Status struct {
	Service
	Installed bool
	// Active is "active", "inactive" (stopped) or "failed", or the service
	// manager's own word for anything else (activating, stopping, ...).
	Active string
	// Boot is "enabled" or "disabled", or systemd's own word (masked, static, ...).
	Boot string
	// Runlevels are the OpenRC runlevels the service is in.
	Runlevels []string
}

// Running reports whether the service is up.
func (s Status) Running() bool { return s.Active == "active" }

// State is a short description, e.g. "running", "stopped", "failed".
func (s Status) State() string {
	switch {
	case !s.Installed:
		return "not installed"
	case s.Active == "active":
		return "running"
	case s.Active == "inactive":
		return "stopped"
	case s.Active == "":
		return "unknown"
	}
	return s.Active
}

// Query reads the state of every service.
func (m Manager) Query() ([]Status, error) {
	var pkgs, units []string
	for _, s := range m.List() {
		pkgs = append(pkgs, s.Package)
		units = append(units, s.Unit)
	}
	if m.alpine() {
		return m.queryOpenRC(pkgs)
	}
	// dpkg-query exits 1 when a package is unknown but still lists the rest.
	out, _ := m.Run.Run("", "dpkg-query", append([]string{"-W", "-f", "${Package} ${db:Status-Abbrev}\n"}, pkgs...)...)
	installed := ParseDpkg(out)

	out, err := m.Run.Run("", "systemctl", append([]string{"show", "-p", "Id,ActiveState,UnitFileState"}, units...)...)
	props := ParseShow(out)

	var st []Status
	for _, s := range m.List() {
		p := props[s.Unit]
		st = append(st, Status{Service: s, Installed: installed[s.Package],
			Active: p["ActiveState"], Boot: p["UnitFileState"]})
	}
	return st, err
}

func (m Manager) queryOpenRC(pkgs []string) ([]Status, error) {
	// apk info -e prints the installed ones and exits 1 if any is missing.
	out, _ := m.Run.Run("", "apk", append([]string{"info", "-e"}, pkgs...)...)
	installed := map[string]bool{}
	for _, name := range strings.Fields(out) {
		installed[name] = true
	}
	out, err := m.Run.Run("", "rc-status", "-s")
	states := ParseRCStatus(out)
	out, err2 := m.Run.Run("", "rc-update", "show", "-v")
	levels := ParseRCUpdate(out)
	if err == nil {
		err = err2
	}

	var st []Status
	for _, s := range m.List() {
		boot := "disabled"
		if len(levels[s.Unit]) > 0 {
			boot = "enabled"
		}
		active := states[s.Unit]
		switch active {
		case "started":
			active = "active"
		case "stopped":
			active = "inactive"
		case "crashed":
			active = "failed"
		case "inactive": // OpenRC: started, but waiting for something
			active = "waiting"
		}
		st = append(st, Status{Service: s, Installed: installed[s.Package],
			Active: active, Boot: boot, Runlevels: levels[s.Unit]})
	}
	return st, err
}

// ParseDpkg parses `dpkg-query -W -f '${Package} ${db:Status-Abbrev}\n'`:
// a package is installed when its status starts with "ii".
func ParseDpkg(out string) map[string]bool {
	m := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			m[f[0]] = strings.HasPrefix(f[1], "ii")
		}
	}
	return m
}

// ParseShow parses `systemctl show -p Id,...` output for several units:
// blocks of key=value lines separated by blank lines, keyed by Id.
func ParseShow(out string) map[string]map[string]string {
	all := map[string]map[string]string{}
	cur := map[string]string{}
	flush := func() {
		if id := cur["Id"]; id != "" {
			all[id] = cur
		}
		cur = map[string]string{}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			cur[k] = v
		}
	}
	flush()
	return all
}

// ParseRCStatus parses `rc-status -s`: one " name   [  state  ]" line per
// service.
func ParseRCStatus(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.NewReplacer("[", " [ ", "]", " ] ").Replace(line))
		if len(f) == 4 && f[1] == "[" && f[3] == "]" {
			m[f[0]] = f[2]
		}
	}
	return m
}

// ParseRCUpdate parses `rc-update show -v`: "name | runlevel ..." for every
// service, with nothing after the bar when it is in no runlevel.
func ParseRCUpdate(out string) map[string][]string {
	m := map[string][]string{}
	for _, line := range strings.Split(out, "\n") {
		name, levels, ok := strings.Cut(line, "|")
		if name = strings.TrimSpace(name); ok && name != "" {
			m[name] = strings.Fields(levels)
		}
	}
	return m
}

// Verb is a service action.
type Verb string

const (
	Start   Verb = "start"
	Stop    Verb = "stop"
	Restart Verb = "restart"
	Enable  Verb = "enable"  // start at boot
	Disable Verb = "disable" // do not start at boot
)

// Commands are the commands Control runs.
func (m Manager) Commands(s Status, v Verb) [][]string {
	if !m.alpine() {
		return [][]string{append([]string{"systemctl", string(v)}, s.Units...)}
	}
	var cmds [][]string
	for _, u := range s.Units {
		switch v {
		case Enable:
			cmds = append(cmds, []string{"rc-update", "add", u, "default"})
		case Disable:
			levels := s.Runlevels
			if len(levels) == 0 {
				levels = []string{"default"}
			}
			cmds = append(cmds, append([]string{"rc-update", "del", u}, levels...))
		default:
			cmds = append(cmds, []string{"rc-service", u, string(v)})
		}
	}
	return cmds
}

// Control starts, stops or restarts a service, or changes whether it
// starts at boot.
func (m Manager) Control(s Status, v Verb) error {
	return m.runAll(m.Commands(s, v))
}

// InstallCommands are the commands Install runs.
//
// Ubuntu: apt-get refreshes the package lists first (fresh cloud images
// ship without them); on a freshly booted server unattended-upgrades often
// holds the dpkg lock, so it waits up to five minutes for it. The package
// starts and is enabled at boot by itself.
//
// Alpine: apk refreshes its index and waits for its lock the same way, then
// the service is enabled at boot and started, which apk does not do.
func (m Manager) InstallCommands(k Key) [][]string {
	s := m.Find(k)
	if m.alpine() {
		cmds := [][]string{{"apk", "add", "--update-cache", "--wait", "300", s.Package}}
		for _, u := range s.Units {
			cmds = append(cmds, []string{"rc-update", "add", u, "default"}, []string{"rc-service", u, "start"})
		}
		return cmds
	}
	return [][]string{
		{"apt-get", "update", "-q"},
		{"env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "-q", "-o", "DPkg::Lock::Timeout=300", s.Package},
	}
}

// Install installs the package that provides a service.
func (m Manager) Install(k Key) error { return m.runAll(m.InstallCommands(k)) }

func (m Manager) runAll(cmds [][]string) error {
	for _, c := range cmds {
		if _, err := m.Run.Run("", c[0], c[1:]...); err != nil {
			return err
		}
	}
	return nil
}
