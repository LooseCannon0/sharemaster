package tui

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/devdata"
	"github.com/LooseCannon0/sharemaster/internal/exports"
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
	rec   *devdata.System // records commands; answers pdbedit/systemctl/dpkg queries
	paths changes.Paths
}

// newApp starts the app on stock Ubuntu 24.04 files in a temp folder.
func newApp(t *testing.T, w, h int) (Model, *harness) {
	t.Helper()
	return newAppOn(t, devdata.Ubuntu24, w, h)
}

// newAppOn starts the app on a release's stock files in a temp folder.
func newAppOn(t *testing.T, release string, w, h int) (Model, *harness) {
	t.Helper()
	etc, err := devdata.Install(t.TempDir(), release)
	if err != nil {
		t.Fatal(err)
	}
	family := devdata.Family(release)
	hs := &harness{rec: devdata.NewSystem(etc, family), paths: changes.PathsUnder(etc)}
	m := New(Env{
		DistroLabel: release,
		Version:     "test",
		Changes: changes.Env{Family: family, Paths: hs.paths, Run: hs.rec,
			Now: func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local) }},
		// /srv/new* does not exist, /srv/ubuntu* belongs to ubuntu, the rest to root.
		Folder: func(p string) (int, int, bool) {
			switch {
			case strings.HasPrefix(p, "/srv/new"):
				return 0, 0, false
			case strings.HasPrefix(p, "/srv/ubuntu"):
				return 1000, 1000, true
			}
			return 0, 0, true
		},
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
		m = openShareForm(t, m)
		m.form.setText("name", "family")
		m.form.setText("path", "/srv/new/family")
		m.form.setChoice("who", whoMany)
		m.form.setAdvanced(true)
		m.form.focusField("account")
		checkFits(t, "share form many devices", m.render(), w, h)
		m = pressButton(t, m, "save")
		checkFits(t, "password form", m.render(), w, h)

		m, _ = newApp(t, w, h)
		m = openShareForm(t, m)
		m.form.setText("name", "data")
		m.form.setText("path", "/srv/data")
		m.form.setChoice("who", whoMany)
		m.form.setText("account", "ubuntu")
		m = pressButton(t, m, "save")
		if m.modal == nil {
			t.Fatal("expected owner dialog")
		}
		checkFits(t, "owner dialog", m.render(), w, h)

		m, hs := newApp(t, w, h)
		os.WriteFile(hs.paths.Group, append(mustRead(t, hs.paths.Group),
			"family:x:1500:\nmedia:x:1501:\nbackup-admins:x:1502:\nphotos:x:1503:\n"...), 0o644)
		m.reload()
		m = openTab(t, m, tabSambaUsers)
		m.users.btn = userBtnAdd
		m, _ = press(t, m, "enter")
		m = typeText(t, m, "alice")
		m, _ = press(t, m, "down")
		checkFits(t, "user form", m.render(), w, h)

		m, _ = newApp(t, w, h)
		m = openTab(t, m, tabServices)
		m.svcList.btn = 1
		m, _ = press(t, m, "enter")
		checkFits(t, "service confirm", m.render(), w, h)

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

// buttonIndex returns the index of the form button with action a.
func buttonIndex(t *testing.T, f *form, a string) int {
	t.Helper()
	for i, x := range f.actions {
		if x == a {
			return i
		}
	}
	t.Fatalf("no button %q", a)
	return -1
}

// pressButton activates the form button with action a.
func pressButton(t *testing.T, m Model, a string) Model {
	t.Helper()
	m.form.focus, m.form.btn = len(m.form.visible()), buttonIndex(t, m.form, a)
	m, _ = press(t, m, "enter")
	return m
}

func visibleKeys(f *form) string {
	var keys []string
	for _, fl := range f.visible() {
		keys = append(keys, fl.key)
	}
	return strings.Join(keys, " ")
}

func openShareForm(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = press(t, m, "right", "right", "enter")
	m.smb.btn = smbBtnNew
	m, _ = press(t, m, "enter")
	if m.page != pageForm || m.formCtx.kind != formShare {
		t.Fatal("share form not open")
	}
	return m
}

func TestManyDevicesShareEndToEnd(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	m = openShareForm(t, m)
	f := m.form
	f.setText("name", "family")
	f.setText("path", "/srv/new/family")
	if strings.Contains(visibleKeys(f), "account") {
		t.Fatal("shared account must be hidden in Specific users mode (the default)")
	}
	f.focusField("who")
	m, _ = press(t, m, "right")
	if got := visibleKeys(f); strings.Contains(got, "guest") || strings.Contains(got, "valid") || !strings.Contains(got, "account") {
		t.Fatalf("many devices fields: %s", got)
	}
	if f.text("account") != "nas" {
		t.Fatalf("default account = %q", f.text("account"))
	}

	// Save: nas does not exist, so the password step opens.
	m = pressButton(t, m, "save")
	if m.formCtx.kind != formPassword {
		t.Fatalf("expected password step, errs = %v", m.form.errs)
	}
	if !strings.Contains(screen(m), "nas is a new account") {
		t.Fatal("password note not shown")
	}
	m = typeText(t, m, "secret99")
	if strings.Contains(screen(m), "secret99") {
		t.Fatal("password shown on screen")
	}
	m, _ = press(t, m, "down")
	m = typeText(t, m, "secret98")
	m = pressButton(t, m, "save")
	if m.formCtx.kind != formPassword || !strings.Contains(strings.Join(m.form.errs, " "), "do not match") {
		t.Fatalf("mismatch not caught: %v", m.form.errs)
	}
	m = typeText(t, m, "secret99")
	m = pressButton(t, m, "save")
	if m.page != pageMain || m.q.Len() != 1 {
		t.Fatalf("not queued: page %v", m.page)
	}

	c := m.q.Items()[0]
	var acts []string
	for _, a := range c.Actions {
		acts = append(acts, a.Describe())
	}
	want := []string{
		`Create Linux user "nas" (UID 1001, new group nas with GID 1001, no shell login, no home folder)`,
		"Create folder /srv/new/family, owner nas:nas, mode 2775",
		`Set Samba password for "nas"`,
	}
	if strings.Join(acts, "|") != strings.Join(want, "|") {
		t.Fatalf("actions:\n%s", strings.Join(acts, "\n"))
	}

	plan, err := changes.BuildPlan(m.q, m.env.Changes)
	if err != nil || len(plan.Problems) != 0 {
		t.Fatalf("plan: %v %v", err, plan.Problems)
	}
	for _, line := range []string{"+   valid users = nas", "+   force user = nas", "+   force group = nas", "+   guest ok = no"} {
		if !strings.Contains(plan.Files[0].Diff, line) {
			t.Errorf("diff missing %q:\n%s", line, plan.Files[0].Diff)
		}
	}

	// Apply and check the commands, in order.
	m.focus = areaApply
	m, _ = press(t, m, "enter", "enter")
	if strings.Contains(m.modal.body, "secret99") {
		t.Fatal("password in the confirm dialog")
	}
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	if m.apply.result.Failed {
		t.Fatalf("apply failed: %+v", m.apply.result)
	}
	wantCmds := []string{
		"groupadd --gid 1001 -- nas",
		"useradd --no-create-home --shell /usr/sbin/nologin --uid 1001 --gid 1001 -- nas",
		"mkdir -p -- /srv/new/family", "chown -- nas:nas /srv/new/family", "chmod -- 2775 /srv/new/family",
		"systemctl try-reload-or-restart smbd.service",
		"smbpasswd -s -a -- nas",
	}
	if got := hs.rec.Commands(); strings.Join(got, "|") != strings.Join(wantCmds, "|") {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
	last := hs.rec.Calls[len(hs.rec.Calls)-1]
	if last.Stdin != "secret99\nsecret99\n" {
		t.Fatalf("smbpasswd stdin = %q", last.Stdin)
	}
	if strings.Contains(screen(m), "secret99") {
		t.Fatal("password on the result screen")
	}
}

func TestManyDevicesExportReusesPendingAccount(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	// A pending share creates nas.
	m = openShareForm(t, m)
	m.form.setText("name", "family")
	m.form.setText("path", "/srv/new/family")
	m.form.setChoice("who", whoMany)
	m = pressButton(t, m, "save")
	m.form.setText("pw", "pw123456")
	m.form.setText("pw2", "pw123456")
	m = pressButton(t, m, "save")
	if m.q.Len() != 1 {
		t.Fatal("share not queued")
	}

	// An export of the same folder for many devices: no password, no folder
	// step, mapped to nas's planned UID/GID.
	m, _ = press(t, m, "esc", "left", "left") // back to Overview
	m = openNFSForm(t, m)
	m.form.setText("path", "/srv/new/family")
	m.form.setText("clients", "192.168.1.0/24")
	m.form.setChoice("who", whoMany)
	m.form.setAdvanced(true)
	if got := visibleKeys(m.form); strings.Contains(got, "squash") || strings.Contains(got, "anonuid") || !strings.Contains(got, "sync") {
		t.Fatalf("user mapping must be hidden in many devices mode: %s", got)
	}
	m = pressButton(t, m, "save")
	if m.page != pageMain || m.q.Len() != 2 {
		t.Fatalf("export not queued: kind %v errs %v", m.formCtx.kind, m.form)
	}
	e, _ := m.data.cand.Exports.Get("/srv/new/family")
	if got := exports.Format(e); !strings.Contains(got, "all_squash") || !strings.Contains(got, "anonuid=1001") || !strings.Contains(got, "anongid=1001") {
		t.Fatalf("export = %s", got)
	}

	// The export carries its own copy of the account and folder actions, so
	// removing the share change does not strand it; the plan runs them once.
	plan, _ := changes.BuildPlan(m.q, m.env.Changes)
	if len(plan.Before) != 2 || len(plan.After) != 1 {
		t.Fatalf("plan before=%d after=%d", len(plan.Before), len(plan.After))
	}
	m.q.Remove(m.q.Items()[0].ID)
	plan, _ = changes.BuildPlan(m.q, m.env.Changes)
	if len(plan.Before) != 2 || len(plan.After) != 0 {
		t.Fatalf("after removing the share: before=%d after=%d", len(plan.Before), len(plan.After))
	}

	// Editing the export shows it in many devices mode with nas.
	m.reload()
	m.nfs.sel, m.nfs.btn = 0, nfsBtnEdit
	for i, r := range m.nfsRows() {
		if r.export.Path == "/srv/new/family" {
			m.nfs.sel = i
		}
	}
	m.focus = areaContent
	m, _ = press(t, m, "enter")
	if m.page != pageForm || !isMany(m.form) || m.form.text("account") != "nas" {
		t.Fatalf("edit should open in many devices mode with nas")
	}
}

func TestManyDevicesExistingAccountAndFolder(t *testing.T) {
	m, _ := newApp(t, 110, 34) // ubuntu is a Samba user already

	// ubuntu exists and is a Samba user, and /srv/ubuntu is already its
	// folder: no steps at all.
	m = openShareForm(t, m)
	m.form.setText("name", "u")
	m.form.setText("path", "/srv/ubuntu")
	m.form.setChoice("who", whoMany)
	m.form.setText("account", "ubuntu")
	m = pressButton(t, m, "save")
	if m.page != pageMain || m.q.Len() != 1 || len(m.q.Items()[0].Actions) != 0 {
		t.Fatalf("expected a plain queued change, kind %v errs %v", m.formCtx.kind, m.form)
	}

	// /srv/data belongs to root: offer to hand it over. The default keeps it.
	m, _ = press(t, m, "up")
	m.smb.btn = smbBtnNew
	m, _ = press(t, m, "enter")
	m.form.setText("name", "data")
	m.form.setText("path", "/srv/data")
	m.form.setChoice("who", whoMany)
	m.form.setText("account", "ubuntu")
	m = pressButton(t, m, "save")
	if m.modal == nil || !strings.Contains(m.modal.body, "belongs to root:root") {
		t.Fatalf("expected owner offer, modal %+v", m.modal)
	}
	m, _ = press(t, m, "esc")
	if m.q.Len() != 1 || m.page != pageForm {
		t.Fatal("esc must go back to the form without queuing")
	}
	m = pressButton(t, m, "save")
	m, _ = press(t, m, "enter") // Leave as is
	if m.q.Len() != 2 || len(m.q.Items()[1].Actions) != 0 {
		t.Fatal("leave as is should queue without touching the folder")
	}

	m.q.Remove(m.q.Items()[1].ID)
	m.reload()
	m.focus = areaContent
	m.smb.btn = smbBtnNew
	m, _ = press(t, m, "enter")
	m.form.setText("name", "data")
	m.form.setText("path", "/srv/data")
	m.form.setChoice("who", whoMany)
	m.form.setText("account", "ubuntu")
	m = pressButton(t, m, "save")
	m, _ = press(t, m, "right", "enter") // Change owner
	acts := m.q.Items()[len(m.q.Items())-1].Actions
	if len(acts) != 1 || acts[0].Describe() != "Change owner of /srv/data and everything in it to ubuntu:ubuntu, folder mode 2775" {
		t.Fatalf("actions = %v", acts)
	}
}

func TestManyDevicesRejectsSystemAccount(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m = openShareForm(t, m)
	m.form.setText("name", "x")
	m.form.setText("path", "/srv/x")
	m.form.setChoice("who", whoMany)
	for _, name := range []string{"www-data", "Bad Name", "nobody"} {
		m.form.setText("account", name)
		m = pressButton(t, m, "save")
		if m.q.Len() != 0 || len(m.form.errs) == 0 {
			t.Fatalf("%q should be refused", name)
		}
	}
}

// openTab focuses the content of tab t.
func openTab(t *testing.T, m Model, tab tabID) Model {
	t.Helper()
	m.tab, m.focus, m.page = tab, areaContent, pageMain
	return m
}

func TestSambaUsersAddNewAccountWithGroups(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	// A shared group a new account can join.
	if err := os.WriteFile(hs.paths.Group, append(mustRead(t, hs.paths.Group), "family:x:1500:\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	m.reload()
	m = openTab(t, m, tabSambaUsers)
	if s := screen(m); !strings.Contains(s, "ubuntu") || !strings.Contains(s, "UID 1000") {
		t.Fatalf("existing Samba user not listed:\n%s", s)
	}
	m.users.btn = userBtnAdd
	m, _ = press(t, m, "enter")
	if m.formCtx.kind != formUser || strings.Contains(visibleKeys(m.form), "groups") {
		t.Fatal("groups must stay hidden until a new name is typed")
	}
	m = typeText(t, m, "alice")
	if !strings.Contains(visibleKeys(m.form), "groups") {
		t.Fatal("groups should show for a new account")
	}
	g := m.form.get("groups")
	if strings.Join(g.choices, ",") != "family,users" {
		t.Fatalf("group choices = %v (user private groups must be left out)", g.choices)
	}
	m, _ = press(t, m, "down", "space") // tick family
	m, _ = press(t, m, "down")
	m = typeText(t, m, "pw-alice1")
	m, _ = press(t, m, "down")
	m = typeText(t, m, "pw-alice1")
	m = pressButton(t, m, "save")
	if m.page != pageMain || m.q.Len() != 1 {
		t.Fatalf("not queued: %v", m.form)
	}
	if s := screen(m); !strings.Contains(s, "alice") || !strings.Contains(s, "new, UID 1001") {
		t.Fatalf("pending user not shown:\n%s", s)
	}

	// Apply: account first, then the config (unchanged), then smbpasswd.
	m.focus = areaApply
	m, _ = press(t, m, "enter", "enter")
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	if m.apply.result.Failed {
		t.Fatalf("apply failed: %+v", m.apply.result)
	}
	want := []string{"groupadd --gid 1001 -- alice",
		"useradd --no-create-home --shell /usr/sbin/nologin --uid 1001 --gid 1001 --groups family -- alice",
		"smbpasswd -s -a -- alice"}
	if got := hs.rec.Commands(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
	// The fake system now has alice in passwd and in Samba.
	m, _ = press(t, m, "enter")
	if !strings.Contains(screen(openTab(t, m, tabSambaUsers)), "UID 1001") {
		t.Fatal("alice should be a live user after Apply")
	}
}

func TestSambaUsersValidation(t *testing.T) {
	m, _ := newApp(t, 110, 34)
	m = openTab(t, m, tabSambaUsers)
	m.users.btn = userBtnAdd
	m, _ = press(t, m, "enter")
	for name, want := range map[string]string{
		"ubuntu":   "already a Samba user",
		"www-data": "system account",
		"Bad":      "lowercase",
	} {
		m.form.setText("name", name)
		m.form.setText("pw", "x")
		m.form.setText("pw2", "x")
		m = pressButton(t, m, "save")
		if m.q.Len() != 0 || !strings.Contains(strings.Join(m.form.errs, " "), want) {
			t.Errorf("%s: errs %v", name, m.form.errs)
		}
	}
	m.form.setText("name", "ubuntu2")
	m.form.setText("pw", "a")
	m.form.setText("pw2", "b")
	m = pressButton(t, m, "save")
	if !strings.Contains(strings.Join(m.form.errs, " "), "do not match") {
		t.Fatalf("errs %v", m.form.errs)
	}
}

func TestSambaUsersPasswordToggleDelete(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	m = openTab(t, m, tabSambaUsers)

	m.users.btn = userBtnPassword
	m, _ = press(t, m, "enter")
	m.form.setText("pw", "newpass1")
	m.form.setText("pw2", "newpass1")
	m = pressButton(t, m, "save")
	if m.q.Len() != 1 || !strings.Contains(screen(m), "password") {
		t.Fatal("password change not queued")
	}

	m.users.btn = userBtnToggle
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.title, "Disable ubuntu") {
		t.Fatalf("modal %+v", m.modal)
	}
	m, _ = press(t, m, "right", "enter")
	if !strings.Contains(screen(m), "disabled") {
		t.Fatal("pending disable not shown")
	}

	m.users.btn = userBtnDelete
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.modal.body, "Linux account ubuntu and its files are kept") {
		t.Fatalf("delete must say the Linux account stays: %s", m.modal.body)
	}
	m, _ = press(t, m, "right", "enter")
	if m.q.Len() != 3 {
		t.Fatalf("pending = %d", m.q.Len())
	}

	m.focus = areaApply
	m, _ = press(t, m, "enter", "enter")
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	want := []string{"smbpasswd -s -a -- ubuntu", "smbpasswd -d -- ubuntu", "smbpasswd -x -- ubuntu"}
	if got := hs.rec.Commands(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("commands: %v", got)
	}
}

func TestServices(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	m = openTab(t, m, tabServices)
	s := screen(m)
	for _, want := range []string{"NFS server", "rpcbind", "Samba", "running", "enabled", "● Samba"} {
		if !strings.Contains(s, want) {
			t.Errorf("services screen missing %q", want)
		}
	}

	// Stop Samba (third row): confirm, run in the background, refresh.
	m.svcList.sel, m.svcList.btn = 2, 1
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.body, "systemctl stop smbd.service") {
		t.Fatalf("modal %+v", m.modal)
	}
	m, cmd := press(t, m, "right", "enter")
	if m.busy == "" {
		t.Fatal("should show busy while running")
	}
	if _, c := press(t, m, "ctrl+c"); c != nil {
		t.Fatal("ctrl+c must wait while a service action runs")
	}
	m = run(t, m, cmd)
	if m.busy != "" || !strings.Contains(m.flash, "Samba stopped") || !strings.Contains(screen(m), "stopped") {
		t.Fatalf("flash %q", m.flash)
	}
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.flash, "not running") {
		t.Fatalf("stopping again should say so: %q", m.flash)
	}

	// rpcbind is controlled together with its socket.
	m.svcList.sel, m.svcList.btn = 1, 2
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.body, "rpcbind.socket rpcbind.service") {
		t.Fatalf("rpcbind restart modal: %+v", m.modal)
	}
	m, _ = press(t, m, "esc")

	// A failure shows the error.
	hs.rec.Fail = func(c sysops.Call) error { return errors.New("Job for nfs-server.service failed") }
	m.svcList.sel, m.svcList.btn = 0, 2
	m, _ = press(t, m, "enter")
	m, cmd = press(t, m, "right", "enter")
	m = run(t, m, cmd)
	if m.modal == nil || !strings.Contains(m.modal.body, "nfs-server.service failed") {
		t.Fatalf("error not shown: %+v", m.modal)
	}
}

func TestInstallFromNotInstalledTab(t *testing.T) {
	m, hs := newApp(t, 110, 34)
	hs.rec.NotInstalled["samba"] = true
	m.refreshServices()
	m.reload()
	m = openTab(t, m, tabSambaShares)
	if !strings.Contains(screen(m), "Install samba") {
		t.Fatalf("install button missing:\n%s", screen(m))
	}
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.body, "apt-get install samba") {
		t.Fatal("install must be confirmed")
	}
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	want := "apt-get update -q|env DEBIAN_FRONTEND=noninteractive apt-get install -y -q -o DPkg::Lock::Timeout=300 samba"
	if got := strings.Join(hs.rec.Commands(), "|"); got != want {
		t.Fatalf("commands %s", got)
	}
	if !m.sambaInstalled() || !strings.Contains(screen(m), "printers") {
		t.Fatal("shares should show after installing")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The Alpine tests cover what differs there: busybox accounts, OpenRC,
// apk, and the missing nfs.conf.

func TestAlpineManyDevicesShare(t *testing.T) {
	m, hs := newAppOn(t, devdata.Alpine, 110, 34)
	m = openShareForm(t, m)
	m.form.setText("name", "family")
	m.form.setText("path", "/srv/new/family")
	m.form.setChoice("who", whoMany)
	m = pressButton(t, m, "save")
	if m.formCtx.kind != formPassword {
		t.Fatalf("expected password step, errs = %v", m.form.errs)
	}
	m = typeText(t, m, "secret99")
	m, _ = press(t, m, "down")
	m = typeText(t, m, "secret99")
	m = pressButton(t, m, "save")

	m.focus = areaApply
	m, _ = press(t, m, "enter", "enter")
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	if m.apply.result.Failed {
		t.Fatalf("apply failed: %+v", m.apply.result)
	}
	// Alpine's stock passwd has no regular user, so nas gets 1000.
	want := []string{
		"addgroup -g 1000 -- nas",
		"adduser -D -H -s /sbin/nologin -u 1000 -G nas -- nas",
		"mkdir -p -- /srv/new/family", "chown -- nas:nas /srv/new/family", "chmod -- 2775 /srv/new/family",
		"rc-service --ifstarted samba reload",
		"smbpasswd -s -a -- nas",
	}
	if got := hs.rec.Commands(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("commands:\n%s", strings.Join(got, "\n"))
	}
	m, _ = press(t, m, "esc")
	m = openTab(t, m, tabSambaUsers)
	if s := screen(m); !strings.Contains(s, "nas") || !strings.Contains(s, "UID 1000") {
		t.Fatalf("users tab:\n%s", s)
	}
}

func TestAlpineNFSVersionsCreatesNFSConf(t *testing.T) {
	m, hs := newAppOn(t, devdata.Alpine, 110, 34)
	if _, err := os.Stat(hs.paths.NFSConf); !os.IsNotExist(err) {
		t.Fatal("Alpine ships no nfs.conf")
	}
	m, _ = press(t, m, "right", "enter")
	if !strings.Contains(screen(m), "NFSv3 on · NFSv4 on") {
		t.Fatalf("defaults:\n%s", screen(m))
	}
	m.nfs.btn = nfsBtnVersions
	m, _ = press(t, m, "enter", "space") // v3 off
	m.form.focus = len(m.form.visible())
	m, _ = press(t, m, "enter")
	m, _ = press(t, m, "esc")
	m.focus = areaApply
	m, _ = press(t, m, "enter")
	if !strings.Contains(screen(m), "New file "+hs.paths.NFSConf) {
		t.Fatalf("preview:\n%s", screen(m))
	}
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.modal.body, "create "+hs.paths.NFSConf) {
		t.Fatalf("confirm: %s", m.modal.body)
	}
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	if m.apply.result.Failed {
		t.Fatalf("apply failed: %+v", m.apply.result)
	}
	want := "rc-service nfs stop|rc-service --ifstarted rpc.statd restart|rc-service nfs start|exportfs -ra"
	if got := strings.Join(hs.rec.Commands(), "|"); got != want {
		t.Fatalf("commands %s", got)
	}
	if got := string(mustRead(t, hs.paths.NFSConf)); got != "[nfsd]\nvers3=n\nvers4=y\n" {
		t.Fatalf("nfs.conf:\n%s", got)
	}
}

func TestAlpineServicesAndInstall(t *testing.T) {
	m, hs := newAppOn(t, devdata.Alpine, 110, 34)
	m = openTab(t, m, tabServices)
	s := screen(m)
	for _, want := range []string{"nfs-utils", "running", "enabled"} {
		if !strings.Contains(s, want) {
			t.Errorf("services screen missing %q", want)
		}
	}
	// Stopping rpcbind stops nfs too on Alpine.
	m.svcList.sel, m.svcList.btn = 1, 1
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.body, "rc-service rpcbind stop") ||
		!strings.Contains(m.modal.body, "stops the NFS server too") {
		t.Fatalf("modal %+v", m.modal)
	}
	m, _ = press(t, m, "esc")
	m.svcList.sel, m.svcList.btn = 2, 4
	m, _ = press(t, m, "enter")
	m, cmd := press(t, m, "right", "enter")
	m = run(t, m, cmd)
	if got := strings.Join(hs.rec.Commands(), "|"); got != "rc-update del samba default" {
		t.Fatalf("commands %s", got)
	}
	if !strings.Contains(screen(m), "disabled") {
		t.Fatal("boot state not refreshed")
	}

	// Install from the NFS tab: apk, then enable and start.
	hs.rec.Calls = nil
	hs.rec.NotInstalled["nfs-utils"] = true
	m.refreshServices()
	m.reload()
	m = openTab(t, m, tabNFS)
	if !strings.Contains(screen(m), "Install nfs-utils") {
		t.Fatalf("install button missing:\n%s", screen(m))
	}
	m, _ = press(t, m, "enter")
	if m.modal == nil || !strings.Contains(m.modal.body, "apk add nfs-utils, then rc-update add nfs default and rc-service nfs start") {
		t.Fatalf("install confirm: %+v", m.modal)
	}
	m, cmd = press(t, m, "right", "enter")
	m = run(t, m, cmd)
	want := "apk add --update-cache --wait 300 nfs-utils|rc-update add nfs default|rc-service nfs start"
	if got := strings.Join(hs.rec.Commands(), "|"); got != want {
		t.Fatalf("commands %s", got)
	}
	if !m.nfsInstalled() {
		t.Fatal("NFS should show as installed")
	}
}

func TestAlpineRenderFitsScreen(t *testing.T) {
	for _, s := range [][2]int{{50, 14}, {80, 24}} {
		w, h := s[0], s[1]
		for tab := range numTabs {
			m, _ := newAppOn(t, devdata.Alpine, w, h)
			m.tab = tab
			checkFits(t, "tab", m.render(), w, h)
		}
		m, _ := newAppOn(t, devdata.Alpine, w, h)
		m = openTab(t, m, tabServices)
		m.svcList.sel, m.svcList.btn = 1, 1
		m, _ = press(t, m, "enter")
		checkFits(t, "rpcbind stop confirm", m.render(), w, h)

		m, hs := newAppOn(t, devdata.Alpine, w, h)
		hs.rec.NotInstalled["samba"] = true
		m.refreshServices()
		m = openTab(t, m, tabSambaShares)
		m, _ = press(t, m, "enter")
		checkFits(t, "install confirm", m.render(), w, h)
	}
}
