package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

const (
	minTermWidth  = 28
	minTermHeight = 8
)

// uiLayout is the single source of truth for screen geometry.
type uiLayout struct {
	isWide     bool
	sidebarW   int
	listX      int
	listY      int
	listW      int
	listHeight int
	termX      int
	termW      int
	scroll     int
}

func (m Model) layout() uiLayout {
	var l uiLayout
	l.isWide = m.Width >= 78
	if l.isWide {
		l.sidebarW = max(sidebarContentWidth(), 20)
		l.listX = l.sidebarW + 1
		l.listW = max(26, min(34, (m.Width-l.sidebarW-2)/3))
		l.termX = l.listX + l.listW + 1
		l.termW = m.Width - l.termX
		if l.termW < 10 {
			l.termW = 10
		}
	} else {
		l.listX = 0
		l.listW = m.Width
		l.termW = 0
	}
	bodyHeight := m.Height - 1
	l.listY = 3
	l.listHeight = bodyHeight - l.listY - 1
	if l.listHeight < 1 {
		l.listHeight = 1
	}
	selected := m.SelectedIdx[m.Screen]
	if selected >= l.listHeight {
		l.scroll = selected - l.listHeight + 1
	}
	return l
}

func (m Model) View() string {
	if m.Width == 0 || m.Height == 0 {
		return ""
	}
	if m.Width < minTermWidth || m.Height < minTermHeight {
		return fmt.Sprintf("터미널이 너무 작습니다 (%d×%d). 최소 %d×%d\n크기를 늘리거나 q를 눌러 종료하세요.", m.Width, m.Height, minTermWidth, minTermHeight)
	}

	l := m.layout()

	var body string
	if l.isWide {
		sidebar := m.renderSidebar()
		div1 := m.renderVerticalDivider(m.Height - 1)
		list := m.renderMain()
		div2 := m.renderVerticalDivider(m.Height - 1)
		terminal := m.renderRightTerminal()

		body = lipgloss.JoinHorizontal(lipgloss.Top, sidebar, div1, list, div2, terminal)
	} else {
		body = m.renderMain()
	}

	full := lipgloss.JoinVertical(lipgloss.Left, body, m.renderFooter())

	if m.ActiveModal != ModalNone {
		return lipgloss.Place(m.Width, m.Height, lipgloss.Center, lipgloss.Center, m.renderModal())
	}
	return full
}

func (m Model) renderVerticalDivider(height int) string {
	lines := make([]string, height)
	for i := range lines {
		lines[i] = m.Theme.DimText.Render("│")
	}
	return strings.Join(lines, "\n")
}

// ── Sidebar ──────────────────────────────────────────────────────────

func sidebarContentWidth() int {
	w := runewidth.StringWidth("🧭 t [사이드바]")
	for _, cat := range sidebarCategories {
		label := cat.Icon() + " " + cat.Label()
		candidate := runewidth.StringWidth(label) + 1 + runewidth.StringWidth(cat.LeaderHint())
		if candidate > w {
			w = candidate
		}
	}
	return w + 1
}

func (m Model) renderSidebar() string {
	l := m.layout()
	width, height := l.sidebarW, m.Height-1

	var rows []string
	headerText := "🧭 t [사이드바]"
	if m.Focus == FocusSidebar {
		headerText += " *"
	}
	rows = append(rows, m.Theme.Breadcrumb.Render(runewidth.FillRight(runewidth.Truncate(headerText, width, ""), width)))
	rows = append(rows, m.Theme.DimText.Render(strings.Repeat("─", width)))

	for _, cat := range sidebarCategories {
		label := cat.Icon() + " " + cat.Label()
		hint := cat.LeaderHint()
		gap := width - runewidth.StringWidth(label) - runewidth.StringWidth(hint)
		if gap < 1 {
			gap = 1
		}
		line := runewidth.FillRight(runewidth.Truncate(label+strings.Repeat(" ", gap)+hint, width, ""), width)
		if cat == m.Sidebar {
			if m.Focus == FocusSidebar {
				rows = append(rows, m.Theme.CursorRow.Render(line))
			} else {
				rows = append(rows, m.Theme.ExecText.Render(line))
			}
		} else {
			rows = append(rows, m.Theme.NormalRow.Render(line))
		}
	}

	rows = append(rows, m.Theme.DimText.Render(strings.Repeat("─", width)))
	rows = append(rows, m.Theme.DimText.Render(runewidth.FillRight(runewidth.Truncate("📌 탭 목록", width, "…"), width)))

	for i, tab := range m.Tabs {
		activeMark := " "
		if i == m.ActiveTab {
			activeMark = "*"
		}
		line := fmt.Sprintf("[%d: %s%s]", i+1, tab.Title, activeMark)
		line = runewidth.FillRight(runewidth.Truncate(line, width, "…"), width)
		if i == m.ActiveTab {
			rows = append(rows, m.Theme.CursorRow.Render(line))
		} else {
			rows = append(rows, m.Theme.NormalRow.Render(line))
		}
	}

	lineNewTab := runewidth.FillRight(runewidth.Truncate("+ 새 탭 (Ctrl+N)", width, "…"), width)
	rows = append(rows, m.Theme.DimText.Render(lineNewTab))

	for len(rows) < height {
		rows = append(rows, strings.Repeat(" ", width))
	}
	return strings.Join(rows[:height], "\n")
}

// ── Main Content Pane (Center List) ──────────────────────────────────

func (m Model) breadcrumb() string {
	switch m.Screen {
	case "workspaces":
		return "🧭 t / 📁 워크스페이스"
	case "clients":
		return "🧭 t / 💻 클라이언트"
	case "bookmarks":
		return "🧭 t / ⭐ 북마크"
	case "recent":
		return "🧭 t / 🕘 최근"
	case "windows":
		return "🧭 t / 세션 / " + m.Session
	case "panes":
		return "🧭 t / 세션 / " + m.Session + " / 🪟 " + m.Window
	default:
		return "🧭 t / 세션"
	}
}

func (m Model) description() string {
	switch m.Screen {
	case "sessions":
		return "tmux 세션 (Enter 연결)"
	case "windows":
		return fmt.Sprintf("'%s' 창 관리", m.Session)
	case "panes":
		return fmt.Sprintf("'%s:%s' 패널 관리", m.Session, m.Window)
	case "clients":
		return "연결된 터미널 관리"
	case "workspaces":
		return "📁 프로젝트 탐색"
	case "bookmarks":
		return "⭐ 북마크 세션"
	case "recent":
		return "🕘 최근 세션"
	}
	return ""
}

func (m Model) renderMain() string {
	l := m.layout()
	height := m.Height - 1
	listW := l.listW

	var out []string
	bcText := m.breadcrumb()
	if m.Focus == FocusList {
		bcText += " *"
	}
	out = append(out, m.Theme.Breadcrumb.Render(runewidth.FillRight(runewidth.Truncate(bcText, listW, "…"), listW)))
	out = append(out, m.Theme.DimText.Render(runewidth.FillRight(runewidth.Truncate(m.description(), listW, "…"), listW)))
	out = append(out, m.Theme.DimText.Render(strings.Repeat("─", listW)))

	out = append(out, m.renderItemList(listW, l.listHeight)...)

	msgLine := strings.Repeat(" ", listW)
	if m.Message != "" {
		style := m.Theme.TFrameWarning
		if strings.HasPrefix(m.Message, "❌") {
			style = m.Theme.TFrameDanger
		}
		msgLine = style.Render(runewidth.FillRight(runewidth.Truncate(m.Message, listW, "…"), listW))
	}
	out = append(out, msgLine)

	for len(out) < height {
		out = append(out, strings.Repeat(" ", listW))
	}
	return strings.Join(out[:height], "\n")
}

func (m Model) renderItemList(width, height int) []string {
	items := m.Items
	selected := m.SelectedIdx[m.Screen]

	if len(items) == 0 {
		empty := "📭 항목 없음"
		if m.Screen == "sessions" {
			empty += " (n: 생성)"
		}
		lines := []string{m.Theme.TFrameWarning.Render(runewidth.FillRight(runewidth.Truncate(empty, width, "…"), width))}
		for len(lines) < height {
			lines = append(lines, strings.Repeat(" ", width))
		}
		return lines[:height]
	}

	scroll := 0
	if selected >= height {
		scroll = selected - height + 1
	}
	end := min(len(items), scroll+height)

	var lines []string
	for i := scroll; i < end; i++ {
		var number *int
		if m.Screen == "sessions" {
			n := i + 1
			number = &n
		}
		text, style := m.lineFor(items[i], number)
		text = runewidth.FillRight(runewidth.Truncate(text, width, "…"), width)
		if i == selected && m.Focus == FocusList {
			lines = append(lines, m.Theme.CursorRow.Render(text))
		} else if i == selected {
			lines = append(lines, m.Theme.ExecText.Render(text))
		} else {
			lines = append(lines, style.Render(text))
		}
	}
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", width))
	}
	return lines[:height]
}

func (m Model) lineFor(item Item, number *int) (string, lipgloss.Style) {
	switch item.Kind {
	case "workspaces":
		if len(item.Fields) < 2 {
			break
		}
		path := item.Fields[0]
		return fmt.Sprintf("📂 %s · %s", item.Name, filepath.Base(path)), m.Theme.DirText

	case "sessions":
		icon := "⚪"
		if item.Active {
			icon = "🟢"
		}
		shortcut := "   "
		if number != nil {
			shortcut = fmt.Sprintf("[%d]", *number)
		}
		windows, attached := "?", "?"
		if len(item.Fields) >= 2 {
			windows, attached = item.Fields[0], item.Fields[1]
		}
		status := "대기"
		if item.Active {
			status = attached + "명"
		}
		return fmt.Sprintf("%s %s %s · %s창 · %s", shortcut, icon, item.Name, windows, status), m.Theme.ExecText

	case "windows":
		icon := "⚪"
		if item.Active {
			icon = "🟢"
		}
		panes, command := "?", ""
		if len(item.Fields) >= 2 {
			panes, command = item.Fields[0], item.Fields[1]
		}
		return fmt.Sprintf("%s %s: %s · %s패널 · %s", icon, item.Key, item.Name, panes, command), m.Theme.ExecText

	case "panes":
		icon := "▦"
		if len(item.Fields) > 1 && item.Fields[1] == "1" {
			icon = "🔍"
		} else if item.Active {
			icon = "🟢"
		}
		index, pw, ph, command := "?", "?", "?", ""
		if len(item.Fields) >= 5 {
			index, pw, ph, command = item.Fields[0], item.Fields[2], item.Fields[3], item.Fields[4]
		}
		return fmt.Sprintf("%s %s: %s · %s×%s · %s", icon, index, item.Name, pw, ph, command), m.Theme.ExecText

	case "clients":
		session, pw, ph := "", "?", "?"
		if len(item.Fields) >= 3 {
			session, pw, ph = item.Fields[0], item.Fields[1], item.Fields[2]
		}
		return fmt.Sprintf("💻 %s · %s · %s×%s", item.Name, session, pw, ph), m.Theme.ExecText

	case "bookmarks":
		path := ""
		if len(item.Fields) > 0 {
			path = item.Fields[0]
		}
		return fmt.Sprintf("⭐ %s · %s", item.Name, path), m.Theme.DirText

	case "recent":
		kind, when := "", ""
		if len(item.Fields) >= 2 {
			kind, when = item.Fields[0], item.Fields[1]
		}
		icon := "💻"
		if kind == "workspaces" {
			icon = "📁"
		}
		return fmt.Sprintf("%s %s · %s", icon, item.Name, when), m.Theme.DirText
	}
	return item.Name, m.Theme.NormalRow
}

func detailFor(item Item) []string {
	switch item.Kind {
	case "sessions":
		if len(item.Fields) < 5 {
			break
		}
		windows, attached, created, activity, path := item.Fields[0], item.Fields[1], item.Fields[2], item.Fields[3], item.Fields[4]
		return []string{
			"이름        " + item.Name,
			"창          " + windows + "개",
			"클라이언트  " + attached + "명",
			"생성        " + formatUnixTime(created),
			"최근 활동   " + formatUnixTime(activity),
			"기본 경로   " + path,
		}
	case "windows":
		if len(item.Fields) < 3 {
			break
		}
		return []string{
			"번호 / 이름 " + item.Key + " / " + item.Name,
			"패널        " + item.Fields[0] + "개",
			"현재 명령   " + item.Fields[1],
			"현재 경로   " + item.Fields[2],
		}
	case "panes":
		if len(item.Fields) < 7 {
			break
		}
		index, zoom, w, h, command, path, pid := item.Fields[0], item.Fields[1], item.Fields[2], item.Fields[3], item.Fields[4], item.Fields[5], item.Fields[6]
		zoomStr := "아니요"
		if zoom == "1" {
			zoomStr = "예"
		}
		return []string{
			"ID / 번호   " + item.Key + " / " + index,
			"제목        " + item.Name,
			"크기        " + w + " × " + h,
			"PID         " + pid,
			"현재 명령   " + command,
			"현재 경로   " + path,
			"확대        " + zoomStr,
		}
	case "workspaces":
		if len(item.Fields) < 2 {
			break
		}
		return []string{
			"이름        " + item.Name,
			"경로        " + item.Fields[0],
			"태그        " + item.Fields[1],
		}
	}
	return []string{item.Name}
}

func formatUnixTime(s string) string {
	ts, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return s
	}
	return time.Unix(ts, 0).Format("2006-01-02 15:04:05")
}

// ── Right Terminal Pane ──────────────────────────────────────────────

func (m Model) renderRightTerminal() string {
	l := m.layout()
	termW := l.termW
	height := m.Height - 1

	targetName := ""
	if m.Terminal != nil {
		targetName = m.Terminal.Target()
	}
	if targetName == "" {
		targetName = "선택 안됨"
	}

	headerText := fmt.Sprintf("🖥 Tmux: %s", targetName)
	if m.Focus == FocusTerminal {
		headerText += " (작업 중: Ctrl+O 복귀)"
	} else {
		headerText += " [Enter/클릭 진입]"
	}

	headerStyle := m.Theme.Breadcrumb
	if m.Focus == FocusTerminal {
		headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))
	}

	var rows []string
	rows = append(rows, headerStyle.Render(runewidth.FillRight(runewidth.Truncate(headerText, termW, "…"), termW)))
	rows = append(rows, m.Theme.DimText.Render(strings.Repeat("─", termW)))

	termBodyHeight := height - 2
	if termBodyHeight < 1 {
		termBodyHeight = 1
	}

	termStr := ""
	if m.Terminal != nil {
		termStr = m.Terminal.Render(termW, termBodyHeight)
	}
	termLines := strings.Split(termStr, "\n")

	for i := 0; i < termBodyHeight; i++ {
		line := ""
		if i < len(termLines) {
			line = termLines[i]
		}
		rows = append(rows, runewidth.FillRight(runewidth.Truncate(line, termW, ""), termW))
	}

	for len(rows) < height {
		rows = append(rows, strings.Repeat(" ", termW))
	}
	return strings.Join(rows[:height], "\n")
}

// ── Footer ───────────────────────────────────────────────────────────

func (m Model) renderFooter() string {
	w := m.Width
	focusHint := "좌측 탐색: 방향키/Tab/h,l  |  Enter: 우측 터미널 접속  |  Ctrl+O: 좌우 이동  |  Ctrl+N: 새 탭"
	if m.Focus == FocusTerminal {
		focusHint = "🟢 [우측 Tmux 터미널 작업 중]  |  Ctrl+O 또는 마우스 클릭: 좌측 내비게이션 복귀"
	}
	return m.Theme.StatusBar.Render(runewidth.FillRight(runewidth.Truncate(focusHint, w, "…"), w))
}

// ── Modal rendering ──────────────────────────────────────────────────

func (m Model) renderModal() string {
	w := min(64, max(40, m.Width-10))
	switch m.ActiveModal {
	case ModalHelp:
		title := "❓  도움말"
		body := strings.Join([]string{
			"• 좌측 탐색  : 방향키 / h,j,k,l / Tab / Shift+Tab",
			"• 터미널 진입: 엔터 (Enter)",
			"• 좌우 포커스: Ctrl+O",
			"• 새 탭/닫기 : Ctrl+N / Ctrl+W",
			"• 빠른 탐색  : gs 세션 / gw 워크스페이스 / gp 창·패널",
			"• 모달/명령  : / 검색 / : 명령 메뉴 / ? 도움말",
			"• 종료      : q (좌측 탐색 중)",
		}, "\n")
		return m.boxModal(title, body, w)

	case ModalDetail:
		title := "ℹ️  상세 정보"
		body := strings.Join(m.DetailLines, "\n")
		return m.boxModal(title, body, w)

	case ModalServerInfo:
		title := "ℹ️  tmux 서버 정보"
		body := strings.Join(m.DetailLines, "\n")
		return m.boxModal(title, body, w)

	case ModalPrompt:
		content := m.Theme.Breadcrumb.Render(m.PromptLabel) + "\n" + m.ModalInput.View()
		return m.boxModal(m.PromptTitle, content, w)

	case ModalConfirm:
		title := "⚠️  확인"
		body := m.ConfirmText + "\n\n(y: 예 / n: 아니요)"
		return m.boxModal(title, body, w)

	case ModalCommandMenu:
		title := "⚙️  명령 메뉴"
		var lines []string
		for i, c := range commandMenuChoices {
			line := fmt.Sprintf("[%s] %s", c.id, c.label)
			if i == m.CommandMenuIdx {
				lines = append(lines, m.Theme.CursorRow.Render(runewidth.FillRight(runewidth.Truncate(line, w-4, "…"), w-4)))
			} else {
				lines = append(lines, m.Theme.NormalRow.Render(line))
			}
		}
		return m.boxModal(title, strings.Join(lines, "\n"), w)
	}
	return ""
}

func (m Model) boxModal(title, body string, w int) string {
	border := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("63")).
		Padding(1, 2).
		Width(w)

	titleRendered := m.Theme.Breadcrumb.Render(title)
	return border.Render(titleRendered + "\n\n" + body)
}
