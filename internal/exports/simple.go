package exports

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Squash is how client user IDs are mapped on the server.
type Squash int

const (
	SquashRoot Squash = iota // root_squash: client root becomes nobody (default)
	SquashNone               // no_root_squash: client root stays root
	SquashAll                // all_squash: every client user becomes nobody (or anonuid)
)

// Simple is an export in the shape of the NFS form: one set of options shared
// by every client.
type Simple struct {
	Path     string
	Clients  []string
	ReadOnly bool
	Async    bool
	Squash   Squash
	AnonUID  string
	AnonGID  string
	Other    []string // every other option, in order
}

// ToSimple converts an export for the form. ok is false when clients have
// different options; such exports are view-only in sharemaster.
func ToSimple(e Export) (Simple, bool) {
	s := Simple{Path: e.Path, ReadOnly: true} // exports(5): ro is the default
	var opts []string
	for i, c := range e.Clients {
		eff := slices.Concat(e.DefaultOptions, c.Options)
		if i == 0 {
			opts = eff
		} else if strings.Join(eff, ",") != strings.Join(opts, ",") {
			return Simple{}, false
		}
		s.Clients = append(s.Clients, c.Host)
	}
	if len(e.Clients) == 0 {
		opts = e.DefaultOptions
	}
	// Later options override earlier ones, as in exportfs.
	for _, o := range opts {
		name, val, _ := strings.Cut(o, "=")
		switch name {
		case "ro":
			s.ReadOnly = true
		case "rw":
			s.ReadOnly = false
		case "sync":
			s.Async = false
		case "async":
			s.Async = true
		case "root_squash":
			if s.Squash != SquashAll {
				s.Squash = SquashRoot
			}
		case "no_root_squash":
			if s.Squash != SquashAll {
				s.Squash = SquashNone
			}
		case "all_squash":
			s.Squash = SquashAll
		case "no_all_squash":
			if s.Squash == SquashAll {
				s.Squash = SquashRoot
			}
		case "anonuid":
			s.AnonUID = val
		case "anongid":
			s.AnonGID = val
		default:
			s.Other = append(s.Other, o)
		}
	}
	return s, true
}

// Options returns the option list for s, in a fixed order.
func (s Simple) Options() []string {
	opts := []string{"rw"}
	if s.ReadOnly {
		opts[0] = "ro"
	}
	if s.Async {
		opts = append(opts, "async")
	} else {
		opts = append(opts, "sync")
	}
	switch s.Squash {
	case SquashNone:
		opts = append(opts, "no_root_squash")
	case SquashAll:
		opts = append(opts, "all_squash")
	default:
		opts = append(opts, "root_squash")
	}
	if s.AnonUID != "" {
		opts = append(opts, "anonuid="+s.AnonUID)
	}
	if s.AnonGID != "" {
		opts = append(opts, "anongid="+s.AnonGID)
	}
	return append(opts, s.Other...)
}

// Export converts the form back to an export line.
func (s Simple) Export() Export {
	e := Export{Path: s.Path}
	opts := s.Options()
	for _, h := range s.Clients {
		e.Clients = append(e.Clients, Client{Host: h, Options: slices.Clone(opts)})
	}
	return e
}

// Sourced is an export from /etc/exports.d, with the file it came from.
type Sourced struct {
	Export
	Source string
}

// DefaultDir holds extra export files read by the NFS server.
const DefaultDir = "/etc/exports.d"

// LoadDir reads every *.exports file in dir. A missing dir is not an error.
func LoadDir(dir string) ([]Sourced, error) {
	files, err := filepath.Glob(filepath.Join(globEscape(dir), "*.exports"))
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	var out []Sourced
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for _, e := range Parse(string(data)).Exports() {
			out = append(out, Sourced{Export: e, Source: f})
		}
	}
	return out, nil
}

func globEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(s)
}
