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
	// list navigation remains usable until Enter opens a real PTY.
	FocusPreview
	FocusTerminal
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

type Tab struct {
	ID           string
	Title        string
	Sidebar      SidebarCategory
	Screen       string
	Session      string
	Window       string
	SelectedIdx  map[string]int
	ActiveTarget string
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
	Tabs        []Tab
	ActiveTab   int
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
	previewDirty  bool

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

	PendingLeader  bool
	AnimationFrame int
	NoAnimation    bool

	PendingOp     string
	PendingTarget string

	Width, Height int
	Theme         Theme

	Terminal *TerminalManager

	lastLoad time.Time
}

func isTruthyEnv(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes":
		return true
	}
	return false
}

func InitialModel() Model {
	mi := textinput.New()
	mi.CharLimit = 60
	mi.Width = 50

	defaultTab := Tab{
		ID:          "1",
		Title:       "탭 1",
		Sidebar:     CatSessions,
		Screen:      "sessions",
		SelectedIdx: make(map[string]int),
	}

	m := Model{
		Focus:       FocusList,
		Tabs:        []Tab{defaultTab},
		ActiveTab:   0,
		Sidebar:     CatSessions,
		Screen:      "sessions",
		SelectedIdx: make(map[string]int),
		ModalInput:  mi,
		ActiveModal: ModalNone,
		Bookmarks:   LoadBookmarks(),
		Recent:      LoadRecent(),
		Theme:       DefaultTheme(),
		NoAnimation: isTruthyEnv(os.Getenv("T_NO_ANIMATION")),
		Terminal:    NewTerminalManager(),
	}
	m.reloadItems()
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

type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(85*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(tickCmd(), textinput.Blink)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		l := m.layout()
		if m.Terminal != nil {
			m.Terminal.Resize(l.termW, m.Height-3)
		}
		return m, nil

	case ptyDataMsg:
		if m.Terminal != nil {
			m.Terminal.ProcessData(msg)
			// EOF/read errors are terminal states, not work to retry. Reissuing
			// ReadCmd after an EOF spins immediately and makes the UI appear
			// frozen after a failed or closed connection.
			if msg.err == nil {
				return m, m.Terminal.ReadCmd()
			}
		}
		return m, nil

	case terminalConnectedMsg:
		return m, msg.readCmd

	case sessionReadyMsg:
		if msg.err != "" {
			icon := "❌  "
			if msg.warn {
				icon = "⚠️  "
			}
			m.Message = icon + msg.err
			return m, nil
		}
		return m.connectAndQuit(msg.sessName)

	case itemsLoadedMsg:
		if msg.screen != m.Screen || msg.session != m.Session || msg.window != m.Window {
			return m, nil
		}
		if msg.err != nil {
			m.Items = nil
			m.Message = "❌  " + msg.err.Error()
		} else {
			m.Items = msg.items
		}
		m.lastLoad = time.Now()
		idx := m.SelectedIdx[m.Screen]
		if len(m.Items) == 0 {
			idx = 0
		} else if idx >= len(m.Items) {
			idx = len(m.Items) - 1
		}
		if idx < 0 {
			idx = 0
		}
		m.SelectedIdx[m.Screen] = idx
		m.refreshPreview()
		return m, nil

	case tickMsg:
		if !m.NoAnimation && len(TFrames) > 0 {
			m.AnimationFrame = (m.AnimationFrame + 1) % len(TFrames)
		}
		if time.Since(m.lastLoad) >= time.Second {
			m.reloadItems()
		}
		cmds := []tea.Cmd{tickCmd()}
		if m.previewDirty {
			m.previewDirty = false
			cmds = append(cmds, fetchPreviewCmd(m.PreviewTarget))
		}
		return m, tea.Batch(cmds...)

	case previewResultMsg:
		// Cursor movement can outrun a single capture-pane round trip, so a
		// result for a target we've since navigated away from is stale —
		// applying it would flash an older selection's screen back onto the
		// current one.
		if msg.target == "" || msg.target != m.PreviewTarget {
			return m, nil
		}
		if msg.err != nil {
			m.PreviewText = "아직 실행 중인 tmux 세션이 아닙니다.\n\nEnter 또는 →를 누르면 입력 모드로 전환합니다."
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

// ── Tab Management ───────────────────────────────────────────────────

func (m *Model) syncTabState() {
	if m.ActiveTab < 0 || m.ActiveTab >= len(m.Tabs) {
		m.ActiveTab = 0
	}
	tab := &m.Tabs[m.ActiveTab]
	tab.Sidebar = m.Sidebar
	tab.Screen = m.Screen
	tab.Session = m.Session
	tab.Window = m.Window
	tab.SelectedIdx = m.SelectedIdx
	if m.Terminal != nil {
		tab.ActiveTarget = m.Terminal.Target()
	}
}

func (m *Model) loadTabState(idx int) {
	if idx < 0 || idx >= len(m.Tabs) {
		return
	}
	m.syncTabState()
	m.ActiveTab = idx
	tab := m.Tabs[idx]
	m.Sidebar = tab.Sidebar
	m.Screen = tab.Screen
	m.Session = tab.Session
	m.Window = tab.Window
	m.SelectedIdx = tab.SelectedIdx
	if m.SelectedIdx == nil {
		m.SelectedIdx = make(map[string]int)
	}
	m.reloadItems()
}

func (m *Model) addTab() {
	m.syncTabState()
	newIdx := len(m.Tabs) + 1
	newTab := Tab{
		ID:          fmt.Sprintf("%d", newIdx),
		Title:       fmt.Sprintf("탭 %d", newIdx),
		Sidebar:     CatSessions,
		Screen:      "sessions",
		SelectedIdx: make(map[string]int),
	}
	m.Tabs = append(m.Tabs, newTab)
	m.loadTabState(len(m.Tabs) - 1)
	m.Message = "✅ 새 탭을 추가했습니다."
}

func (m *Model) closeTab(idx int) {
	if len(m.Tabs) <= 1 {
		m.Message = "⚠️ 마지막 탭은 닫을 수 없습니다."
		return
	}
	m.Tabs = append(m.Tabs[:idx], m.Tabs[idx+1:]...)
	if m.ActiveTab >= len(m.Tabs) {
		m.ActiveTab = len(m.Tabs) - 1
	}
	m.loadTabState(m.ActiveTab)
	m.Message = "✅ 탭을 닫았습니다."
}

// ── Mouse Handling ───────────────────────────────────────────────────

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.ActiveModal != ModalNone {
		return m, nil
	}

	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		if len(m.Items) == 0 {
			return m, nil
		}
		idx := m.SelectedIdx[m.Screen]
		if msg.Button == tea.MouseButtonWheelUp {
			idx = (idx - 1 + len(m.Items)) % len(m.Items)
		} else {
			idx = (idx + 1) % len(m.Items)
		}
		m.SelectedIdx[m.Screen] = idx
		m.refreshPreview()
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

func (m *Model) reloadItems() {
	switch m.Screen {
	case "bookmarks":
		m.Items = bookmarksToItems(m.Bookmarks)
	case "recent":
		m.Items = recentToItems(m.Recent)
	default:
		items, err := LoadItems(m.Screen, m.Session, m.Window)
		if err != nil {
			m.Items = nil
			m.Message = "❌  " + err.Error()
		} else {
			m.Items = items
		}
	}
	m.lastLoad = time.Now()

	idx := m.SelectedIdx[m.Screen]
	if len(m.Items) == 0 {
		idx = 0
	} else if idx >= len(m.Items) {
		idx = len(m.Items) - 1
	}
	if idx < 0 {
		idx = 0
	}
	m.SelectedIdx[m.Screen] = idx
	m.refreshPreview()
}

// itemsLoadedMsg carries the result of an async LoadItems() call, tagged
// with the screen/session/window it was requested for. If the user has
// since navigated further away by the time it arrives, it's stale and gets
// dropped instead of clobbering whatever's now on screen (same idea as
// previewResultMsg's staleness guard below).
type itemsLoadedMsg struct {
	screen  string
	session string
	window  string
	items   []Item
	err     error
}

// reloadItemsCmd is reloadItems' async twin, used only by the drill-in/out
// navigation keys (Right/Space to enter windows/panes, Left/Backspace/Esc to
// back out via popLevel). Those fire on every keystroke while someone is
// just moving around, and LoadItems() shells out to tmux — running that
// synchronously blocked the whole UI for as long as tmux took to answer,
// which is exactly what made bouncing left/right through the list feel like
// it randomly froze. Every other reloadItems() call site is a one-off
// action (rename, kill, new window, ...) that isn't repeated rapidly and
// wants the list to reflect the change immediately, so those are
// deliberately left calling the synchronous version.
func reloadItemsCmd(screen, session, window string) tea.Cmd {
	return func() tea.Msg {
		items, err := LoadItems(screen, session, window)
		return itemsLoadedMsg{screen: screen, session: session, window: window, items: items, err: err}
	}
}

// refreshPreview only records which target the preview should show next; it
// never shells out to tmux itself. `capture-pane` is a subprocess round trip
// (tens of ms once tmux's client/server handshake is counted), and this is
// called straight from key/mouse handling on every cursor move — running it
// synchronously here would block Bubble Tea's single-threaded Update loop,
// so holding an arrow key or spinning the mouse wheel would back up input
// processing and make the whole UI appear to freeze. Instead this just flags
// the preview dirty; the tickMsg handler (already on an 85ms cadence) picks
// it up and fetches it via a real tea.Cmd, off the Update path entirely.
func (m *Model) refreshPreview() {
	target := m.targetForItem(m.selectedItem())
	m.PreviewTarget = target
	if target == "" {
		m.PreviewText = "선택한 항목의 화면이 여기에 표시됩니다.\n\nEnter 또는 →를 누르면 우측 tmux 터미널에서 바로 작업할 수 있습니다."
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
	case "workspaces":
		return filepath.Base(item.Key)
	case "bookmarks", "recent":
		return item.Key
	}
	return item.Name
}

// sessionReadyMsg reports that a tmux session — created first if it didn't
// already exist — is ready to attach to.
type sessionReadyMsg struct {
	sessName string
	err      string
	warn     bool // true = "⚠️" (session no longer exists, not created), false = "❌" (tmux failure)
}

// ensureSessionCmd moves tmux's has-session/new-session shell-outs off the
// Update() path. Those calls are just as blocking as the capture-pane call
// refreshPreview used to make synchronously — running them straight from a
// key handler froze the whole UI for as long as tmux took to fork a new
// session (worse on a slow shell rc or a workspace on a slow filesystem),
// which is exactly what made moving the cursor and pressing Enter feel like
// it randomly hung. If create is false, a missing session is reported as a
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
				args = append(args, "-c", dir)
			}
			_, stderr, ok := tmuxRun(args...)
			if !ok {
				return sessionReadyMsg{sessName: sessName, err: tmuxErrMsg("", stderr)}
			}
		}
		return sessionReadyMsg{sessName: sessName}
	}
}

func (m *Model) connectToTerminal(target string) (tea.Model, tea.Cmd) {
	if target == "" {
		return m, nil
	}
	if len(m.Tabs) > 0 && m.ActiveTab < len(m.Tabs) {
		m.Tabs[m.ActiveTab].ActiveTarget = target
	}
	m.Focus = FocusTerminal

	l := m.layout()
	termW := l.termW
	termH := m.Height - 3
	if termW < 5 {
		termW = 5
	}
	if termH < 3 {
		termH = 3
	}
	cmd := m.Terminal.ConnectCmd(target, termW, termH)
	return m, cmd
}

func (m Model) connectAndQuit(target string) (tea.Model, tea.Cmd) {
	kind := "sessions"
	if m.Screen == "workspaces" {
		kind = "workspaces"
	}
	m.Recent = RecordRecent(m.Recent, kind, target, target)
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
	if _, ok := CurrentClient(); ok {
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

func (m Model) popLevel() (Model, tea.Cmd) {
	switch m.Screen {
	case "panes":
		m.Screen = "windows"
		m.Window = ""
	case "windows", "clients":
		m.Screen = "sessions"
		m.Session = ""
		m.Sidebar = CatSessions
	}
	return m, reloadItemsCmd(m.Screen, m.Session, m.Window)
}

// ── Key Dispatch ────────────────────────────────────────────────────

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()

	// 1. Unconditional Emergency Exit: Ctrl+C / Ctrl+Q always cleans up and quits
	if k == "ctrl+c" || k == "ctrl+q" {
		if m.Terminal != nil {
			m.Terminal.Close()
		}
		return m, tea.Quit
	}

	// 2. Modals Key Dispatch
	if m.ActiveModal != ModalNone {
		return m.handleModalKey(msg, k)
	}

	// 3. Live Terminal Mode
	if m.Focus == FocusTerminal {
		// Escape back to list
		if k == "ctrl+o" || k == "ctrl+left" || k == "alt+left" || k == "ctrl+\\" {
			m.Focus = FocusList
			m.refreshPreview()
			return m, nil
		}
		// If terminal is disconnected or failed, q / esc returns to list or quits
		if m.Terminal == nil || !m.Terminal.IsConnected() {
			if k == "q" {
				if m.Terminal != nil {
					m.Terminal.Close()
				}
				return m, tea.Quit
			}
			if isEscKey(msg) || k == "left" || k == "h" {
				m.Focus = FocusList
				m.refreshPreview()
				return m, nil
			}
		}
		// Forward key to interactive tmux PTY
		if m.Terminal != nil {
			m.Terminal.WriteKey(msg)
		}
		return m, nil
	}

	// 4. 'q' ALWAYS quits immediately from normal navigation views
	if k == "q" {
		if m.Terminal != nil {
			m.Terminal.Close()
		}
		return m, tea.Quit
	}

	// 5. Left/Right Pane Focus Switching (Ctrl+O toggles)
	if k == "ctrl+o" {
		if m.Focus == FocusPreview {
			m.Focus = FocusList
			m.refreshPreview()
		} else {
			m.Focus = FocusPreview
		}
		return m, nil
	}

	if m.Focus == FocusPreview {
		if k == "left" || k == "h" || k == "ctrl+left" || k == "alt+left" || isEscKey(msg) || k == "shift+tab" {
			m.Focus = FocusList
			m.refreshPreview()
			return m, nil
		}
		if k == "enter" || k == "right" || k == "l" {
			if item := m.selectedItem(); item != nil {
				target := m.targetForItem(item)
				return m.connectAndQuit(target)
			}
			return m, nil
		}
		if (k == "up" || k == "k") && len(m.Items) > 0 {
			idx := m.SelectedIdx[m.Screen]
			m.SelectedIdx[m.Screen] = (idx - 1 + len(m.Items)) % len(m.Items)
			m.refreshPreview()
			return m, nil
		}
		if (k == "down" || k == "j") && len(m.Items) > 0 {
			idx := m.SelectedIdx[m.Screen]
			m.SelectedIdx[m.Screen] = (idx + 1) % len(m.Items)
			m.refreshPreview()
			return m, nil
		}
		if k == "tab" {
			return m.cycleSidebar(1), nil
		}
	}

	if k == "ctrl+right" {
		m.Focus = FocusPreview
		return m, nil
	}

	if (k == "right" || k == "l") && !isDrillView(m.Screen) {
		m.Focus = FocusPreview
		return m, nil
	}

	// 6. Navigation Leader key (gs, gw, gp, gb, gr)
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

	// 7. 1-9 fast session jump
	if m.Screen == "sessions" && len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		idx := int(k[0] - '1')
		if idx < len(m.Items) {
			target := m.targetForItem(&m.Items[idx])
			return m.connectAndQuit(target)
		}
		m.Message = fmt.Sprintf("⚠️  %s번 세션이 없습니다.", k)
		return m, nil
	}

	// 8. List cursor navigation
	if (k == "up" || k == "k") && len(m.Items) > 0 {
		idx := m.SelectedIdx[m.Screen]
		m.SelectedIdx[m.Screen] = (idx - 1 + len(m.Items)) % len(m.Items)
		m.refreshPreview()
		return m, nil
	}
	if (k == "down" || k == "j") && len(m.Items) > 0 {
		idx := m.SelectedIdx[m.Screen]
		m.SelectedIdx[m.Screen] = (idx + 1) % len(m.Items)
		m.refreshPreview()
		return m, nil
	}
	if k == "left" || k == "backspace" || isEscKey(msg) {
		if isDrillView(m.Screen) {
			return m.popLevel()
		}
		if isEscKey(msg) {
			if m.Terminal != nil {
				m.Terminal.Close()
			}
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
			m.Bookmarks = append(m.Bookmarks, Bookmark{Name: "💻 " + item.Name, Path: path})
			SaveBookmarks(m.Bookmarks)
			m.Message = "✅  북마크에 추가했습니다."
		}
	case "right", " ":
		if item != nil {
			m.Session = item.Name
			m.LastSession = item.Name
			m.Screen = "windows"
			m.Sidebar = CatWindowsPanes
			return m, reloadItemsCmd(m.Screen, m.Session, m.Window)
		}
	case "enter":
		if item != nil {
			return m.connectAndQuit(item.Name)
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
		m.Message = tmuxAction("새 창을 만들었습니다.", "new-window", "-d", "-t", m.Session+":")
		m.reloadItems()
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
			return m, reloadItemsCmd(m.Screen, m.Session, m.Window)
		}
	case "enter":
		if item != nil {
			return m.connectAndQuit(target)
		}
	}
	return m, nil
}

func (m Model) handlePanesKey(k string, item *Item) (tea.Model, tea.Cmd) {
	switch k {
	case "v", "h":
		flag := "-h"
		if k == "h" {
			flag = "-v"
		}
		m.Message = tmuxAction("패널을 분할했습니다.", "split-window", "-d", flag, "-t", item.Key)
		m.reloadItems()
	case "e":
		m.openPrompt("✏️  패널 제목 변경", "제목", item.Name, "rename_pane", item.Key)
	case "x":
		m.openConfirm("이 패널과 실행 중인 작업을 종료할까요?", "kill_pane", item.Key)
	case "z":
		m.Message = tmuxAction("확대 상태를 전환했습니다.", "resize-pane", "-Z", "-t", item.Key)
		m.reloadItems()
	case "H", "J", "K", "L":
		dir := map[string]string{"H": "-L", "J": "-D", "K": "-U", "L": "-R"}[k]
		m.Message = tmuxAction("패널 크기를 조절했습니다.", "resize-pane", dir, "5", "-t", item.Key)
		m.reloadItems()
	case "R":
		m.Message = tmuxAction("패널 배치를 회전했습니다.", "rotate-window", "-t", m.Session+":"+m.Window)
		m.reloadItems()
	case "b":
		m.Message = tmuxAction("패널을 새 창으로 분리했습니다.", "break-pane", "-d", "-s", item.Key)
		m.reloadItems()
	case "m":
		m.openPrompt("📥  다른 창에 합치기", "대상", "세션:창번호", "join_pane", item.Key)
	case "y":
		m.Message = CopyPane(item.Key)
	case "[":
		_, stderr, ok := tmuxRun("copy-mode", "-t", item.Key)
		if !ok {
			m.Message = "❌  " + tmuxErrMsg("", stderr)
		} else {
			tmuxRun("select-pane", "-t", item.Key)
			return m.connectAndQuit(m.Session + ":" + m.Window)
		}
	case "enter":
		tmuxRun("select-pane", "-t", item.Key)
		return m.connectAndQuit(m.Session + ":" + m.Window)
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

func (m Model) handleWorkspacesKey(k string, item *Item) (tea.Model, tea.Cmd) {
	switch k {
	case "enter":
		if item == nil {
			return m, nil
		}
		path := item.Key
		if len(item.Fields) > 0 {
			path = item.Fields[0]
		}
		sessName := strings.NewReplacer(".", "-", ":", "-").Replace(item.Name)
		return m, ensureSessionCmd(sessName, path, true)
	case "a":
		if item != nil {
			path := item.Key
			if len(item.Fields) > 0 {
				path = item.Fields[0]
			}
			m.Bookmarks = append(m.Bookmarks, Bookmark{Name: "📁 " + item.Name, Path: path})
			SaveBookmarks(m.Bookmarks)
			m.Message = "✅  북마크에 추가했습니다."
		}
	}
	return m, nil
}

func (m Model) handleBookmarksKey(k string, item *Item) (tea.Model, tea.Cmd) {
	if item == nil {
		return m, nil
	}
	switch k {
	case "enter":
		sessName := strings.NewReplacer(".", "-", ":", "-").Replace(item.Name)
		return m, ensureSessionCmd(sessName, item.Key, true)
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
	sessName := strings.NewReplacer(".", "-", ":", "-").Replace(item.Name)
	return m, ensureSessionCmd(sessName, item.Key, true)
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
		return m, nil
	}
	return m, nil
}

func (m Model) handlePromptSubmit(value string) (tea.Model, tea.Cmd) {
	purpose, target := m.PromptPurpose, m.PromptTarget

	switch purpose {
	case "search":
		if value == "" {
			return m, nil
		}
		found := -1
		needle := strings.ToLower(value)
		for i, it := range m.Items {
			if strings.Contains(strings.ToLower(strings.Join(detailFor(it), " ")), needle) {
				found = i
				break
			}
		}
		if found == -1 {
			m.Message = fmt.Sprintf("⚠️  '%s'을 찾지 못했습니다.", value)
		} else {
			m.SelectedIdx[m.Screen] = found
		}
		return m, nil

	case "new_session":
		if errMsg := SessionNameError(value, ""); errMsg != "" {
			m.Message = "⚠️  " + errMsg
		} else {
			return m, ensureSessionCmd(value, "", true)
		}

	case "rename_session":
		if value != "" && value != target {
			if errMsg := SessionNameError(value, target); errMsg != "" {
				m.Message = "⚠️  " + errMsg
			} else {
				m.Message = tmuxAction(fmt.Sprintf("'%s'으로 변경했습니다.", value), "rename-session", "-t", target, value)
			}
		}

	case "clone_group":
		if errMsg := SessionNameError(value, ""); errMsg != "" {
			m.Message = "⚠️  " + errMsg
		} else {
			m.Message = tmuxAction("그룹 세션을 만들었습니다.", "new-session", "-d", "-t", target, "-s", value)
		}

	case "rename_window":
		if value != "" {
			m.Message = tmuxAction("창 이름을 변경했습니다.", "rename-window", "-t", target, value)
		}

	case "move_window", "swap_window":
		if value != "" {
			cmdName := "move-window"
			if purpose == "swap_window" {
				cmdName = "swap-window"
			}
			m.Message = tmuxAction("창 위치를 변경했습니다.", cmdName, "-s", target, "-t", m.Session+":"+value)
		}

	case "link_window":
		if value != "" {
			m.Message = tmuxAction("창을 연결했습니다.", "link-window", "-s", target, "-t", value+":")
		}

	case "separate_window":
		if value != "" {
			m.Message = SeparateWindow(target, value)
		}

	case "rename_pane":
		if value != "" {
			m.Message = tmuxAction("제목을 변경했습니다.", "select-pane", "-t", target, "-T", value)
		}

	case "join_pane":
		if value != "" {
			m.Message = tmuxAction("패널을 합쳤습니다.", "join-pane", "-d", "-s", target, "-t", value)
		}

	case "switch_client":
		if value != "" {
			m.Message = tmuxAction("클라이언트를 이동했습니다.", "switch-client", "-c", target, "-t", value)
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

	m.reloadItems()
	return m, nil
}

func (m Model) handleConfirmSubmit(purpose, target string) (tea.Model, tea.Cmd) {
	switch purpose {
	case "kill_session":
		m.Message = tmuxAction("세션을 종료했습니다.", "kill-session", "-t", target)
	case "kill_session_others":
		m.Message = tmuxAction("세션을 종료했습니다.", "kill-session", "-a", "-t", target)
	case "kill_window":
		m.Message = tmuxAction("창을 종료했습니다.", "kill-window", "-t", target)
	case "unlink_window":
		m.Message = tmuxAction("연결을 해제했습니다.", "unlink-window", "-t", target)
	case "kill_pane":
		m.Message = tmuxAction("패널을 종료했습니다.", "kill-pane", "-t", target)
	case "detach_client":
		m.Message = tmuxAction("클라이언트를 분리했습니다.", "detach-client", "-t", target)
	case "detach_client_others":
		m.Message = tmuxAction("다른 클라이언트를 모두 분리했습니다.", "detach-client", "-a", "-t", target)
	case "delete_bookmark":
		idx, _ := strconv.Atoi(target)
		if idx >= 0 && idx < len(m.Bookmarks) {
			m.Bookmarks = append(append([]Bookmark{}, m.Bookmarks[:idx]...), m.Bookmarks[idx+1:]...)
			SaveBookmarks(m.Bookmarks)
			m.Message = "✅  북마크를 삭제했습니다."
		}
	}
	m.reloadItems()
	return m, nil
}

func (m Model) handleCommandMenuSubmit(id string) (tea.Model, tea.Cmd) {
	switch id {
	case "detach":
		if _, ok := CurrentClient(); ok {
			return m.detachAndQuit()
		}
		m.Message = "tmux 안에서 실행 중일 때만 분리할 수 있습니다."
	case "1":
		home, _ := os.UserHomeDir()
		m.Message = tmuxAction("설정을 다시 읽었습니다.", "source-file", filepath.Join(home, ".tmux.conf"))
	case "2":
		m.Message = ToggleOption("mouse")
	case "3":
		m.Message = ToggleOption("status")
	case "4":
		m.Message = ToggleOption("renumber-windows")
	case "5":
		info, err := ServerInfo()
		if err != nil {
			m.DetailLines = []string{err.Error()}
		} else {
			m.DetailLines = strings.Split(strings.TrimRight(info, "\n"), "\n")
		}
		m.ActiveModal = ModalServerInfo
		return m, nil
	case "6":
		m.openPrompt("☠️  전체 서버 종료", "확인", "KILL 입력", "kill_server", "")
		return m, nil
	}
	return m, nil
}
