// Package exports reads and edits /etc/exports (see exports(5)). Lines it does
// not change, including comments, are kept byte for byte.
package exports

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// DefaultPath is the live exports file.
const DefaultPath = "/etc/exports"

// Client is one host specification with its options, e.g.
// 192.168.1.0/24(rw,sync).
type Client struct {
	Host    string
	Options []string
}

// Export is one line of /etc/exports.
type Export struct {
	Path string
	// DefaultOptions come from a "-opt,opt" token after the path and apply to
	// every client on the line. Rarely used; kept so hand-written lines
	// survive editing.
	DefaultOptions []string
	Clients        []Client
}

type line struct {
	raw    string
	export *Export // nil for comments, blank and unparseable lines
	err    error   // why a non-comment line could not be parsed
}

// File is a parsed exports file.
type File struct {
	lines        []*line
	finalNewline bool
}

// Load reads and parses a file. A missing file is treated as empty.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Parse(""), nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(string(data)), nil
}

// Parse parses exports content. It never fails; problem lines are kept and
// reported by Problems.
func Parse(text string) *File {
	f := &File{finalNewline: strings.HasSuffix(text, "\n")}
	text = strings.TrimSuffix(text, "\n")
	if text == "" && !f.finalNewline {
		return f
	}
	phys := strings.Split(text, "\n")
	for i := 0; i < len(phys); i++ {
		raw := phys[i]
		for isContinued(raw) && i+1 < len(phys) {
			i++
			raw += "\n" + phys[i]
		}
		l := &line{raw: raw}
		t := strings.TrimSpace(raw)
		if t != "" && !strings.HasPrefix(t, "#") {
			l.export, l.err = parseExport(raw)
		}
		f.lines = append(f.lines, l)
	}
	return f
}

func isContinued(s string) bool {
	t := strings.TrimRight(s, " \t\r")
	return strings.HasSuffix(t, "\\") && !strings.HasPrefix(strings.TrimSpace(t), "#")
}

// parseExport parses one logical line.
func parseExport(raw string) (*Export, error) {
	// Join continuation lines.
	raw = strings.ReplaceAll(raw, "\\\n", " ")
	raw = strings.TrimSpace(strings.TrimRight(raw, "\r"))

	path, rest, err := splitPath(raw)
	if err != nil {
		return nil, err
	}
	e := &Export{Path: path}
	toks := strings.Fields(rest)
	for i, tok := range toks {
		if i == 0 && strings.HasPrefix(tok, "-") {
			e.DefaultOptions = splitOpts(tok[1:])
			continue
		}
		if strings.HasPrefix(tok, "(") {
			// "host (opts)" with a space means the options apply to the
			// whole world, a well-known exports(5) trap. Refuse to guess.
			return nil, fmt.Errorf("options %s are separated from their host by a space; "+
				"exports(5) then applies them to everyone", tok)
		}
		host, opts, hasOpts := strings.Cut(tok, "(")
		c := Client{Host: host}
		if hasOpts {
			if !strings.HasSuffix(opts, ")") {
				return nil, fmt.Errorf("unclosed '(' in %q", tok)
			}
			c.Options = splitOpts(strings.TrimSuffix(opts, ")"))
		}
		e.Clients = append(e.Clients, c)
	}
	return e, nil
}

// splitPath returns the (unescaped) export path and the rest of the line.
// Paths may be double-quoted, and may use \ooo octal escapes such as \040.
func splitPath(s string) (path, rest string, err error) {
	if strings.HasPrefix(s, `"`) {
		end := strings.Index(s[1:], `"`)
		if end < 0 {
			return "", "", fmt.Errorf("unterminated quote in path")
		}
		return unescapeOctal(s[1 : end+1]), s[end+2:], nil
	}
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return unescapeOctal(s[:i]), s[i:], nil
	}
	return unescapeOctal(s), "", nil
}

func unescapeOctal(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func splitOpts(s string) []string {
	var out []string
	for _, o := range strings.Split(s, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// String renders the file.
func (f *File) String() string {
	var b strings.Builder
	for i, l := range f.lines {
		b.WriteString(l.raw)
		if i < len(f.lines)-1 || f.finalNewline {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Exports returns every parsed export line in file order.
func (f *File) Exports() []Export {
	var out []Export
	for _, l := range f.lines {
		if l.export != nil {
			out = append(out, *l.export)
		}
	}
	return out
}

// Problem is a line that could not be parsed.
type Problem struct {
	Line int // 1-based physical line number
	Text string
	Err  error
}

// Problems lists lines that could not be parsed. They are left untouched.
func (f *File) Problems() []Problem {
	var out []Problem
	n := 1
	for _, l := range f.lines {
		if l.err != nil {
			out = append(out, Problem{Line: n, Text: l.raw, Err: l.err})
		}
		n += strings.Count(l.raw, "\n") + 1
	}
	return out
}

func (f *File) find(path string) int {
	for i, l := range f.lines {
		if l.export != nil && l.export.Path == path {
			return i
		}
	}
	return -1
}

// Get returns the export for path.
func (f *File) Get(path string) (Export, bool) {
	if i := f.find(path); i >= 0 {
		return *f.lines[i].export, true
	}
	return Export{}, false
}

// Put creates or replaces an export. oldPath is the export's current path (""
// for a new export). The line is rewritten in place, so it keeps its position.
func (f *File) Put(oldPath string, e Export) error {
	if oldPath != e.Path && f.find(e.Path) >= 0 {
		return fmt.Errorf("%s is already exported", e.Path)
	}
	l := &line{raw: Format(e), export: &e}
	if oldPath == "" {
		f.lines = append(f.lines, l)
		f.finalNewline = true
		return nil
	}
	i := f.find(oldPath)
	if i < 0 {
		return fmt.Errorf("%s is not exported", oldPath)
	}
	f.lines[i] = l
	return nil
}

// Delete removes the export for path.
func (f *File) Delete(path string) error {
	i := f.find(path)
	if i < 0 {
		return fmt.Errorf("%s is not exported", path)
	}
	f.lines = append(f.lines[:i], f.lines[i+1:]...)
	return nil
}

// Format renders an export as one exports(5) line.
func Format(e Export) string {
	var b strings.Builder
	b.WriteString(quotePath(e.Path))
	if len(e.DefaultOptions) > 0 {
		b.WriteString(" -" + strings.Join(e.DefaultOptions, ","))
	}
	for _, c := range e.Clients {
		b.WriteString(" " + c.Host)
		if len(c.Options) > 0 {
			b.WriteString("(" + strings.Join(c.Options, ",") + ")")
		}
	}
	return b.String()
}

func quotePath(p string) string {
	if strings.ContainsAny(p, " \t\"\\") {
		var b strings.Builder
		for i := 0; i < len(p); i++ {
			switch c := p[i]; c {
			case ' ', '\t', '"', '\\':
				fmt.Fprintf(&b, "\\%03o", c)
			default:
				b.WriteByte(c)
			}
		}
		return b.String()
	}
	return p
}
