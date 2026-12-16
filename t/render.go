package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	minTermWidth  = 28
	minTermHeight = 8
)

// uiLayout is the single source of truth for screen geometry.
type uiLayout struct {
	isWide     bool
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
		l.listX = 0
		available := m.Width - 1
		l.listW = max(30, available*2/5)
		l.termX = l.listX + l.listW + 1
		l.termW = m.Width - l.termX
		if l.termW < 10 {
			l.termW = 10
		}
	} else {
		l.listX = 0
		l.listW, l.termW = m.Width, m.Width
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

	// A modal replaces the whole screen, so nothing behind it is rendered.
	if m.ActiveModal != ModalNone {
		return lipgloss.Place(m.Width, m.Height, lipgloss.Center, lipgloss.Center, m.renderModal())
	}

	l := m.layout()
	body := m.renderMain(l)
	if l.isWide {
		body = joinColumns(body, m.Theme.DimText.Render("│"), m.renderRightTerminal(l))
	}
	return body + "\n" + m.renderFooter()
}

// joinColumns places left and right side by side with sep on every row.
// Both blocks have the same number of lines, each already padded to its
// column width, so no line needs to be measured again.
func joinColumns(left, sep, right string) string {
	l, r := strings.Split(left, "\n"), strings.Split(right, "\n")
	var b strings.Builder
	b.Grow(len(left) + len(right) + len(l)*len(sep))
	for i := range l {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l[i])
		b.WriteString(sep)
		if i < len(r) {
			b.WriteString(r[i])
		}
	}
	return b.String()
}

// ── Sidebar ──────────────────────────────────────────────────────────

// ── Main Content Pane (Center List) ──────────────────────────────────

func (m *Model) breadcrumb() string {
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

func (m *Model) description() string {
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

func (m *Model) renderMain(l uiLayout) string {
	height := m.Height - 1
	listW := l.listW

	var out []string
	bcText := "○ 목록 · " + m.description()
	if m.Focus == FocusList {
		bcText = "● 활성 목록 · " + m.description()
	}
	headerLine := fitWidth(bcText, listW, "…")
	if m.Focus == FocusList {
		out = append(out, m.Theme.CursorRow.Render(headerLine))
	} else {
		out = append(out, m.Theme.Breadcrumb.Render(headerLine))
	}
	out = append(out, m.Theme.DimText.Render(fitWidth("Tab: 목록 전환  /: 검색  i: 상세", listW, "…")))
	out = append(out, m.Theme.DimText.Render(strings.Repeat("─", listW)))

	out = append(out, m.renderItemList(listW, l.listHeight)...)

	msgLine := strings.Repeat(" ", listW)
	if m.Message != "" {
		style := m.Theme.TFrameWarning
		if strings.HasPrefix(m.Message, "❌") {
			style = m.Theme.TFrameDanger
		}
		msgLine = style.Render(fitWidth(m.Message, listW, "…"))
	}
	out = append(out, msgLine)

	for len(out) < height {
		out = append(out, strings.Repeat(" ", listW))
	}
	return strings.Join(out[:height], "\n")
}

func (m *Model) renderItemList(width, height int) []string {
	items := m.Items
	selected := m.SelectedIdx[m.Screen]

	if len(items) == 0 {
		empty := "📭 항목 없음"
		if m.Screen == "sessions" {
			empty += " (n: 생성)"
		}
		lines := []string{m.Theme.TFrameWarning.Render(fitWidth(empty, width, "…"))}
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
		text = sanitizeLine(text)
		text = fitWidth(text, width, "…")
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

func (m *Model) lineFor(item Item, number *int) (string, lipgloss.Style) {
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

// sanitizeLine replaces control characters (other than newlines) so text from
// tmux or config files cannot inject terminal escape sequences or move the
// cursor; tabs become spaces so width calculations stay correct.
// fitWidth truncates s to exactly width display cells (padding with spaces
// when shorter), measuring cells the way lipgloss and the terminal do —
// grapheme-aware, so emoji with variation selectors ("ℹ️") count as 2 and a
// row can never spill past its column.
func fitWidth(s string, width int, tail string) string {
	if width <= 0 {
		return ""
	}
	w := ansi.StringWidth(s)
	if w > width {
		s = ansi.Truncate(s, width, tail)
		w = ansi.StringWidth(s)
	}
	if w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

func sanitizeLine(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)) }) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteString("    ")
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			b.WriteRune('�')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatUnixTime(s string) string {
	ts, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return s
	}
	return time.Unix(ts, 0).Format("2006-01-02 15:04:05")
}

// ── Right Terminal Pane ──────────────────────────────────────────────

func (m *Model) renderRightTerminal(l uiLayout) string {
	termW := l.termW
	height := m.Height - 1

	targetName := sanitizeLine(m.PreviewTarget)
	if targetName == "" {
		targetName = "선택 안됨"
	}

	headerText := fmt.Sprintf("○ preview · %s", targetName)
	previewActive := m.Focus == FocusPreview
	if previewActive {
		headerText = fmt.Sprintf("● 활성 프리뷰 · %s  [Enter로 연결]", targetName)
	} else {
		headerText += " [Enter 연결 · Ctrl+→ 포커스]"
	}

	headerStyle := m.Theme.Breadcrumb
	if previewActive {
		headerStyle = m.Theme.CursorRow
	}

	var rows []string
	rows = append(rows, headerStyle.Render(fitWidth(headerText, termW, "…")))
	rows = append(rows, m.Theme.DimText.Render(strings.Repeat("─", termW)))

	termBodyHeight := height - 2
	if termBodyHeight < 1 {
		termBodyHeight = 1
	}

	// capture-pane output is whatever the pane's programs printed: a raw
	// CR or escape byte would move the real terminal's cursor and corrupt the
	// adjacent list, so each line is sanitised before layout.
	termLines := strings.Split(m.PreviewText, "\n")

	for i := 0; i < termBodyHeight; i++ {
		line := ""
		if i < len(termLines) {
			line = sanitizeLine(termLines[i])
		}
		rows = append(rows, fitWidth(line, termW, ""))
	}

	for len(rows) < height {
		rows = append(rows, strings.Repeat(" ", termW))
	}
	return strings.Join(rows[:height], "\n")
}

// ── Footer ───────────────────────────────────────────────────────────

func (m *Model) renderFooter() string {
	w := m.Width
	focusHint := "↑↓ 선택  Tab 목록 전환  Enter 연결  Ctrl+→ 포커스  / 검색  : 명령  ? 도움말"
	if m.Focus == FocusPreview {
		focusHint = "우측 프리뷰 활성  |  리스트 키는 계속 사용 가능 · Ctrl+←: 목록 강조"
	}
	return m.Theme.StatusBar.Render(fitWidth(focusHint, w, "…"))
}

// ── Modal rendering ──────────────────────────────────────────────────

func (m *Model) renderModal() string {
	w := min(64, max(40, m.Width-10))
	switch m.ActiveModal {
	case ModalHelp:
		title := "❓  도움말"
		body := strings.Join([]string{
			"• 목록 이동  : 방향키 / j,k",
			"• 목록 전환  : Tab (세션·작업공간·북마크·최근)",
			"• 세션 연결  : 목록에서 Enter (t 종료 후 tmux로 전환)",
			"• 하위 이동  : Space (세션 → 창 → 패널), ←/Backspace 상위",
			"• 포커스 이동: Ctrl+← / Ctrl+→ 또는 마우스 클릭",
			"• 모달/명령  : / 검색 / : 명령 메뉴 / ? 도움말",
			"• 종료      : q (좌측 탐색 중)",
		}, "\n")
		return m.boxModal(title, body, w)

	case ModalDetail:
		title := "ℹ️  상세 정보"
		body := sanitizeLine(strings.Join(m.DetailLines, "\n"))
		return m.boxModal(title, body, w)

	case ModalServerInfo:
		title := "ℹ️  tmux 서버 정보"
		body := sanitizeLine(strings.Join(m.DetailLines, "\n"))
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
				lines = append(lines, m.Theme.CursorRow.Render(fitWidth(line, w-4, "…")))
			} else {
				lines = append(lines, m.Theme.NormalRow.Render(line))
			}
		}
		return m.boxModal(title, strings.Join(lines, "\n"), w)
	}
	return ""
}

func (m *Model) boxModal(title, body string, w int) string {
	border := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("63")).
		Padding(1, 2).
		Width(w)

	titleRendered := m.Theme.Breadcrumb.Render(title)
	return border.Render(titleRendered + "\n\n" + body)
}
