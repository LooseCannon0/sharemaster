// Package services reads and controls the systemd services and Debian
// packages sharemaster depends on.
package services

import (
	"strings"

	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// Service is one row of the Services screen.
type Service struct {
	Name    string   // shown to the user
	Unit    string   // systemd unit whose status is shown
	Units   []string // units controlled together (rpcbind has a socket too)
	Package string   // Debian package that provides it
	About   string
}

// List is every service sharemaster shows, in display order.
var List = []Service{
	{Name: "NFS server", Unit: "nfs-server.service", Units: []string{"nfs-server.service"},
		Package: "nfs-kernel-server", About: "Serves the NFS exports."},
	{Name: "rpcbind", Unit: "rpcbind.service", Units: []string{"rpcbind.socket", "rpcbind.service"},
		Package: "rpcbind", About: "Needed by NFSv3 clients to find the NFS ports."},
	{Name: "Samba", Unit: "smbd.service", Units: []string{"smbd.service"},
		Package: "samba", About: "Serves the Samba shares."},
}

// Find returns the service provided by pkg.
func Find(pkg string) (Service, bool) {
	for _, s := range List {
		if s.Package == pkg {
			return s, true
		}
	}
	return Service{}, false
}

// Status is the state of one service.
type Status struct {
	Service
	Installed bool
	Active    string // systemd ActiveState: active, inactive, failed, activating, ...
	Sub       string // systemd SubState: running, dead, exited, ...
	Boot      string // systemd UnitFileState: enabled, disabled, masked, ...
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

// Query reads the state of every service with dpkg-query and systemctl show.
func Query(r sysops.Runner) ([]Status, error) {
	var pkgs, units []string
	for _, s := range List {
		pkgs = append(pkgs, s.Package)
		units = append(units, s.Unit)
	}
	// dpkg-query exits 1 when a package is unknown but still lists the rest.
	out, _ := r.Run("", "dpkg-query", append([]string{"-W", "-f", "${Package} ${db:Status-Abbrev}\n"}, pkgs...)...)
	installed := ParseDpkg(out)

	out, err := r.Run("", "systemctl", append([]string{"show", "-p", "Id,ActiveState,SubState,UnitFileState"}, units...)...)
	props := ParseShow(out)

	var st []Status
	for _, s := range List {
		p := props[s.Unit]
		st = append(st, Status{Service: s, Installed: installed[s.Package],
			Active: p["ActiveState"], Sub: p["SubState"], Boot: p["UnitFileState"]})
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

// Verb is a service action.
type Verb string

const (
	Start   Verb = "start"
	Stop    Verb = "stop"
	Restart Verb = "restart"
	Enable  Verb = "enable"  // start at boot
	Disable Verb = "disable" // do not start at boot
)

// Control runs systemctl verb on the service's units.
func Control(r sysops.Runner, s Service, v Verb) error {
	_, err := r.Run("", "systemctl", append([]string{string(v)}, s.Units...)...)
	return err
}

// Install installs a package with apt-get, refreshing the package lists
// first (fresh cloud images ship without them). On a freshly booted server
// unattended-upgrades often holds the dpkg lock, so it waits up to five
// minutes for it instead of failing straight away.
func Install(r sysops.Runner, pkg string) error {
	if _, err := r.Run("", "apt-get", "update", "-q"); err != nil {
		return err
	}
	_, err := r.Run("", "env", "DEBIAN_FRONTEND=noninteractive",
		"apt-get", "install", "-y", "-q", "-o", "DPkg::Lock::Timeout=300", pkg)
	return err
}
