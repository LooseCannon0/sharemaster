// Package platform detects the distro and which family it belongs to.
// The packages that run commands (services, sysops, changes) pick their
// commands by family.
package platform

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// DefaultOSReleasePath is where the running system describes itself.
const DefaultOSReleasePath = "/etc/os-release"

// Distro is the subset of /etc/os-release that sharemaster uses.
type Distro struct {
	ID             string   // e.g. "ubuntu", "linuxmint", "pop"
	IDLike         []string // e.g. ["ubuntu", "debian"]
	VersionID      string   // e.g. "24.04"
	PrettyName     string   // e.g. "Ubuntu 24.04.1 LTS"
	UbuntuCodename string   // e.g. "noble"; set by Ubuntu and its derivatives
}

// Family is a group of distros that install packages, run services and
// create accounts the same way.
type Family string

const (
	Ubuntu Family = "ubuntu" // apt, systemd, useradd
	Alpine Family = "alpine" // apk, OpenRC, busybox adduser
)

// Release is a supported distro release.
type Release struct {
	Family  Family
	Version string // e.g. "24.04", "3.25"
}

func (r Release) String() string {
	if r.Family == Alpine {
		return "Alpine " + r.Version
	}
	return "Ubuntu " + r.Version
}

// ubuntuCodenames are the Ubuntu LTS releases sharemaster supports.
// Derivatives (Mint, Pop!_OS, ...) are accepted when built on one of them.
var ubuntuCodenames = []struct{ codename, version string }{
	{"noble", "24.04"},
	{"resolute", "26.04"},
}

// alpineVersions are the Alpine releases still supported by Alpine (each
// gets two years). See https://alpinelinux.org/releases/.
var alpineVersions = []string{"3.22", "3.23", "3.24", "3.25"}

// SupportedSummary is a human-readable list of supported releases, for error
// messages.
func SupportedSummary() string {
	var names []string
	for _, b := range ubuntuCodenames {
		names = append(names, "Ubuntu "+b.version+" LTS")
	}
	return strings.Join(names, ", ") + " (and distros based on them), Alpine Linux " +
		strings.Join(alpineVersions, ", ")
}

// Release returns the supported release this distro is, or is built on.
// ok is false when the distro is not supported.
func (d Distro) Release() (r Release, ok bool) {
	if d.ID == "alpine" {
		// VERSION_ID is e.g. "3.25.0"; edge has "3.26.0_alpha20261201".
		parts := strings.SplitN(d.VersionID, ".", 3)
		if len(parts) < 2 || strings.Contains(d.VersionID, "_") || !slices.Contains(alpineVersions, parts[0]+"."+parts[1]) {
			return Release{}, false
		}
		return Release{Alpine, parts[0] + "." + parts[1]}, true
	}
	if d.ID != "ubuntu" && !slices.Contains(d.IDLike, "ubuntu") {
		return Release{}, false
	}
	for _, b := range ubuntuCodenames {
		if d.UbuntuCodename == b.codename {
			return Release{Ubuntu, b.version}, true
		}
	}
	return Release{}, false
}

// Label is a short name for the header bar, e.g. "Ubuntu 24.04",
// "Alpine 3.25" or "Linux Mint 22 (Ubuntu 24.04)".
func (d Distro) Label() string {
	name := d.PrettyName
	if name == "" {
		name = strings.TrimSpace(d.ID + " " + d.VersionID)
	}
	r, ok := d.Release()
	switch {
	case !ok:
		return name
	case d.ID == "ubuntu" || d.ID == "alpine":
		return r.String()
	}
	return fmt.Sprintf("%s (%s)", name, r)
}

// LoadOSRelease reads and parses an os-release file.
func LoadOSRelease(path string) (Distro, error) {
	f, err := os.Open(path)
	if err != nil {
		return Distro{}, err
	}
	defer f.Close()
	return ParseOSRelease(f)
}

// ParseOSRelease parses os-release(5) content.
func ParseOSRelease(r io.Reader) (Distro, error) {
	vals := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		vals[strings.TrimSpace(key)] = unquote(strings.TrimSpace(val))
	}
	if err := sc.Err(); err != nil {
		return Distro{}, err
	}
	return Distro{
		ID:             strings.ToLower(vals["ID"]),
		IDLike:         strings.Fields(strings.ToLower(vals["ID_LIKE"])),
		VersionID:      vals["VERSION_ID"],
		PrettyName:     vals["PRETTY_NAME"],
		UbuntuCodename: strings.ToLower(vals["UBUNTU_CODENAME"]),
	}, nil
}

// unquote removes shell-style quoting as allowed by os-release(5).
func unquote(s string) string {
	if len(s) >= 2 {
		switch {
		case s[0] == '\'' && s[len(s)-1] == '\'':
			return s[1 : len(s)-1]
		case s[0] == '"' && s[len(s)-1] == '"':
			s = s[1 : len(s)-1]
			var b strings.Builder
			for i := 0; i < len(s); i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.ContainsRune("\"\\$`", rune(s[i+1])) {
					i++
				}
				b.WriteByte(s[i])
			}
			return b.String()
		}
	}
	return s
}
