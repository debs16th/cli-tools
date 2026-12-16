package main

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// ── Mouse ────────────────────────────────────────────────────────────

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

// ── Sidebar navigation ───────────────────────────────────────────────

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

// ── Key dispatch ─────────────────────────────────────────────────────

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
		return m, selectPaneCmd(pane, window, true)
	case "enter":
		return m, selectPaneCmd(pane, window, false)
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

// ── Modal keys ───────────────────────────────────────────────────────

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
