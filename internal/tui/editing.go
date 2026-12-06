package tui

import (
	"fmt"
	"os/user"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/defaults"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

type formKind int

const (
	formExport formKind = iota
	formShare
	formVersions
	formFolder
)

// formCtx says what the open form edits.
type formCtx struct {
	kind   formKind
	oldKey string // original path or share name; "" for new
}

// pendingSave is a validated edit waiting for the folder step.
type pendingSave struct {
	summary    string
	path       string
	edit       func(*changes.Configs) error
	folderHint string
}

// formStack lets the folder step sit on top of the share form, so "Back"
// returns to the share form unchanged.
type formFrame struct {
	form *form
	ctx  formCtx
}

func (m *Model) openForm(f *form, ctx formCtx) {
	m.form, m.formCtx = f, ctx
	m.page = pageForm
}

func (m *Model) closeForm() {
	if n := len(m.formStack); n > 0 {
		top := m.formStack[n-1]
		m.formStack = m.formStack[:n-1]
		m.form, m.formCtx = top.form, top.ctx
		return
	}
	m.form = nil
	m.page = pageMain
	m.focus = areaContent
}

// closeAllForms leaves the form page entirely.
func (m *Model) closeAllForms() {
	m.formStack = nil
	m.closeForm()
}

func (m *Model) formKey(msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() == "esc" {
		m.cancelForm()
		return nil
	}
	action, cmd := m.form.update(msg)
	switch {
	case action == "":
		return cmd
	case action == "cancel":
		m.cancelForm()
	case action == "advanced":
		m.form.setAdvanced(!m.form.advanced)
	case strings.HasPrefix(action, "preset:"):
		p := defaults.Preset(strings.TrimPrefix(action, "preset:"))
		if m.formCtx.kind == formExport {
			m.exportPreset(p)
		} else {
			m.sharePreset(p)
		}
	case action == "save":
		switch m.formCtx.kind {
		case formExport:
			return m.saveExport()
		case formShare:
			return m.saveShare()
		case formVersions:
			return m.saveVersions()
		case formFolder:
			return m.saveFolder()
		}
	}
	return cmd
}

func (m *Model) cancelForm() {
	if m.formCtx.kind != formFolder && m.form.dirty() {
		m.modal = newConfirm("Discard changes?", "The changes in this form have not been saved.",
			"Discard", "Keep editing",
			func(m *Model) tea.Cmd { m.closeAllForms(); return nil })
		return
	}
	m.closeForm()
}

// queue adds a change and refreshes the screens.
func (m *Model) queue(c changes.Change) {
	m.q.Add(c)
	m.reload()
	m.flash = "Queued: " + c.Summary + ". Use Apply to make it live."
}

// continueSave runs after validation (and any extra confirmation): it asks
// about creating the folder if it does not exist, then queues the change.
func (m *Model) continueSave(ps *pendingSave) {
	if m.env.PathExists != nil && !m.env.PathExists(ps.path) && !m.folderQueued(ps.path) {
		m.openFolderForm(ps)
		return
	}
	m.commitSave(ps, nil)
}

func (m *Model) commitSave(ps *pendingSave, mk *sysops.MakeDir) {
	c := changes.Change{Summary: ps.summary, Edit: ps.edit}
	if mk != nil {
		c.Actions = append(c.Actions, *mk)
	}
	m.closeAllForms()
	m.queue(c)
}

func (m *Model) openFolderForm(ps *pendingSave) {
	m.formStack = append(m.formStack, formFrame{form: m.form, ctx: m.formCtx})
	f := newForm("Create folder?",
		textField("owner", "Owner", "", "Linux user that owns the folder. Empty means root."),
		textField("group", "Group", "", "Linux group of the folder. Empty means root's group."),
		textField("mode", "Mode", defaults.FolderMode, "Octal permissions, e.g. 2775: owner and group can write, others can read; new files keep the folder's group."),
	).button("Create at Apply", "save").button("Back", "cancel")
	f.note = ps.path + " does not exist. sharemaster can create it when you apply. " + ps.folderHint
	m.pendingFolder = ps
	m.openForm(f, formCtx{kind: formFolder})
}

func (m *Model) saveFolder() tea.Cmd {
	f := m.form
	mk := sysops.MakeDir{Path: m.pendingFolder.path, Owner: f.text("owner"), Group: f.text("group"), Mode: f.text("mode")}
	var errs []string
	if err := mk.Check(); err != nil {
		errs = append(errs, err.Error())
	}
	if mk.Owner != "" && !m.userKnown(mk.Owner) {
		errs = append(errs, fmt.Sprintf("no Linux user named %q", mk.Owner))
	}
	if mk.Group != "" {
		if _, err := user.LookupGroup(mk.Group); err != nil {
			errs = append(errs, fmt.Sprintf("no Linux group named %q", mk.Group))
		}
	}
	if len(errs) > 0 {
		f.errs = errs
		return nil
	}
	m.commitSave(m.pendingFolder, &mk)
	m.pendingFolder = nil
	return nil
}

// userKnown reports whether a Linux user exists or is about to be created by
// a pending change.
func (m *Model) userKnown(name string) bool {
	if _, err := user.Lookup(name); err == nil {
		return true
	}
	for _, c := range m.q.Items() {
		for _, a := range c.Actions {
			if cu, ok := a.(sysops.CreateUser); ok && cu.Name == name {
				return true
			}
		}
	}
	return false
}

// offerPreset asks before overwriting form fields with a preset.
func (m *Model) offerPreset(p defaults.Preset, changesText string, apply func()) {
	name := string(p)
	for _, info := range defaults.Presets {
		if info.ID == p {
			name = info.Name
		}
	}
	if changesText == "" {
		m.flash = "The form already matches the " + name + " preset"
		return
	}
	m.modal = newConfirm("Use the "+name+" preset?",
		"These fields will change (nothing is saved until you press Save):\n\n"+changesText,
		"Use preset", "Cancel",
		func(m *Model) tea.Cmd { apply(); return nil })
}

// describeChanges renders [label, from, to] triples.
func describeChanges(d [][3]string) string {
	var b strings.Builder
	for _, c := range d {
		from, to := c[1], c[2]
		if from == "" {
			from = "(empty)"
		}
		if to == "" {
			to = "(empty)"
		}
		fmt.Fprintf(&b, "%s: %s → %s\n", c[0], from, to)
	}
	return strings.TrimRight(b.String(), "\n")
}
