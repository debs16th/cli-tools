package main

import (
	"io"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWideViewHasListAndTerminalWithoutSidebar(t *testing.T) {
	m := Model{Focus: FocusList, Screen: "sessions", SelectedIdx: map[string]int{}, Theme: DefaultTheme(), Width: 120, Height: 30}
	view := strip(m.View())
	if strings.Contains(view, "사이드바") {
		t.Fatal("removed sidebar rendered")
	}
	if !strings.Contains(view, "preview") || !strings.Contains(view, "tmux 세션") {
		t.Fatalf("expected two-pane list/preview view, got:\n%s", view)
	}
}

func TestCtrlOReturnsTerminalFocusToList(t *testing.T) {
	m := Model{Focus: FocusTerminal, SelectedIdx: map[string]int{}}
	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlO})
	if next.(Model).Focus != FocusList {
		t.Fatal("Ctrl+O should return focus to the list")
	}
}

func TestCtrlArrowsMoveFocusWithoutConnecting(t *testing.T) {
	m := Model{Focus: FocusList, SelectedIdx: map[string]int{}}
	next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlRight})
	if cmd != nil || next.(Model).Focus != FocusPreview {
		t.Fatal("Ctrl+Right must move focus without starting a terminal command")
	}
	next, cmd = next.(Model).handleKey(tea.KeyMsg{Type: tea.KeyCtrlLeft})
	if cmd != nil || next.(Model).Focus != FocusList {
		t.Fatal("Ctrl+Left must return focus to the list")
	}
}

func TestMouseClicksOnlyMoveFocus(t *testing.T) {
	m := Model{
		Focus:       FocusList,
		Screen:      "sessions",
		SelectedIdx: map[string]int{"sessions": 0},
		Items:       []Item{{Kind: "sessions", Name: "demo"}},
		Theme:       DefaultTheme(),
		Width:       120,
		Height:      30,
	}
	l := m.layout()
	next, cmd := m.handleMouse(tea.MouseMsg{X: l.termX, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if cmd != nil || next.(Model).Focus != FocusPreview {
		t.Fatal("right-pane click must only move focus")
	}
	next, cmd = next.(Model).handleMouse(tea.MouseMsg{X: 0, Y: l.listY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if cmd != nil || next.(Model).Focus != FocusList {
		t.Fatal("left-list click must only move focus/select")
	}
}

func TestPreviewFocusKeepsListKeyboardActions(t *testing.T) {
	m := Model{
		Focus:       FocusPreview,
		Screen:      "sessions",
		SelectedIdx: map[string]int{},
	}
	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if next.(Model).ActiveModal != ModalHelp {
		t.Fatal("preview focus must not swallow list keyboard actions")
	}
}

func TestPTYEOFDoesNotScheduleAnotherRead(t *testing.T) {
	m := Model{Terminal: NewTerminalManager(), SelectedIdx: map[string]int{}}
	_, cmd := m.Update(ptyDataMsg{err: io.EOF})
	if cmd != nil {
		t.Fatal("EOF must stop the PTY read loop")
	}
}

func TestQAlwaysQuits(t *testing.T) {
	screens := []string{"sessions", "workspaces", "windows", "panes", "bookmarks", "recent"}
	for _, screen := range screens {
		m := Model{
			Focus:       FocusList,
			Screen:      screen,
			SelectedIdx: map[string]int{screen: 0},
			Terminal:    NewTerminalManager(),
		}
		_, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
		if cmd == nil {
			t.Fatalf("pressing 'q' on screen %s must return tea.Quit command", screen)
		}
	}
}

func TestEmergencyExit(t *testing.T) {
	keys := []tea.KeyType{tea.KeyCtrlC, tea.KeyCtrlQ}
	for _, key := range keys {
		m := Model{
			Focus:       FocusTerminal,
			Screen:      "sessions",
			SelectedIdx: map[string]int{"sessions": 0},
			Terminal:    NewTerminalManager(),
		}
		_, cmd := m.handleKey(tea.KeyMsg{Type: key})
		if cmd == nil {
			t.Fatalf("emergency key %v must return tea.Quit command", key)
		}
	}
}

func TestTerminalManagerTargetConcurrency(t *testing.T) {
	tm := NewTerminalManager()
	tm.target = "test-session"
	for i := 0; i < 100; i++ {
		target := tm.Target()
		if target != "test-session" {
			t.Fatalf("expected target 'test-session', got '%s'", target)
		}
	}
}

// popLevel and the sessions/windows "drill in" keys used to call
// reloadItems() straight from the key handler, which shells out to tmux —
// blocking Update() on every Left/Right press while someone was just
// browsing. They must hand back a Cmd instead of loading synchronously.
func TestPopLevelReturnsAsyncReloadInsteadOfBlocking(t *testing.T) {
	m := Model{Screen: "windows", Session: "demo", SelectedIdx: map[string]int{}}
	next, cmd := m.popLevel()
	if next.Screen != "sessions" {
		t.Fatalf("popLevel should drop back to sessions, got %q", next.Screen)
	}
	if cmd == nil {
		t.Fatal("popLevel must return a reload Cmd instead of blocking synchronously")
	}
}

func TestDrillIntoWindowsReturnsAsyncReload(t *testing.T) {
	m := Model{Screen: "sessions", SelectedIdx: map[string]int{}}
	_, cmd := m.handleSessionsKey("right", &Item{Name: "demo"})
	if cmd == nil {
		t.Fatal("drilling into windows must return a reload Cmd instead of blocking on tmux synchronously")
	}
}

// A itemsLoadedMsg answering a request for a screen/session/window the user
// has since navigated away from must be dropped rather than clobbering
// whatever's now on screen.
func TestStaleItemsLoadedMsgIsDropped(t *testing.T) {
	m := Model{Screen: "windows", Session: "demo", SelectedIdx: map[string]int{}, Items: []Item{{Name: "existing"}}}
	next, cmd := m.Update(itemsLoadedMsg{screen: "sessions", items: []Item{{Name: "stale"}}})
	nm := next.(Model)
	if cmd != nil {
		t.Fatal("a stale itemsLoadedMsg should not trigger further work")
	}
	if len(nm.Items) != 1 || nm.Items[0].Name != "existing" {
		t.Fatal("a stale itemsLoadedMsg must not overwrite the current items")
	}
}

func TestFreshItemsLoadedMsgPopulatesItems(t *testing.T) {
	m := Model{Screen: "windows", Session: "demo", SelectedIdx: map[string]int{}}
	next, _ := m.Update(itemsLoadedMsg{screen: "windows", session: "demo", items: []Item{{Name: "win0"}}})
	nm := next.(Model)
	if len(nm.Items) != 1 || nm.Items[0].Name != "win0" {
		t.Fatal("a matching itemsLoadedMsg should populate Items")
	}
}

