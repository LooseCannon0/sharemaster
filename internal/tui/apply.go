package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// applyView is the Apply page: review, run, result.
type applyView struct {
	plan     *changes.Plan
	err      error // building the plan failed
	sel      int   // selected pending change
	btn      int
	scroll   int
	running  bool
	result   *changes.Result
	recorded []string // dev mode: commands that would have run
}

type applyDoneMsg struct {
	res      changes.Result
	recorded []string
}

const (
	applyBtnApply = iota
	applyBtnRemove
	applyBtnBack
)

var applyButtons = []string{"Apply now", "Remove selected change", "Back"}

func (m *Model) openApply() {
	if m.q.Len() == 0 {
		m.flash = "Nothing to apply"
		return
	}
	plan, err := changes.BuildPlan(m.q, m.env.Changes)
	m.apply = &applyView{plan: plan, err: err}
	if err != nil || len(plan.Problems) > 0 {
		m.apply.btn = applyBtnRemove
	}
	m.page = pageApply
}

func (m *Model) rebuildPlan() {
	a := m.apply
	a.plan, a.err = changes.BuildPlan(m.q, m.env.Changes)
	a.sel = max(0, min(a.sel, m.q.Len()-1))
}

func (m *Model) applyKey(key string) tea.Cmd {
	a := m.apply
	if a.running {
		return nil
	}
	if a.result != nil {
		if key == "enter" || key == "space" || key == "esc" {
			m.apply = nil
			m.page = pageMain
			m.focus = areaTabs
		}
		return nil
	}
	switch key {
	case "esc":
		m.apply = nil
		m.page = pageMain
	case "up":
		a.sel = max(0, a.sel-1)
	case "down":
		a.sel = min(m.q.Len()-1, a.sel+1)
	case "pgdown":
		a.scroll += 10
	case "pgup":
		a.scroll = max(0, a.scroll-10)
	case "left", "shift+tab":
		a.btn = (a.btn + len(applyButtons) - 1) % len(applyButtons)
	case "right", "tab":
		a.btn = (a.btn + 1) % len(applyButtons)
	case "enter", "space":
		switch a.btn {
		case applyBtnBack:
			m.apply = nil
			m.page = pageMain
		case applyBtnRemove:
			items := m.q.Items()
			if len(items) == 0 {
				return nil
			}
			c := items[a.sel]
			m.modal = newConfirm("Remove this change?", c.Summary+"\n\nIt is dropped from the pending list. Nothing on the system changes.",
				"Remove", "Keep",
				func(m *Model) tea.Cmd {
					m.q.Remove(c.ID)
					m.reload()
					if m.q.Len() == 0 {
						m.apply = nil
						m.page = pageMain
						m.flash = "No pending changes left"
						return nil
					}
					m.rebuildPlan()
					return nil
				})
		case applyBtnApply:
			return m.confirmApply()
		}
	}
	return nil
}

func (m *Model) confirmApply() tea.Cmd {
	a := m.apply
	if a.err != nil {
		m.flash = "Cannot apply: " + a.err.Error()
		return nil
	}
	if len(a.plan.Problems) > 0 {
		m.flash = "Fix or remove the changes with problems first"
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Apply %d change(s)?\n", m.q.Len())
	for _, f := range a.plan.Files {
		if f.New {
			fmt.Fprintf(&b, "\n• create %s", f.Path)
		} else {
			fmt.Fprintf(&b, "\n• write %s (the old file is backed up next to it)", f.Path)
		}
	}
	for _, act := range append(append([]sysops.Action{}, a.plan.Before...), a.plan.After...) {
		fmt.Fprintf(&b, "\n• %s", act.Describe())
	}
	for _, s := range serviceEffects(a.plan) {
		fmt.Fprintf(&b, "\n• %s", s)
	}
	m.modal = newConfirm("Apply changes?", b.String(), "Apply", "Cancel", func(m *Model) tea.Cmd {
		m.apply.running = true
		plan, env := m.apply.plan, m.env.Changes
		recorded := recordSince(env.Run)
		return func() tea.Msg {
			res := changes.Apply(plan, env)
			return applyDoneMsg{res: res, recorded: recorded()}
		}
	})
	return nil
}

func serviceEffects(p *changes.Plan) []string {
	var out []string
	if p.ReloadSamba {
		out = append(out, "reload Samba, if running; connected clients stay connected")
	}
	if p.RestartNFS {
		out = append(out, "restart the NFS server and rpc.statd, if running; connected clients pause briefly")
	}
	if p.ReexportNFS || p.RestartNFS {
		out = append(out, "re-export NFS shares (exportfs -ra)")
	}
	return out
}

func (m *Model) applyDone(msg applyDoneMsg) {
	if m.apply == nil {
		return
	}
	m.apply.running = false
	m.apply.result = &msg.res
	m.apply.recorded = msg.recorded
	if !msg.res.Failed {
		m.q.Clear()
	}
	m.reload()
}

func (m *Model) renderApply(w, h int) string {
	a := m.apply
	var lines []string
	add := func(s ...string) { lines = append(lines, s...) }
	focusLine := 0

	if a.running {
		return styleTitle.Render("Applying…") + "\n\n" + styleFaint.Render("Please wait.")
	}
	if a.result != nil {
		return m.renderResult(w, h)
	}

	add(styleTitle.Render(fmt.Sprintf("Pending changes (%d)", m.q.Len())), "")
	for i, c := range m.q.Items() {
		text := fmt.Sprintf("%d. %s", i+1, c.Summary)
		if i == a.sel {
			focusLine = len(lines)
			add(styleFocused.Render("› " + text))
		} else {
			add("  " + text)
		}
	}
	if a.err != nil {
		add("", styleError.Render("! Cannot read the config files: "+a.err.Error()))
	} else {
		p := a.plan
		if len(p.Problems) > 0 {
			add("", styleError.Render("Problems (Apply is blocked until these are fixed or removed):"))
			for _, pr := range p.Problems {
				add(wrap(styleError.Render("  ! "+pr), w)...)
			}
		}
		if len(p.Before) > 0 || len(p.After) > 0 {
			add("", styleTitle.Render("System changes"))
			for _, act := range p.Before {
				add(wrap("  • "+act.Describe(), w)...)
			}
			for _, act := range p.After {
				add(wrap("  • "+act.Describe(), w)...)
			}
		}
		if eff := serviceEffects(p); len(eff) > 0 {
			add("", styleTitle.Render("Services"))
			for _, s := range eff {
				add(wrap("  • "+s, w)...)
			}
		}
		for _, f := range p.Files {
			title := "Changes to " + f.Path
			if f.New {
				title = "New file " + f.Path
			}
			add("", styleTitle.Render(title))
			for _, dl := range strings.Split(strings.TrimRight(f.Diff, "\n"), "\n") {
				add(diffLines(dl, w)...)
			}
		}
		if len(p.Files) == 0 && len(p.Before) == 0 && len(p.After) == 0 && len(p.Problems) == 0 {
			add("", styleFaint.Render("These changes cancel each other out: applying them changes nothing."))
		}
	}

	btns := buttonRow(applyButtons, a.btn, true, w)
	bodyH := max(1, h-len(btns)-1)
	// Keep the selected change visible; PgUp/PgDn scroll further.
	maxScroll := max(0, len(lines)-bodyH)
	a.scroll = min(a.scroll, maxScroll)
	if focusLine < a.scroll {
		a.scroll = focusLine
	}
	if focusLine >= a.scroll+bodyH {
		a.scroll = focusLine - bodyH + 1
	}
	body := lines[a.scroll:min(len(lines), a.scroll+bodyH)]
	for len(body) < bodyH {
		body = append(body, "")
	}
	return strings.Join(append(append(body, ""), btns...), "\n")
}

// diffLines colours one unified-diff line, wrapping it to width w. Wrapped
// parts repeat the +/- marker so it stays clear which side they belong to.
func diffLines(l string, w int) []string {
	l = strings.ReplaceAll(l, "\t", "    ")
	style := lipgloss.NewStyle()
	switch {
	case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "@@"):
		return []string{styleFaint.Render(truncate(l, w))}
	case strings.HasPrefix(l, "+"):
		style = styleAdd
	case strings.HasPrefix(l, "-"):
		style = styleDel
	}
	r := []rune(l)
	if len(r) <= w || w < 4 {
		return []string{style.Render(truncate(l, w))}
	}
	marker := string(r[0])
	var out []string
	out = append(out, style.Render(string(r[:w])))
	for rest := r[w:]; len(rest) > 0; {
		n := min(len(rest), w-2)
		out = append(out, style.Render(marker+" "+string(rest[:n])))
		rest = rest[n:]
	}
	return out
}

func (m *Model) renderResult(w, h int) string {
	a := m.apply
	res := a.result
	var lines []string
	add := func(s ...string) { lines = append(lines, s...) }
	switch {
	case !res.Failed:
		add(styleOK.Render("✓ All changes applied."))
	case res.RolledBack:
		add(styleError.Render("✗ Apply failed. The config files were restored to how they were before."))
	default:
		add(styleError.Render("✗ Apply failed."))
	}
	add("")
	for _, s := range res.Steps {
		if s.Err != nil {
			add(wrap(styleError.Render("✗ "+s.Desc+": "+s.Err.Error()), w)...)
		} else {
			add(wrap("✓ "+s.Desc, w)...)
		}
	}
	if res.Failed && len(res.Partial) > 0 {
		add("", styleWarn.Render("These were done before the failure and were not undone:"))
		for _, p := range res.Partial {
			add(wrap("  • "+p, w)...)
		}
	}
	if res.Failed {
		add("", styleFaint.Render("Your pending changes are kept, so you can fix them and apply again."))
	}
	if m.env.DevMode && len(a.recorded) > 0 {
		add("", styleWarn.Render("Dev mode: these commands were recorded, not run:"))
		for _, c := range a.recorded {
			add("  $ " + c)
		}
	}
	add("", "[ "+styleFocused.Render(" Done ")+" ]")
	return window(lines, len(lines)-1, h)
}

func truncate(s string, w int) string {
	r := []rune(s)
	if len(r) > w && w > 1 {
		return string(r[:w-1]) + "…"
	}
	return s
}

// recordSince returns a function listing the commands r records from now on.
// Only the dev mode and test runners record; for the real system it returns
// nothing.
func recordSince(r sysops.Runner) func() []string {
	rec, ok := r.(interface{ Commands() []string })
	if !ok {
		return func() []string { return nil }
	}
	n := len(rec.Commands())
	return func() []string { return rec.Commands()[n:] }
}
