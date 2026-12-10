package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWideViewHasListAndPreviewWithoutSidebar(t *testing.T) {
	m := Model{Focus: FocusList, Screen: "sessions", SelectedIdx: map[string]int{}, Theme: DefaultTheme(), Width: 120, Height: 30}
	view := strip(m.View())
	if strings.Contains(view, "사이드바") {
		t.Fatal("removed sidebar rendered")
	}
	if !strings.Contains(view, "preview") || !strings.Contains(view, "tmux 세션") {
		t.Fatalf("expected two-pane list/preview view, got:\n%s", view)
	}
}

func TestCtrlOTogglesPreviewFocus(t *testing.T) {
	m := Model{Focus: FocusList, SelectedIdx: map[string]int{}}
	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlO})
	if next.(Model).Focus != FocusPreview {
		t.Fatal("Ctrl+O should move focus to the preview")
	}
	next, _ = next.(Model).handleKey(tea.KeyMsg{Type: tea.KeyCtrlO})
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
	m := Model{Focus: FocusPreview, Screen: "sessions", SelectedIdx: map[string]int{}}
	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if next.(Model).ActiveModal != ModalHelp {
		t.Fatal("preview focus must not swallow list keyboard actions")
	}
}

// Enter with the preview focused used to attach to targetForItem() directly —
// for a workspace that is a session that may not exist yet, for a bookmark a
// filesystem path. It must run the same action as Enter in the list.
func TestPreviewEnterOnWorkspaceCreatesSessionFirst(t *testing.T) {
	m := Model{
		Focus:       FocusPreview,
		Screen:      "workspaces",
		SelectedIdx: map[string]int{"workspaces": 0},
		Items:       []Item{{Kind: "workspaces", Key: "/tmp/my.app", Name: "my.app", Fields: []string{"/tmp/my.app", "Go"}}},
	}
	next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if next.(Model).PendingOp != "" {
		t.Fatal("must not quit/attach before the session exists")
	}
	if cmd == nil {
		t.Fatal("expected an ensure-session command")
	}
}

func TestQAlwaysQuits(t *testing.T) {
	for _, screen := range []string{"sessions", "workspaces", "windows", "panes", "bookmarks", "recent"} {
		m := Model{Focus: FocusList, Screen: screen, SelectedIdx: map[string]int{screen: 0}}
		_, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
		if cmd == nil {
			t.Fatalf("pressing 'q' on screen %s must return tea.Quit command", screen)
		}
	}
}

func TestEmergencyExit(t *testing.T) {
	for _, key := range []tea.KeyType{tea.KeyCtrlC, tea.KeyCtrlQ} {
		m := Model{Focus: FocusList, Screen: "sessions", SelectedIdx: map[string]int{"sessions": 0}, ActiveModal: ModalPrompt}
		_, cmd := m.handleKey(tea.KeyMsg{Type: key})
		if cmd == nil {
			t.Fatalf("emergency key %v must return tea.Quit command", key)
		}
	}
}

// Navigation must never shell out to tmux on the event loop: it only
// requests a reload, which Update turns into a background command.
func TestNavigationReloadsAsynchronously(t *testing.T) {
	m := Model{Screen: "windows", Session: "demo", SelectedIdx: map[string]int{}}
	next := m.popLevel()
	if next.Screen != "sessions" {
		t.Fatalf("popLevel should drop back to sessions, got %q", next.Screen)
	}
	if !next.reloadPending {
		t.Fatal("popLevel must request an async reload")
	}

	m = Model{Screen: "sessions", SelectedIdx: map[string]int{}}
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	_ = updated
	if cmd != nil {
		t.Fatal("no selection: nothing to drill into")
	}
	m.Items = []Item{{Kind: "sessions", Name: "demo"}}
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	um := updated.(Model)
	if um.Screen != "windows" || !um.loading || cmd == nil {
		t.Fatal("drilling into windows must dispatch a background reload")
	}
}

func TestStaleItemsLoadedMsgIsDropped(t *testing.T) {
	m := Model{Screen: "windows", Session: "demo", SelectedIdx: map[string]int{}, Items: []Item{{Name: "existing"}}, loadSeq: 2, loading: true}
	next, _ := m.Update(itemsLoadedMsg{seq: 1, screen: "windows", session: "demo", items: []Item{{Name: "stale"}}})
	nm := next.(Model)
	if len(nm.Items) != 1 || nm.Items[0].Name != "existing" {
		t.Fatal("a superseded itemsLoadedMsg must not overwrite the current items")
	}
	next, _ = m.Update(itemsLoadedMsg{seq: 2, screen: "sessions", items: []Item{{Name: "other"}}})
	if nm := next.(Model); nm.Items[0].Name != "existing" || nm.loading {
		t.Fatal("a result for another screen must be dropped and end the loading state")
	}
}

func TestFreshItemsLoadedMsgPopulatesItems(t *testing.T) {
	m := Model{Screen: "windows", Session: "demo", SelectedIdx: map[string]int{}, loadSeq: 1, loading: true}
	next, _ := m.Update(itemsLoadedMsg{seq: 1, screen: "windows", session: "demo", items: []Item{{Name: "win0"}}})
	nm := next.(Model)
	if len(nm.Items) != 1 || nm.Items[0].Name != "win0" || nm.loading {
		t.Fatal("a matching itemsLoadedMsg should populate Items")
	}
}

func TestSessionNameForStripsDecorationAndReservedCharacters(t *testing.T) {
	cases := map[string]string{"📁 my.app": "my-app", "💻 work": "work", "a:b": "a-b", "  ": "workspace"}
	for in, want := range cases {
		if got := sessionNameFor(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestConnectRecordsReconnectableRecentEntries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := Model{SelectedIdx: map[string]int{}}
	next, _ := m.connectAndQuit("proj:2", "")
	if r := next.(Model).Recent; len(r) != 1 || r[0].Kind != "sessions" || r[0].Key != "proj" {
		t.Fatalf("window target must be remembered as its session, got %+v", r)
	}
	next, _ = m.connectAndQuit("my-app", "/src/my.app")
	if r := next.(Model).Recent; r[0].Kind != "workspaces" || r[0].Key != "/src/my.app" || r[0].Name != "my-app" {
		t.Fatalf("workspace must be remembered by its directory, got %+v", r)
	}
}

func TestSessionNameSyntax(t *testing.T) {
	for _, bad := range []string{"", "a.b", "a:b", "-x", "=x", "a\x1bb"} {
		if sessionNameSyntaxError(bad) == "" {
			t.Errorf("%q should be rejected", bad)
		}
	}
	if sessionNameSyntaxError("work-1") != "" {
		t.Error("valid name rejected")
	}
}

func TestSanitizeLine(t *testing.T) {
	if got := sanitizeLine("a\x1b[2Jb\r\tc\nd"); strings.ContainsAny(got, "\x1b\r\t") || !strings.Contains(got, "\n") {
		t.Fatalf("got %q", got)
	}
}
