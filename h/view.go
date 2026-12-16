package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"
	"github.com/mattn/go-runewidth"
)

func (m Model) View() string {
	if m.Width == 0 || m.Height == 0 {
		return ""
	}
	if m.Width < 40 || m.Height < 10 {
		return "화면 크기가 너무 작습니다. (최소 40×10)"
	}
	// A modal replaces the whole screen, so nothing behind it is rendered.
	if m.ActiveModal != ModalNone {
		return lipgloss.Place(m.Width, m.Height, lipgloss.Center, lipgloss.Center, m.renderModal())
	}

	// 1. Top Header Bar
	dispPath := sanitizeDisplay(displayPath(m.CurrentDir))
	leftHeader := fmt.Sprintf("  h  ›  %s ", dispPath)
	rightHeader := fmt.Sprintf(" %d 항목  ·  💾 %s 여유 ", len(m.Entries), m.DiskFree)
	availHeaderW := m.Width - ansi.StringWidth(rightHeader)
	if availHeaderW < 10 {
		availHeaderW = 10
	}
	headerLeft := fitWidth(leftHeader, availHeaderW, "…")
	headerLine := m.Theme.Breadcrumb.Render(headerLeft) + m.Theme.DiskUsage.Render(rightHeader)
	headerView := m.Theme.HeaderBar.Render(headerLine)

	// 2. Main Content Layout (Miller Columns / Dual Pane)
	mainHeight := m.Height - 3
	if mainHeight < 4 {
		mainHeight = 4
	}
	listHeight := mainHeight - 1
	if listHeight < 1 {
		listHeight = 1
	}

	scrollOffset := m.ScrollOffset
	if m.Cursor < scrollOffset {
		scrollOffset = m.Cursor
	} else if m.Cursor >= scrollOffset+listHeight {
		scrollOffset = m.Cursor - listHeight + 1
	}
	if scrollOffset < 0 {
		scrollOffset = 0
	}
	maxScroll := len(m.Entries) - listHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	if scrollOffset > maxScroll {
		scrollOffset = maxScroll
	}

	var mainView string
	if m.Width >= 96 && m.ShowPreview {
		fileListW := int(float64(m.Width) * 0.52)
		previewW := m.Width - fileListW - 1
		right := m.renderPreviewPane(previewW, mainHeight)
		if m.RightPanel == RightPanelTerminal {
			right = m.renderTerminalPane(previewW, mainHeight)
		}
		// The divider is drawn on the top row only, as before.
		mainView = joinColumns(m.renderFileList(fileListW, listHeight, scrollOffset), fileListW,
			m.Theme.ColumnBorder.Render("│"), right, previewW)
	} else {
		mainView = m.renderFileList(m.Width, listHeight, scrollOffset)
	}

	// 3. Status Bar
	var statusLeft string
	if m.Searching {
		statusLeft = fmt.Sprintf(" 🔍 %s", m.SearchInput.View())
	} else {
		// Sizes were captured when marking: stat-ing every marked file on
		// every frame made rendering O(marks) syscalls.
		markedCount := len(m.Marked)
		var markedSize int64
		for _, size := range m.Marked {
			markedSize += size
		}

		statusLeft = fmt.Sprintf(" 📁 항목 %d개", len(m.Entries))
		if m.FilterQuery != "" {
			statusLeft += fmt.Sprintf(" [🔍 %s]", m.FilterQuery)
		}
		if markedCount > 0 {
			statusLeft += fmt.Sprintf(" │ 선택: %d개 (%s)", markedCount, humanize.Bytes(uint64(markedSize)))
		}
		if m.StatusMessage != "" && (time.Now().Before(m.StatusExpiry) || m.busyOps > 0) {
			statusLeft = " " + m.StatusMessage
		} else {
			statusLeft += " │ Ctrl+T:터미널 │ Ctrl+O:포커스 │ Ctrl+P:미리보기"
			if m.Width >= 100 {
				statusLeft += " │ f:찾기 F:grep u:용량 H:이력"
			}
		}
	}

	sortStr := fmt.Sprintf("정렬: %s │ 숨김: %s ", m.SortKey, onOff(m.ShowHidden, "ON", "OFF"))
	availStatusW := m.Width - ansi.StringWidth(sortStr)
	if availStatusW < 10 {
		availStatusW = 10
	}
	// Grapheme-aware: status messages carry emoji such as "⚠️" whose
	// variation selector runewidth ignores, which made the bar overflow.
	statusLeft = fitWidth(statusLeft, availStatusW, "…")
	statusLine := m.Theme.StatusBar.Render(statusLeft + sortStr)

	return strings.Join([]string{headerView, mainView, statusLine, m.fkeyBar()}, "\n")
}

var fkeys = []struct{ num, label string }{
	{"F1", "도움"}, {"F2", "정보"}, {"F3", "보기"}, {"F4", "편집"}, {"F5", "복사"},
	{"F6", "이동"}, {"F7", "새폴더"}, {"F8", "삭제"}, {"F9", "정렬"}, {"F10", "종료"},
}

// fkeyBar renders the bottom function-key row, padded to the screen width.
// It depends only on the width and theme, so it is built once per pair.
func (m *Model) fkeyBar() string {
	key := fkeyBarKey{m.Width, m.Theme}
	if bar, ok := fkeyBarCache[key]; ok {
		return bar
	}
	slotW := max(4, m.Width/len(fkeys))
	var b strings.Builder
	for _, fk := range fkeys {
		labelW := max(1, slotW-runewidth.StringWidth(fk.num))
		b.WriteString(m.Theme.FKeyNum.Render(fk.num))
		b.WriteString(m.Theme.FKeyLabel.Render(runewidth.FillRight(runewidth.Truncate(fk.label, labelW, ""), labelW)))
	}
	if pad := m.Width - slotW*len(fkeys); pad > 0 {
		b.WriteString(strings.Repeat(" ", pad))
	}
	if len(fkeyBarCache) > 32 {
		clear(fkeyBarCache)
	}
	fkeyBarCache[key] = b.String()
	return b.String()
}

type fkeyBarKey struct {
	width int
	theme *Theme
}

var fkeyBarCache = map[fkeyBarKey]string{}

// joinColumns places two blocks side by side with a one-line separator
// between them. Every line of both blocks is already exactly leftW / rightW
// cells wide, so lines are concatenated without lipgloss re-measuring each.
func joinColumns(left string, leftW int, sep, right string, rightW int) string {
	l, r := strings.Split(left, "\n"), strings.Split(right, "\n")
	n := max(len(l), len(r))
	blankL, blankR := strings.Repeat(" ", leftW), strings.Repeat(" ", rightW)
	var b strings.Builder
	b.Grow(len(left) + len(right) + n*4)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte('\n')
		}
		if i < len(l) {
			b.WriteString(l[i])
		} else {
			b.WriteString(blankL)
		}
		if i == 0 {
			b.WriteString(sep)
		} else {
			b.WriteByte(' ')
		}
		if i < len(r) {
			b.WriteString(r[i])
		} else {
			b.WriteString(blankR)
		}
	}
	return b.String()
}

// boxed draws the theme's rounded preview border around lines, each of which
// is already exactly innerW cells wide, filling the panel background.
func (m *Model) boxed(lines []string, innerW int) string {
	bg, fg := m.Theme.previewBg, m.Theme.borderFg
	edge := strings.Repeat("─", innerW)
	var b strings.Builder
	b.WriteString(fg.wrap("╭" + edge + "╮"))
	for _, line := range lines {
		b.WriteByte('\n')
		b.WriteString(fg.wrap("│"))
		b.WriteString(bg.wrap(line))
		b.WriteString(fg.wrap("│"))
	}
	b.WriteByte('\n')
	b.WriteString(fg.wrap("╰" + edge + "╯"))
	return b.String()
}

func (m *Model) renderFileList(width int, listHeight int, scrollOffset int) string {
	colTimeW := 10
	colSizeW := 9
	colNameW := width - colTimeW - colSizeW - 8
	if colNameW < 12 {
		colNameW = 12
	}

	colHeader := fmt.Sprintf("  %s %s %s %s %s",
		runewidth.FillRight("이름 (Name)", colNameW),
		m.Theme.ColumnBorder.Render("│"),
		runewidth.FillLeft("크기", colSizeW),
		m.Theme.ColumnBorder.Render("│"),
		runewidth.FillRight("수정", colTimeW),
	)
	headerRow := m.Theme.ColumnHeader.Render(fitWidth(colHeader, width, ""))

	var rows []string
	rows = append(rows, headerRow)

	visible := m.Entries
	if scrollOffset < len(visible) {
		end := scrollOffset + listHeight
		if end > len(visible) {
			end = len(visible)
		}
		visible = visible[scrollOffset:end]
	} else {
		visible = nil
	}

	fx := &m.Theme.fx
	sep := fx.border.wrap("│")
	nameW := max(6, colNameW-2)

	for i, entry := range visible {
		realIdx := scrollOffset + i
		isCursor := realIdx == m.Cursor
		_, isMarked := m.Marked[entry.Path]

		sizeStr := "<DIR>"
		if !entry.IsDir {
			sizeStr = humanize.Bytes(uint64(entry.Size))
		}
		timeStr := ""
		if entry.Name != ".." {
			timeStr = RelativeTimeString(entry.ModTime)
		}
		name := runewidth.FillRight(runewidth.Truncate(entry.Icon+entry.Display, nameW, "…"), nameW)
		size := runewidth.FillLeft(sizeStr, colSizeW)
		when := runewidth.FillRight(timeStr, colTimeW)
		badge := gitBadge(fx, entry.GitStatus)

		var row string
		switch {
		case isCursor:
			row = fx.cursor.wrap(fitWidth("> "+badge+" "+name+" │ "+size+" │ "+when, width, ""))
		case isMarked:
			row = fx.marked.wrap(fitWidth("* "+badge+" "+name+" │ "+size+" │ "+when, width, ""))
		default:
			nameFx := fx.doc
			if entry.IsDir {
				nameFx = fx.dir
			} else if entry.IsExec {
				nameFx = fx.exec
			}
			row = fitWidth("  "+badge+" "+nameFx.wrap(name)+" "+sep+" "+fx.dim.wrap(size)+" "+sep+" "+fx.dim.wrap(when), width, "")
		}
		rows = append(rows, row)
	}

	// Fill remaining blank rows up to exactly listHeight + 1 (equals mainHeight)
	targetRows := listHeight + 1
	for len(rows) < targetRows {
		rows = append(rows, runewidth.FillRight("", width))
	}
	if len(rows) > targetRows {
		rows = rows[:targetRows]
	}

	return strings.Join(rows, "\n")
}

// gitBadge is the one-cell git status marker of a row.
func gitBadge(fx *rowAffixes, status string) string {
	switch status {
	case "":
		return " "
	case "?":
		return fx.gitUntracked.wrap("?")
	case "A":
		return fx.gitAdded.wrap("A")
	case "D":
		return fx.gitDeleted.wrap("D")
	default: // M, R, U, ...
		return fx.gitModified.wrap(status[:1])
	}
}

func (m *Model) renderPreviewPane(width int, height int) string {
	if width < 10 || height < 4 {
		return ""
	}
	innerW := width - 2
	innerHeight := height - 2

	var title string
	var sizeBadge string
	if len(m.Entries) > 0 && m.Cursor < len(m.Entries) {
		entry := m.Entries[m.Cursor]
		title = fmt.Sprintf(" %s%s ", entry.Icon, entry.Display)
		if !entry.IsDir {
			sizeBadge = fmt.Sprintf("[ %s ] ", humanize.Bytes(uint64(entry.Size)))
		}
	} else {
		title = " 미리보기 "
	}

	availTitleW := innerW - runewidth.StringWidth(sizeBadge) - 2
	if availTitleW < 6 {
		availTitleW = 6
	}
	truncatedTitle := runewidth.Truncate(title, availTitleW, "… ")

	headerLeft := m.Theme.PreviewHeader.Render(truncatedTitle)
	headerRight := m.Theme.DimText.Render(sizeBadge)

	headerLine := headerLeft
	if sizeBadge != "" {
		padLen := innerW - runewidth.StringWidth(truncatedTitle) - runewidth.StringWidth(sizeBadge)
		if padLen > 0 {
			headerLine += strings.Repeat(" ", padLen) + headerRight
		}
	}
	headerLine = fitWidth(headerLine, innerW, "…")

	maxBodyLines := innerHeight - 1
	if maxBodyLines < 1 {
		maxBodyLines = 1
	}

	body := m.PreviewContent
	if body == "" {
		body = m.Theme.DimText.Render("내용 없음")
	}

	bodyLines := strings.Split(body, "\n")
	var clippedBody []string
	for i, line := range bodyLines {
		if i >= maxBodyLines {
			break
		}
		// ANSI-aware: the body is syntax highlighted, and a width count that
		// includes escape codes would cut lines short or split a sequence.
		clippedBody = append(clippedBody, fitWidth(line, innerW, "…"))
	}
	for len(clippedBody) < maxBodyLines {
		clippedBody = append(clippedBody, strings.Repeat(" ", innerW))
	}

	return m.boxed(append([]string{headerLine}, clippedBody...), innerW)
}

func (m *Model) renderTerminalPane(width int, height int) string {
	if width < 10 || height < 4 {
		return ""
	}
	innerW, innerHeight := width-2, height-2
	bodyHeight := innerHeight - 1
	if bodyHeight < 1 {
		bodyHeight = 1
	}

	title := " ⌨ TERMINAL · " + sanitizeDisplay(displayPath(m.CurrentDir))
	if m.Focus == FocusTerminal {
		title += "  [입력 중 · Ctrl+O 복귀]"
	} else {
		title += "  [Ctrl+O 입력]"
	}
	header := m.Theme.PreviewHeader.Render(fitWidth(title, innerW, "…"))

	body := "터미널을 시작하는 중..."
	if m.Terminal != nil {
		body = m.Terminal.Render(innerW, bodyHeight)
	}
	lines := strings.Split(body, "\n")
	clipped := make([]string, 0, bodyHeight)
	for i := 0; i < bodyHeight; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		clipped = append(clipped, fitWidth(line, innerW, ""))
	}
	return m.boxed(append([]string{header}, clipped...), innerW)
}

// relPath shows search results relative to the current directory.
func (m *Model) relPath(p string) string {
	if rel, err := filepath.Rel(m.CurrentDir, p); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return displayPath(p)
}

// modalListRows returns how many result rows a scrollable modal
// (history/find/grep/disk-usage) can show without the box growing
// taller than the terminal and pushing its title/input off-screen.
func (m *Model) modalListRows() int {
	rows := m.Height - 10
	if rows < 5 {
		rows = 5
	}
	return rows
}

// visibleWindow returns the [start, end) slice bounds into a list of
// length total, sized to at most maxRows, that keeps `selected` inside
// the window (centered when possible).
func visibleWindow(total, selected, maxRows int) (int, int) {
	if maxRows < 1 {
		maxRows = 1
	}
	if total <= maxRows {
		return 0, total
	}
	start := selected - maxRows/2
	if start < 0 {
		start = 0
	}
	if start+maxRows > total {
		start = total - maxRows
	}
	if start < 0 {
		start = 0
	}
	return start, start + maxRows
}
