package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/dustin/go-humanize"
	"github.com/mattn/go-runewidth"
)

func (m *Model) renderModal() string {
	switch m.ActiveModal {
	case ModalHelp:
		helpText := `🧭 HDIR (H 파일 매니저) 가이드

↑/↓, j/k        : 커서 이동
Enter, l, →     : 폴더 진입 / 파일 편집 / 압축 해제
Backspace, ←, h : 상위 디렉터리 (..)
~               : 홈 디렉터리 (~/)로 이동
Space           : 파일 다중 선택 (마킹)
b               : ⭐ 디렉터리 북마크 (즐겨찾기)
T               : 🎨 컬러 테마 팔레트 전환
X               : 📦 압축 파일 즉시 해제
/               : 실시간 퍼지 검색 (현재 목록)
p               : 실시간 미리보기 토글
Ctrl+T / Ctrl+O : 우측 터미널 시작 / 포커스 전환
.               : 숨김 파일(Dotfiles) 토글
a               : 🤖 AI 도구 (Claude / Codex / AGY)
t               : 🪟 tmux 워크스페이스 전환
f               : 🔎 파일명 재귀 검색 (find 대체)
F               : 🔍 파일 내용 재귀 검색 (grep 대체)
u               : 📊 용량 보기, 하위 항목 크기순 (du -d 1 대체)
H               : 🕘 쉘 명령어 히스토리 조회 / 실행

F1  도움  F2  정보   F3  보기(less)  F4  편집(vi)  F5  복사
F6  이동/이름변경   F7  새폴더   F8  삭제   F9  정렬   F10  종료
q, Esc          : 종료`
		return m.Theme.ModalBox.Render(helpText)

	case ModalInfo:
		if len(m.Entries) == 0 || m.Cursor >= len(m.Entries) {
			return ""
		}
		e := m.Entries[m.Cursor]
		info := fmt.Sprintf(`ℹ️  파일 상세 정보

이름       : %s
경로       : %s
유형       : %s
크기       : %s (%s bytes)
수정 일시  : %s (%s)
접근 권한  : %s
Git 상태   : %s
디스크여유 : %s

[ 아무 키나 누르면 닫힙니다 ]`,
			e.Display,
			sanitizeDisplay(e.Path),
			map[bool]string{true: "디렉터리 (Directory)", false: "일반 파일"}[e.IsDir],
			humanize.Bytes(uint64(e.Size)), humanize.Comma(e.Size),
			e.ModTime.Format("2006-01-02 15:04:05"),
			RelativeTimeString(e.ModTime),
			e.Mode.String(),
			map[bool]string{true: e.GitStatus, false: "정상 (Clean)"}[e.GitStatus != ""],
			m.DiskFree,
		)
		return m.Theme.ModalBox.Render(info)

	case ModalBookmarks:
		var rows []string
		rows = append(rows, "⭐ 디렉터리 북마크 (즐겨찾기)\n")
		for i, bm := range m.Bookmarks {
			cursor := "  "
			line := sanitizeDisplay(fmt.Sprintf("[%s] %s  (%s)", bm.Shortcut, bm.Name, displayPath(bm.Path)))
			if i == m.SelectedBookmarkIdx {
				cursor = "> "
				rows = append(rows, m.Theme.CursorRow.Render(cursor+line))
			} else {
				rows = append(rows, m.Theme.NormalRow.Render(cursor+line))
			}
		}
		rows = append(rows, "\n[ 1-9/Enter: 이동 ]  [ a: 현재 폴더 추가 ]  [ d: 삭제 ]  [ Esc: 닫기 ]")
		return m.Theme.ModalBox.Render(strings.Join(rows, "\n"))

	case ModalTheme:
		var rows []string
		rows = append(rows, "🎨 컬러 테마 팔레트 선택\n")
		for i, tName := range m.ThemeList {
			cursor := "  "
			line := fmt.Sprintf("%-15s", tName)
			if tName == m.Theme.Name {
				line += " (현재 적용됨) ✓"
			}
			if i == m.SelectedThemeIdx {
				cursor = "> "
				rows = append(rows, m.Theme.CursorRow.Render(cursor+line))
			} else {
				rows = append(rows, m.Theme.NormalRow.Render(cursor+line))
			}
		}
		rows = append(rows, "\n[ ↑/↓: 선택 (실시간 반영) ]  [ Enter: 확인 ]  [ Esc: 닫기 ]")
		return m.Theme.ModalBox.Render(strings.Join(rows, "\n"))

	case ModalArchiveExtract:
		return m.Theme.ModalBox.Render("📦 압축 파일 해제\n\n대상 하위 폴더 이름:\n" + m.ModalInput.View() + "\n\n[ Enter: 현재 디렉터리에 압축 해제 ]    [ Esc: 취소 ]")

	case ModalDelete:
		modeStr := "안전 삭제 (휴지통으로 이동)"
		if !m.DeleteSafeMode {
			modeStr = "⚠️ 영구 삭제 (복구 불가)"
		}
		msg := fmt.Sprintf("🗑️ 파일 삭제 확인\n\n현재 모드: %s\n\n[ Enter: 실행 ]  [ t: 모드 전환 (휴지통 ↔ 영구삭제) ]  [ Esc: 취소 ]", modeStr)
		if m.DeleteSafeMode {
			return m.Theme.ModalBox.Render(msg)
		}
		return m.Theme.DangerModalBox.Render(msg)

	case ModalMkdir:
		return m.Theme.ModalBox.Render("📁 새 폴더 만들기\n\n" + m.ModalInput.View() + "\n\n[ Enter: 생성 ]    [ Esc: 취소 ]")

	case ModalRename:
		return m.Theme.ModalBox.Render("✏️ 이름 변경\n\n" + m.ModalInput.View() + "\n\n[ Enter: 변경 ]    [ Esc: 취소 ]")

	case ModalAI:
		var rows []string
		rows = append(rows, "🤖 AI 어시스턴트 실행 & 프롬프트 전달\n")

		// Tool list
		for i, tool := range m.AITools {
			shortcut := fmt.Sprintf("[%d] ", i+1)
			line := sanitizeDisplay(fmt.Sprintf("%s%s %s - %s", shortcut, tool.Icon, tool.Name, tool.Desc))
			if i == m.SelectedAIIdx {
				rows = append(rows, m.Theme.CursorRow.Render("❯ "+line))
			} else {
				rows = append(rows, m.Theme.NormalRow.Render("  "+line))
			}
		}

		// Target context information
		var targetInfo string
		if len(m.Marked) > 0 {
			targetInfo = fmt.Sprintf("선택된 항목 %d개", len(m.Marked))
		} else if len(m.Entries) > 0 && m.Cursor < len(m.Entries) && m.Entries[m.Cursor].Name != ".." {
			targetInfo = fmt.Sprintf("%s%s", m.Entries[m.Cursor].Icon, m.Entries[m.Cursor].Display)
		} else {
			targetInfo = fmt.Sprintf("📁 %s (현재 디렉터리)", sanitizeDisplay(filepath.Base(m.CurrentDir)))
		}
		rows = append(rows, "")
		rows = append(rows, m.Theme.DimText.Render(fmt.Sprintf("📌 대상 컨텍스트: %s", targetInfo)))
		rows = append(rows, "")

		// Prompt input box
		rows = append(rows, "💬 전달할 초기 프롬프트 / 지시사항:")
		rows = append(rows, m.ModalInput.View())
		rows = append(rows, "")

		// Action footer
		rows = append(rows, m.Theme.DimText.Render("[ Enter: 실행 ]  [ Tab/↑↓: 도구 전환 ]  [ 1-9: 빠른 선택 ]  [ Esc: 취소 ]"))
		return m.Theme.ModalBox.Render(strings.Join(rows, "\n"))

	case ModalCopy:
		return m.Theme.ModalBox.Render("📋 파일 복사 (F5)\n\n대상 디렉터리:\n" + m.ModalInput.View() + "\n\n[ Enter: 복사 실행 ]    [ Esc: 취소 ]")

	case ModalHistory:
		maxLineW := m.Width - 16
		if maxLineW < 24 {
			maxLineW = 24
		}
		maxRows := m.modalListRows()
		var rows []string
		rows = append(rows, "🕘 쉘 명령어 히스토리\n")
		rows = append(rows, "필터: "+m.ModalInput.View()+"\n")
		filtered := m.filteredHistory()
		if len(filtered) == 0 {
			rows = append(rows, "(히스토리 없음 — ~/.bash_history, ~/.zsh_history 확인)")
		}
		start, end := visibleWindow(len(filtered), m.SelectedHistoryIdx, maxRows)
		if start > 0 {
			rows = append(rows, fmt.Sprintf("  ↑ 위로 %d개 더", start))
		}
		for i := start; i < end; i++ {
			line := runewidth.Truncate(sanitizeDisplay(filtered[i]), maxLineW, "…")
			cursor := "  "
			if i == m.SelectedHistoryIdx {
				cursor = "> "
				rows = append(rows, m.Theme.CursorRow.Render(cursor+line))
			} else {
				rows = append(rows, m.Theme.NormalRow.Render(cursor+line))
			}
		}
		if end < len(filtered) {
			rows = append(rows, fmt.Sprintf("  ↓ 아래로 %d개 더", len(filtered)-end))
		}
		rows = append(rows, "\n[ ↑/↓: 이동 ]  [ Enter: 현재 폴더에서 실행 ]  [ Esc: 닫기 ]")
		return m.Theme.ModalBox.Render(strings.Join(rows, "\n"))

	case ModalDiskUsage:
		maxNameW := m.Width - 40
		if maxNameW < 16 {
			maxNameW = 16
		}
		var rows []string
		rows = append(rows, fmt.Sprintf("📊 용량 보기 (du -d 1): %s\n", runewidth.Truncate(sanitizeDisplay(displayPath(m.CurrentDir)), m.Width-20, "…")))
		switch {
		case m.DiskUsageLoading:
			rows = append(rows, "⏳ 계산 중...")
		case m.DiskUsageErr != "":
			rows = append(rows, "❌ "+m.DiskUsageErr)
		case len(m.DiskUsageEntries) == 0:
			rows = append(rows, "(항목 없음)")
		default:
			var maxSize int64
			for _, e := range m.DiskUsageEntries {
				if e.Size > maxSize {
					maxSize = e.Size
				}
			}
			maxRows := m.modalListRows()
			start, end := visibleWindow(len(m.DiskUsageEntries), m.SelectedDUIdx, maxRows)
			if start > 0 {
				rows = append(rows, fmt.Sprintf("  ↑ 위로 %d개 더", start))
			}
			for i := start; i < end; i++ {
				e := m.DiskUsageEntries[i]
				barLen := 0
				if maxSize > 0 {
					barLen = int(float64(e.Size) / float64(maxSize) * 20)
				}
				icon := "📄"
				if e.IsDir {
					icon = "📁"
				}
				name := runewidth.Truncate(icon+" "+sanitizeDisplay(e.Name), maxNameW, "…")
				line := fmt.Sprintf("%-10s %s %s", humanize.Bytes(uint64(e.Size)), runewidth.FillRight(name, maxNameW), strings.Repeat("█", barLen))
				cursor := "  "
				if i == m.SelectedDUIdx {
					cursor = "> "
					rows = append(rows, m.Theme.CursorRow.Render(cursor+line))
				} else {
					rows = append(rows, m.Theme.NormalRow.Render(cursor+line))
				}
			}
			if end < len(m.DiskUsageEntries) {
				rows = append(rows, fmt.Sprintf("  ↓ 아래로 %d개 더", len(m.DiskUsageEntries)-end))
			}
		}
		rows = append(rows, "\n[ ↑/↓: 이동 ]  [ Enter: 폴더 진입 ]  [ Esc: 닫기 ]")
		return m.Theme.ModalBox.Render(strings.Join(rows, "\n"))

	case ModalFind, ModalGrep:
		maxLineW := m.Width - 16
		if maxLineW < 24 {
			maxLineW = 24
		}
		title := "🔎 파일명 재귀 검색 (find 대체)"
		if m.ActiveModal == ModalGrep {
			title = "🔍 파일 내용 재귀 검색 (grep 대체)"
		}
		var rows []string
		rows = append(rows, title+"\n")
		rows = append(rows, "검색어: "+m.ModalInput.View())

		switch {
		case m.SearchLoading:
			rows = append(rows, "\n⏳ 검색 중...")
		case m.SearchErr != "":
			rows = append(rows, "\n❌ "+m.SearchErr)
		case m.SearchResultsPhase:
			rows = append(rows, "")
			maxRows := m.modalListRows()
			if m.ActiveModal == ModalFind {
				if len(m.FindResults) == 0 {
					rows = append(rows, "(결과 없음)")
				}
				start, end := visibleWindow(len(m.FindResults), m.SelectedSearchIdx, maxRows)
				if start > 0 {
					rows = append(rows, fmt.Sprintf("  ↑ 위로 %d개 더", start))
				}
				for i := start; i < end; i++ {
					line := runewidth.Truncate(sanitizeDisplay(m.relPath(m.FindResults[i])), maxLineW, "…")
					cursor := "  "
					if i == m.SelectedSearchIdx {
						cursor = "> "
						rows = append(rows, m.Theme.CursorRow.Render(cursor+line))
					} else {
						rows = append(rows, m.Theme.NormalRow.Render(cursor+line))
					}
				}
				if end < len(m.FindResults) {
					rows = append(rows, fmt.Sprintf("  ↓ 아래로 %d개 더", len(m.FindResults)-end))
				}
			} else {
				if len(m.GrepResults) == 0 {
					rows = append(rows, "(결과 없음)")
				}
				start, end := visibleWindow(len(m.GrepResults), m.SelectedSearchIdx, maxRows)
				if start > 0 {
					rows = append(rows, fmt.Sprintf("  ↑ 위로 %d개 더", start))
				}
				for i := start; i < end; i++ {
					r := m.GrepResults[i]
					line := runewidth.Truncate(sanitizeDisplay(fmt.Sprintf("%s:%d: %s", m.relPath(r.Path), r.Line, r.Text)), maxLineW, "…")
					cursor := "  "
					if i == m.SelectedSearchIdx {
						cursor = "> "
						rows = append(rows, m.Theme.CursorRow.Render(cursor+line))
					} else {
						rows = append(rows, m.Theme.NormalRow.Render(cursor+line))
					}
				}
				if end < len(m.GrepResults) {
					rows = append(rows, fmt.Sprintf("  ↓ 아래로 %d개 더", len(m.GrepResults)-end))
				}
			}
			rows = append(rows, "\n[ ↑/↓: 이동 ]  [ Enter: 해당 위치로 이동 ]  [ Esc: 닫기 ]")
		default:
			rows = append(rows, "\n[ Enter: 검색 실행 ]  [ Esc: 취소 ]")
		}
		return m.Theme.ModalBox.Render(strings.Join(rows, "\n"))
	}

	return ""
}
