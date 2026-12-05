package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func press(t *testing.T, m Model, keys ...string) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		var next tea.Model
		next, cmd = m.handleKey(k)
		m = next.(Model)
	}
	return m, cmd
}

func newSized(w, h int) Model {
	m := New(Env{DistroLabel: "Ubuntu 24.04", Version: "test"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model)
}

func TestTabNavigation(t *testing.T) {
	m := newSized(100, 30)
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
	m, _ = press(t, m, "left") // arrows in content must not change tab
	if m.tab != tabBackups {
		t.Fatalf("tab changed while content focused")
	}
	m, _ = press(t, m, "esc")
	if m.focus != areaTabs {
		t.Fatalf("esc should return to tabs, got %v", m.focus)
	}
}

func TestTypingDoesNothing(t *testing.T) {
	m := newSized(100, 30)
	before := m
	m, cmd := press(t, m, "q", "n", "d", "a", "?")
	if cmd != nil || m.tab != before.tab || m.focus != before.focus || m.modal != nil {
		t.Fatal("letter keys must not trigger actions")
	}
}

func TestFocusCycle(t *testing.T) {
	m := newSized(100, 30)
	want := []area{areaContent, areaApply, areaTabs}
	for _, w := range want {
		m, _ = press(t, m, "tab")
		if m.focus != w {
			t.Fatalf("focus = %v, want %v", m.focus, w)
		}
	}
	m, _ = press(t, m, "shift+tab")
	if m.focus != areaApply {
		t.Fatalf("shift+tab: focus = %v, want apply", m.focus)
	}
	m, _ = press(t, m, "enter")
	if m.flash == "" {
		t.Fatal("applying with nothing pending should show a message")
	}
}

func TestQuitWithoutPending(t *testing.T) {
	m := newSized(100, 30)
	m, cmd := press(t, m, "ctrl+c")
	if cmd == nil || !m.quit {
		t.Fatal("ctrl+c with nothing pending should quit")
	}
}

func TestQuitWithPendingAsks(t *testing.T) {
	m := newSized(100, 30)
	m.pending = 2

	m, cmd := press(t, m, "ctrl+c")
	if cmd != nil || m.modal == nil {
		t.Fatal("ctrl+c with pending changes should ask first")
	}
	m, _ = press(t, m, "enter") // default choice is "Keep editing"
	if m.modal != nil || m.quit {
		t.Fatal("default choice must not quit")
	}

	m, _ = press(t, m, "ctrl+c", "right", "enter")
	if !m.quit {
		t.Fatal("choosing quit should quit")
	}

	m = newSized(100, 30)
	m.pending = 1
	m, _ = press(t, m, "ctrl+c", "ctrl+c")
	if !m.quit {
		t.Fatal("second ctrl+c should quit")
	}

	m = newSized(100, 30)
	m.pending = 1
	m, _ = press(t, m, "ctrl+c", "right", "esc")
	if m.quit || m.modal != nil {
		t.Fatal("esc should cancel")
	}
}

func TestRenderFitsScreen(t *testing.T) {
	sizes := [][2]int{{50, 14}, {71, 20}, {72, 20}, {80, 24}, {200, 60}}
	for _, s := range sizes {
		for tab := range numTabs {
			m := newSized(s[0], s[1])
			m.tab = tab
			m.env.DevMode = true
			checkFits(t, m.render(), s[0], s[1])

			m.pending = 3
			m, _ = press(t, m, "ctrl+c")
			checkFits(t, m.render(), s[0], s[1])
		}
	}
}

func TestTooSmall(t *testing.T) {
	m := newSized(30, 10)
	if !strings.Contains(m.render(), "too small") {
		t.Fatal("expected a too-small message")
	}
}

func checkFits(t *testing.T, out string, w, h int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Errorf("%dx%d: got %d lines, want %d", w, h, len(lines), h)
	}
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			t.Errorf("%dx%d: line %d is %d wide", w, h, i, lw)
		}
	}
}
