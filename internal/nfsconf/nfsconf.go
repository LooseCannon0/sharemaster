// Package nfsconf reads and edits /etc/nfs.conf: which NFS versions the
// server offers, and the fixed ports NFSv3's helper daemons listen on.
package nfsconf

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/LooseCannon0/sharemaster/internal/ini"
)

// DefaultPath is the live NFS config file.
const DefaultPath = "/etc/nfs.conf"

var dialect = ini.Dialect{
	NormalizeKey:     strings.ToLower,
	NormalizeSection: strings.ToLower,
	Separator:        "=",
}

// Ports are the fixed NFSv3 helper ports, so a firewall can open them.
// nfsd itself always uses 2049 and rpcbind 111.
type Ports struct {
	Mountd        int // [mountd] port
	Statd         int // [statd] port
	StatdOutgoing int // [statd] outgoing-port
	LockdTCP      int // [lockd] port   (applied by rpc.statd at start-up)
	LockdUDP      int // [lockd] udp-port
}

// PinnedPorts are the ports sharemaster sets when NFSv3 is enabled.
var PinnedPorts = Ports{
	Mountd:        20048,
	Statd:         32765,
	StatdOutgoing: 32766,
	LockdTCP:      32767,
	LockdUDP:      32767,
}

type portKey struct{ section, key string }

func (p *Ports) fields() []struct {
	k portKey
	v *int
} {
	return []struct {
		k portKey
		v *int
	}{
		{portKey{"mountd", "port"}, &p.Mountd},
		{portKey{"statd", "port"}, &p.Statd},
		{portKey{"statd", "outgoing-port"}, &p.StatdOutgoing},
		{portKey{"lockd", "port"}, &p.LockdTCP},
		{portKey{"lockd", "udp-port"}, &p.LockdUDP},
	}
}

// Config is a parsed nfs.conf.
type Config struct {
	doc *ini.Doc
}

// Parse parses nfs.conf content.
func Parse(text string) *Config { return &Config{doc: ini.Parse(text, dialect)} }

// Load reads and parses a file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(string(data)), nil
}

// String renders the file.
func (c *Config) String() string { return c.doc.String() }

// Versions reports whether NFSv3 and NFSv4 are enabled. Both default to on.
func (c *Config) Versions() (v3, v4 bool) {
	return c.boolean("nfsd", "vers3", true), c.boolean("nfsd", "vers4", true)
}

// ErrNoVersion is returned when asked to turn off every NFS version.
var ErrNoVersion = errors.New("at least one of NFSv3 and NFSv4 must stay enabled")

// SetVersions turns NFSv3 and NFSv4 on or off. Turning NFSv3 on also pins its
// helper ports so the firewall can open them.
func (c *Config) SetVersions(v3, v4 bool) error {
	if !v3 && !v4 {
		return ErrNoVersion
	}
	c.doc.Set("nfsd", "vers3", yn(v3))
	c.doc.Set("nfsd", "vers4", yn(v4))
	if v3 {
		c.SetPorts(PinnedPorts)
	}
	return nil
}

// Ports returns the configured helper ports; 0 means not fixed (random).
func (c *Config) Ports() Ports {
	var p Ports
	for _, f := range p.fields() {
		if v, ok := c.doc.Get(f.k.section, f.k.key); ok {
			*f.v, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	return p
}

// SetPorts writes the helper ports. Each value goes right after the stock
// file's commented-out example (e.g. "# port=0") when there is one.
func (c *Config) SetPorts(p Ports) {
	for _, f := range p.fields() {
		c.doc.Set(f.k.section, f.k.key, strconv.Itoa(*f.v))
	}
}

func (c *Config) boolean(section, key string, def bool) bool {
	v, ok := c.doc.Get(section, key)
	if !ok {
		return def
	}
	b, ok := parseBool(v)
	if !ok {
		return def
	}
	return b
}

// parseBool follows nfs.conf(5): true/t/yes/y/on/1 and false/f/no/n/off/0.
func parseBool(s string) (val, ok bool) {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(s), `"`)) {
	case "true", "t", "yes", "y", "on", "1":
		return true, true
	case "false", "f", "no", "n", "off", "0":
		return false, true
	}
	return false, false
}

func yn(b bool) string {
	if b {
		return "y"
	}
	return "n"
}
