// Package platform holds everything that differs between Linux
// distributions: detection, package manager, service manager and firewall.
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

// ubuntuBase is an Ubuntu LTS release that sharemaster supports.
type ubuntuBase struct {
	Codename string
	Version  string
}

// supportedBases lists the Ubuntu releases v1 supports. Derivatives (Mint,
// Pop!_OS, ...) are accepted when they are built on one of these.
var supportedBases = []ubuntuBase{
	{Codename: "noble", Version: "24.04"},
	{Codename: "resolute", Version: "26.04"},
}

// SupportedSummary is a human-readable list of supported releases, for error
// messages.
func SupportedSummary() string {
	names := make([]string, len(supportedBases))
	for i, b := range supportedBases {
		names[i] = "Ubuntu " + b.Version + " LTS"
	}
	return strings.Join(names, ", ") + " (and distros based on them)"
}

// Base returns the supported Ubuntu release this distro is, or is built on.
// ok is false when the distro is not supported.
func (d Distro) Base() (version string, ok bool) {
	isUbuntuFamily := d.ID == "ubuntu" || slices.Contains(d.IDLike, "ubuntu")
	if !isUbuntuFamily {
		return "", false
	}
	for _, b := range supportedBases {
		if d.UbuntuCodename == b.Codename {
			return b.Version, true
		}
	}
	return "", false
}

// Label is a short name for the header bar, e.g. "Ubuntu 24.04" or
// "Linux Mint 22 (Ubuntu 24.04)".
func (d Distro) Label() string {
	name := d.PrettyName
	if name == "" {
		name = strings.TrimSpace(d.ID + " " + d.VersionID)
	}
	if d.ID == "ubuntu" {
		if v, ok := d.Base(); ok {
			return "Ubuntu " + v
		}
		return name
	}
	if v, ok := d.Base(); ok {
		return fmt.Sprintf("%s (Ubuntu %s)", name, v)
	}
	return name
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
