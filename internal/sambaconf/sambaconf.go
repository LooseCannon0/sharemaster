// Package sambaconf reads and edits /etc/samba/smb.conf, and validates
// candidate files with testparm.
package sambaconf

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/LooseCannon0/sharemaster/internal/ini"
)

// DefaultPath is the live Samba config file.
const DefaultPath = "/etc/samba/smb.conf"

// dialect matches Samba's rules: keys ignore case and whitespace
// ("Read Only" == "readonly"), section names ignore case.
var dialect = ini.Dialect{
	NormalizeKey:     func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) },
	NormalizeSection: strings.ToLower,
	Separator:        " = ",
	Indent:           "   ",
	Continuation:     true,
}

// systemSections are shown read-only and never edited by sharemaster.
var systemSections = []string{"global", "homes", "printers", "print$"}

// IsSystemSection reports whether name is one of Samba's special sections.
func IsSystemSection(name string) bool {
	return slices.Contains(systemSections, strings.ToLower(name))
}

// Share is one share section, in the shape the forms use.
type Share struct {
	Name    string
	System  bool // [global], [homes], [printers], [print$]: view only
	Path    string
	Comment string

	ReadOnly   bool
	Browseable bool
	GuestOK    bool
	ValidUsers string

	// Advanced fields.
	WriteList     string
	CreateMask    string
	DirectoryMask string
	ForceUser     string
	ForceGroup    string

	// Extra holds every other parameter in the section, in file order.
	Extra []ini.Param
}

// field describes one managed parameter: its canonical name, the synonyms
// Samba accepts for it, and which synonyms mean the opposite.
type field struct {
	key      string
	synonyms []string
	inverted []string
}

var (
	fPath       = field{key: "path", synonyms: []string{"directory"}}
	fComment    = field{key: "comment"}
	fReadOnly   = field{key: "read only", inverted: []string{"writeable", "writable", "write ok"}}
	fBrowseable = field{key: "browseable", synonyms: []string{"browsable"}}
	fGuestOK    = field{key: "guest ok", synonyms: []string{"public"}}
	fValidUsers = field{key: "valid users"}
	fWriteList  = field{key: "write list"}
	fCreateMask = field{key: "create mask", synonyms: []string{"create mode"}}
	fDirMask    = field{key: "directory mask", synonyms: []string{"directory mode"}}
	fForceUser  = field{key: "force user"}
	fForceGroup = field{key: "force group"}

	managedFields = []field{fPath, fComment, fReadOnly, fBrowseable, fGuestOK, fValidUsers,
		fWriteList, fCreateMask, fDirMask, fForceUser, fForceGroup}
)

func (f field) allKeys() []string {
	return slices.Concat([]string{f.key}, f.synonyms, f.inverted)
}

func isManaged(key string) bool {
	nk := dialect.NormalizeKey(key)
	for _, f := range managedFields {
		for _, k := range f.allKeys() {
			if dialect.NormalizeKey(k) == nk {
				return true
			}
		}
	}
	return false
}

// Config is a parsed smb.conf.
type Config struct {
	doc *ini.Doc
}

// Parse parses smb.conf content.
func Parse(text string) *Config {
	return &Config{doc: ini.Parse(text, dialect)}
}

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

// Global returns the [global] parameters in file order.
func (c *Config) Global() []ini.Param { return c.doc.Params("global") }

// GlobalValue returns one [global] parameter.
func (c *Config) GlobalValue(key string) (string, bool) { return c.doc.Get("global", key) }

// SetGlobal sets one [global] parameter (used by the hardening review).
func (c *Config) SetGlobal(key, value string) { c.doc.Set("global", key, value) }

// Params returns a section's parameters as written, in file order.
func (c *Config) Params(section string) []ini.Param { return c.doc.Params(section) }

// Shares returns every section except [global], in file order.
func (c *Config) Shares() []Share {
	var out []Share
	for _, name := range c.doc.Sections() {
		if strings.EqualFold(name, "global") {
			continue
		}
		s, _ := c.Share(name)
		out = append(out, s)
	}
	return out
}

// Share returns one section as a Share.
func (c *Config) Share(name string) (Share, bool) {
	if !c.doc.HasSection(name) {
		return Share{}, false
	}
	s := Share{Name: name, System: IsSystemSection(name)}
	for _, n := range c.doc.Sections() {
		if strings.EqualFold(n, name) {
			s.Name = n // spelling as written
			break
		}
	}
	str := func(f field) string { v, _ := c.get(name, f); return v }
	b := func(f field, def bool) bool {
		v, inv := c.get(name, f)
		val, ok := ParseBool(v)
		if !ok {
			return def
		}
		return val != inv
	}
	s.Path = str(fPath)
	s.Comment = str(fComment)
	s.ReadOnly = b(fReadOnly, true) // Samba's default is read only = yes
	s.Browseable = b(fBrowseable, true)
	s.GuestOK = b(fGuestOK, false)
	s.ValidUsers = str(fValidUsers)
	s.WriteList = str(fWriteList)
	s.CreateMask = str(fCreateMask)
	s.DirectoryMask = str(fDirMask)
	s.ForceUser = str(fForceUser)
	s.ForceGroup = str(fForceGroup)
	for _, p := range c.doc.Params(name) {
		if !isManaged(p.Key) {
			s.Extra = append(s.Extra, p)
		}
	}
	return s, true
}

// get returns the value of a field, looking at the canonical key and its
// synonyms. The last one in the file wins, as in Samba. inverted reports
// that the value came from an opposite-meaning synonym (e.g. "writeable").
func (c *Config) get(section string, f field) (val string, inverted bool) {
	params := c.doc.Params(section)
	for _, p := range params {
		nk := dialect.NormalizeKey(p.Key)
		for _, k := range slices.Concat([]string{f.key}, f.synonyms) {
			if dialect.NormalizeKey(k) == nk {
				val, inverted = p.Value, false
			}
		}
		for _, k := range f.inverted {
			if dialect.NormalizeKey(k) == nk {
				val, inverted = p.Value, true
			}
		}
	}
	return val, inverted
}

// PutShare creates or updates a share. oldName is the share's current name
// ("" for a new share); if it differs from s.Name the section is renamed.
// Parameters sharemaster does not manage are replaced by s.Extra.
func (c *Config) PutShare(oldName string, s Share) error {
	if IsSystemSection(s.Name) || (oldName != "" && IsSystemSection(oldName)) {
		return fmt.Errorf("[%s] is a system section and cannot be edited", s.Name)
	}
	if oldName == "" {
		if c.doc.HasSection(s.Name) {
			return fmt.Errorf("a share named %q already exists", s.Name)
		}
		c.doc.AddSection(s.Name)
	} else {
		if !c.doc.HasSection(oldName) {
			return fmt.Errorf("share %q not found", oldName)
		}
		if !strings.EqualFold(oldName, s.Name) && c.doc.HasSection(s.Name) {
			return fmt.Errorf("a share named %q already exists", s.Name)
		}
		c.doc.RenameSection(oldName, s.Name)
	}

	name := s.Name
	c.setField(name, fPath, s.Path)
	c.setField(name, fComment, s.Comment)
	c.setField(name, fReadOnly, FormatBool(s.ReadOnly))
	c.setField(name, fBrowseable, FormatBool(s.Browseable))
	c.setField(name, fGuestOK, FormatBool(s.GuestOK))
	c.setField(name, fValidUsers, s.ValidUsers)
	c.setField(name, fWriteList, s.WriteList)
	c.setField(name, fCreateMask, s.CreateMask)
	c.setField(name, fDirMask, s.DirectoryMask)
	c.setField(name, fForceUser, s.ForceUser)
	c.setField(name, fForceGroup, s.ForceGroup)

	keep := map[string]bool{}
	for _, p := range s.Extra {
		if isManaged(p.Key) {
			return fmt.Errorf("%q must be set with its own field, not as an extra parameter", p.Key)
		}
		keep[dialect.NormalizeKey(p.Key)] = true
	}
	for _, p := range c.doc.Params(name) {
		if !isManaged(p.Key) && !keep[dialect.NormalizeKey(p.Key)] {
			c.doc.Unset(name, p.Key)
		}
	}
	for _, p := range s.Extra {
		c.doc.Set(name, p.Key, p.Value)
	}
	return nil
}

// setField writes the canonical key and removes synonyms. An empty value
// removes the parameter entirely.
func (c *Config) setField(section string, f field, value string) {
	// Drop synonyms (e.g. "writeable", "public") so only the canonical key
	// remains and there is no ambiguity about which one wins.
	for _, p := range c.doc.Params(section) {
		nk := dialect.NormalizeKey(p.Key)
		if nk != dialect.NormalizeKey(f.key) && slices.ContainsFunc(f.allKeys(), func(k string) bool {
			return dialect.NormalizeKey(k) == nk
		}) {
			c.doc.Unset(section, p.Key)
		}
	}
	if value == "" {
		c.doc.Unset(section, f.key)
		return
	}
	c.doc.Set(section, f.key, value)
}

// DeleteShare removes a share section.
func (c *Config) DeleteShare(name string) error {
	if IsSystemSection(name) {
		return fmt.Errorf("[%s] is a system section and cannot be deleted", name)
	}
	if !c.doc.HasSection(name) {
		return fmt.Errorf("share %q not found", name)
	}
	c.doc.RemoveSection(name)
	return nil
}

// ParseBool parses a Samba boolean. ok is false for anything else.
func ParseBool(s string) (val, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true", "1", "on":
		return true, true
	case "no", "false", "0", "off":
		return false, true
	}
	return false, false
}

// FormatBool writes a boolean the way the stock smb.conf does.
func FormatBool(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// CheckShareName reports why name cannot be used as a share name, or nil.
// Windows limits share names to 80 characters and forbids these characters.
func CheckShareName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("share name is required")
	case strings.TrimSpace(name) != name:
		return fmt.Errorf("share name must not start or end with a space")
	case len([]rune(name)) > 80:
		return fmt.Errorf("share name must be at most 80 characters")
	case strings.ContainsAny(name, `[]\/:*?"<>|;,=+%`):
		return fmt.Errorf(`share name must not contain any of [ ] \ / : * ? " < > | ; , = + %%`)
	case IsSystemSection(name):
		return fmt.Errorf("%q is reserved by Samba", name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("share name contains a control character")
		}
	}
	return nil
}
