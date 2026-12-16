package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// Update dispatches msg and then launches any background work the handler
// requested (see pendingCmds).
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	if extra := m.pendingCmds(); len(extra) > 0 {
		cmd = tea.Batch(append(extra, cmd)...)
	}
	return m, cmd
}

// update mutates m in place. Handlers take *Model so a message costs no
// copies of the (large) model beyond the one Bubble Tea hands us.
func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.handleResize(msg)
	case tea.KeyMsg:
		return m.handleKey(msg)
	case previewMsg:
		m.handlePreviewResult(msg)
	case gitStatusMsg:
		if msg.seq == m.gitSeq && msg.dir == m.CurrentDir {
			m.gitCache, m.gitCacheDir = msg.status, msg.dir
			m.applyGitStatus(msg.status)
		}
	case execDoneMsg:
		m.handleExecDone(msg)
	case fileOpDoneMsg:
		if m.busyOps > 0 {
			m.busyOps--
		}
		m.setStatus(msg.status, 3*time.Second)
		m.ReloadDirectory()
	case ptyDataMsg:
		if m.Terminal != nil {
			m.Terminal.ProcessData(msg)
			return m.Terminal.ReadCmd()
		}
	case findResultMsg:
		if msg.seq == m.searchSeq && m.ActiveModal == ModalFind {
			m.finishSearch(msg.err, func() { m.FindResults = msg.results })
		}
	case grepResultMsg:
		if msg.seq == m.searchSeq && m.ActiveModal == ModalGrep {
			m.finishSearch(msg.err, func() { m.GrepResults = msg.results })
		}
	case duResultMsg:
		if msg.seq == m.duSeq {
			m.DiskUsageLoading = false
			if msg.err != nil {
				m.DiskUsageErr = msg.err.Error()
			} else {
				m.DiskUsageEntries = msg.entries
			}
		}
	}
	return nil
}

func (m *Model) handleResize(msg tea.WindowSizeMsg) {
	m.Width, m.Height = msg.Width, msg.Height
	m.AdjustScroll()
	m.UpdatePreview()
	if width, height, ok := m.terminalDimensions(); ok {
		if m.Terminal != nil {
			m.Terminal.Resize(width, height)
		}
	} else if m.Focus == FocusTerminal {
		// The terminal pane is hidden below the wide layout; don't keep
		// sending keystrokes to a shell the user can no longer see.
		m.Focus = FocusFileList
	}
}

func (m *Model) handlePreviewResult(msg previewMsg) {
	m.storePreviewCache(msg.key, msg.content)
	if msg.seq == m.previewSeq {
		m.PreviewContent = msg.content
	}
}

func (m *Model) handleExecDone(msg execDoneMsg) {
	m.ReloadDirectory()
	if msg.err == nil {
		return
	}
	var exitErr *exec.ExitError
	if errors.As(msg.err, &exitErr) {
		m.setStatus(fmt.Sprintf("⚠️ %s 종료 코드 %d", msg.what, exitErr.ExitCode()), 3*time.Second)
	} else {
		m.setStatus(fmt.Sprintf("❌ %s 실행 실패: %v", msg.what, msg.err), 4*time.Second)
	}
}

func (m *Model) finishSearch(err error, apply func()) {
	m.SearchLoading = false
	if err != nil {
		m.SearchErr = err.Error()
		return
	}
	apply()
	m.SearchResultsPhase = true
	m.SelectedSearchIdx = 0
}

// ── Key routing ──────────────────────────────────────────────────────

func isEscKey(msg tea.KeyMsg) bool {
	return msg.Type == tea.KeyEscape || msg.String() == "esc"
}

// handleKey routes a key to exactly one input mode, in priority order:
// embedded terminal, modal, inline filter, file list.
func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	switch {
	case m.ActiveModal == ModalNone && m.Focus == FocusTerminal:
		return m.handleTerminalKey(msg)
	case m.ActiveModal != ModalNone:
		return m.handleModalKey(msg)
	case m.Searching:
		return m.handleFilterKey(msg)
	default:
		return m.handleListKey(msg)
	}
}

func (m *Model) handleTerminalKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+o", "alt+left":
		m.Focus = FocusFileList
	case "ctrl+p":
		m.Focus = FocusFileList
		m.RightPanel = RightPanelPreview
		m.UpdatePreview()
	case "ctrl+t":
		return m.startTerminal()
	default:
		if m.Terminal != nil {
			m.Terminal.WriteKey(msg)
		}
	}
	return nil
}

func (m *Model) handleFilterKey(msg tea.KeyMsg) tea.Cmd {
	if isEscKey(msg) {
		m.Searching = false
		m.FilterQuery = ""
		m.applyFilter()
		return nil
	}
	if msg.String() == "enter" {
		m.Searching = false
		m.FilterQuery = m.SearchInput.Value()
		m.applyFilter()
		return nil
	}
	var cmd tea.Cmd
	m.SearchInput, cmd = m.SearchInput.Update(msg)
	if q := m.SearchInput.Value(); q != m.FilterQuery {
		m.FilterQuery = q
		m.applyFilter()
	}
	return cmd
}

// ── Modals ───────────────────────────────────────────────────────────

func (m *Model) closeModal() {
	if m.ActiveModal == ModalTheme {
		m.Theme = m.themeBeforeModal // cancel the live preview
	}
	m.ActiveModal = ModalNone
	m.SearchResultsPhase = false
	m.SearchLoading = false
	m.DiskUsageLoading = false
}

func (m *Model) updateModalInput(msg tea.KeyMsg) tea.Cmd {
	var cmd tea.Cmd
	m.ModalInput, cmd = m.ModalInput.Update(msg)
	return cmd
}

func (m *Model) handleModalKey(msg tea.KeyMsg) tea.Cmd {
	// Every modal closes on a single Esc.
	if isEscKey(msg) {
		m.closeModal()
		return nil
	}
	switch m.ActiveModal {
	case ModalHelp, ModalInfo:
		// Read-only info screens close on any key, as they say they do.
		m.ActiveModal = ModalNone
		return nil
	case ModalMkdir, ModalRename, ModalArchiveExtract, ModalCopy:
		if msg.String() == "enter" {
			return m.handleModalSubmit()
		}
		return m.updateModalInput(msg)
	case ModalAI:
		return m.handleAIModalKey(msg)
	case ModalHistory:
		return m.handleHistoryModalKey(msg)
	case ModalDiskUsage:
		return m.handleDiskUsageModalKey(msg)
	case ModalFind, ModalGrep:
		return m.handleSearchModalKey(msg)
	case ModalBookmarks:
		return m.handleBookmarksModalKey(msg)
	case ModalTheme:
		return m.handleThemeModalKey(msg)
	case ModalDelete:
		switch msg.String() {
		case "enter":
			return m.handleModalSubmit()
		case "t", "T":
			m.DeleteSafeMode = !m.DeleteSafeMode
		case "q":
			m.ActiveModal = ModalNone
		}
	}
	return nil
}

// cycle moves idx by delta within [0, n), wrapping around.
func cycle(idx, delta, n int) int {
	if n == 0 {
		return 0
	}
	return ((idx+delta)%n + n) % n
}

func (m *Model) handleAIModalKey(msg tea.KeyMsg) tea.Cmd {
	switch k := msg.String(); k {
	case "enter":
		return m.handleModalSubmit()
	case "tab", "down", "ctrl+n":
		m.SelectedAIIdx = cycle(m.SelectedAIIdx, 1, len(m.AITools))
		return nil
	case "shift+tab", "up", "ctrl+p":
		m.SelectedAIIdx = cycle(m.SelectedAIIdx, -1, len(m.AITools))
		return nil
	default:
		// 1-9 pick a tool while the prompt is still empty.
		if m.ModalInput.Value() == "" && len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			if idx := int(k[0] - '1'); idx < len(m.AITools) {
				m.SelectedAIIdx = idx
				return nil
			}
		}
		return m.updateModalInput(msg)
	}
}

func (m *Model) handleHistoryModalKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		return m.handleModalSubmit()
	case "up", "ctrl+p":
		if m.SelectedHistoryIdx > 0 {
			m.SelectedHistoryIdx--
		}
		return nil
	case "down", "ctrl+n":
		if m.SelectedHistoryIdx < len(m.filteredHistory())-1 {
			m.SelectedHistoryIdx++
		}
		return nil
	default:
		cmd := m.updateModalInput(msg)
		m.SelectedHistoryIdx = 0
		return cmd
	}
}

func (m *Model) handleDiskUsageModalKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		m.ActiveModal = ModalNone
	case "up", "k":
		if m.SelectedDUIdx > 0 {
			m.SelectedDUIdx--
		}
	case "down", "j":
		if m.SelectedDUIdx < len(m.DiskUsageEntries)-1 {
			m.SelectedDUIdx++
		}
	case "enter":
		return m.handleModalSubmit()
	}
	return nil
}

// handleSearchModalKey: the first Enter runs the search, after which ↑/↓
// move through the results and Enter jumps to one.
func (m *Model) handleSearchModalKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		if m.SearchResultsPhase {
			return m.handleModalSubmit()
		}
		query := strings.TrimSpace(m.ModalInput.Value())
		if query == "" {
			return nil
		}
		m.SearchLoading = true
		m.SearchErr = ""
		m.searchSeq++
		if m.ActiveModal == ModalFind {
			return runFindCmd(m.searchSeq, m.CurrentDir, query)
		}
		return runGrepCmd(m.searchSeq, m.CurrentDir, query)
	case "up":
		if m.SearchResultsPhase && m.SelectedSearchIdx > 0 {
			m.SelectedSearchIdx--
		}
		return nil
	case "down":
		n := len(m.FindResults)
		if m.ActiveModal == ModalGrep {
			n = len(m.GrepResults)
		}
		if m.SearchResultsPhase && m.SelectedSearchIdx < n-1 {
			m.SelectedSearchIdx++
		}
		return nil
	default:
		if m.SearchResultsPhase {
			return nil
		}
		return m.updateModalInput(msg)
	}
}

func (m *Model) handleBookmarksModalKey(msg tea.KeyMsg) tea.Cmd {
	switch k := msg.String(); k {
	case "q":
		m.ActiveModal = ModalNone
	case "enter":
		return m.handleModalSubmit()
	case "up", "k":
		m.SelectedBookmarkIdx = cycle(m.SelectedBookmarkIdx, -1, len(m.Bookmarks))
	case "down", "j":
		m.SelectedBookmarkIdx = cycle(m.SelectedBookmarkIdx, 1, len(m.Bookmarks))
	case "a", "A":
		m.addCurrentDirBookmark()
	case "d", "D":
		m.deleteSelectedBookmark()
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if idx := int(k[0] - '1'); idx < len(m.Bookmarks) {
			m.ActiveModal = ModalNone
			m.chdir(expandPath(m.Bookmarks[idx].Path, m.CurrentDir))
		}
	}
	return nil
}

func (m *Model) addCurrentDirBookmark() {
	for _, bm := range m.Bookmarks {
		if bm.Path == m.CurrentDir {
			m.setStatus("⭐ 이미 북마크에 있는 디렉터리입니다.", 2*time.Second)
			return
		}
	}
	// Copy before appending so a slice shared with an older Model value is
	// never mutated in place.
	bms := append(append([]Bookmark{}, m.Bookmarks...), Bookmark{
		Name: fmt.Sprintf("📁 %s", filepath.Base(m.CurrentDir)),
		Path: m.CurrentDir,
	})
	renumberBookmarks(bms)
	m.Bookmarks = bms
	SaveBookmarks(m.Bookmarks)
	m.setStatus("⭐ 현재 디렉터리가 북마크에 추가되었습니다.", 2*time.Second)
}

func (m *Model) deleteSelectedBookmark() {
	idx := m.SelectedBookmarkIdx
	if idx >= len(m.Bookmarks) {
		return
	}
	bms := append(append([]Bookmark{}, m.Bookmarks[:idx]...), m.Bookmarks[idx+1:]...)
	renumberBookmarks(bms)
	m.Bookmarks = bms
	if m.SelectedBookmarkIdx >= len(m.Bookmarks) && m.SelectedBookmarkIdx > 0 {
		m.SelectedBookmarkIdx = len(m.Bookmarks) - 1
	}
	SaveBookmarks(m.Bookmarks)
	m.setStatus("🗑️ 북마크가 삭제되었습니다.", 2*time.Second)
}

func (m *Model) handleThemeModalKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		m.ActiveModal = ModalNone
	case "enter":
		return m.handleModalSubmit()
	case "up", "k":
		m.SelectedThemeIdx = cycle(m.SelectedThemeIdx, -1, len(m.ThemeList))
		m.Theme = GetTheme(m.ThemeList[m.SelectedThemeIdx])
	case "down", "j":
		m.SelectedThemeIdx = cycle(m.SelectedThemeIdx, 1, len(m.ThemeList))
		m.Theme = GetTheme(m.ThemeList[m.SelectedThemeIdx])
	}
	return nil
}

// ── File list ────────────────────────────────────────────────────────

// moveCursor sets the cursor (clamped to the list) and refreshes the
// scroll position and preview only when it actually moved.
func (m *Model) moveCursor(to int) {
	if to >= len(m.Entries) {
		to = len(m.Entries) - 1
	}
	if to < 0 {
		to = 0
	}
	if to == m.Cursor {
		return
	}
	m.Cursor = to
	m.AdjustScroll()
	m.UpdatePreview()
}

func (m *Model) pageSize() int {
	return max(1, m.Height-4)
}

// openInputModal shows a text-input modal pre-filled with value.
func (m *Model) openInputModal(modal ModalType, value, placeholder string) tea.Cmd {
	m.ActiveModal = modal
	m.ModalInput.Reset()
	m.ModalInput.Placeholder = placeholder
	if value != "" {
		m.ModalInput.SetValue(value)
		m.ModalInput.CursorEnd()
	}
	m.ModalInput.Focus()
	return textinput.Blink
}

func (m *Model) openSearchModal(modal ModalType, placeholder string) tea.Cmd {
	m.SearchResultsPhase = false
	m.SearchLoading = false
	m.SearchErr = ""
	return m.openInputModal(modal, "", placeholder)
}

func (m *Model) handleListKey(msg tea.KeyMsg) tea.Cmd {
	if isEscKey(msg) {
		return m.handleListEsc()
	}

	switch msg.String() {
	// Navigation
	case "up", "k":
		m.moveCursor(m.Cursor - 1)
	case "down", "j":
		m.moveCursor(m.Cursor + 1)
	case "home", "g":
		m.moveCursor(0)
	case "G", "end":
		m.moveCursor(len(m.Entries) - 1)
	case "pgup", "ctrl+u":
		m.moveCursor(m.Cursor - m.pageSize())
	case "pgdown", "ctrl+d":
		m.moveCursor(m.Cursor + m.pageSize())
	case "enter", "l", "right":
		return m.openCursorEntry()
	case "backspace", "left", "h":
		m.goParent()
	case "~":
		if home, err := os.UserHomeDir(); err == nil && m.CurrentDir != home && m.chdir(home) {
			m.setStatus("🏠 홈 디렉터리로 이동 (~)", 2*time.Second)
		}
	case " ":
		if e := m.cursorEntry(); e != nil && e.Name != ".." {
			m.toggleMark(*e)
			m.moveCursor(m.Cursor + 1)
		}

	// Right pane
	case "ctrl+o":
		if _, _, ok := m.terminalDimensions(); ok && m.Terminal != nil && m.Terminal.IsConnected() {
			m.RightPanel = RightPanelTerminal
			m.ShowPreview = true
			m.Focus = FocusTerminal
			return nil
		}
		m.setStatus("⌨️ Ctrl+T로 우측 터미널을 시작하세요.", 2*time.Second)
	case "ctrl+t":
		return m.startTerminal()
	case "ctrl+p":
		m.RightPanel = RightPanelPreview
		m.Focus = FocusFileList
		m.setStatus("👁️ 우측 패널: 미리보기", 2*time.Second)
	case "p", "P":
		m.togglePreview()

	// View options
	case ".":
		m.ShowHidden = !m.ShowHidden
		m.ReloadDirectory()
		m.setStatus("숨김 파일: "+onOff(m.ShowHidden, "표시 (ON)", "숨김 (OFF)"), 2*time.Second)
	case "f9", "s":
		m.cycleSort()
	case "/":
		m.Searching = true
		m.SearchInput.Reset()
		m.SearchInput.Focus()
		return textinput.Blink

	// Modals
	case "q", "f10":
		return tea.Quit
	case "f1", "?":
		m.ActiveModal = ModalHelp
	case "f2", "i":
		if len(m.Entries) > 0 {
			m.ActiveModal = ModalInfo
		}
	case "b", "B":
		m.Bookmarks = LoadBookmarks()
		m.ActiveModal = ModalBookmarks
		m.SelectedBookmarkIdx = 0
	case "T":
		m.openThemeModal()
	case "a", "A":
		m.AITools = LoadAITools()
		m.SelectedAIIdx = 0
		m.ModalInput.Width = 50
		return m.openInputModal(ModalAI, "", "프롬프트 입력 (비워두면 대화형 세션 시작)...")
	case "f5", "c":
		if len(m.targets()) > 0 {
			return m.openInputModal(ModalCopy, m.CurrentDir, "")
		}
	case "f6", "r":
		if e := m.cursorEntry(); e != nil && e.Name != ".." {
			return m.openInputModal(ModalRename, e.Name, "")
		}
	case "f7", "n":
		return m.openInputModal(ModalMkdir, "", "새 폴더 이름")
	case "f8", "x", "delete":
		if len(m.targets()) > 0 {
			m.ActiveModal = ModalDelete
			m.DeleteSafeMode = true
		}
	case "X":
		if e := m.cursorEntry(); e != nil && !e.IsDir && canExtract(e.Name) {
			return m.openExtractModal(*e)
		}
	case "f":
		return m.openSearchModal(ModalFind, "파일명 검색어 (예: *.go) 입력 후 Enter")
	case "F":
		return m.openSearchModal(ModalGrep, "파일 내용 검색어 입력 후 Enter (grep)")
	case "u", "U":
		m.ActiveModal = ModalDiskUsage
		m.DiskUsageLoading = true
		m.DiskUsageErr = ""
		m.DiskUsageEntries = nil
		m.SelectedDUIdx = 0
		m.duSeq++
		return runDiskUsageCmd(m.duSeq, m.CurrentDir)
	case "H":
		m.History = LoadShellHistory(300)
		m.SelectedHistoryIdx = 0
		return m.openInputModal(ModalHistory, "", "필터...")

	// External programs
	case "f3", "v":
		if e := m.cursorEntry(); e != nil && !e.IsDir {
			prog, args := splitCommand(os.Getenv("PAGER"), "less")
			return execCmd(exec.Command(prog, append(args, "--", e.Path)...), prog)
		}
	case "f4", "e":
		if e := m.cursorEntry(); e != nil && !e.IsDir {
			return m.openInEditor(*e)
		}
	case "t":
		return m.launchTmuxManager()
	}
	return nil
}

// handleListEsc peels back one layer of state: filter, then marks, then quit.
// main() closes the terminal and saves the exit directory once the program
// has stopped.
func (m *Model) handleListEsc() tea.Cmd {
	switch {
	case m.FilterQuery != "":
		m.FilterQuery = ""
		m.applyFilter()
		m.setStatus("🔍 검색 필터 초기화", 1500*time.Millisecond)
	case len(m.Marked) > 0:
		m.clearMarks()
		m.setStatus("선택 해제됨", 1500*time.Millisecond)
	default:
		return tea.Quit
	}
	return nil
}

func onOff(on bool, yes, no string) string {
	if on {
		return yes
	}
	return no
}

var sortCycle = []string{"name", "size", "time", "ext"}

func (m *Model) cycleSort() {
	for i, k := range sortCycle {
		if m.SortKey == k {
			m.SortKey = sortCycle[(i+1)%len(sortCycle)]
			break
		}
	}
	// Re-sorting the cached listing is enough: nothing on disk changed.
	sortEntries(m.allEntries, m.SortKey, m.SortAsc)
	m.applyFilter()
	m.setStatus(fmt.Sprintf("정렬 기준: %s", m.SortKey), 2*time.Second)
}

func (m *Model) togglePreview() {
	if m.RightPanel == RightPanelTerminal {
		m.RightPanel = RightPanelPreview
		m.ShowPreview = true
		m.setStatus("👁️ 우측 패널: 미리보기 (Ctrl+O로 터미널 복귀)", 2*time.Second)
		m.UpdatePreview()
		return
	}
	m.ShowPreview = !m.ShowPreview
	m.setStatus("라이브 미리보기: "+onOff(m.ShowPreview, "표시 (ON)", "숨김 (OFF)"), 2*time.Second)
	m.UpdatePreview()
}

func (m *Model) openThemeModal() {
	m.ActiveModal = ModalTheme
	m.themeBeforeModal = m.Theme
	m.ThemeList = GetThemeList()
	for i, t := range m.ThemeList {
		if t == m.Theme.Name {
			m.SelectedThemeIdx = i
			break
		}
	}
}

func (m *Model) openCursorEntry() tea.Cmd {
	e := m.cursorEntry()
	switch {
	case e == nil:
		return nil
	case e.Name == "..":
		m.goParent()
	case e.IsDir:
		m.chdir(e.Path)
	case canExtract(e.Name):
		return m.openExtractModal(*e)
	default:
		return m.openInEditor(*e)
	}
	return nil
}

func (m *Model) launchTmuxManager() tea.Cmd {
	if tPath, err := exec.LookPath("t"); err == nil {
		return execCmd(exec.Command(tPath), "t")
	}
	// Fallback: look relative to this binary (e.g. ../t/t-native)
	if exePath, err := os.Executable(); err == nil {
		for _, rel := range []string{"t-native", filepath.Join("..", "t", "t-native")} {
			tBin := filepath.Join(filepath.Dir(exePath), rel)
			if _, err := os.Stat(tBin); err == nil {
				return execCmd(exec.Command(tBin), "t")
			}
		}
	}
	m.setStatus("⚠️ tmux 매니저 (t)를 찾을 수 없습니다. PATH에 추가하세요.", 3*time.Second)
	return nil
}

// filteredHistory returns m.History filtered by the ModalInput text
// (case-insensitive substring match); with no filter it returns it as-is.
func (m *Model) filteredHistory() []string {
	q := strings.ToLower(strings.TrimSpace(m.ModalInput.Value()))
	if q == "" {
		return m.History
	}
	var out []string
	for _, c := range m.History {
		if strings.Contains(strings.ToLower(c), q) {
			out = append(out, c)
		}
	}
	return out
}

// jumpToPath navigates the file list to p: cd's into it if it's a
// directory, or cd's into its parent and places the cursor on it if
// it's a file. Used by the find/grep/disk-usage result modals.
func (m *Model) jumpToPath(p string) {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	st, err := os.Stat(abs)
	if err != nil {
		m.setStatus(fmt.Sprintf("❌ 이동 실패: %v", err), 3*time.Second)
		return
	}
	if st.IsDir() {
		m.chdir(abs)
		return
	}
	if m.chdir(filepath.Dir(abs)) {
		m.selectName(filepath.Base(abs))
	}
}

func (m *Model) openExtractModal(entry FileEntry) tea.Cmd {
	return m.openInputModal(ModalArchiveExtract, archiveBaseName(entry.Name), "")
}

func (m *Model) openInEditor(entry FileEntry) tea.Cmd {
	if BinaryExtensions[strings.ToLower(entry.Ext)] || isBinaryFile(entry.Path) {
		m.setStatus(fmt.Sprintf("ℹ️ 바이너리/미디어 파일은 편집기로 열 수 없습니다 (%s)", entry.Display), 2*time.Second)
		return nil
	}
	// $EDITOR may carry arguments ("code -w", "nvim -p"); "--" keeps a file
	// named like an option from being parsed as one.
	prog, args := splitCommand(os.Getenv("EDITOR"), "vim")
	c := exec.Command(prog, append(args, "--", entry.Path)...)
	c.Dir = m.CurrentDir
	return execCmd(c, prog)
}
