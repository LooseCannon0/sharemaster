// Package ini reads and edits INI-style config files (smb.conf, nfs.conf)
// without disturbing anything it was not asked to change: comments, blank
// lines, ordering, indentation and unrecognized lines are kept byte for byte.
package ini

import (
	"strings"
)

// Dialect describes the small differences between INI flavours.
type Dialect struct {
	// NormalizeKey maps a key to the form used for comparisons.
	NormalizeKey func(string) string
	// NormalizeSection maps a section name to the form used for comparisons.
	NormalizeSection func(string) string
	// Separator is placed between key and value on lines this package writes.
	Separator string
	// Indent prefixes parameter lines this package writes, when there is no
	// existing parameter in the section to copy indentation from.
	Indent string
	// Continuation enables "\" at end of line to continue a value.
	Continuation bool
}

type kind int

const (
	kindBlank kind = iota
	kindComment
	kindSection
	kindParam
	kindOther
)

// line is one logical line. raw may span several physical lines when a value
// is continued with a trailing backslash.
type line struct {
	raw  string
	kind kind
	name string // section name, for kindSection
	key  string // as written, for kindParam
	val  string // trimmed value with continuations joined, for kindParam
}

// Param is a key/value pair as written in the file.
type Param struct {
	Key   string
	Value string
}

// Doc is a parsed config file.
type Doc struct {
	d            Dialect
	lines        []*line
	finalNewline bool
}

// Parse parses text. It never fails: lines it cannot interpret are kept as is.
func Parse(text string, d Dialect) *Doc {
	if d.NormalizeKey == nil {
		d.NormalizeKey = func(s string) string { return s }
	}
	if d.NormalizeSection == nil {
		d.NormalizeSection = func(s string) string { return s }
	}
	doc := &Doc{d: d, finalNewline: strings.HasSuffix(text, "\n")}
	text = strings.TrimSuffix(text, "\n")
	if text == "" && !doc.finalNewline {
		return doc
	}
	phys := strings.Split(text, "\n")
	for i := 0; i < len(phys); i++ {
		raw := phys[i]
		// Join continued lines into one logical line.
		for d.Continuation && endsWithBackslash(raw) && !isComment(raw) && i+1 < len(phys) {
			i++
			raw += "\n" + phys[i]
		}
		doc.lines = append(doc.lines, classify(raw))
	}
	return doc
}

func endsWithBackslash(s string) bool {
	return strings.HasSuffix(strings.TrimRight(s, " \t\r"), "\\")
}

func isComment(s string) bool {
	t := strings.TrimLeft(s, " \t")
	return strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";")
}

func classify(raw string) *line {
	l := &line{raw: raw}
	t := strings.TrimSpace(raw)
	switch {
	case t == "":
		l.kind = kindBlank
	case isComment(raw):
		l.kind = kindComment
	case strings.HasPrefix(t, "["):
		end := strings.Index(t, "]")
		if end < 0 {
			l.kind = kindOther
			return l
		}
		l.kind = kindSection
		l.name = strings.TrimSpace(t[1:end])
	case strings.Contains(t, "="):
		k, v, _ := strings.Cut(t, "=")
		l.kind = kindParam
		l.key = strings.TrimSpace(k)
		l.val = joinContinuation(v)
	default:
		l.kind = kindOther
	}
	return l
}

// joinContinuation turns "a \\\n   b" into "a b".
func joinContinuation(v string) string {
	parts := strings.Split(v, "\n")
	for i, p := range parts {
		p = strings.TrimSpace(strings.TrimRight(p, "\r"))
		if i < len(parts)-1 {
			p = strings.TrimSpace(strings.TrimSuffix(p, "\\"))
		}
		parts[i] = p
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// String renders the document.
func (doc *Doc) String() string {
	var b strings.Builder
	for i, l := range doc.lines {
		b.WriteString(l.raw)
		if i < len(doc.lines)-1 || doc.finalNewline {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Sections returns section names in file order, as written.
func (doc *Doc) Sections() []string {
	var out []string
	for _, l := range doc.lines {
		if l.kind == kindSection {
			out = append(out, l.name)
		}
	}
	return out
}

// HasSection reports whether a section exists.
func (doc *Doc) HasSection(name string) bool {
	start, _ := doc.sectionRange(name)
	return start >= 0
}

// sectionRange returns the index of the first section header matching name
// and the index just past its last line (the next header or end of file).
// start is -1 if the section does not exist.
func (doc *Doc) sectionRange(name string) (start, end int) {
	want := doc.d.NormalizeSection(name)
	start = -1
	for i, l := range doc.lines {
		if l.kind != kindSection {
			continue
		}
		if start >= 0 {
			return start, i
		}
		if doc.d.NormalizeSection(l.name) == want {
			start = i
		}
	}
	if start < 0 {
		return -1, -1
	}
	return start, len(doc.lines)
}

func (doc *Doc) keyIs(l *line, key string) bool {
	return l.kind == kindParam && doc.d.NormalizeKey(l.key) == doc.d.NormalizeKey(key)
}

// Params returns the parameters of a section in file order.
func (doc *Doc) Params(section string) []Param {
	start, end := doc.sectionRange(section)
	if start < 0 {
		return nil
	}
	var out []Param
	for _, l := range doc.lines[start+1 : end] {
		if l.kind == kindParam {
			out = append(out, Param{Key: l.key, Value: l.val})
		}
	}
	return out
}

// Get returns the value of key in section. If the key appears more than once
// the last one wins, as in Samba.
func (doc *Doc) Get(section, key string) (string, bool) {
	start, end := doc.sectionRange(section)
	if start < 0 {
		return "", false
	}
	val, found := "", false
	for _, l := range doc.lines[start+1 : end] {
		if doc.keyIs(l, key) {
			val, found = l.val, true
		}
	}
	return val, found
}

// Set sets key in section, creating the section if needed. An existing line
// is rewritten in place (keeping its indentation and spelling of the key);
// any duplicates are removed. A new key goes after a commented-out example of
// the same key if there is one, otherwise after the section's last parameter.
func (doc *Doc) Set(section, key, value string) {
	start, end := doc.sectionRange(section)
	if start < 0 {
		doc.AddSection(section)
		start, end = doc.sectionRange(section)
	}

	first := -1
	for i := end - 1; i > start; i-- {
		if !doc.keyIs(doc.lines[i], key) {
			continue
		}
		if first >= 0 {
			doc.remove(first)
		}
		first = i
	}
	if first >= 0 {
		l := doc.lines[first]
		indent := leadingSpace(l.raw)
		*l = *classify(indent + l.key + doc.d.Separator + value)
		return
	}

	at := doc.insertPoint(start, end, key)
	doc.insert(at, classify(doc.indentFor(start, end)+key+doc.d.Separator+value))
}

// insertPoint picks where a new key goes inside the section [start, end).
func (doc *Doc) insertPoint(start, end int, key string) int {
	want := doc.d.NormalizeKey(key)
	for i := end - 1; i > start; i-- {
		l := doc.lines[i]
		if l.kind != kindComment {
			continue
		}
		body := strings.TrimLeft(strings.TrimSpace(l.raw), "#;")
		if k, _, ok := strings.Cut(body, "="); ok && doc.d.NormalizeKey(strings.TrimSpace(k)) == want {
			return i + 1
		}
	}
	for i := end - 1; i > start; i-- {
		if doc.lines[i].kind == kindParam {
			return i + 1
		}
	}
	return start + 1
}

func (doc *Doc) indentFor(start, end int) string {
	for i := start + 1; i < end; i++ {
		if doc.lines[i].kind == kindParam {
			return leadingSpace(doc.lines[i].raw)
		}
	}
	return doc.d.Indent
}

// Unset removes every occurrence of key from section.
func (doc *Doc) Unset(section, key string) {
	start, end := doc.sectionRange(section)
	if start < 0 {
		return
	}
	for i := end - 1; i > start; i-- {
		if doc.keyIs(doc.lines[i], key) {
			doc.remove(i)
		}
	}
}

// AddSection appends an empty section at the end of the file, separated from
// what comes before by a blank line. It does nothing if the section exists.
func (doc *Doc) AddSection(name string) {
	if doc.HasSection(name) {
		return
	}
	if n := len(doc.lines); n > 0 && doc.lines[n-1].kind != kindBlank {
		doc.lines = append(doc.lines, classify(""))
	}
	doc.lines = append(doc.lines, classify("["+name+"]"))
	doc.finalNewline = true
}

// RemoveSection deletes a section's header and everything up to and including
// its last parameter. Comments and blank lines after the last parameter are
// kept, because they usually describe the next section.
func (doc *Doc) RemoveSection(name string) {
	start, end := doc.sectionRange(name)
	if start < 0 {
		return
	}
	last := start
	for i := start + 1; i < end; i++ {
		if doc.lines[i].kind == kindParam || doc.lines[i].kind == kindOther {
			last = i
		}
	}
	doc.lines = append(doc.lines[:start], doc.lines[last+1:]...)
	// Avoid leaving two blank lines where the section was.
	if start > 0 && start < len(doc.lines) &&
		doc.lines[start-1].kind == kindBlank && doc.lines[start].kind == kindBlank {
		doc.remove(start)
	}
}

// RenameSection changes a section header's name, keeping everything else.
func (doc *Doc) RenameSection(oldName, newName string) {
	start, _ := doc.sectionRange(oldName)
	if start < 0 {
		return
	}
	l := doc.lines[start]
	*l = *classify(leadingSpace(l.raw) + "[" + newName + "]")
}

func (doc *Doc) insert(at int, l *line) {
	doc.lines = append(doc.lines, nil)
	copy(doc.lines[at+1:], doc.lines[at:])
	doc.lines[at] = l
}

func (doc *Doc) remove(at int) {
	doc.lines = append(doc.lines[:at], doc.lines[at+1:]...)
}

func leadingSpace(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}
