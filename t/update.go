package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type tickMsg time.Time

// tickCmd drives the periodic refresh of live tmux views. It runs once per
// second: nothing on screen animates, so a faster tick only re-renders the
// whole UI for nothing.
func tickCmd() tea.Cmd {
	return tea.Tick(refreshInterval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type previewDebounceMsg struct{ seq int }

// actionDoneMsg carries the status line of a tmux action that ran in the
// background (rename, kill, split, ...).
type actionDoneMsg struct{ message string }

func (m Model) Init() tea.Cmd {
	return tea.Batch(tickCmd(), textinput.Blink, reloadItemsCmd(m.loadSeq, m.Screen, m.Session, m.Window))
}

// Update dispatches msg, then launches any reload / preview work the handler
// requested.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	nm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	var cmds []tea.Cmd
	if nm.reloadPending {
		nm.reloadPending = false
		nm.loadSeq++
		nm.loading = true
		cmds = append(cmds, reloadItemsCmd(nm.loadSeq, nm.Screen, nm.Session, nm.Window))
	}
	if nm.previewDirty {
		// Debounce: holding an arrow key must not fork one capture-pane
		// per row; only the row the cursor settles on is captured.
		nm.previewDirty = false
		nm.previewSeq++
		seq := nm.previewSeq
		cmds = append(cmds, tea.Tick(previewDebounce, func(time.Time) tea.Msg { return previewDebounceMsg{seq: seq} }))
	}
	if len(cmds) == 0 {
		return nm, cmd
	}
	return nm, tea.Batch(append(cmds, cmd)...)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		return m, nil

	case sessionReadyMsg:
		if msg.err != "" {
			icon := "❌  "
			if msg.warn {
				icon = "⚠️  "
			}
			m.Message = icon + msg.err
			return m, nil
		}
		return m.connectAndQuit(msg.sessName, msg.dir)

	case actionDoneMsg:
		m.Message = msg.message
		m.reloadItems()
		return m, nil

	case serverInfoMsg:
		m.Message = ""
		m.DetailLines = msg.lines
		m.ActiveModal = ModalServerInfo
		return m, nil

	case itemsLoadedMsg:
		// Only the newest request counts: an older one may describe a screen
		// the user has left, or tmux state that is already out of date.
		if msg.seq != m.loadSeq {
			return m, nil
		}
		m.loading = false
		m.lastLoad = time.Now()
		if msg.screen != m.Screen || msg.session != m.Session || msg.window != m.Window {
			return m, nil
		}
		if msg.err != nil {
			m.Items = nil
			m.Message = "❌  " + msg.err.Error()
		} else {
			m.Items = msg.items
		}
		m.clampSelection()
		m.refreshPreview()
		return m, nil

	case tickMsg:
		if isLiveView(m.Screen) && !m.loading && time.Since(m.lastLoad) >= refreshInterval {
			m.reloadPending = true
		}
		return m, tickCmd()

	case previewDebounceMsg:
		if msg.seq != m.previewSeq || m.PreviewTarget == "" {
			return m, nil
		}
		return m, fetchPreviewCmd(m.PreviewTarget)

	case previewResultMsg:
		// Cursor movement can outrun a single capture-pane round trip, so a
		// result for a target we've since navigated away from is stale —
		// applying it would flash an older selection's screen back onto the
		// current one.
		if msg.target == "" || msg.target != m.PreviewTarget {
			return m, nil
		}
		if msg.err != nil {
			m.PreviewText = "아직 실행 중인 tmux 세션이 아닙니다.\n\nEnter를 누르면 세션을 만들고 연결합니다."
			return m, nil
		}
		text := strings.TrimRight(msg.text, "\n")
		if text == "" {
			text = "(터미널 출력이 없습니다)"
		}
		m.PreviewText = text
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}
	return m, nil
}

func (m *Model) clampSelection() {
	if m.SelectedIdx == nil {
		m.SelectedIdx = make(map[string]int)
	}
	idx := m.SelectedIdx[m.Screen]
	if idx >= len(m.Items) {
		idx = len(m.Items) - 1
	}
	if idx < 0 {
		idx = 0
	}
	m.SelectedIdx[m.Screen] = idx
}

// reloadItems refreshes the list. Bookmarks and recent entries live in memory
// and are applied immediately; tmux views and the workspace scan are loaded
// in the background (see Update).
func (m *Model) reloadItems() {
	switch m.Screen {
	case "bookmarks":
		m.Items = bookmarksToItems(m.Bookmarks)
	case "recent":
		m.Items = recentToItems(m.Recent)
	default:
		m.reloadPending = true
		return
	}
	m.lastLoad = time.Now()
	m.clampSelection()
	m.refreshPreview()
}

// itemsLoadedMsg carries the result of an async LoadItems() call, tagged
// with the request sequence number and the screen/session/window it was
// requested for.
type itemsLoadedMsg struct {
	seq     int
	screen  string
	session string
	window  string
	items   []Item
	err     error
}

func reloadItemsCmd(seq int, screen, session, window string) tea.Cmd {
	return func() tea.Msg {
		items, err := LoadItems(screen, session, window)
		return itemsLoadedMsg{seq: seq, screen: screen, session: session, window: window, items: items, err: err}
	}
}

// refreshPreview only records which target the preview should show next; it
// never shells out to tmux itself (capture-pane is a subprocess round trip).
// The Update wrapper debounces the request into a fetchPreviewCmd.
func (m *Model) refreshPreview() {
	target := m.targetForItem(m.selectedItem())
	m.PreviewTarget = target
	if target == "" {
		m.PreviewText = "선택한 항목의 화면이 여기에 표시됩니다.\n\nEnter를 누르면 해당 tmux 세션으로 전환합니다."
		m.previewDirty = false
		return
	}
	m.previewDirty = true
}

type previewResultMsg struct {
	target string
	text   string
	err    error
}

func fetchPreviewCmd(target string) tea.Cmd {
	return func() tea.Msg {
		if target == "" {
			return previewResultMsg{}
		}
		text, err := CapturePane(target)
		return previewResultMsg{target: target, text: text, err: err}
	}
}
