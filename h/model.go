package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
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
	Marked              map[string]int64 // marked path → size (0 for directories)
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
	Theme               *Theme
	gitCache            map[string]string
	gitCacheDir         string
	// allEntries is the directory listing before an in-memory name filter.
	// Re-reading a large directory for every typed character is needlessly slow.
	allEntries   []FileEntry
	previewCache map[string]string

	// Background work requested during Update and dispatched by the Update
	// wrapper; the sequence numbers drop results that arrive after newer
	// requests (e.g. the user navigated on while git status was running).
	gitSeq      int
	gitWant     bool
	previewSeq  int
	previewWant *previewRequest
	searchSeq   int
	duSeq       int
	busyOps     int // file operations (copy/delete/extract) still running

	themeBeforeModal *Theme // restored when the theme picker is cancelled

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
		Marked:         make(map[string]int64),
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

// setStatus shows a transient message in the status bar.
func (m *Model) setStatus(msg string, d time.Duration) {
	m.StatusMessage = msg
	m.StatusExpiry = time.Now().Add(d)
}

// ReloadDirectory re-reads CurrentDir, e.g. after a file operation.
func (m *Model) ReloadDirectory() error {
	entries, err := m.readDir(m.CurrentDir)
	if err != nil {
		m.setStatus(fmt.Sprintf("❌ 디렉터리 읽기 오류: %v", err), 3*time.Second)
		entries = []FileEntry{}
	}
	m.setListing(entries)
	return err
}

// readDir lists dir with the cached git badges when the cache belongs to it.
func (m *Model) readDir(dir string) ([]FileEntry, error) {
	var status map[string]string
	if m.gitCacheDir == dir {
		status = m.gitCache
	}
	return ReadDirEntries(dir, m.ShowHidden, m.SortKey, m.SortAsc, status)
}

// setListing installs a fresh listing of CurrentDir. Git badges are refreshed
// asynchronously: `git status` can take seconds in a large repository and
// must not stall navigation.
func (m *Model) setListing(entries []FileEntry) {
	m.DiskFree = GetDiskFreeSpace(m.CurrentDir)
	m.gitSeq++
	m.gitWant = true
	m.allEntries = entries
	m.applyFilter()
}

// chdir moves to dir, staying put (with an error message) when it cannot be
// read, and resets per-directory state such as the name filter. The listing
// read to validate dir is the one displayed: the directory is read once.
func (m *Model) chdir(dir string) bool {
	entries, err := m.readDir(dir)
	if err != nil {
		m.setStatus(fmt.Sprintf("❌ 이동 실패: %v", err), 3*time.Second)
		return false
	}
	m.CurrentDir = dir
	m.Cursor = 0
	m.ScrollOffset = 0
	m.FilterQuery = ""
	m.Searching = false
	m.SearchInput.Reset()
	m.setListing(entries)
	return true
}

// goParent moves up one level and places the cursor on the directory we
// came from.
func (m *Model) goParent() {
	parent := filepath.Dir(m.CurrentDir)
	if parent == m.CurrentDir {
		return
	}
	oldName := filepath.Base(m.CurrentDir)
	if m.chdir(parent) {
		m.selectName(oldName)
	}
}

// selectName puts the cursor on the entry called name, if present.
func (m *Model) selectName(name string) {
	for i, e := range m.Entries {
		if e.Name == name {
			m.Cursor = i
			break
		}
	}
	m.AdjustScroll()
	m.UpdatePreview()
}

// applyGitStatus stamps a freshly computed git status map onto the listing.
func (m *Model) applyGitStatus(status map[string]string) {
	for i := range m.allEntries {
		m.allEntries[i].GitStatus = status[m.allEntries[i].Name]
	}
	for i := range m.Entries {
		if m.Entries[i].Name != ".." {
			m.Entries[i].GitStatus = status[m.Entries[i].Name]
		}
	}
}

func (m *Model) toggleMark(e FileEntry) {
	if _, ok := m.Marked[e.Path]; ok {
		delete(m.Marked, e.Path)
		return
	}
	size := e.Size
	if e.IsDir {
		size = 0
	}
	m.Marked[e.Path] = size
}

func (m *Model) clearMarks() { m.Marked = make(map[string]int64) }

// targets returns the marked paths, or the highlighted entry when nothing is
// marked. ".." is never a target.
func (m *Model) targets() []string {
	targets := make([]string, 0, len(m.Marked))
	for p := range m.Marked {
		targets = append(targets, p)
	}
	if len(targets) == 0 {
		if e := m.cursorEntry(); e != nil && e.Name != ".." {
			targets = append(targets, e.Path)
		}
	}
	sort.Strings(targets)
	return targets
}

// cursorEntry returns the highlighted entry, or nil when the list is empty.
func (m *Model) cursorEntry() *FileEntry {
	if m.Cursor < 0 || m.Cursor >= len(m.Entries) {
		return nil
	}
	return &m.Entries[m.Cursor]
}

// applyFilter updates the visible entries without touching the filesystem.
func (m *Model) applyFilter() {
	var filtered []FileEntry
	if m.FilterQuery != "" {
		q := strings.ToLower(m.FilterQuery)
		for _, e := range m.allEntries {
			if strings.Contains(e.lowerName, q) {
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
			Name:    "..",
			Display: "..",
			Path:    parent,
			IsDir:   true,
			Ext:     "",
			Icon:    "📁 ",
			Mode:    0755,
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

// previewGeometry is the line/column budget of the preview body.
func (m *Model) previewGeometry() (maxLines, maxWidth int) {
	return max(4, m.Height-6), max(10, int(float64(m.Width)*0.45)-4)
}

// UpdatePreview shows the highlighted entry's preview. Cached previews are
// shown at once; anything else is generated off the event loop (syntax
// highlighting costs milliseconds per file, an archive listing seconds, and a
// slow disk arbitrarily long), so a key press never waits for it. Until the
// result arrives the previous body stays up instead of flashing a placeholder.
func (m *Model) UpdatePreview() {
	m.previewWant = nil
	entry := m.cursorEntry()
	if !m.ShowPreview || entry == nil {
		m.PreviewContent = ""
		return
	}
	maxLines, maxWidth := m.previewGeometry()
	m.previewSeq++
	key := fmt.Sprintf("%s:%d:%d:%d:%d", entry.Path, entry.Size, entry.ModTime.UnixNano(), maxLines, maxWidth)
	if preview, ok := m.previewCache[key]; ok {
		m.PreviewContent = preview
		return
	}
	if !entry.IsDir && canListArchive(entry.Name) {
		m.PreviewContent = "📦 압축 파일 목록을 읽는 중..."
	}
	m.previewWant = &previewRequest{seq: m.previewSeq, key: key, entry: *entry, maxLines: maxLines, maxWidth: maxWidth}
}

func (m *Model) storePreviewCache(key, preview string) {
	if m.previewCache == nil || len(m.previewCache) >= 128 {
		m.previewCache = make(map[string]string)
	}
	m.previewCache[key] = preview
}

// terminalDimensions returns the usable content size inside the right panel.
// It intentionally matches the preview panel's border and header geometry.
func (m *Model) terminalDimensions() (width, height int, ok bool) {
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

func (m *Model) startTerminal() tea.Cmd {
	width, height, ok := m.terminalDimensions()
	if !ok {
		m.setStatus("⚠️ 우측 터미널은 가로 96칸 이상의 화면에서 사용할 수 있습니다.", 3*time.Second)
		return nil
	}
	if m.Terminal == nil {
		m.Terminal = NewTerminalManager()
	}
	m.RightPanel = RightPanelTerminal
	m.ShowPreview = true // the right pane is only drawn while it is enabled
	m.Focus = FocusTerminal
	m.setStatus(fmt.Sprintf("⌨️ 터미널 시작: %s", displayPath(m.CurrentDir)), 2*time.Second)
	return m.Terminal.StartShell(m.CurrentDir, width, height)
}
