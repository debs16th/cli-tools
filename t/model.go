package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// Item mirrors the Python Item dataclass: one listable tmux/workspace entity.
type Item struct {
	Kind   string
	Key    string
	Name   string
	Active bool
	Fields []string
}

type FocusArea int

const (
	FocusSidebar FocusArea = iota
	FocusList
	// FocusPreview is visual focus only. It never consumes keyboard input;
	// list navigation keeps working and Enter connects as it does in the list.
	FocusPreview
)

// SidebarCategory is the left-hand navigation rail.
type SidebarCategory int

const (
	CatSessions SidebarCategory = iota
	CatWorkspaces
	CatWindowsPanes
	CatBookmarks
	CatRecent
)

var sidebarCategories = []SidebarCategory{CatSessions, CatWorkspaces, CatWindowsPanes, CatBookmarks, CatRecent}

func (c SidebarCategory) Icon() string {
	switch c {
	case CatSessions:
		return "💻"
	case CatWorkspaces:
		return "📁"
	case CatWindowsPanes:
		return "🪟"
	case CatBookmarks:
		return "⭐"
	case CatRecent:
		return "🕘"
	}
	return " "
}

func (c SidebarCategory) Label() string {
	switch c {
	case CatSessions:
		return "세션"
	case CatWorkspaces:
		return "작업공간"
	case CatWindowsPanes:
		return "창·패널"
	case CatBookmarks:
		return "북마크"
	case CatRecent:
		return "최근"
	}
	return ""
}

func (c SidebarCategory) LeaderHint() string {
	switch c {
	case CatSessions:
		return "gs"
	case CatWorkspaces:
		return "gw"
	case CatWindowsPanes:
		return "gp"
	case CatBookmarks:
		return "gb"
	case CatRecent:
		return "gr"
	}
	return ""
}

type ModalType int

const (
	ModalNone ModalType = iota
	ModalHelp
	ModalDetail
	ModalPrompt
	ModalConfirm
	ModalCommandMenu
	ModalServerInfo
)

type commandChoice struct{ id, label string }

var commandMenuChoices = []commandChoice{
	{"detach", "⏏️  현재 세션 분리 (Detach)"},
	{"1", "🔄 설정 다시 읽기"},
	{"2", "🖱 마우스 모드 전환"},
	{"3", "📊 상태줄 전환"},
	{"4", "🔢 창 번호 자동정렬 전환"},
	{"5", "ℹ️ 서버 정보"},
	{"6", "☠️ 전체 서버 종료"},
}

type Model struct {
	Focus       FocusArea
	Sidebar     SidebarCategory
	Screen      string // "sessions"|"windows"|"panes"|"clients"|"workspaces"|"bookmarks"|"recent"
	Session     string
	Window      string
	LastSession string

	SelectedIdx   map[string]int
	Items         []Item
	Message       string
	PreviewTarget string
	PreviewText   string

	Bookmarks []Bookmark
	Recent    []RecentEntry

	ActiveModal    ModalType
	ModalInput     textinput.Model
	PromptTitle    string
	PromptLabel    string
	PromptPurpose  string
	PromptTarget   string
	ConfirmText    string
	ConfirmPurpose string
	ConfirmTarget  string
	CommandMenuIdx int
	DetailLines    []string

	PendingLeader bool

	PendingOp     string
	PendingTarget string

	Width, Height int
	Theme         Theme

	// Background work. Handlers only *request* a reload or a preview
	// refresh; the Update wrapper turns requests into tea.Cmds so no tmux
	// subprocess (or workspace scan) ever runs on the event loop. Sequence
	// numbers let late results for superseded requests be dropped.
	reloadPending bool
	loading       bool
	loadSeq       int
	previewDirty  bool
	previewSeq    int
	lastLoad      time.Time
}

func InitialModel() Model {
	mi := textinput.New()
	mi.CharLimit = 60
	mi.Width = 50

	m := Model{
		Focus:       FocusList,
		Sidebar:     CatSessions,
		Screen:      "sessions",
		SelectedIdx: make(map[string]int),
		ModalInput:  mi,
		ActiveModal: ModalNone,
		Bookmarks:   LoadBookmarks(),
		Recent:      LoadRecent(),
		Theme:       DefaultTheme(),
	}
	// The first listing is loaded by Init's command, not synchronously
	// here, so the UI appears immediately even when tmux is slow.
	m.loadSeq = 1
	m.loading = true
	return m
}

func isEscKey(msg tea.KeyMsg) bool {
	return msg.Type == tea.KeyEscape || msg.Type == tea.KeyEsc || msg.String() == "esc" || msg.String() == "\x1b"
}

func isDrillView(view string) bool {
	switch view {
	case "windows", "panes", "clients":
		return true
	}
	return false
}

// isLiveView reports whether a screen shows tmux state that changes on its
// own and is therefore refreshed periodically.
func isLiveView(view string) bool {
	switch view {
	case "sessions", "windows", "panes", "clients":
		return true
	}
	return false
}

const (
	refreshInterval = time.Second
	previewDebounce = 60 * time.Millisecond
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

// ── Mouse Handling ───────────────────────────────────────────────────

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.ActiveModal != ModalNone {
		return m, nil
	}

	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		if msg.Button == tea.MouseButtonWheelUp {
			m.moveSelection(-1)
		} else {
			m.moveSelection(1)
		}
		return m, nil
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	l := m.layout()

	// Click in the left list.
	if msg.X >= l.listX && msg.X < l.listX+l.listW && msg.Y >= l.listY && msg.Y < l.listY+l.listHeight {
		m.Focus = FocusList
		idx := l.scroll + (msg.Y - l.listY)
		if idx >= 0 && idx < len(m.Items) {
			m.SelectedIdx[m.Screen] = idx
			m.refreshPreview()
		}
		return m, nil
	}

	// A right-pane click only changes focus. Connection is deliberately
	// keyboard-explicit (Enter in the list), so mouse exploration cannot
	// accidentally create or attach a tmux client.
	if l.isWide && msg.X >= l.termX && msg.X < m.Width && msg.Y >= 0 && msg.Y < m.Height-1 {
		m.Focus = FocusPreview
		return m, nil
	}

	return m, nil
}

// moveSelection moves the cursor by delta, wrapping around the list.
func (m *Model) moveSelection(delta int) {
	if len(m.Items) == 0 {
		return
	}
	n := len(m.Items)
	m.SelectedIdx[m.Screen] = ((m.SelectedIdx[m.Screen]+delta)%n + n) % n
	m.refreshPreview()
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

// runAction runs a mutating tmux command in the background and reports its
// status line through actionDoneMsg (which also reloads the list).
func (m Model) runAction(fn func() string) (tea.Model, tea.Cmd) {
	return m, func() tea.Msg { return actionDoneMsg{message: fn()} }
}

func bookmarksToItems(bms []Bookmark) []Item {
	items := make([]Item, 0, len(bms))
	for _, b := range bms {
		items = append(items, Item{Kind: "bookmarks", Key: b.Path, Name: b.Name, Active: false, Fields: []string{b.Path, b.Shortcut}})
	}
	return items
}

func recentToItems(entries []RecentEntry) []Item {
	items := make([]Item, 0, len(entries))
	for _, e := range entries {
		items = append(items, Item{Kind: "recent", Key: e.Key, Name: e.Name, Active: false, Fields: []string{e.Kind, e.LastUsed.Format("2006-01-02 15:04")}})
	}
	return items
}

func (m Model) selectedItem() *Item {
	idx := m.SelectedIdx[m.Screen]
	if idx < 0 || idx >= len(m.Items) {
		return nil
	}
	return &m.Items[idx]
}

// targetForItem returns the tmux target the preview pane captures for item.
func (m Model) targetForItem(item *Item) string {
	if item == nil {
		return ""
	}
	switch m.Screen {
	case "sessions":
		return item.Name
	case "windows":
		return m.Session + ":" + item.Key
	case "panes":
		return item.Key
	case "workspaces", "bookmarks":
		return sessionNameFor(item.Name)
	case "recent":
		if len(item.Fields) > 0 && item.Fields[0] == "workspaces" {
			return sessionNameFor(item.Name)
		}
		return item.Key
	}
	return item.Name
}

// sessionNameFor derives a valid tmux session name from a workspace or
// bookmark label: tmux reserves "." and ":" in targets, and bookmark labels
// carry a decorative emoji prefix that must not leak into the session name
// (it would create "📁 proj" instead of reusing "proj").
func sessionNameFor(label string) string {
	for _, prefix := range []string{"💻 ", "📁 ", "⭐ "} {
		label = strings.TrimPrefix(label, prefix)
	}
	name := strings.TrimSpace(strings.NewReplacer(".", "-", ":", "-").Replace(label))
	if name == "" {
		name = "workspace"
	}
	return name
}

// sessionReadyMsg reports that a tmux session — created first if it didn't
// already exist — is ready to attach to.
type sessionReadyMsg struct {
	sessName string
	dir      string // workspace directory the session was opened for, if any
	err      string
	warn     bool // true = "⚠️" (session no longer exists, not created), false = "❌" (tmux failure)
}

// ensureSessionCmd moves tmux's has-session/new-session shell-outs off the
// Update() path. If create is false, a missing session is reported as a
// warning instead of being created (used for "최근" entries that name an
// exact session, where conjuring a same-named session back would be wrong).
func ensureSessionCmd(sessName, dir string, create bool) tea.Cmd {
	return func() tea.Msg {
		if !HasSession(sessName) {
			if !create {
				return sessionReadyMsg{sessName: sessName, err: "세션이 더 이상 존재하지 않습니다.", warn: true}
			}
			args := []string{"new-session", "-d", "-s", sessName}
			if dir != "" {
				if st, err := os.Stat(dir); err == nil && st.IsDir() {
					args = append(args, "-c", dir)
				} else {
					dir = ""
				}
			}
			_, stderr, ok := tmuxRun(args...)
			if !ok {
				return sessionReadyMsg{sessName: sessName, err: tmuxErrMsg("", stderr)}
			}
		}
		return sessionReadyMsg{sessName: sessName, dir: dir}
	}
}

// connectAndQuit records the connection in the recent list and exits; main
// then attaches/switches the real terminal to target. dir is the workspace
// directory when the session was opened from one.
func (m Model) connectAndQuit(target, dir string) (tea.Model, tea.Cmd) {
	if dir != "" {
		m.Recent = RecordRecent(m.Recent, "workspaces", dir, target)
	} else {
		// "sess:1" / "sess:1.%3" → remember the session itself, which is
		// what a recent entry can reconnect to later.
		session := target
		if idx := strings.IndexByte(session, ':'); idx != -1 {
			session = session[:idx]
		}
		if session != "" && !strings.HasPrefix(session, "%") {
			m.Recent = RecordRecent(m.Recent, "sessions", session, session)
		}
	}
	SaveRecent(m.Recent)
	m.PendingOp = "connect"
	m.PendingTarget = target
	return m, tea.Quit
}

func (m Model) detachAndQuit() (tea.Model, tea.Cmd) {
	m.PendingOp = "detach"
	return m, tea.Quit
}

func (m Model) tryDetach() (tea.Model, tea.Cmd) {
	if os.Getenv("TMUX") != "" {
		return m.detachAndQuit()
	}
	m.Message = "tmux 안에서 실행 중일 때만 분리할 수 있습니다."
	return m, nil
}

func (m *Model) openPrompt(title, label, placeholder, purpose, target string) {
	m.ActiveModal = ModalPrompt
	m.PromptTitle = title
	m.PromptLabel = label
	m.PromptPurpose = purpose
	m.PromptTarget = target
	m.ModalInput.Reset()
	m.ModalInput.Placeholder = placeholder
	m.ModalInput.Focus()
}

func (m *Model) openConfirm(text, purpose, target string) {
	m.ActiveModal = ModalConfirm
	m.ConfirmText = text
	m.ConfirmPurpose = purpose
	m.ConfirmTarget = target
}

// addBookmark appends a bookmark unless the same path is already saved.
func (m *Model) addBookmark(name, path string) {
	for _, b := range m.Bookmarks {
		if b.Path == path && b.Name == name {
			m.Message = "⭐  이미 북마크에 있습니다."
			return
		}
	}
	m.Bookmarks = append(append([]Bookmark{}, m.Bookmarks...), Bookmark{Name: name, Path: path})
	SaveBookmarks(m.Bookmarks)
	m.Message = "✅  북마크에 추가했습니다."
}

// ── Sidebar navigation ──────────────────────────────────────────────

func (m Model) jumpSidebar(cat SidebarCategory) Model {
	if cat == CatWindowsPanes {
		return m.jumpWindowsPanes()
	}
	m.Sidebar = cat
	switch cat {
	case CatSessions:
		m.Screen = "sessions"
	case CatWorkspaces:
		m.Screen = "workspaces"
	case CatBookmarks:
		m.Screen = "bookmarks"
	case CatRecent:
		m.Screen = "recent"
	}
	m.Session, m.Window = "", ""
	m.Message = ""
	m.reloadItems()
	return m
}

func (m Model) jumpWindowsPanes() Model {
	if m.LastSession == "" {
		m.Message = "⚠️  먼저 세션을 선택하세요."
		return m
	}
	m.Sidebar = CatWindowsPanes
	m.Session = m.LastSession
	m.Window = ""
	m.Screen = "windows"
	m.Message = ""
	m.reloadItems()
	return m
}

func (m Model) cycleSidebar(dir int) Model {
	views := []SidebarCategory{CatSessions, CatWorkspaces, CatBookmarks, CatRecent}
	idx := 0
	for i, c := range views {
		if c == m.Sidebar {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(views)) % len(views)
	return m.jumpSidebar(views[idx])
}

func (m Model) popLevel() Model {
	switch m.Screen {
	case "panes":
		m.Screen = "windows"
		m.Window = ""
	case "windows", "clients":
		m.Screen = "sessions"
		m.Session = ""
		m.Sidebar = CatSessions
	}
	m.reloadItems()
	return m
}

// ── Key Dispatch ────────────────────────────────────────────────────

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()

	// 1. Unconditional Emergency Exit: Ctrl+C / Ctrl+Q always quit.
	if k == "ctrl+c" || k == "ctrl+q" {
		return m, tea.Quit
	}

	// 2. Modals Key Dispatch
	if m.ActiveModal != ModalNone {
		return m.handleModalKey(msg, k)
	}

	// 3. 'q' ALWAYS quits immediately from normal navigation views
	if k == "q" {
		return m, tea.Quit
	}

	// 4. Left/Right Pane Focus Switching (Ctrl+O toggles)
	if k == "ctrl+o" {
		if m.Focus == FocusPreview {
			m.Focus = FocusList
		} else {
			m.Focus = FocusPreview
		}
		return m, nil
	}

	if m.Focus == FocusPreview {
		if k == "left" || k == "h" || k == "ctrl+left" || k == "alt+left" || isEscKey(msg) || k == "shift+tab" {
			m.Focus = FocusList
			return m, nil
		}
		if k == "enter" || k == "right" || k == "l" {
			// Same action as Enter in the list, so a workspace/bookmark
			// gets its session created and a pane its window selected.
			return m.handleViewKey("enter")
		}
	}

	if k == "ctrl+right" {
		m.Focus = FocusPreview
		return m, nil
	}
	if k == "ctrl+left" || k == "alt+left" {
		m.Focus = FocusList
		return m, nil
	}

	if (k == "right" || k == "l") && !isDrillView(m.Screen) {
		m.Focus = FocusPreview
		return m, nil
	}

	// 5. Navigation Leader key (gs, gw, gp, gb, gr)
	if m.PendingLeader {
		m.PendingLeader = false
		switch k {
		case "s":
			return m.jumpSidebar(CatSessions), nil
		case "w":
			return m.jumpSidebar(CatWorkspaces), nil
		case "p":
			return m.jumpWindowsPanes(), nil
		case "b":
			return m.jumpSidebar(CatBookmarks), nil
		case "r":
			return m.jumpSidebar(CatRecent), nil
		}
		return m, nil
	}
	if k == "g" {
		m.PendingLeader = true
		return m, nil
	}

	// 6. 1-9 fast session jump
	if m.Screen == "sessions" && len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		idx := int(k[0] - '1')
		if idx < len(m.Items) {
			return m.connectAndQuit(m.Items[idx].Name, "")
		}
		m.Message = fmt.Sprintf("⚠️  %s번 세션이 없습니다.", k)
		return m, nil
	}

	// 7. List cursor navigation
	if k == "up" || k == "k" {
		m.moveSelection(-1)
		return m, nil
	}
	if k == "down" || k == "j" {
		m.moveSelection(1)
		return m, nil
	}
	if k == "left" || k == "backspace" || isEscKey(msg) {
		if isDrillView(m.Screen) {
			return m.popLevel(), nil
		}
		if isEscKey(msg) {
			return m, tea.Quit
		}
		return m, nil
	}
	if k == "?" {
		m.ActiveModal = ModalHelp
		return m, nil
	}
	if k == "i" {
		if item := m.selectedItem(); item != nil {
			m.DetailLines = detailFor(*item)
			m.ActiveModal = ModalDetail
		}
		return m, nil
	}
	if k == "/" {
		if len(m.Items) > 0 {
			m.openPrompt("🔎  검색", "검색", "이름 또는 명령", "search", "")
		}
		return m, nil
	}
	if k == ":" {
		m.ActiveModal = ModalCommandMenu
		m.CommandMenuIdx = 0
		return m, nil
	}
	if k == "t" && m.Screen != "clients" {
		return m.tryDetach()
	}
	if k == "d" && (m.Screen == "sessions" || m.Screen == "windows" || m.Screen == "panes") {
		return m.tryDetach()
	}
	if k == "w" {
		return m.jumpSidebar(CatWorkspaces), nil
	}
	if k == "tab" {
		return m.cycleSidebar(1), nil
	}
	if k == "shift+tab" {
		return m.cycleSidebar(-1), nil
	}

	return m.handleViewKey(k)
}

func (m Model) handleViewKey(k string) (tea.Model, tea.Cmd) {
	item := m.selectedItem()
	switch m.Screen {
	case "sessions":
		return m.handleSessionsKey(k, item)
	case "windows":
		if m.Session == "" {
			return m, nil
		}
		return m.handleWindowsKey(k, item)
	case "panes":
		if item == nil {
			return m, nil
		}
		return m.handlePanesKey(k, item)
	case "clients":
		if item == nil {
			return m, nil
		}
		return m.handleClientsKey(k, item)
	case "workspaces":
		return m.handleWorkspacesKey(k, item)
	case "bookmarks":
		return m.handleBookmarksKey(k, item)
	case "recent":
		return m.handleRecentKey(k, item)
	}
	return m, nil
}

func (m Model) handleSessionsKey(k string, item *Item) (tea.Model, tea.Cmd) {
	switch k {
	case "C":
		m.Screen = "clients"
		m.reloadItems()
	case "n":
		m.openPrompt("✨  새 세션", "이름", "예: work", "new_session", "")
	case "e":
		if item != nil {
			m.openPrompt("✏️  세션 이름 변경", "새 이름", item.Name, "rename_session", item.Name)
		}
	case "G":
		if item != nil {
			m.openPrompt("🔗  그룹 세션 복제", "새 이름", item.Name+"-copy", "clone_group", item.Name)
		}
	case "x":
		if item != nil {
			m.openConfirm(fmt.Sprintf("'%s' 세션을 종료할까요?", item.Name), "kill_session", item.Name)
		}
	case "X":
		if item != nil {
			m.openConfirm(fmt.Sprintf("'%s' 외의 모든 세션을 종료할까요?", item.Name), "kill_session_others", item.Name)
		}
	case "a":
		if item != nil {
			path := ""
			if len(item.Fields) >= 5 {
				path = item.Fields[4]
			}
			m.addBookmark(item.Name, path)
			m.reloadItems()
		}
	case "right", " ":
		if item != nil {
			m.Session = item.Name
			m.LastSession = item.Name
			m.Window = ""
			m.Screen = "windows"
			m.Sidebar = CatWindowsPanes
			m.reloadItems()
		}
	case "enter":
		if item != nil {
			return m.connectAndQuit(item.Name, "")
		}
	}
	return m, nil
}

func (m Model) handleWindowsKey(k string, item *Item) (tea.Model, tea.Cmd) {
	var target string
	if item != nil {
		target = m.Session + ":" + item.Key
	}
	switch k {
	case "n":
		session := m.Session
		return m.runAction(func() string {
			return tmuxAction("새 창을 만들었습니다.", "new-window", "-d", "-t", exactSession(session)+":")
		})
	case "e":
		if item != nil {
			m.openPrompt("✏️  창 이름 변경", "새 이름", item.Name, "rename_window", target)
		}
	case "x":
		if item != nil {
			m.openConfirm(fmt.Sprintf("'%s' 창을 종료할까요?", item.Name), "kill_window", target)
		}
	case "m":
		if item != nil {
			m.openPrompt("↕  창 이동", "대상 번호", "예: 2", "move_window", target)
		}
	case "s":
		if item != nil {
			m.openPrompt("🔀  창 교환", "대상 번호", "예: 2", "swap_window", target)
		}
	case "l":
		if item != nil {
			m.openPrompt("🔗  다른 세션에 연결", "대상 세션", "세션 이름", "link_window", target)
		}
	case "u":
		if item != nil {
			m.openConfirm("이 창의 현재 연결을 해제할까요?", "unlink_window", target)
		}
	case "b":
		if item != nil {
			m.openPrompt("📤  새 세션으로 분리", "세션 이름", m.Session+"-"+item.Key, "separate_window", target)
		}
	case "right", " ":
		if item != nil {
			m.Window = item.Key
			m.Screen = "panes"
			m.reloadItems()
		}
	case "enter":
		if item != nil {
			return m.connectAndQuit(target, "")
		}
	}
	return m, nil
}

func (m Model) handlePanesKey(k string, item *Item) (tea.Model, tea.Cmd) {
	pane := item.Key
	window := m.Session + ":" + m.Window
	switch k {
	case "v", "h":
		flag := "-h"
		if k == "h" {
			flag = "-v"
		}
		return m.runAction(func() string {
			return tmuxAction("패널을 분할했습니다.", "split-window", "-d", flag, "-t", pane)
		})
	case "e":
		m.openPrompt("✏️  패널 제목 변경", "제목", item.Name, "rename_pane", pane)
	case "x":
		m.openConfirm("이 패널과 실행 중인 작업을 종료할까요?", "kill_pane", pane)
	case "z":
		return m.runAction(func() string {
			return tmuxAction("확대 상태를 전환했습니다.", "resize-pane", "-Z", "-t", pane)
		})
	case "H", "J", "K", "L":
		dir := map[string]string{"H": "-L", "J": "-D", "K": "-U", "L": "-R"}[k]
		return m.runAction(func() string {
			return tmuxAction("패널 크기를 조절했습니다.", "resize-pane", dir, "5", "-t", pane)
		})
	case "R":
		return m.runAction(func() string {
			return tmuxAction("패널 배치를 회전했습니다.", "rotate-window", "-t", window)
		})
	case "b":
		return m.runAction(func() string {
			return tmuxAction("패널을 새 창으로 분리했습니다.", "break-pane", "-d", "-s", pane)
		})
	case "m":
		m.openPrompt("📥  다른 창에 합치기", "대상", "세션:창번호", "join_pane", pane)
	case "y":
		return m.runAction(func() string { return CopyPane(pane) })
	case "[":
		_, stderr, ok := tmuxRun("copy-mode", "-t", pane)
		if !ok {
			m.Message = "❌  " + tmuxErrMsg("", stderr)
			return m, nil
		}
		tmuxRun("select-pane", "-t", pane)
		return m.connectAndQuit(window, "")
	case "enter":
		tmuxRun("select-pane", "-t", pane)
		return m.connectAndQuit(window, "")
	}
	return m, nil
}

func (m Model) handleClientsKey(k string, item *Item) (tea.Model, tea.Cmd) {
	switch k {
	case "t":
		return m.tryDetach()
	case "d":
		m.openConfirm(fmt.Sprintf("'%s'을 분리할까요?", item.Name), "detach_client", item.Key)
	case "D":
		m.openConfirm(fmt.Sprintf("'%s'만 남기고 다른 클라이언트를 모두 분리할까요?", item.Name), "detach_client_others", item.Key)
	case "s":
		session := ""
		if len(item.Fields) > 0 {
			session = item.Fields[0]
		}
		m.openPrompt("🔀  클라이언트 이동", "대상 세션", session, "switch_client", item.Key)
	}
	return m, nil
}

func workspacePath(item *Item) string {
	if len(item.Fields) > 0 {
		return item.Fields[0]
	}
	return item.Key
}

func (m Model) handleWorkspacesKey(k string, item *Item) (tea.Model, tea.Cmd) {
	if item == nil {
		return m, nil
	}
	switch k {
	case "enter":
		return m, ensureSessionCmd(sessionNameFor(item.Name), workspacePath(item), true)
	case "a":
		m.addBookmark(item.Name, workspacePath(item))
	}
	return m, nil
}

func (m Model) handleBookmarksKey(k string, item *Item) (tea.Model, tea.Cmd) {
	if item == nil {
		return m, nil
	}
	switch k {
	case "enter":
		return m, ensureSessionCmd(sessionNameFor(item.Name), item.Key, true)
	case "d":
		idx := m.SelectedIdx[m.Screen]
		m.openConfirm(fmt.Sprintf("북마크 '%s'를 삭제할까요?", item.Name), "delete_bookmark", strconv.Itoa(idx))
	}
	return m, nil
}

func (m Model) handleRecentKey(k string, item *Item) (tea.Model, tea.Cmd) {
	if item == nil || k != "enter" {
		return m, nil
	}
	kind := ""
	if len(item.Fields) > 0 {
		kind = item.Fields[0]
	}
	if kind == "sessions" {
		return m, ensureSessionCmd(item.Key, "", false)
	}
	return m, ensureSessionCmd(sessionNameFor(item.Name), item.Key, true)
}

// ── Modal Key Dispatch ──────────────────────────────────────────────

func (m Model) handleModalKey(msg tea.KeyMsg, k string) (tea.Model, tea.Cmd) {
	switch m.ActiveModal {
	case ModalHelp, ModalDetail, ModalServerInfo:
		m.ActiveModal = ModalNone
		return m, nil

	case ModalPrompt:
		if isEscKey(msg) {
			m.ActiveModal = ModalNone
			m.ModalInput.Reset()
			return m, nil
		}
		if k == "enter" {
			value := strings.TrimSpace(m.ModalInput.Value())
			m.ActiveModal = ModalNone
			m.ModalInput.Reset()
			return m.handlePromptSubmit(value)
		}
		if k == "ctrl+u" {
			m.ModalInput.Reset()
			return m, nil
		}
		var cmd tea.Cmd
		m.ModalInput, cmd = m.ModalInput.Update(msg)
		return m, cmd

	case ModalConfirm:
		purpose := m.ConfirmPurpose
		target := m.ConfirmTarget
		m.ActiveModal = ModalNone
		if k == "y" || k == "Y" {
			return m.handleConfirmSubmit(purpose, target)
		}
		return m, nil

	case ModalCommandMenu:
		if isEscKey(msg) {
			m.ActiveModal = ModalNone
			return m, nil
		}
		if k == "d" || k == "t" {
			m.ActiveModal = ModalNone
			return m.tryDetach()
		}
		if k == "up" || k == "k" {
			m.CommandMenuIdx = (m.CommandMenuIdx - 1 + len(commandMenuChoices)) % len(commandMenuChoices)
			return m, nil
		}
		if k == "down" || k == "j" {
			m.CommandMenuIdx = (m.CommandMenuIdx + 1) % len(commandMenuChoices)
			return m, nil
		}
		if k == "enter" {
			id := commandMenuChoices[m.CommandMenuIdx].id
			m.ActiveModal = ModalNone
			return m.handleCommandMenuSubmit(id)
		}
		// Number keys pick a menu entry directly, as the [n] labels suggest.
		for i, c := range commandMenuChoices {
			if c.id == k {
				m.CommandMenuIdx = i
				m.ActiveModal = ModalNone
				return m.handleCommandMenuSubmit(c.id)
			}
		}
		return m, nil
	}
	return m, nil
}

// exactSession turns a session name into an exact-match target: a bare name
// is also matched as a prefix / pattern by tmux, so "web" could hit "webapp".
func exactSession(name string) string { return "=" + name }

func (m Model) handlePromptSubmit(value string) (tea.Model, tea.Cmd) {
	purpose, target := m.PromptPurpose, m.PromptTarget
	session := m.Session

	switch purpose {
	case "search":
		if value == "" {
			return m, nil
		}
		needle := strings.ToLower(value)
		n := len(m.Items)
		start := m.SelectedIdx[m.Screen]
		// Search forward from the item after the cursor so repeating the
		// same query steps through every match.
		for off := 1; off <= n; off++ {
			i := (start + off) % n
			if strings.Contains(strings.ToLower(strings.Join(detailFor(m.Items[i]), " ")), needle) {
				m.SelectedIdx[m.Screen] = i
				m.refreshPreview()
				return m, nil
			}
		}
		m.Message = fmt.Sprintf("⚠️  '%s'을 찾지 못했습니다.", value)
		return m, nil

	case "new_session":
		if errMsg := sessionNameSyntaxError(value); errMsg != "" {
			m.Message = "⚠️  " + errMsg
			return m, nil
		}
		return m, func() tea.Msg {
			if HasSession(value) {
				return sessionReadyMsg{err: fmt.Sprintf("'%s' 세션이 이미 있습니다.", value), warn: true}
			}
			return ensureSessionCmd(value, "", true)()
		}

	case "rename_session":
		if value == "" || value == target {
			return m, nil
		}
		if errMsg := sessionNameSyntaxError(value); errMsg != "" {
			m.Message = "⚠️  " + errMsg
			return m, nil
		}
		return m.runAction(func() string {
			if errMsg := SessionNameError(value, target); errMsg != "" {
				return "⚠️  " + errMsg
			}
			return tmuxAction(fmt.Sprintf("'%s'으로 변경했습니다.", value), "rename-session", "-t", exactSession(target), value)
		})

	case "clone_group":
		if errMsg := sessionNameSyntaxError(value); errMsg != "" {
			m.Message = "⚠️  " + errMsg
			return m, nil
		}
		return m.runAction(func() string {
			if errMsg := SessionNameError(value, ""); errMsg != "" {
				return "⚠️  " + errMsg
			}
			return tmuxAction("그룹 세션을 만들었습니다.", "new-session", "-d", "-t", exactSession(target), "-s", value)
		})

	case "rename_window":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("창 이름을 변경했습니다.", "rename-window", "-t", target, value)
			})
		}

	case "move_window", "swap_window":
		if value != "" {
			cmdName := "move-window"
			if purpose == "swap_window" {
				cmdName = "swap-window"
			}
			return m.runAction(func() string {
				return tmuxAction("창 위치를 변경했습니다.", cmdName, "-s", target, "-t", session+":"+value)
			})
		}

	case "link_window":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("창을 연결했습니다.", "link-window", "-s", target, "-t", value+":")
			})
		}

	case "separate_window":
		if value != "" {
			return m.runAction(func() string { return SeparateWindow(target, value) })
		}

	case "rename_pane":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("제목을 변경했습니다.", "select-pane", "-t", target, "-T", value)
			})
		}

	case "join_pane":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("패널을 합쳤습니다.", "join-pane", "-d", "-s", target, "-t", value)
			})
		}

	case "switch_client":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("클라이언트를 이동했습니다.", "switch-client", "-c", target, "-t", value)
			})
		}

	case "kill_server":
		if value == "KILL" {
			tmuxRun("kill-server")
			return m, tea.Quit
		}
		if value != "" {
			m.Message = "서버 종료를 취소했습니다."
		}
	}

	return m, nil
}

func (m Model) handleConfirmSubmit(purpose, target string) (tea.Model, tea.Cmd) {
	var args []string
	var success string
	switch purpose {
	case "kill_session":
		success, args = "세션을 종료했습니다.", []string{"kill-session", "-t", exactSession(target)}
	case "kill_session_others":
		success, args = "세션을 종료했습니다.", []string{"kill-session", "-a", "-t", exactSession(target)}
	case "kill_window":
		success, args = "창을 종료했습니다.", []string{"kill-window", "-t", target}
	case "unlink_window":
		success, args = "연결을 해제했습니다.", []string{"unlink-window", "-t", target}
	case "kill_pane":
		success, args = "패널을 종료했습니다.", []string{"kill-pane", "-t", target}
	case "detach_client":
		success, args = "클라이언트를 분리했습니다.", []string{"detach-client", "-t", target}
	case "detach_client_others":
		success, args = "다른 클라이언트를 모두 분리했습니다.", []string{"detach-client", "-a", "-t", target}
	case "delete_bookmark":
		idx, _ := strconv.Atoi(target)
		if idx >= 0 && idx < len(m.Bookmarks) {
			m.Bookmarks = append(append([]Bookmark{}, m.Bookmarks[:idx]...), m.Bookmarks[idx+1:]...)
			SaveBookmarks(m.Bookmarks)
			m.Message = "✅  북마크를 삭제했습니다."
		}
		m.reloadItems()
		return m, nil
	default:
		return m, nil
	}
	return m.runAction(func() string { return tmuxAction(success, args...) })
}

// serverInfoMsg carries `tmux info` output for the server-info modal.
type serverInfoMsg struct{ lines []string }

func (m Model) handleCommandMenuSubmit(id string) (tea.Model, tea.Cmd) {
	switch id {
	case "detach":
		return m.tryDetach()
	case "1":
		home, _ := os.UserHomeDir()
		conf := filepath.Join(home, ".tmux.conf")
		return m.runAction(func() string {
			return tmuxAction("설정을 다시 읽었습니다.", "source-file", conf)
		})
	case "2":
		return m.runAction(func() string { return ToggleOption("mouse") })
	case "3":
		return m.runAction(func() string { return ToggleOption("status") })
	case "4":
		return m.runAction(func() string { return ToggleOption("renumber-windows") })
	case "5":
		m.Message = "⏳  서버 정보를 불러오는 중..."
		return m, func() tea.Msg {
			info, err := ServerInfo()
			if err != nil {
				return serverInfoMsg{lines: []string{err.Error()}}
			}
			return serverInfoMsg{lines: strings.Split(strings.TrimRight(info, "\n"), "\n")}
		}
	case "6":
		m.openPrompt("☠️  전체 서버 종료", "확인", "KILL 입력", "kill_server", "")
		return m, nil
	}
	return m, nil
}
