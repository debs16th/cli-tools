package main

import (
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
	Theme         *Theme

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
