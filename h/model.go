package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/dustin/go-humanize"
	"github.com/mattn/go-runewidth"
)

type ModalType int

const (
	ModalNone ModalType = iota
	ModalHelp
	ModalInfo
	ModalDelete
	ModalMkdir
	ModalRename
	ModalAI
	ModalBookmarks
	ModalTheme
	ModalArchiveExtract
	ModalCopy
	ModalHistory
	ModalDiskUsage
	ModalFind
	ModalGrep
)

type FocusArea int

const (
	FocusFileList FocusArea = iota
	FocusTerminal
)

type RightPanelMode int

const (
	RightPanelPreview RightPanelMode = iota
	RightPanelTerminal
)

type Model struct {
	CurrentDir          string
	Entries             []FileEntry
	Cursor              int
	ScrollOffset        int
	Marked              map[string]bool
	Width               int
	Height              int
	ShowPreview         bool
	Focus               FocusArea
	RightPanel          RightPanelMode
	Terminal            *TerminalManager
	ShowHidden          bool
	SortKey             string
	SortAsc             bool
	FilterQuery         string
	Searching           bool
	SearchInput         textinput.Model
	ModalInput          textinput.Model
	ActiveModal         ModalType
	SelectedAIIdx       int
	AITools             []AITool
	Bookmarks           []Bookmark
	SelectedBookmarkIdx int
	ThemeList           []string
	SelectedThemeIdx    int
	DeleteSafeMode      bool
	PreviewContent      string
	DiskFree            string
	StatusMessage       string
	StatusExpiry        time.Time
	CwdFile             string
	Theme               Theme
	gitCache            map[string]string
	gitCacheDir         string
	// allEntries is the directory listing before an in-memory name filter.
	// Re-reading a large directory for every typed character is needlessly slow.
	allEntries   []FileEntry
	previewCache map[string]string

	// 쉘 명령어 히스토리 (H)
	History            []string
	SelectedHistoryIdx int

	// 용량 보기 (u) — du -d 1 대체
	DiskUsageEntries []DUEntry
	DiskUsageLoading bool
	DiskUsageErr     string
	SelectedDUIdx    int

	// 파일명 검색 (f) / 내용 검색 (F) — find, grep 대체
	FindResults        []string
	GrepResults        []GrepMatch
	SearchResultsPhase bool
	SearchLoading      bool
	SearchErr          string
	SelectedSearchIdx  int
}

func InitialModel(startDir, cwdFile string) Model {
	cwd := ""
	if startDir != "" {
		if strings.HasPrefix(startDir, "~") {
			if home, err := os.UserHomeDir(); err == nil {
				startDir = filepath.Join(home, strings.TrimPrefix(startDir, "~"))
			}
		}
		if abs, err := filepath.Abs(startDir); err == nil {
			if st, err := os.Stat(abs); err == nil && st.IsDir() {
				cwd = abs
			}
		}
	}
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			cwd = os.Getenv("HOME")
		}
	}

	ti := textinput.New()
	ti.Placeholder = "검색어 입력..."
	ti.CharLimit = 100
	ti.Width = 30

	mi := textinput.New()
	mi.CharLimit = 200
	mi.Width = 40

	m := Model{
		CurrentDir:     cwd,
		Marked:         make(map[string]bool),
		ShowPreview:    true,
		Focus:          FocusFileList,
		RightPanel:     RightPanelPreview,
		Terminal:       NewTerminalManager(),
		ShowHidden:     false,
		SortKey:        "name",
		SortAsc:        true,
		SearchInput:    ti,
		ModalInput:     mi,
		ActiveModal:    ModalNone,
		AITools:        LoadAITools(),
		Bookmarks:      LoadBookmarks(),
		ThemeList:      GetThemeList(),
		DeleteSafeMode: true,
		CwdFile:        cwdFile,
		Theme:          DefaultTheme(),
		previewCache:   make(map[string]string),
	}

	m.ReloadDirectory()
	return m
}

func (m *Model) ReloadDirectory() {
	m.DiskFree = GetDiskFreeSpace(m.CurrentDir)
	if m.CurrentDir != m.gitCacheDir {
		m.gitCache = GetGitStatusMap(m.CurrentDir)
		m.gitCacheDir = m.CurrentDir
	}
	entries, err := ReadDirEntries(m.CurrentDir, m.ShowHidden, m.SortKey, m.SortAsc, m.gitCache)
	if err != nil {
		m.StatusMessage = fmt.Sprintf("❌ 디렉터리 읽기 오류: %v", err)
		m.StatusExpiry = time.Now().Add(3 * time.Second)
		entries = []FileEntry{}
	}

	m.allEntries = entries
	m.applyFilter()
}

// applyFilter updates the visible entries without touching the filesystem.
func (m *Model) applyFilter() {
	var filtered []FileEntry
	if m.FilterQuery != "" {
		q := strings.ToLower(m.FilterQuery)
		for _, e := range m.allEntries {
			if strings.Contains(strings.ToLower(e.Name), q) {
				filtered = append(filtered, e)
			}
		}
	} else {
		filtered = m.allEntries
	}

	// Always ensure parent entry ".." exists at the top if not root
	parent := filepath.Dir(m.CurrentDir)
	if parent != m.CurrentDir {
		parentEntry := FileEntry{
			Name:  "..",
			Path:  parent,
			IsDir: true,
			Ext:   "",
			Icon:  "📁 ",
			Mode:  0755,
		}
		filtered = append([]FileEntry{parentEntry}, filtered...)
	}

	m.Entries = filtered
	if len(m.Entries) == 0 {
		m.Cursor = 0
	} else if m.Cursor >= len(m.Entries) {
		m.Cursor = len(m.Entries) - 1
	}

	m.AdjustScroll()
	m.UpdatePreview()
}

func (m *Model) AdjustScroll() {
	mainHeight := m.Height - 3
	if mainHeight < 4 {
		mainHeight = 4
	}
	listHeight := mainHeight - 1
	if listHeight < 1 {
		listHeight = 1
	}

	if m.Cursor < m.ScrollOffset {
		m.ScrollOffset = m.Cursor
	} else if m.Cursor >= m.ScrollOffset+listHeight {
		m.ScrollOffset = m.Cursor - listHeight + 1
	}

	if m.ScrollOffset < 0 {
		m.ScrollOffset = 0
	}
	maxScroll := len(m.Entries) - listHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.ScrollOffset > maxScroll {
		m.ScrollOffset = maxScroll
	}
}

func (m *Model) UpdatePreview() {
	if !m.ShowPreview || len(m.Entries) == 0 || m.Cursor < 0 || m.Cursor >= len(m.Entries) {
		m.PreviewContent = ""
		return
	}

	entry := &m.Entries[m.Cursor]
	maxLines := m.Height - 6
	if maxLines < 4 {
		maxLines = 4
	}
	maxWidth := int(float64(m.Width)*0.45) - 4
	if maxWidth < 10 {
		maxWidth = 10
	}

	cacheKey := fmt.Sprintf("%s:%d:%d:%d:%d", entry.Path, entry.Size, entry.ModTime.UnixNano(), maxLines, maxWidth)
	if preview, ok := m.previewCache[cacheKey]; ok {
		m.PreviewContent = preview
		return
	}
	preview := GeneratePreview(entry, maxLines, maxWidth)
	if len(m.previewCache) >= 64 {
		m.previewCache = make(map[string]string)
	}
	m.previewCache[cacheKey] = preview
	m.PreviewContent = preview
}

// terminalDimensions returns the usable content size inside the right panel.
// It intentionally matches the preview panel's border and header geometry.
func (m Model) terminalDimensions() (width, height int, ok bool) {
	if m.Width < 96 {
		return 0, 0, false
	}
	fileListW := int(float64(m.Width) * 0.52)
	panelW := m.Width - fileListW - 1
	mainHeight := m.Height - 3
	if panelW < 12 || mainHeight < 6 {
		return 0, 0, false
	}
	return panelW - 2, mainHeight - 3, true
}

func (m Model) startTerminal() (tea.Model, tea.Cmd) {
	width, height, ok := m.terminalDimensions()
	if !ok {
		m.StatusMessage = "⚠️ 우측 터미널은 가로 96칸 이상의 화면에서 사용할 수 있습니다."
		m.StatusExpiry = time.Now().Add(3 * time.Second)
		return m, nil
	}
	if m.Terminal == nil {
		m.Terminal = NewTerminalManager()
	}
	m.RightPanel = RightPanelTerminal
	m.Focus = FocusTerminal
	m.StatusMessage = fmt.Sprintf("⌨️ 터미널 시작: %s", m.CurrentDir)
	m.StatusExpiry = time.Now().Add(2 * time.Second)
	return m, m.Terminal.StartShell(m.CurrentDir, width, height)
}

func isEscKey(msg tea.KeyMsg) bool {
	return msg.Type == tea.KeyEscape || msg.Type == tea.KeyEsc || msg.String() == "esc" || msg.String() == "\x1b"
}

func (m Model) Init() tea.Cmd {
	return textinput.Blink
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		m.AdjustScroll()
		m.UpdatePreview()
		if m.Terminal != nil {
			if width, height, ok := m.terminalDimensions(); ok {
				m.Terminal.Resize(width, height)
			}
		}
		return m, nil

	case ptyDataMsg:
		if m.Terminal != nil {
			m.Terminal.ProcessData(msg)
			return m, m.Terminal.ReadCmd()
		}
		return m, nil

	case findResultMsg:
		m.SearchLoading = false
		if msg.err != nil {
			m.SearchErr = msg.err.Error()
		} else {
			m.FindResults = msg.results
			m.SearchResultsPhase = true
			m.SelectedSearchIdx = 0
		}
		return m, nil

	case grepResultMsg:
		m.SearchLoading = false
		if msg.err != nil {
			m.SearchErr = msg.err.Error()
		} else {
			m.GrepResults = msg.results
			m.SearchResultsPhase = true
			m.SelectedSearchIdx = 0
		}
		return m, nil

	case duResultMsg:
		m.DiskUsageLoading = false
		if msg.err != nil {
			m.DiskUsageErr = msg.err.Error()
		} else {
			m.DiskUsageEntries = msg.entries
		}
		return m, nil

	case tea.KeyMsg:
		if m.ActiveModal == ModalNone && m.Focus == FocusTerminal {
			switch msg.String() {
			case "ctrl+o", "alt+left":
				m.Focus = FocusFileList
				return m, nil
			case "ctrl+t":
				return m.startTerminal()
			default:
				if m.Terminal != nil {
					m.Terminal.WriteKey(msg)
				}
				return m, nil
			}
		}

		// Modal handling: instant 1-key Escape cancellation for ALL modals
		if m.ActiveModal != ModalNone {
			if isEscKey(msg) {
				m.ActiveModal = ModalNone
				m.SearchResultsPhase = false
				return m, nil
			}

			if m.ActiveModal == ModalMkdir || m.ActiveModal == ModalRename || m.ActiveModal == ModalArchiveExtract || m.ActiveModal == ModalCopy {
				if msg.String() == "enter" {
					return m.handleModalSubmit()
				}
				var cmd tea.Cmd
				m.ModalInput, cmd = m.ModalInput.Update(msg)
				return m, cmd
			}

			// AI 도구 실행기: 프롬프트 입력 + Tab/방향키로 도구 전환
			if m.ActiveModal == ModalAI {
				switch msg.String() {
				case "enter":
					return m.handleModalSubmit()
				case "tab", "down", "ctrl+n":
					if len(m.AITools) > 0 {
						m.SelectedAIIdx = (m.SelectedAIIdx + 1) % len(m.AITools)
					}
					return m, nil
				case "shift+tab", "up", "ctrl+p":
					if len(m.AITools) > 0 {
						m.SelectedAIIdx = (m.SelectedAIIdx - 1 + len(m.AITools)) % len(m.AITools)
					}
					return m, nil
				default:
					if m.ModalInput.Value() == "" && len(msg.String()) == 1 {
						ch := msg.String()[0]
						if ch >= '1' && ch <= '9' {
							idx := int(ch - '1')
							if idx < len(m.AITools) {
								m.SelectedAIIdx = idx
								return m, nil
							}
						}
					}
					var cmd tea.Cmd
					m.ModalInput, cmd = m.ModalInput.Update(msg)
					return m, cmd
				}
			}

			// 히스토리: 입력창은 필터, ↑/↓는 목록 이동
			if m.ActiveModal == ModalHistory {
				switch msg.String() {
				case "enter":
					return m.handleModalSubmit()
				case "up", "ctrl+p":
					if m.SelectedHistoryIdx > 0 {
						m.SelectedHistoryIdx--
					}
					return m, nil
				case "down", "ctrl+n":
					if m.SelectedHistoryIdx < len(m.filteredHistory())-1 {
						m.SelectedHistoryIdx++
					}
					return m, nil
				default:
					var cmd tea.Cmd
					m.ModalInput, cmd = m.ModalInput.Update(msg)
					m.SelectedHistoryIdx = 0
					return m, cmd
				}
			}

			// 용량 보기: ↑/↓ 이동, Enter로 하위 폴더 진입
			if m.ActiveModal == ModalDiskUsage {
				switch msg.String() {
				case "q":
					m.ActiveModal = ModalNone
					return m, nil
				case "up":
					if m.SelectedDUIdx > 0 {
						m.SelectedDUIdx--
					}
					return m, nil
				case "down":
					if m.SelectedDUIdx < len(m.DiskUsageEntries)-1 {
						m.SelectedDUIdx++
					}
					return m, nil
				case "enter":
					return m.handleModalSubmit()
				}
				return m, nil
			}

			// 파일명 검색(f) / 내용 검색(F): 첫 Enter로 검색 실행, 이후 ↑/↓로 결과 이동
			if m.ActiveModal == ModalFind || m.ActiveModal == ModalGrep {
				switch msg.String() {
				case "enter":
					if !m.SearchResultsPhase {
						query := strings.TrimSpace(m.ModalInput.Value())
						if query == "" {
							return m, nil
						}
						m.SearchLoading = true
						m.SearchErr = ""
						if m.ActiveModal == ModalFind {
							return m, runFindCmd(m.CurrentDir, query)
						}
						return m, runGrepCmd(m.CurrentDir, query)
					}
					return m.handleModalSubmit()
				case "up":
					if m.SearchResultsPhase && m.SelectedSearchIdx > 0 {
						m.SelectedSearchIdx--
					}
					return m, nil
				case "down":
					max := len(m.FindResults)
					if m.ActiveModal == ModalGrep {
						max = len(m.GrepResults)
					}
					if m.SearchResultsPhase && m.SelectedSearchIdx < max-1 {
						m.SelectedSearchIdx++
					}
					return m, nil
				default:
					if m.SearchResultsPhase {
						return m, nil
					}
					var cmd tea.Cmd
					m.ModalInput, cmd = m.ModalInput.Update(msg)
					return m, cmd
				}
			}

			switch msg.String() {
			case "q":
				m.ActiveModal = ModalNone
				return m, nil
			case "enter":
				return m.handleModalSubmit()
			case "up", "k":
				if m.ActiveModal == ModalBookmarks && len(m.Bookmarks) > 0 {
					m.SelectedBookmarkIdx = (m.SelectedBookmarkIdx - 1 + len(m.Bookmarks)) % len(m.Bookmarks)
					return m, nil
				}
				if m.ActiveModal == ModalTheme && len(m.ThemeList) > 0 {
					m.SelectedThemeIdx = (m.SelectedThemeIdx - 1 + len(m.ThemeList)) % len(m.ThemeList)
					m.Theme = GetTheme(m.ThemeList[m.SelectedThemeIdx])
					return m, nil
				}
			case "down", "j":
				if m.ActiveModal == ModalBookmarks && len(m.Bookmarks) > 0 {
					m.SelectedBookmarkIdx = (m.SelectedBookmarkIdx + 1) % len(m.Bookmarks)
					return m, nil
				}
				if m.ActiveModal == ModalTheme && len(m.ThemeList) > 0 {
					m.SelectedThemeIdx = (m.SelectedThemeIdx + 1) % len(m.ThemeList)
					m.Theme = GetTheme(m.ThemeList[m.SelectedThemeIdx])
					return m, nil
				}
			case "t", "T":
				if m.ActiveModal == ModalDelete {
					m.DeleteSafeMode = !m.DeleteSafeMode
					return m, nil
				}
			case "a", "A":
				if m.ActiveModal == ModalBookmarks {
					newBm := Bookmark{
						Name:     fmt.Sprintf("📁 %s", filepath.Base(m.CurrentDir)),
						Path:     m.CurrentDir,
						Shortcut: fmt.Sprintf("%d", len(m.Bookmarks)+1),
					}
					m.Bookmarks = append(m.Bookmarks, newBm)
					SaveBookmarks(m.Bookmarks)
					m.StatusMessage = "⭐ 현재 디렉터리가 북마크에 추가되었습니다."
					m.StatusExpiry = time.Now().Add(2 * time.Second)
					return m, nil
				}
			case "d", "D":
				if m.ActiveModal == ModalBookmarks && len(m.Bookmarks) > 0 {
					m.Bookmarks = append(m.Bookmarks[:m.SelectedBookmarkIdx], m.Bookmarks[m.SelectedBookmarkIdx+1:]...)
					if m.SelectedBookmarkIdx >= len(m.Bookmarks) && m.SelectedBookmarkIdx > 0 {
						m.SelectedBookmarkIdx = len(m.Bookmarks) - 1
					}
					SaveBookmarks(m.Bookmarks)
					m.StatusMessage = "🗑️ 북마크가 삭제되었습니다."
					m.StatusExpiry = time.Now().Add(2 * time.Second)
					return m, nil
				}
			case "1", "2", "3", "4", "5", "6", "7", "8", "9":
				if m.ActiveModal == ModalBookmarks {
					idx := int(msg.String()[0] - '1')
					if idx >= 0 && idx < len(m.Bookmarks) {
						m.CurrentDir = m.Bookmarks[idx].Path
						m.Cursor = 0
						m.FilterQuery = ""
						m.ActiveModal = ModalNone
						m.ReloadDirectory()
						return m, nil
					}
				}
			}
			return m, nil
		}

		// Search mode handling
		if m.Searching {
			if isEscKey(msg) {
				m.Searching = false
				m.FilterQuery = ""
				m.applyFilter()
				return m, nil
			}
			switch msg.String() {
			case "enter":
				m.Searching = false
				m.FilterQuery = m.SearchInput.Value()
				m.applyFilter()
				return m, nil
			default:
				m.SearchInput, cmd = m.SearchInput.Update(msg)
				m.FilterQuery = m.SearchInput.Value()
				m.applyFilter()
				return m, cmd
			}
		}

		// Main navigation keys
		if isEscKey(msg) {
			if m.FilterQuery != "" {
				m.FilterQuery = ""
				m.applyFilter()
				m.StatusMessage = "🔍 검색 필터 초기화"
				m.StatusExpiry = time.Now().Add(1500 * time.Millisecond)
				return m, nil
			}
			if len(m.Marked) > 0 {
				m.Marked = make(map[string]bool)
				m.StatusMessage = "선택 해제됨"
				m.StatusExpiry = time.Now().Add(1500 * time.Millisecond)
				return m, nil
			}
			if m.Terminal != nil {
				m.Terminal.Close()
			}
			m.SaveExitDir()
			return m, tea.Quit
		}

		switch msg.String() {
		case "ctrl+o":
			if m.Terminal != nil && m.Terminal.IsConnected() && m.Width >= 96 {
				m.RightPanel = RightPanelTerminal
				m.Focus = FocusTerminal
				return m, nil
			}
			m.StatusMessage = "⌨️ Ctrl+T로 우측 터미널을 시작하세요."
			m.StatusExpiry = time.Now().Add(2 * time.Second)

		case "ctrl+t":
			return m.startTerminal()

		case "ctrl+p":
			m.RightPanel = RightPanelPreview
			m.Focus = FocusFileList
			m.StatusMessage = "👁️ 우측 패널: 미리보기"
			m.StatusExpiry = time.Now().Add(2 * time.Second)

		case "q", "f10":
			if m.Terminal != nil {
				m.Terminal.Close()
			}
			m.SaveExitDir()
			return m, tea.Quit

		case "up", "k":
			if m.Cursor > 0 {
				m.Cursor--
				m.AdjustScroll()
				m.UpdatePreview()
			}

		case "down", "j":
			if m.Cursor < len(m.Entries)-1 {
				m.Cursor++
				m.AdjustScroll()
				m.UpdatePreview()
			}

		case "home", "g":
			m.Cursor = 0
			m.AdjustScroll()
			m.UpdatePreview()

		case "G", "end":
			if len(m.Entries) > 0 {
				m.Cursor = len(m.Entries) - 1
				m.AdjustScroll()
				m.UpdatePreview()
			}

		case "pgup", "ctrl+u":
			pageSize := m.Height - 4
			if pageSize < 1 {
				pageSize = 1
			}
			m.Cursor -= pageSize
			if m.Cursor < 0 {
				m.Cursor = 0
			}
			m.AdjustScroll()
			m.UpdatePreview()

		case "pgdown", "ctrl+d":
			pageSize := m.Height - 4
			if pageSize < 1 {
				pageSize = 1
			}
			m.Cursor += pageSize
			if m.Cursor >= len(m.Entries) {
				m.Cursor = len(m.Entries) - 1
				if m.Cursor < 0 {
					m.Cursor = 0
				}
			}
			m.AdjustScroll()
			m.UpdatePreview()

		case "enter", "l", "right":
			if len(m.Entries) > 0 {
				entry := m.Entries[m.Cursor]
				if entry.IsDir {
					m.CurrentDir = entry.Path
					m.Cursor = 0
					m.FilterQuery = ""
					m.ReloadDirectory()
				} else {
					if isArchiveExt(entry.Ext) {
						m.ActiveModal = ModalArchiveExtract
						folderName := strings.TrimSuffix(entry.Name, entry.Ext)
						if strings.HasSuffix(strings.ToLower(entry.Name), ".tar.gz") {
							folderName = strings.TrimSuffix(entry.Name, ".tar.gz")
						} else if strings.HasSuffix(strings.ToLower(entry.Name), ".tar.xz") {
							folderName = strings.TrimSuffix(entry.Name, ".tar.xz")
						}
						m.ModalInput.SetValue(folderName)
						m.ModalInput.Focus()
						return m, textinput.Blink
					}
					if BinaryExtensions[strings.ToLower(entry.Ext)] || isBinaryFile(entry.Path) {
						m.StatusMessage = fmt.Sprintf("ℹ️ 바이너리/미디어 파일은 vi로 편집할 수 없습니다 (%s)", entry.Name)
						m.StatusExpiry = time.Now().Add(2 * time.Second)
						return m, nil
					}
					// Open in vim / $EDITOR
					editor := os.Getenv("EDITOR")
					if editor == "" {
						editor = "vim"
					}
					c := exec.Command(editor, entry.Path)
					return m, tea.ExecProcess(c, func(err error) tea.Msg {
						return nil
					})
				}
			}

		case "b", "B":
			m.Bookmarks = LoadBookmarks()
			m.ActiveModal = ModalBookmarks
			m.SelectedBookmarkIdx = 0

		case "T":
			m.ActiveModal = ModalTheme
			m.ThemeList = GetThemeList()
			for i, t := range m.ThemeList {
				if t == m.Theme.Name {
					m.SelectedThemeIdx = i
					break
				}
			}

		case "X":
			if len(m.Entries) > 0 && isArchiveExt(m.Entries[m.Cursor].Ext) {
				entry := m.Entries[m.Cursor]
				m.ActiveModal = ModalArchiveExtract
				folderName := strings.TrimSuffix(entry.Name, entry.Ext)
				if strings.HasSuffix(strings.ToLower(entry.Name), ".tar.gz") {
					folderName = strings.TrimSuffix(entry.Name, ".tar.gz")
				} else if strings.HasSuffix(strings.ToLower(entry.Name), ".tar.xz") {
					folderName = strings.TrimSuffix(entry.Name, ".tar.xz")
				}
				m.ModalInput.SetValue(folderName)
				m.ModalInput.Focus()
				return m, textinput.Blink
			}

		case "~":
			home, err := os.UserHomeDir()
			if err == nil && m.CurrentDir != home {
				m.CurrentDir = home
				m.Cursor = 0
				m.FilterQuery = ""
				m.ReloadDirectory()
				m.StatusMessage = "🏠 홈 디렉터리로 이동 (~)"
				m.StatusExpiry = time.Now().Add(2 * time.Second)
			}

		case "backspace", "left", "h":
			parent := filepath.Dir(m.CurrentDir)
			if parent != m.CurrentDir {
				oldName := filepath.Base(m.CurrentDir)
				m.CurrentDir = parent
				m.ReloadDirectory()
				for i, e := range m.Entries {
					if e.Name == oldName {
						m.Cursor = i
						break
					}
				}
				m.AdjustScroll()
				m.UpdatePreview()
			}

		case " ":
			if len(m.Entries) > 0 {
				entry := m.Entries[m.Cursor]
				if entry.Name != ".." {
					if m.Marked[entry.Path] {
						delete(m.Marked, entry.Path)
					} else {
						m.Marked[entry.Path] = true
					}
					if m.Cursor < len(m.Entries)-1 {
						m.Cursor++
						m.AdjustScroll()
						m.UpdatePreview()
					}
				}
			}

		case "p", "P":
			if m.RightPanel == RightPanelTerminal {
				m.RightPanel = RightPanelPreview
				m.ShowPreview = true
				m.StatusMessage = "👁️ 우측 패널: 미리보기 (Ctrl+O로 터미널 복귀)"
				m.StatusExpiry = time.Now().Add(2 * time.Second)
				m.UpdatePreview()
				return m, nil
			}
			m.ShowPreview = !m.ShowPreview
			if m.ShowPreview {
				m.StatusMessage = "라이브 미리보기: 표시 (ON)"
			} else {
				m.StatusMessage = "라이브 미리보기: 숨김 (OFF)"
			}
			m.StatusExpiry = time.Now().Add(2 * time.Second)
			m.UpdatePreview()

		case ".":
			m.ShowHidden = !m.ShowHidden
			m.ReloadDirectory()
			if m.ShowHidden {
				m.StatusMessage = "숨김 파일: 표시 (ON)"
			} else {
				m.StatusMessage = "숨김 파일: 숨김 (OFF)"
			}
			m.StatusExpiry = time.Now().Add(2 * time.Second)

		case "/":
			m.Searching = true
			m.SearchInput.Reset()
			m.SearchInput.Focus()
			return m, textinput.Blink

		case "a", "A":
			m.AITools = LoadAITools()
			m.ActiveModal = ModalAI
			m.SelectedAIIdx = 0
			m.ModalInput.Reset()
			m.ModalInput.Placeholder = "프롬프트 입력 (비워두면 대화형 세션 시작)..."
			m.ModalInput.Width = 50
			m.ModalInput.Focus()
			return m, textinput.Blink

		case "t":
			// Open tmux session manager
			if tPath, err := exec.LookPath("t"); err == nil {
				c := exec.Command(tPath)
				return m, tea.ExecProcess(c, func(err error) tea.Msg {
					return nil
				})
			}
			// Fallback: look relative to this binary (e.g. ../t/t-native)
			if exePath, err := os.Executable(); err == nil {
				for _, rel := range []string{"t-native", filepath.Join("..", "t", "t-native")} {
					tBin := filepath.Join(filepath.Dir(exePath), rel)
					if _, err := os.Stat(tBin); err == nil {
						c := exec.Command(tBin)
						return m, tea.ExecProcess(c, func(err error) tea.Msg {
							return nil
						})
					}
				}
			}
			m.StatusMessage = "⚠️ tmux 매니저 (t)를 찾을 수 없습니다. PATH에 추가하세요."
			m.StatusExpiry = time.Now().Add(3 * time.Second)

		case "f1", "?":
			m.ActiveModal = ModalHelp

		case "f2", "i":
			if len(m.Entries) > 0 {
				m.ActiveModal = ModalInfo
			}

		case "f3", "v":
			if len(m.Entries) > 0 && !m.Entries[m.Cursor].IsDir {
				entry := m.Entries[m.Cursor]
				pager := os.Getenv("PAGER")
				if pager == "" {
					pager = "less"
				}
				c := exec.Command(pager, entry.Path)
				return m, tea.ExecProcess(c, func(err error) tea.Msg {
					return nil
				})
			}

		case "f4", "e":
			if len(m.Entries) > 0 && !m.Entries[m.Cursor].IsDir {
				entry := m.Entries[m.Cursor]
				if BinaryExtensions[strings.ToLower(entry.Ext)] || isBinaryFile(entry.Path) {
					m.StatusMessage = fmt.Sprintf("ℹ️ 바이너리/미디어 파일은 vi로 편집할 수 없습니다 (%s)", entry.Name)
					m.StatusExpiry = time.Now().Add(2 * time.Second)
					return m, nil
				}
				editor := os.Getenv("EDITOR")
				if editor == "" {
					editor = "vim"
				}
				c := exec.Command(editor, entry.Path)
				return m, tea.ExecProcess(c, func(err error) tea.Msg {
					return nil
				})
			}

		case "f5", "c":
			if len(m.Marked) > 0 || (len(m.Entries) > 0 && m.Entries[m.Cursor].Name != "..") {
				m.ActiveModal = ModalCopy
				m.ModalInput.SetValue(m.CurrentDir)
				m.ModalInput.Focus()
				return m, textinput.Blink
			}

		case "f7", "n":
			m.ActiveModal = ModalMkdir
			m.ModalInput.Reset()
			m.ModalInput.Placeholder = "새 폴더 이름"
			m.ModalInput.Focus()
			return m, textinput.Blink

		case "f6", "r":
			if len(m.Entries) > 0 && m.Entries[m.Cursor].Name != ".." {
				m.ActiveModal = ModalRename
				m.ModalInput.SetValue(m.Entries[m.Cursor].Name)
				m.ModalInput.Focus()
				return m, textinput.Blink
			}

		case "f8", "x", "delete":
			if len(m.Marked) > 0 || (len(m.Entries) > 0 && m.Entries[m.Cursor].Name != "..") {
				m.ActiveModal = ModalDelete
				m.DeleteSafeMode = true
			}

		case "f9", "s":
			sortCycle := []string{"name", "size", "time", "ext"}
			for i, k := range sortCycle {
				if m.SortKey == k {
					m.SortKey = sortCycle[(i+1)%len(sortCycle)]
					break
				}
			}
			m.ReloadDirectory()
			m.StatusMessage = fmt.Sprintf("정렬 기준: %s", m.SortKey)
			m.StatusExpiry = time.Now().Add(2 * time.Second)

		case "f":
			m.ActiveModal = ModalFind
			m.SearchResultsPhase = false
			m.SearchLoading = false
			m.SearchErr = ""
			m.ModalInput.Reset()
			m.ModalInput.Placeholder = "파일명 검색어 (예: *.go) 입력 후 Enter"
			m.ModalInput.Focus()
			return m, textinput.Blink

		case "F":
			m.ActiveModal = ModalGrep
			m.SearchResultsPhase = false
			m.SearchLoading = false
			m.SearchErr = ""
			m.ModalInput.Reset()
			m.ModalInput.Placeholder = "파일 내용 검색어 입력 후 Enter (grep)"
			m.ModalInput.Focus()
			return m, textinput.Blink

		case "u", "U":
			m.ActiveModal = ModalDiskUsage
			m.DiskUsageLoading = true
			m.DiskUsageErr = ""
			m.DiskUsageEntries = nil
			m.SelectedDUIdx = 0
			return m, runDiskUsageCmd(m.CurrentDir)

		case "H":
			m.ActiveModal = ModalHistory
			m.History = LoadShellHistory(300)
			m.SelectedHistoryIdx = 0
			m.ModalInput.Reset()
			m.ModalInput.Placeholder = "필터..."
			m.ModalInput.Focus()
			return m, textinput.Blink
		}
	}

	return m, nil
}

// filteredHistory returns m.History filtered by the ModalInput text
// (case-insensitive substring match); with no filter it returns it as-is.
func (m Model) filteredHistory() []string {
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
		return
	}
	if st.IsDir() {
		m.CurrentDir = abs
		m.Cursor = 0
		m.FilterQuery = ""
		m.ReloadDirectory()
		return
	}
	m.CurrentDir = filepath.Dir(abs)
	m.FilterQuery = ""
	m.ReloadDirectory()
	base := filepath.Base(abs)
	for i, e := range m.Entries {
		if e.Name == base {
			m.Cursor = i
			break
		}
	}
	m.AdjustScroll()
	m.UpdatePreview()
}

func (m Model) handleModalSubmit() (tea.Model, tea.Cmd) {
	switch m.ActiveModal {
	case ModalMkdir:
		name := strings.TrimSpace(m.ModalInput.Value())
		if name != "" {
			err := os.MkdirAll(filepath.Join(m.CurrentDir, name), 0755)
			if err != nil {
				m.StatusMessage = fmt.Sprintf("❌ 폴더 생성 실패: %v", err)
			} else {
				m.StatusMessage = fmt.Sprintf("✅ 폴더 생성: %s", name)
			}
			m.StatusExpiry = time.Now().Add(2 * time.Second)
			m.ReloadDirectory()
		}
		m.ActiveModal = ModalNone

	case ModalRename:
		newName := strings.TrimSpace(m.ModalInput.Value())
		if newName != "" && len(m.Entries) > 0 {
			oldPath := m.Entries[m.Cursor].Path
			newPath := filepath.Join(m.CurrentDir, newName)
			err := os.Rename(oldPath, newPath)
			if err != nil {
				m.StatusMessage = fmt.Sprintf("❌ 이름 변경 실패: %v", err)
			} else {
				m.StatusMessage = fmt.Sprintf("✅ 이름 변경: %s", newName)
			}
			m.StatusExpiry = time.Now().Add(2 * time.Second)
			m.ReloadDirectory()
		}
		m.ActiveModal = ModalNone

	case ModalBookmarks:
		if len(m.Bookmarks) > 0 && m.SelectedBookmarkIdx < len(m.Bookmarks) {
			m.CurrentDir = m.Bookmarks[m.SelectedBookmarkIdx].Path
			m.Cursor = 0
			m.FilterQuery = ""
			m.ActiveModal = ModalNone
			m.ReloadDirectory()
			return m, nil
		}
		m.ActiveModal = ModalNone

	case ModalTheme:
		m.ActiveModal = ModalNone
		m.StatusMessage = fmt.Sprintf("🎨 테마 적용: %s", m.Theme.Name)
		m.StatusExpiry = time.Now().Add(2 * time.Second)

	case ModalArchiveExtract:
		if len(m.Entries) > 0 && m.Cursor < len(m.Entries) {
			archivePath := m.Entries[m.Cursor].Path
			destDirName := strings.TrimSpace(m.ModalInput.Value())
			if destDirName == "" {
				destDirName = "."
			}
			targetDest := filepath.Join(m.CurrentDir, destDirName)
			err := ExtractArchive(archivePath, targetDest)
			if err != nil {
				m.StatusMessage = fmt.Sprintf("❌ 압축 해제 실패: %v", err)
			} else {
				m.StatusMessage = fmt.Sprintf("✅ 압축 해제 완료: %s", destDirName)
			}
			m.StatusExpiry = time.Now().Add(3 * time.Second)
			m.ActiveModal = ModalNone
			m.ReloadDirectory()
			return m, nil
		}
		m.ActiveModal = ModalNone

	case ModalDelete:
		targets := make([]string, 0)
		for p := range m.Marked {
			targets = append(targets, p)
		}
		if len(targets) == 0 && len(m.Entries) > 0 && m.Entries[m.Cursor].Name != ".." {
			targets = append(targets, m.Entries[m.Cursor].Path)
		}

		if m.DeleteSafeMode {
			count, err := MoveToTrash(targets)
			if err != nil {
				m.StatusMessage = fmt.Sprintf("❌ 휴지통 이동 실패: %v", err)
			} else {
				m.StatusMessage = fmt.Sprintf("🗑️ %d개 항목을 휴지통으로 안전하게 이동했습니다.", count)
			}
		} else {
			count := 0
			for _, t := range targets {
				if err := os.RemoveAll(t); err == nil {
					count++
				}
			}
			m.StatusMessage = fmt.Sprintf("⚠️ %d개 항목 영구 삭제 완료", count)
		}
		m.Marked = make(map[string]bool)
		m.StatusExpiry = time.Now().Add(3 * time.Second)
		m.ActiveModal = ModalNone
		m.ReloadDirectory()

	case ModalAI:
		if len(m.AITools) == 0 || m.SelectedAIIdx >= len(m.AITools) {
			m.ActiveModal = ModalNone
			return m, nil
		}
		tool := m.AITools[m.SelectedAIIdx]
		prompt := strings.TrimSpace(m.ModalInput.Value())
		m.ActiveModal = ModalNone

		// Gather target files / context
		var targetFiles []string
		for p := range m.Marked {
			rel, err := filepath.Rel(m.CurrentDir, p)
			if err != nil {
				rel = filepath.Base(p)
			}
			targetFiles = append(targetFiles, rel)
		}
		if len(targetFiles) == 0 && len(m.Entries) > 0 && m.Cursor < len(m.Entries) && m.Entries[m.Cursor].Name != ".." {
			targetFiles = append(targetFiles, m.Entries[m.Cursor].Name)
		}

		targetStr := strings.Join(targetFiles, " ")
		cmdStr := tool.Command

		// Placeholder support ({prompt}, {file}, {dir}) or auto-append
		if strings.Contains(cmdStr, "{prompt}") || strings.Contains(cmdStr, "{file}") || strings.Contains(cmdStr, "{dir}") {
			cmdStr = strings.ReplaceAll(cmdStr, "{prompt}", prompt)
			cmdStr = strings.ReplaceAll(cmdStr, "{file}", targetStr)
			cmdStr = strings.ReplaceAll(cmdStr, "{dir}", m.CurrentDir)
		} else if prompt != "" {
			escapedPrompt := strings.ReplaceAll(prompt, "'", "'\\''")
			if targetStr != "" {
				escapedPrompt = fmt.Sprintf("[%s] %s", targetStr, escapedPrompt)
			}
			cmdStr = fmt.Sprintf("%s '%s'", tool.Command, escapedPrompt)
		}

		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/bash"
		}
		c := exec.Command(shell, "-c", cmdStr)
		c.Dir = m.CurrentDir
		return m, tea.ExecProcess(c, func(err error) tea.Msg {
			return nil
		})

	case ModalCopy:
		dest := strings.TrimSpace(m.ModalInput.Value())
		if dest != "" {
			var targets []string
			for p := range m.Marked {
				targets = append(targets, p)
			}
			if len(targets) == 0 && len(m.Entries) > 0 && m.Entries[m.Cursor].Name != ".." {
				targets = append(targets, m.Entries[m.Cursor].Path)
			}
			okCount, failCount := 0, 0
			for _, src := range targets {
				if err := CopyPath(src, dest); err != nil {
					failCount++
				} else {
					okCount++
				}
			}
			if failCount > 0 {
				m.StatusMessage = fmt.Sprintf("⚠️ 복사 완료 %d개, 실패 %d개", okCount, failCount)
			} else {
				m.StatusMessage = fmt.Sprintf("✅ %d개 항목 복사 완료 → %s", okCount, dest)
			}
			m.StatusExpiry = time.Now().Add(3 * time.Second)
			m.Marked = make(map[string]bool)
			m.ReloadDirectory()
		}
		m.ActiveModal = ModalNone

	case ModalHistory:
		filtered := m.filteredHistory()
		if len(filtered) > 0 && m.SelectedHistoryIdx < len(filtered) {
			cmdStr := filtered[m.SelectedHistoryIdx]
			m.ActiveModal = ModalNone
			shell := os.Getenv("SHELL")
			if shell == "" {
				shell = "/bin/bash"
			}
			// tea.ExecProcess hands the terminal to the child and h
			// redraws the instant it exits — a fast command (ls, git
			// status, ...) would flash its output and vanish before
			// it could be read. Pause on a plain `read` (portable
			// across bash/zsh/sh, unlike bash-only `read -p`) so the
			// output stays on screen until the user acknowledges it.
			// An interactive program (vim, htop, ...) still runs
			// fully interactively — the pause only kicks in after it
			// exits on its own.
			wrapped := cmdStr + "; echo; echo '[Enter를 누르면 h로 돌아갑니다 / press Enter to return to h]'; read _h_ret"
			c := exec.Command(shell, "-c", wrapped)
			c.Dir = m.CurrentDir
			return m, tea.ExecProcess(c, func(err error) tea.Msg {
				return nil
			})
		}
		m.ActiveModal = ModalNone

	case ModalDiskUsage:
		if len(m.DiskUsageEntries) > 0 && m.SelectedDUIdx < len(m.DiskUsageEntries) {
			e := m.DiskUsageEntries[m.SelectedDUIdx]
			if e.IsDir {
				m.jumpToPath(e.Path)
			}
		}
		m.ActiveModal = ModalNone

	case ModalFind:
		if len(m.FindResults) > 0 && m.SelectedSearchIdx < len(m.FindResults) {
			m.jumpToPath(m.FindResults[m.SelectedSearchIdx])
		}
		m.ActiveModal = ModalNone

	case ModalGrep:
		if len(m.GrepResults) > 0 && m.SelectedSearchIdx < len(m.GrepResults) {
			m.jumpToPath(m.GrepResults[m.SelectedSearchIdx].Path)
		}
		m.ActiveModal = ModalNone
	}

	m.ActiveModal = ModalNone
	return m, nil
}

func (m Model) SaveExitDir() {
	// Write to user-specific fallback
	tmpDir := os.TempDir()
	uid := os.Getenv("USER")
	if uid == "" {
		uid = "default"
	}
	_ = os.WriteFile(filepath.Join(tmpDir, fmt.Sprintf(".h_last_dir_%s", uid)), []byte(m.CurrentDir), 0600)
	_ = os.WriteFile(filepath.Join(tmpDir, ".h_last_dir"), []byte(m.CurrentDir), 0644)

	// Write to session specific cwd-file
	if m.CwdFile != "" {
		_ = os.WriteFile(m.CwdFile, []byte(m.CurrentDir), 0644)
	}
}

func (m Model) View() string {
	if m.Width == 0 || m.Height == 0 {
		return ""
	}
	if m.Width < 40 || m.Height < 10 {
		return "화면 크기가 너무 작습니다. (최소 40×10)"
	}

	// 1. Top Header Bar
	home := os.Getenv("HOME")
	dispPath := m.CurrentDir
	if strings.HasPrefix(dispPath, home) {
		dispPath = "~" + strings.TrimPrefix(dispPath, home)
	}
	leftHeader := fmt.Sprintf("  h  ›  %s ", dispPath)
	rightHeader := fmt.Sprintf(" %d 항목  ·  💾 %s 여유 ", len(m.Entries), m.DiskFree)
	availHeaderW := m.Width - runewidth.StringWidth(rightHeader)
	if availHeaderW < 10 {
		availHeaderW = 10
	}
	headerLeft := runewidth.FillRight(runewidth.Truncate(leftHeader, availHeaderW, "…"), availHeaderW)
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
	isWide := m.Width >= 96 && m.ShowPreview

	if isWide {
		fileListW := int(float64(m.Width) * 0.52)
		previewW := m.Width - fileListW - 1

		fileListView := m.renderFileList(fileListW, listHeight, scrollOffset)
		rightPanel := m.renderPreviewPane(previewW, mainHeight)
		if m.RightPanel == RightPanelTerminal {
			rightPanel = m.renderTerminalPane(previewW, mainHeight)
		}

		mainView = lipgloss.JoinHorizontal(lipgloss.Top, fileListView, m.Theme.ColumnBorder.Render("│"), rightPanel)
	} else {
		mainView = m.renderFileList(m.Width, listHeight, scrollOffset)
	}

	// 3. Status Bar
	var statusLeft string
	if m.Searching {
		statusLeft = fmt.Sprintf(" 🔍 %s", m.SearchInput.View())
	} else {
		markedCount := len(m.Marked)
		var markedSize int64
		for p := range m.Marked {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				markedSize += st.Size()
			}
		}

		statusLeft = fmt.Sprintf(" 📁 항목 %d개", len(m.Entries))
		if m.FilterQuery != "" {
			statusLeft += fmt.Sprintf(" [🔍 %s]", m.FilterQuery)
		}
		if markedCount > 0 {
			statusLeft += fmt.Sprintf(" │ 선택: %d개 (%s)", markedCount, humanize.Bytes(uint64(markedSize)))
		}
		if m.StatusMessage != "" && time.Now().Before(m.StatusExpiry) {
			statusLeft = " " + m.StatusMessage
		} else {
			statusLeft += " │ Ctrl+T:터미널 │ Ctrl+O:포커스 │ Ctrl+P:미리보기"
			if m.Width >= 100 {
				statusLeft += " │ f:찾기 F:grep u:용량 H:이력"
			}
		}
	}

	sortStr := fmt.Sprintf("정렬: %s │ 숨김: %s ", m.SortKey, map[bool]string{true: "ON", false: "OFF"}[m.ShowHidden])
	availStatusW := m.Width - runewidth.StringWidth(sortStr)
	if availStatusW < 10 {
		availStatusW = 10
	}
	statusLeft = runewidth.FillRight(runewidth.Truncate(statusLeft, availStatusW, "…"), availStatusW)
	statusLine := m.Theme.StatusBar.Render(statusLeft + sortStr)

	// 4. Bottom Function Keys
	fkeys := []struct {
		num   string
		label string
	}{
		{"F1", "도움"}, {"F2", "정보"}, {"F3", "보기"}, {"F4", "편집"}, {"F5", "복사"},
		{"F6", "이동"}, {"F7", "새폴더"}, {"F8", "삭제"}, {"F9", "정렬"}, {"F10", "종료"},
	}
	slotW := m.Width / len(fkeys)
	if slotW < 4 {
		slotW = 4
	}
	var fkeyParts []string
	for _, fk := range fkeys {
		numPart := m.Theme.FKeyNum.Render(fk.num)
		labelW := slotW - runewidth.StringWidth(fk.num)
		if labelW < 1 {
			labelW = 1
		}
		label := runewidth.FillRight(runewidth.Truncate(fk.label, labelW, ""), labelW)
		labelPart := m.Theme.FKeyLabel.Render(label)
		fkeyParts = append(fkeyParts, numPart+labelPart)
	}
	fkeysLine := lipgloss.JoinHorizontal(lipgloss.Top, fkeyParts...)

	// Compose page
	fullPage := lipgloss.JoinVertical(lipgloss.Left, headerView, mainView, statusLine, fkeysLine)

	// Render modal overlay if active
	if m.ActiveModal != ModalNone {
		modalContent := m.renderModal()
		return lipgloss.Place(m.Width, m.Height, lipgloss.Center, lipgloss.Center, modalContent)
	}

	return fullPage
}

func (m Model) renderFileList(width int, listHeight int, scrollOffset int) string {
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
	headerRow := m.Theme.ColumnHeader.Render(runewidth.FillRight(colHeader, width))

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

	sep := m.Theme.ColumnBorder.Render("│")

	for i, entry := range visible {
		realIdx := scrollOffset + i
		isCursor := realIdx == m.Cursor
		isMarked := m.Marked[entry.Path]

		markChar := "  "
		if isCursor {
			markChar = "> "
		} else if isMarked {
			markChar = "* "
		}

		sizeStr := "<DIR>"
		if !entry.IsDir {
			sizeStr = humanize.Bytes(uint64(entry.Size))
		}
		timeStr := RelativeTimeString(entry.ModTime)
		if entry.Name == ".." {
			timeStr = ""
		}

		// Git status badge
		gitBadge := " "
		if entry.GitStatus != "" {
			switch entry.GitStatus {
			case "M":
				gitBadge = m.Theme.GitModified.Render("M")
			case "?":
				gitBadge = m.Theme.GitUntracked.Render("?")
			case "A":
				gitBadge = m.Theme.GitAdded.Render("A")
			case "D":
				gitBadge = m.Theme.GitDeleted.Render("D")
			case "R":
				gitBadge = m.Theme.GitModified.Render("R")
			default:
				gitBadge = m.Theme.GitModified.Render(entry.GitStatus[:1])
			}
		}

		nameW := colNameW - 2
		if nameW < 6 {
			nameW = 6
		}
		displayName := runewidth.Truncate(entry.Icon+entry.Name, nameW, "…")

		var rowStyled string
		if isCursor {
			rawLine := fmt.Sprintf("%s%s %s │ %s │ %s",
				markChar,
				gitBadge,
				runewidth.FillRight(displayName, nameW),
				runewidth.FillLeft(sizeStr, colSizeW),
				runewidth.FillRight(timeStr, colTimeW),
			)
			rowStyled = m.Theme.CursorRow.Render(runewidth.FillRight(rawLine, width))
		} else if isMarked {
			rawLine := fmt.Sprintf("%s%s %s │ %s │ %s",
				markChar,
				gitBadge,
				runewidth.FillRight(displayName, nameW),
				runewidth.FillLeft(sizeStr, colSizeW),
				runewidth.FillRight(timeStr, colTimeW),
			)
			rowStyled = m.Theme.MarkedRow.Render(runewidth.FillRight(rawLine, width))
		} else {
			// Elegant styled components for normal state
			var nameStyled string
			if entry.IsDir {
				nameStyled = m.Theme.DirText.Render(runewidth.FillRight(displayName, nameW))
			} else if entry.IsExec {
				nameStyled = m.Theme.ExecText.Render(runewidth.FillRight(displayName, nameW))
			} else {
				nameStyled = m.Theme.DocText.Render(runewidth.FillRight(displayName, nameW))
			}

			sizeStyled := m.Theme.DimText.Render(runewidth.FillLeft(sizeStr, colSizeW))
			timeStyled := m.Theme.DimText.Render(runewidth.FillRight(timeStr, colTimeW))

			rawLine := fmt.Sprintf("  %s %s %s %s %s %s", gitBadge, nameStyled, sep, sizeStyled, sep, timeStyled)
			rowStyled = runewidth.FillRight(rawLine, width)
		}
		rows = append(rows, rowStyled)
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

func (m Model) renderPreviewPane(width int, height int) string {
	if width < 10 || height < 4 {
		return ""
	}
	innerW := width - 2
	innerHeight := height - 2

	var title string
	var sizeBadge string
	if len(m.Entries) > 0 && m.Cursor < len(m.Entries) {
		entry := m.Entries[m.Cursor]
		title = fmt.Sprintf(" %s%s ", entry.Icon, entry.Name)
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
	headerLine = runewidth.Truncate(headerLine, innerW, "…")
	headerLine = runewidth.FillRight(headerLine, innerW)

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
		clipped := runewidth.Truncate(line, innerW, "…")
		clipped = runewidth.FillRight(clipped, innerW)
		clippedBody = append(clippedBody, clipped)
	}
	for len(clippedBody) < maxBodyLines {
		clippedBody = append(clippedBody, strings.Repeat(" ", innerW))
	}

	allContent := headerLine + "\n" + strings.Join(clippedBody, "\n")
	return m.Theme.PreviewBox.Width(innerW).Height(innerHeight).Render(allContent)
}

func (m Model) renderTerminalPane(width int, height int) string {
	if width < 10 || height < 4 {
		return ""
	}
	innerW, innerHeight := width-2, height-2
	bodyHeight := innerHeight - 1
	if bodyHeight < 1 {
		bodyHeight = 1
	}

	path := m.CurrentDir
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home) {
		path = "~" + strings.TrimPrefix(path, home)
	}
	title := " ⌨ TERMINAL · " + path
	if m.Focus == FocusTerminal {
		title += "  [입력 중 · Ctrl+O 복귀]"
	} else {
		title += "  [Ctrl+O 입력]"
	}
	header := m.Theme.PreviewHeader.Render(runewidth.FillRight(runewidth.Truncate(title, innerW, "…"), innerW))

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
		clipped = append(clipped, runewidth.FillRight(runewidth.Truncate(line, innerW, ""), innerW))
	}
	return m.Theme.PreviewBox.Width(innerW).Height(innerHeight).Render(header + "\n" + strings.Join(clipped, "\n"))
}

// modalListRows returns how many result rows a scrollable modal
// (history/find/grep/disk-usage) can show without the box growing
// taller than the terminal and pushing its title/input off-screen.
func (m Model) modalListRows() int {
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

func (m Model) renderModal() string {
	switch m.ActiveModal {
	case ModalHelp:
		helpText := `🧭 HDIR (H 파일 매니저) 가이드

↑/↓, j/k        : 커서 이동
Enter, l, →     : 폴더 진입 / 파일 편집 / 압축 해제
Backspace, ←    : 상위 디렉터리 (..)
h, ~            : 홈 디렉터리 (~/)로 이동
Space           : 파일 다중 선택 (마킹)
b               : ⭐ 디렉터리 북마크 (즐겨찾기)
T               : 🎨 컬러 테마 팔레트 전환
X               : 📦 압축 파일 즉시 해제
/               : 실시간 퍼지 검색 (현재 목록)
p               : 실시간 미리보기 토글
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
			e.Name,
			e.Path,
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
			line := fmt.Sprintf("[%s] %s  (%s)", bm.Shortcut, bm.Name, bm.Path)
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
			line := fmt.Sprintf("%s%s %s - %s", shortcut, tool.Icon, tool.Name, tool.Desc)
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
			targetInfo = fmt.Sprintf("%s%s", m.Entries[m.Cursor].Icon, m.Entries[m.Cursor].Name)
		} else {
			targetInfo = fmt.Sprintf("📁 %s (현재 디렉터리)", filepath.Base(m.CurrentDir))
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
			line := runewidth.Truncate(filtered[i], maxLineW, "…")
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
		rows = append(rows, fmt.Sprintf("📊 용량 보기 (du -d 1): %s\n", runewidth.Truncate(m.CurrentDir, m.Width-20, "…")))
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
				name := runewidth.Truncate(icon+" "+e.Name, maxNameW, "…")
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
					line := runewidth.Truncate(m.FindResults[i], maxLineW, "…")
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
					line := runewidth.Truncate(fmt.Sprintf("%s:%d: %s", r.Path, r.Line, r.Text), maxLineW, "…")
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
