package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/devdata"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// keyMsg builds the key press whose String() is s.
func keyMsg(s string) tea.KeyPressMsg {
	switch s {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	if r := []rune(s); len(r) == 1 {
		return tea.KeyPressMsg{Code: r[0], Text: s}
	}
	panic("keyMsg: " + s)
}

func TestKeyMsgStrings(t *testing.T) {
	for _, s := range []string{"tab", "shift+tab", "enter", "esc", "space", "up", "down", "left", "right",
		"pgup", "pgdown", "backspace", "ctrl+c", "q", "/"} {
		if got := keyMsg(s).String(); got != s {
			t.Errorf("keyMsg(%q).String() = %q", s, got)
		}
	}
}

// press sends keys and returns the last command.
func press(t *testing.T, m Model, keys ...string) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		var next tea.Model
		next, cmd = m.Update(keyMsg(k))
		m = next.(Model)
	}
	return m, cmd
}

// typeText types s into the focused field.
func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		k := string(r)
		if r == ' ' {
			k = "space"
		}
		m, _ = press(t, m, k)
	}
	return m
}

// run executes a command and feeds its message back, as Bubble Tea would.
func run(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	next, _ := m.Update(cmd())
	return next.(Model)
}

type harness struct {
	rec   *sysops.Recorder
	paths changes.Paths
}

// newApp starts the app on stock Ubuntu 24.04 files in a temp folder.
func newApp(t *testing.T, w, h int) (Model, *harness) {
	t.Helper()
	etc, err := devdata.Install(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hs := &harness{rec: &sysops.Recorder{}, paths: changes.PathsUnder(etc)}
	m := New(Env{
		DistroLabel: "Ubuntu 24.04",
		Version:     "test",
		Changes: changes.Env{Paths: hs.paths, Run: hs.rec,
			Now: func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local) }},
		PathExists: func(p string) bool { return !strings.HasPrefix(p, "/srv/new") },
	})
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model), hs
}

func screen(m Model) string { return ansi.Strip(m.render()) }

func TestTabNavigation(t *testing.T) {
	m, _ := newApp(t, 100, 30)
	m, _ = press(t, m, "right", "right")
	if m.tab != tabSambaShares {
		t.Fatalf("tab = %v, want Samba Shares", m.tab)
	}
	m, _ = press(t, m, "left", "left", "left")
	if m.tab != tabBackups {
		t.Fatalf("left should wrap to the last tab, got %v", m.tab)
	}
	m, _ = press(t, m, "enter")
	if m.focus != areaContent {
		t.Fatalf("enter should focus content, got %v", m.focus)
	}
	m, _ = press(t, m, "left")
	if m.tab != tabBackups {
		t.Fatalf("tab changed while content focused")
	}
	m, _ = press(t, m, "esc")
	if m.focus != areaTabs {
		t.Fatalf("esc should return to tabs, got %v", m.focus)
	}
}

func TestTypingDoesNothing(t *testing.T) {
	m, _ := newApp(t, 100, 30)
	m, _ = press(t, m, "right", "enter") // NFS list focused
	before := m
	m, cmd := press(t, m, "q", "n", "d", "a", "?")
	if cmd != nil || m.tab != before.tab || m.focus != before.focus || m.modal != nil || m.page != pageMain {
		t.Fatal("letter keys must not trigger actions")
	}
}

func TestFocusCycleAndEmptyApply(t *testing.T) {
	m, _ := newApp(t, 100, 30)
	for _, w := range []area{areaContent, areaApply, areaTabs} {
		m, _ = press(t, m, "tab")
		if m.focus != w {
			t.Fatalf("focus = %v, want %v", m.focus, w)
		}
	}
	m, _ = press(t, m, "shift+tab", "enter")
	if m.flash != "Nothing to apply" || m.page != pageMain {
		t.Fatalf("flash = %q page = %v", m.flash, m.page)
	}
}

func TestQuit(t *testing.T) {
	m, _ := newApp(t, 100, 30)
	m, cmd := press(t, m, "ctrl+c")
	if cmd == nil || !m.quit {
		t.Fatal("ctrl+c with nothing pending should quit")
	}

	m, _ = newApp(t, 100, 30)
	m.q.Add(changes.Change{Summary: "x"})
	m, cmd = press(t, m, "ctrl+c")
	if cmd != nil || m.modal == nil {
		t.Fatal("ctrl+c with pending changes should ask first")
	}
	m, _ = press(t, m, "enter") // default is "Keep editing"
	if m.modal != nil || m.quit {
		t.Fatal("default choice must not quit")
	}
	m, _ = press(t, m, "ctrl+c", "right", "enter")
	if !m.quit {
		t.Fatal("choosing quit should quit")
	}
	m, _ = newApp(t, 100, 30)
	m.q.Add(changes.Change{Summary: "x"})
	m, _ = press(t, m, "ctrl+c", "ctrl+c")
	if !m.quit {
		t.Fatal("second ctrl+c should quit")
	}
}

// openNFSForm goes to the NFS tab and presses "New export".
func openNFSForm(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = press(t, m, "right", "enter") // NFS tab, content
	m.nfs.btn = nfsBtnNew
	m, _ = press(t, m, "enter")
	if m.page != pageForm || m.formCtx.kind != formExport {
		t.Fatalf("form not open: page %v", m.page)
	}
	return m
}

func TestAddExportEndToEnd(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	m = openNFSForm(t, m)
	m = typeText(t, m, "/srv/new/media")
	m, _ = press(t, m, "down")
	m = typeText(t, m, "192.168.1.0/24")

	// Save: the folder does not exist, so the folder step opens.
	m.form.focus = len(m.form.visible())
	m.form.btn = 0
	m, _ = press(t, m, "enter")
	if m.formCtx.kind != formFolder {
		t.Fatalf("expected folder step, errs = %v", m.form.errs)
	}
	if !strings.Contains(screen(m), "/srv/new/media does not exist") {
		t.Fatal("folder note not shown")
	}
	m, _ = press(t, m, "down", "down") // to Mode (prefilled 2775)
	m.form.focus = len(m.form.visible())
	m, _ = press(t, m, "enter") // Create at Apply
	if m.page != pageMain || m.q.Len() != 1 {
		t.Fatalf("change not queued: page %v, pending %d", m.page, m.q.Len())
	}
	if !strings.Contains(screen(m), "/srv/new/media") || !strings.Contains(screen(m), "new") {
		t.Fatal("pending export not shown in the list")
	}

	// Apply.
	m.focus = areaApply
	m, _ = press(t, m, "enter")
	if m.page != pageApply {
		t.Fatal("apply page not open")
	}
	s := screen(m)
	for _, want := range []string{"Add NFS export /srv/new/media", "Create folder /srv/new/media, mode 2775",
		"+/srv/new/media 192.168.1.0/24(rw,sync,root_squash,no_subtree_check,secure)", "exportfs -ra"} {
		if !strings.Contains(s, want) {
			t.Errorf("apply page missing %q", want)
		}
	}
	m, _ = press(t, m, "enter") // Apply now → confirm
	if m.modal == nil {
		t.Fatal("apply must ask for confirmation")
	}
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	if m.apply.result == nil || m.apply.result.Failed {
		t.Fatalf("apply failed: %+v", m.apply.result)
	}
	if m.q.Len() != 0 {
		t.Fatal("queue should be empty after success")
	}
	data, _ := os.ReadFile(hs.paths.Exports)
	if !strings.HasSuffix(string(data), "/srv/new/media 192.168.1.0/24(rw,sync,root_squash,no_subtree_check,secure)\n") {
		t.Fatalf("exports not written:\n%s", data)
	}
	want := []string{"mkdir -p -- /srv/new/media", "chmod -- 2775 /srv/new/media", "exportfs -ra"}
	if got := hs.rec.Commands(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("commands = %v", got)
	}
	if !strings.Contains(screen(m), "All changes applied") {
		t.Fatal("result not shown")
	}
	m, _ = press(t, m, "enter")
	if m.page != pageMain {
		t.Fatal("Done should return to the main page")
	}
}

func TestExportValidationAndEveryoneConfirm(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m = openNFSForm(t, m)
	m = typeText(t, m, "srv/rel")
	m.form.focus = len(m.form.visible())
	m, _ = press(t, m, "enter")
	if m.formCtx.kind != formExport || len(m.form.errs) < 2 {
		t.Fatalf("expected errors for relative path and missing clients, got %v", m.form.errs)
	}
	if !strings.Contains(screen(m), "must be absolute") {
		t.Fatal("error not shown")
	}

	m.form.setText("path", "/srv/pub")
	m.form.setText("clients", "*")
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.title, "everyone") {
		t.Fatal("* should need confirmation")
	}
	m, _ = press(t, m, "enter") // default: Go back
	if m.q.Len() != 0 || m.page != pageForm {
		t.Fatal("going back must not queue")
	}
	m, _ = press(t, m, "enter", "right", "enter")
	if m.q.Len() != 1 {
		t.Fatal("confirmed share with everyone should queue (folder exists)")
	}
}

func TestPresetConfirmAndApply(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m = openNFSForm(t, m)
	idx := -1
	for i, a := range m.form.actions {
		if a == "preset:media" {
			idx = i
		}
	}
	m.form.focus = len(m.form.visible())
	m.form.btn = idx
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.body, "Access: read-write → read-only") {
		t.Fatalf("preset should show what changes: %+v", m.modal)
	}
	m, _ = press(t, m, "right", "enter")
	if m.form.choice("access") != 1 {
		t.Fatal("media preset should make the export read-only")
	}
	m, _ = press(t, m, "enter") // same preset again
	if m.modal != nil || !strings.Contains(m.flash, "already matches") {
		t.Fatalf("second press should say it already matches, flash=%q", m.flash)
	}
}

func TestAddShareWithGuestAndMediaPreset(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	m, _ = press(t, m, "right", "right", "enter") // Samba Shares
	if !strings.Contains(screen(m), "printers") || !strings.Contains(screen(m), "system") {
		t.Fatal("system sections should be listed")
	}
	m.smb.btn = smbBtnNew
	m, _ = press(t, m, "enter")
	f := m.form
	f.setText("name", "media")
	f.setText("path", "/srv/media")
	f.setToggle("guest", true)

	idx := -1
	for i, a := range f.actions {
		if a == "preset:media" {
			idx = i
		}
	}
	f.focus, f.btn = len(f.visible()), idx
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.modal.body, "Guest access: yes → no") || !strings.Contains(m.modal.body, "Write list") {
		t.Fatalf("preset diff: %s", m.modal.body)
	}
	m, _ = press(t, m, "right", "enter")
	if f.toggle("guest") || f.choice("access") != 1 || f.current().key != "write" {
		t.Fatal("media preset not applied or write list not focused")
	}
	m = typeText(t, m, "alice")

	f.focus, f.btn = len(f.visible()), 0
	m, _ = press(t, m, "enter")
	if len(f.errs) == 0 || !strings.Contains(strings.Join(f.errs, " "), "allowed users") {
		t.Fatalf("valid users should be required without guest access: %v", f.errs)
	}
	f.setText("valid", "alice @family")
	m, _ = press(t, m, "enter")
	if m.q.Len() != 1 {
		t.Fatalf("not queued: %v", f.errs)
	}
	plan, err := changes.BuildPlan(m.q, m.env.Changes)
	if err != nil || len(plan.Problems) != 0 {
		t.Fatalf("plan: %v %v", err, plan.Problems)
	}
	if !strings.Contains(plan.Files[0].Diff, "+   read only = yes") || !strings.Contains(plan.Files[0].Diff, "+   write list = alice") {
		t.Fatalf("diff:\n%s", plan.Files[0].Diff)
	}
	_ = hs
}

func TestSystemSectionIsViewOnly(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m, _ = press(t, m, "right", "right", "enter")
	m.smb.btn = smbBtnEdit
	m, _ = press(t, m, "enter")
	if m.modal == nil || m.page != pageMain || !strings.Contains(m.modal.body, "printable = yes") {
		t.Fatalf("expected a view-only dialog with the section's parameters")
	}
	m, _ = press(t, m, "enter")
	m.smb.btn = smbBtnDelete
	m, _ = press(t, m, "enter")
	if m.modal != nil || m.q.Len() != 0 {
		t.Fatal("system sections cannot be deleted")
	}
}

func TestMixedExportIsViewOnlyButDeletable(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	os.WriteFile(hs.paths.Exports, []byte("/srv/x 10.0.0.1(rw) 10.0.0.2(ro)\n"), 0o644)
	m.reload()
	m, _ = press(t, m, "right", "enter")
	if !strings.Contains(screen(m), "mixed") {
		t.Fatal("mixed access not shown")
	}
	m.nfs.btn = nfsBtnEdit
	m, _ = press(t, m, "enter")
	if m.modal == nil || m.page != pageMain {
		t.Fatal("mixed export should open a view-only dialog")
	}
	m, _ = press(t, m, "enter")
	m.nfs.btn = nfsBtnDelete
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.body, "not touched") {
		t.Fatal("delete should confirm and say the folder is kept")
	}
	m, _ = press(t, m, "right", "enter")
	if m.q.Len() != 1 || !strings.Contains(screen(m), "delete") {
		t.Fatal("deletion not queued or not shown")
	}
}

func TestExportsDirShownViewOnly(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	os.MkdirAll(hs.paths.ExportsDir, 0o755)
	os.WriteFile(hs.paths.ExportsDir+"/zfs.exports", []byte("/tank *(ro)\n"), 0o644)
	os.WriteFile(hs.paths.Exports, []byte("/tank 10.0.0.0/8(rw)\n"), 0o644)
	m.reload()
	m, _ = press(t, m, "right", "enter")
	s := screen(m)
	if !strings.Contains(s, "zfs.exports") || !strings.Contains(s, "exported in both") {
		t.Fatalf("exports.d row or duplicate warning missing:\n%s", s)
	}
}

func TestNFSVersions(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m, _ = press(t, m, "right", "enter")
	m.nfs.btn = nfsBtnVersions
	m, _ = press(t, m, "enter", "space") // v3 off
	m, _ = press(t, m, "down", "space")  // v4 off too
	m.form.focus = len(m.form.visible())
	m, _ = press(t, m, "enter")
	if len(m.form.errs) == 0 {
		t.Fatal("turning both off must be refused")
	}
	m.form.setToggle("v4", true)
	m, _ = press(t, m, "enter")
	if m.q.Len() != 1 || !strings.Contains(m.q.Items()[0].Summary, "v3 off, v4 on") {
		t.Fatalf("queue: %+v", m.q.Items())
	}
	if !strings.Contains(screen(m), "NFSv3 off") {
		t.Fatal("list summary should show the pending state")
	}
}

func TestCancelDirtyFormAsks(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m = openNFSForm(t, m)
	m, _ = press(t, m, "esc")
	if m.page != pageMain {
		t.Fatal("untouched form should close without asking")
	}
	m.nfs.btn = nfsBtnNew
	m, _ = press(t, m, "enter")
	m = typeText(t, m, "/x")
	m, _ = press(t, m, "esc")
	if m.modal == nil {
		t.Fatal("edited form should ask before discarding")
	}
	m, _ = press(t, m, "right", "enter")
	if m.page != pageMain {
		t.Fatal("discard should close the form")
	}
}

func TestRemoveChangeOnApplyPage(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m.q.Add(changes.Change{Summary: "Delete share [ghost]", Edit: func(c *changes.Configs) error { return c.Samba.DeleteShare("ghost") }})
	m.reload()
	m.focus = areaApply
	m, _ = press(t, m, "enter")
	if !strings.Contains(screen(m), "Apply is blocked") {
		t.Fatal("problem not shown")
	}
	m.apply.btn = applyBtnApply
	m, _ = press(t, m, "enter")
	if m.modal != nil {
		t.Fatal("apply with problems must not offer to run")
	}
	m.apply.btn = applyBtnRemove
	m, _ = press(t, m, "enter", "right", "enter")
	if m.q.Len() != 0 || m.page != pageMain {
		t.Fatal("removing the last change should return to the main page")
	}
}

func TestRenderFitsScreen(t *testing.T) {
	sizes := [][2]int{{50, 14}, {71, 20}, {72, 20}, {80, 24}, {200, 60}}
	for _, s := range sizes {
		w, h := s[0], s[1]
		for tab := range numTabs {
			m, _ := newApp(t, w, h)
			m.tab = tab
			m.env.DevMode = true
			checkFits(t, "tab", m.render(), w, h)
		}
		m, _ := newApp(t, w, h)
		m = openNFSForm(t, m)
		m.form.setAdvanced(true)
		checkFits(t, "nfs form", m.render(), w, h)

		m, _ = newApp(t, w, h)
		m.q.Add(changes.Change{Summary: "x", Edit: func(c *changes.Configs) error { return c.NFS.SetVersions(true, false) }})
		m.focus = areaApply
		m, _ = press(t, m, "enter")
		checkFits(t, "apply", m.render(), w, h)
		m, _ = press(t, m, "enter")
		checkFits(t, "apply confirm", m.render(), w, h)
	}
}

func TestTooSmall(t *testing.T) {
	m, _ := newApp(t, 30, 10)
	if !strings.Contains(m.render(), "too small") {
		t.Fatal("expected a too-small message")
	}
}

func checkFits(t *testing.T, what, out string, w, h int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Errorf("%s %dx%d: got %d lines, want %d", what, w, h, len(lines), h)
	}
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			t.Errorf("%s %dx%d: line %d is %d wide", what, w, h, i, lw)
		}
	}
}
