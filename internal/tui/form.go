package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type fieldKind int

const (
	fkText fieldKind = iota
	fkToggle
	fkChoice
	fkChecks // several choices can be ticked
)

// field is one row of a form.
type field struct {
	key      string
	label    string
	kind     fieldKind
	input    textinput.Model
	on       bool
	choices  []string
	sel      int
	checked  []bool // fkChecks
	hint     string
	advanced bool
	when     func(f *form) bool // shown only when this returns true; nil means always
}

func newInput(value string) textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.SetValue(value)
	st := in.Styles()
	st.Cursor.Blink = false
	in.SetStyles(st)
	return in
}

func textField(key, label, value, hint string) *field {
	return &field{key: key, label: label, kind: fkText, input: newInput(value), hint: hint}
}

func toggleField(key, label string, on bool, hint string) *field {
	return &field{key: key, label: label, kind: fkToggle, on: on, hint: hint}
}

func choiceField(key, label string, choices []string, sel int, hint string) *field {
	return &field{key: key, label: label, kind: fkChoice, choices: choices, sel: sel, hint: hint}
}

// secretField is a text field that shows • instead of what is typed.
func secretField(key, label, hint string) *field {
	fl := textField(key, label, "", hint)
	fl.input.EchoMode = textinput.EchoPassword
	fl.input.EchoCharacter = '•'
	return fl
}

// checksField lets the user tick any of choices (←→ move, Space ticks).
func checksField(key, label string, choices []string, hint string) *field {
	return &field{key: key, label: label, kind: fkChecks, choices: choices, checked: make([]bool, len(choices)), hint: hint}
}

// ticked returns the ticked choices of a checks field.
func (f *field) ticked() []string {
	var out []string
	for i, c := range f.choices {
		if f.checked[i] {
			out = append(out, c)
		}
	}
	return out
}

func (f *field) adv() *field { f.advanced = true; return f }

// showIf makes the field visible only while cond holds.
func (f *field) showIf(cond func(*form) bool) *field { f.when = cond; return f }

func (f *field) value() string {
	switch f.kind {
	case fkToggle:
		if f.on {
			return "yes"
		}
		return "no"
	case fkChoice:
		return f.choices[f.sel]
	case fkChecks:
		return strings.Join(f.ticked(), ",")
	}
	return f.input.Value()
}

// form is a list of fields followed by a row of buttons.
//
// Keys: ↑/↓ or Tab/Shift+Tab move between rows, ←/→ change a toggle or
// choice (or move between buttons), Space toggles, Enter activates a button
// (or moves to the next row), typing edits text fields.
type form struct {
	title    string
	note     string // shown under the title
	fields   []*field
	buttons  []string
	actions  []string // parallel to buttons; returned when activated
	focus    int      // index into rows(); len(visible fields) = buttons row
	btn      int
	advanced bool // show advanced fields
	errs     []string
	initial  map[string]string
}

func newForm(title string, fields ...*field) *form {
	f := &form{title: title, fields: fields}
	f.initial = f.values()
	f.refocus()
	return f
}

func (f *form) button(label, action string) *form {
	f.buttons = append(f.buttons, label)
	f.actions = append(f.actions, action)
	return f
}

func (f *form) visible() []*field {
	var out []*field
	for _, fl := range f.fields {
		if (!fl.advanced || f.advanced) && (fl.when == nil || fl.when(f)) {
			out = append(out, fl)
		}
	}
	return out
}

func (f *form) onButtons() bool { return f.focus >= len(f.visible()) }

func (f *form) current() *field {
	vis := f.visible()
	if f.focus < len(vis) {
		return vis[f.focus]
	}
	return nil
}

func (f *form) get(key string) *field {
	for _, fl := range f.fields {
		if fl.key == key {
			return fl
		}
	}
	panic("form: no field " + key)
}

func (f *form) text(key string) string { return strings.TrimSpace(f.get(key).input.Value()) }
func (f *form) toggle(key string) bool { return f.get(key).on }
func (f *form) choice(key string) int  { return f.get(key).sel }

func (f *form) setText(key, v string) { f.get(key).input.SetValue(v) }
func (f *form) setToggle(key string, v bool) {
	f.get(key).on = v
}
func (f *form) setChoice(key string, v int) { f.get(key).sel = v }

func (f *form) values() map[string]string {
	out := map[string]string{}
	for _, fl := range f.fields {
		out[fl.key] = fl.value()
	}
	return out
}

func (f *form) dirty() bool {
	for k, v := range f.values() {
		if f.initial[k] != v {
			return true
		}
	}
	return false
}

// setAdvanced shows or hides advanced fields, keeping focus sensible.
func (f *form) setAdvanced(on bool) {
	cur := f.current()
	f.advanced = on
	f.focus = len(f.visible()) // buttons row
	if cur != nil {
		for i, fl := range f.visible() {
			if fl == cur {
				f.focus = i
			}
		}
	}
	f.refocus()
}

// focusField moves focus to the field with key, showing advanced fields if
// needed.
func (f *form) focusField(key string) {
	if fl := f.get(key); fl.advanced && !f.advanced {
		f.advanced = true
	}
	for i, fl := range f.visible() {
		if fl.key == key {
			f.focus = i
		}
	}
	f.refocus()
}

func (f *form) refocus() {
	for _, fl := range f.fields {
		fl.input.Blur()
	}
	if c := f.current(); c != nil && c.kind == fkText {
		c.input.Focus()
		c.input.CursorEnd()
	}
}

func (f *form) move(delta int) {
	n := len(f.visible()) + 1
	f.focus = (f.focus + delta + n) % n
	f.refocus()
}

// update handles a key and returns the action of an activated button, if any.
func (f *form) update(msg tea.KeyPressMsg) (action string, cmd tea.Cmd) {
	key := msg.String()
	switch key {
	case "up", "shift+tab":
		f.move(-1)
		return "", nil
	case "down", "tab":
		f.move(1)
		return "", nil
	}

	if f.onButtons() {
		switch key {
		case "left":
			f.btn = (f.btn + len(f.buttons) - 1) % len(f.buttons)
		case "right":
			f.btn = (f.btn + 1) % len(f.buttons)
		case "enter", "space":
			return f.actions[f.btn], nil
		}
		return "", nil
	}

	c := f.current()
	if key == "enter" {
		f.move(1)
		return "", nil
	}
	switch c.kind {
	case fkToggle:
		if key == "left" || key == "right" || key == "space" {
			c.on = !c.on
		}
	case fkChoice:
		switch key {
		case "left":
			c.sel = (c.sel + len(c.choices) - 1) % len(c.choices)
		case "right", "space":
			c.sel = (c.sel + 1) % len(c.choices)
		}
	case fkChecks:
		switch key {
		case "left":
			c.sel = max(0, c.sel-1)
		case "right":
			c.sel = min(len(c.choices)-1, c.sel+1)
		case "space":
			if len(c.choices) > 0 {
				c.checked[c.sel] = !c.checked[c.sel]
			}
		}
	case fkText:
		c.input, cmd = c.input.Update(msg)
	}
	return "", cmd
}

const labelWidth = 18

func (f *form) render(w, h int) string {
	var lines []string
	add := func(s ...string) { lines = append(lines, s...) }

	add(styleTitle.Render(f.title))
	if f.note != "" {
		add(wrap(styleFaint.Render(f.note), w)...)
	}
	for _, e := range f.errs {
		add(wrap(styleError.Render("! "+e), w)...)
	}
	add("")

	focusLine := 0
	inputW := max(10, w-labelWidth-2)
	shownAdvancedHeader := false
	for i, fl := range f.visible() {
		if fl.advanced && !shownAdvancedHeader {
			add("", styleFaint.Render("── Advanced "+strings.Repeat("─", max(0, w-12))))
			shownAdvancedHeader = true
		}
		focused := i == f.focus
		label := padRight(fl.label, labelWidth-2)
		if focused {
			label = styleFocused.Render(label)
			focusLine = len(lines)
		}
		var val string
		switch fl.kind {
		case fkText:
			fl.input.SetWidth(inputW)
			val = fl.input.View()
			if !focused && fl.input.Value() == "" {
				val = styleFaint.Render("(empty)")
			}
		case fkToggle:
			if fl.on {
				val = "[x] yes"
			} else {
				val = "[ ] no"
			}
		case fkChoice:
			val = "‹ " + fl.choices[fl.sel] + " ›"
		case fkChecks:
			var items []string
			for j, c := range fl.choices {
				box := "[ ] "
				if fl.checked[j] {
					box = "[x] "
				}
				item := box + c
				if focused && j == fl.sel {
					item = styleFocused.Render(item)
				}
				items = append(items, item)
			}
			if len(items) == 0 {
				items = []string{styleFaint.Render("(none)")}
			}
			// Pack whole items into rows under the value column.
			rows := []string{""}
			for _, it := range items {
				last := &rows[len(rows)-1]
				switch {
				case *last == "":
					*last = it
				case lipgloss.Width(*last)+2+lipgloss.Width(it) <= max(10, w-labelWidth):
					*last += "  " + it
				default:
					rows = append(rows, it)
				}
			}
			add(label + "  " + rows[0])
			for _, r := range rows[1:] {
				add(spaces(labelWidth) + r)
			}
			if focused && fl.hint != "" {
				for _, hl := range wrap(fl.hint, w-labelWidth) {
					add(spaces(labelWidth) + styleFaint.Render(hl))
				}
			}
			continue
		}
		add(label + "  " + val)
		if focused && fl.hint != "" {
			for _, hl := range wrap(fl.hint, w-labelWidth) {
				add(spaces(labelWidth) + styleFaint.Render(hl))
			}
		}
	}

	add("")
	if f.onButtons() {
		focusLine = len(lines)
	}
	labels := append([]string(nil), f.buttons...)
	for i, a := range f.actions {
		if a == "advanced" && f.advanced {
			labels[i] = "Hide advanced"
		} else if a == "advanced" {
			labels[i] = "Show advanced"
		}
	}
	add(buttonRow(labels, f.btn, f.onButtons(), w)...)

	return window(lines, focusLine, h)
}

// buttonRow renders buttons, wrapping to more lines when narrow.
func buttonRow(labels []string, sel int, focused bool, w int) []string {
	var out []string
	line, lineW := "", 0
	for i, l := range labels {
		b := "[ " + l + " ]"
		switch {
		case i == sel && focused:
			b = styleFocused.Render(b)
		case i == sel:
			b = styleTitle.Render(b)
		}
		bw := lipgloss.Width(b) + 1
		if lineW > 0 && lineW+bw > w {
			out = append(out, line)
			line, lineW = "", 0
		}
		line += b + " "
		lineW += bw
	}
	return append(out, line)
}

// window returns at most h lines of lines, scrolled so that line focus is
// visible.
func window(lines []string, focus, h int) string {
	if h <= 0 {
		return ""
	}
	if len(lines) <= h {
		return strings.Join(lines, "\n")
	}
	start := 0
	if focus >= h {
		start = focus - h + 1
	}
	start = min(start, len(lines)-h)
	return strings.Join(lines[start:start+h], "\n")
}

// wrap breaks s into lines of at most w cells.
func wrap(s string, w int) []string {
	if w <= 0 {
		return []string{s}
	}
	return strings.Split(lipgloss.NewStyle().Width(w).Render(s), "\n")
}

func padRight(s string, w int) string {
	if pad := w - lipgloss.Width(s); pad > 0 {
		return s + spaces(pad)
	}
	return s
}
