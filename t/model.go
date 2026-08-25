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

	SelectedIdx map[string]int
	Items       []Item
	Message     string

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
			return m, m.Terminal.ReadCmd()
		}
		return m, nil

	case tickMsg:
		if !m.NoAnimation && len(TFrames) > 0 {
			m.AnimationFrame = (m.AnimationFrame + 1) % len(TFrames)
		}
		if time.Since(m.lastLoad) >= time.Second {
			m.reloadItems()
		}
		return m, tickCmd()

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
		return m, nil
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	l := m.layout()

	// Click in Leftmost Sidebar
	if l.isWide && msg.X < l.sidebarW {
		m.Focus = FocusSidebar
		row := msg.Y - 2 // header rows
		if row >= 0 && row < len(sidebarCategories) {
			return m.jumpSidebar(sidebarCategories[row]), nil
		}
		tabStartRow := len(sidebarCategories) + 2
		if row >= tabStartRow && row < tabStartRow+len(m.Tabs) {
			tabIdx := row - tabStartRow
			m.loadTabState(tabIdx)
			return m, nil
		}
		if row == tabStartRow+len(m.Tabs) {
			m.addTab()
			return m, nil
		}
		return m, nil
	}

	// Click in Center-Left List
	if msg.X >= l.listX && msg.X < l.listX+l.listW && msg.Y >= l.listY && msg.Y < l.listY+l.listHeight {
		m.Focus = FocusList
		idx := l.scroll + (msg.Y - l.listY)
		if idx >= 0 && idx < len(m.Items) {
			alreadySelected := idx == m.SelectedIdx[m.Screen]
			m.SelectedIdx[m.Screen] = idx
			if alreadySelected {
				item := m.selectedItem()
				if item != nil {
					target := m.targetForItem(item)
					return m.connectToTerminal(target)
				}
			}
		}
		return m, nil
	}

	// Click in Right Terminal
	if l.isWide && msg.X >= l.termX {
		m.Focus = FocusTerminal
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
	cmd := m.Terminal.Connect(target, termW, termH)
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
	idx := 0
	for i, c := range sidebarCategories {
		if c == m.Sidebar {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(sidebarCategories)) % len(sidebarCategories)
	return m.jumpSidebar(sidebarCategories[idx])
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

	if m.ActiveModal != ModalNone {
		return m.handleModalKey(msg, k)
	}

	// Hotkeys for tab & focus management
	if k == "ctrl+n" {
		m.addTab()
		return m, nil
	}
	if k == "ctrl+w" {
		m.closeTab(m.ActiveTab)
		return m, nil
	}
	if k == "ctrl+o" {
		if m.Focus == FocusTerminal {
			m.Focus = FocusList
		} else {
			m.Focus = FocusTerminal
		}
		return m, nil
	}

	// Terminal Focus Mode: All inputs forwarded to PTY terminal
	if m.Focus == FocusTerminal {
		if k == "alt+left" {
			m.Focus = FocusList
			return m, nil
		}
		if m.Terminal != nil {
			m.Terminal.WriteKey(msg)
		}
		return m, nil
	}

	// Navigation Leader key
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

	// 1-9 fast session jump
	if m.Screen == "sessions" && len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		idx := int(k[0] - '1')
		if idx < len(m.Items) {
			target := m.targetForItem(&m.Items[idx])
			return m.connectToTerminal(target)
		}
		m.Message = fmt.Sprintf("⚠️  %s번 세션이 없습니다.", k)
		return m, nil
	}

	// Sidebar Focus Specific Key Navigation
	if m.Focus == FocusSidebar {
		if k == "up" || k == "k" {
			m = m.cycleSidebar(-1)
			return m, nil
		}
		if k == "down" || k == "j" {
			m = m.cycleSidebar(1)
			return m, nil
		}
		if k == "right" || k == "l" || k == "tab" || k == "enter" {
			m.Focus = FocusList
			return m, nil
		}
	}

	// List Focus Specific Key Navigation
	if m.Focus == FocusList {
		if k == "left" || k == "h" || k == "shift+tab" {
			m.Focus = FocusSidebar
			return m, nil
		}
	}

	if (k == "up" || k == "k") && len(m.Items) > 0 {
		idx := m.SelectedIdx[m.Screen]
		m.SelectedIdx[m.Screen] = (idx - 1 + len(m.Items)) % len(m.Items)
		return m, nil
	}
	if (k == "down" || k == "j") && len(m.Items) > 0 {
		idx := m.SelectedIdx[m.Screen]
		m.SelectedIdx[m.Screen] = (idx + 1) % len(m.Items)
		return m, nil
	}
	if k == "left" || k == "backspace" {
		if isDrillView(m.Screen) {
			m = m.popLevel()
		}
		return m, nil
	}
	if k == "q" || isEscKey(msg) {
		if isDrillView(m.Screen) {
			return m.popLevel(), nil
		}
		if m.Terminal != nil {
			m.Terminal.Close()
		}
		return m, tea.Quit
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
			m.reloadItems()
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
			m.reloadItems()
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
		if !HasSession(sessName) {
			_, stderr, ok := tmuxRun("new-session", "-d", "-s", sessName, "-c", path)
			if !ok {
				m.Message = "❌  " + tmuxErrMsg("", stderr)
				return m, nil
			}
		}
		return m.connectAndQuit(sessName)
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
		if !HasSession(sessName) {
			_, stderr, ok := tmuxRun("new-session", "-d", "-s", sessName, "-c", item.Key)
			if !ok {
				m.Message = "❌  " + tmuxErrMsg("", stderr)
				return m, nil
			}
		}
		return m.connectAndQuit(sessName)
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
		if !HasSession(item.Key) {
			m.Message = "⚠️  세션이 더 이상 존재하지 않습니다."
			return m, nil
		}
		return m.connectAndQuit(item.Key)
	}
	sessName := strings.NewReplacer(".", "-", ":", "-").Replace(item.Name)
	if !HasSession(sessName) {
		_, stderr, ok := tmuxRun("new-session", "-d", "-s", sessName, "-c", item.Key)
		if !ok {
			m.Message = "❌  " + tmuxErrMsg("", stderr)
			return m, nil
		}
	}
	return m.connectAndQuit(sessName)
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
			_, stderr, ok := tmuxRun("new-session", "-d", "-s", value)
			if !ok {
				m.Message = "❌  " + tmuxErrMsg("", stderr)
			} else {
				return m.connectToTerminal(value)
			}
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
