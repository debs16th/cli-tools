package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type Theme struct {
	Name           string
	HeaderBar      lipgloss.Style
	Breadcrumb     lipgloss.Style
	DiskUsage      lipgloss.Style
	ColumnHeader   lipgloss.Style
	ColumnBorder   lipgloss.Style
	CursorRow      lipgloss.Style
	MarkedRow      lipgloss.Style
	NormalRow      lipgloss.Style
	DirText        lipgloss.Style
	ExecText       lipgloss.Style
	DocText        lipgloss.Style
	DimText        lipgloss.Style
	PreviewBox     lipgloss.Style
	PreviewHeader  lipgloss.Style
	StatusBar      lipgloss.Style
	FKeyNum        lipgloss.Style
	FKeyLabel      lipgloss.Style
	ModalBox       lipgloss.Style
	DangerModalBox lipgloss.Style
	GitModified    lipgloss.Style
	GitUntracked   lipgloss.Style
	GitAdded       lipgloss.Style
	GitDeleted     lipgloss.Style

	// Raw escape sequences of the preview panel, for drawing it without
	// lipgloss measuring every line (see Model.boxed).
	previewBg affix
	borderFg  affix
	fx        rowAffixes
}

// rowAffixes are the per-row styles of the file list as raw escape
// sequences; the list renders a few styled cells per row on every frame.
type rowAffixes struct {
	cursor, marked, dir, exec, doc, dim, border     affix
	gitModified, gitUntracked, gitAdded, gitDeleted affix
}

// affix is the escape-sequence prefix/suffix a simple lipgloss style wraps
// around its text.
type affix struct{ pre, suf string }

func styleAffix(st lipgloss.Style) affix {
	r := st.Render("\x00")
	i := strings.IndexByte(r, 0)
	if i < 0 {
		return affix{}
	}
	return affix{r[:i], r[i+1:]}
}

func (a affix) wrap(s string) string { return a.pre + s + a.suf }

func GetThemeList() []string {
	return []string{"tokyo-night", "catppuccin", "nord", "gruvbox", "dracula", "cyberpunk"}
}

func DefaultTheme() *Theme {
	return GetTheme("tokyo-night")
}

// themeCache holds each palette once: building one renders two dozen
// lipgloss styles, and the theme picker switches on every arrow key. The
// model keeps a *Theme, so copying the model per message stays cheap.
var themeCache = map[string]*Theme{}

// GetTheme returns the (shared, read-only) theme called name.
func GetTheme(name string) *Theme {
	key := strings.ToLower(name)
	if t, ok := themeCache[key]; ok {
		return t
	}
	t := buildTheme(key)
	t.previewBg = styleAffix(lipgloss.NewStyle().Background(t.PreviewBox.GetBackground()))
	t.borderFg = styleAffix(lipgloss.NewStyle().Foreground(t.PreviewBox.GetBorderTopForeground()))
	t.fx = rowAffixes{
		cursor: styleAffix(t.CursorRow), marked: styleAffix(t.MarkedRow),
		dir: styleAffix(t.DirText), exec: styleAffix(t.ExecText), doc: styleAffix(t.DocText),
		dim: styleAffix(t.DimText), border: styleAffix(t.ColumnBorder),
		gitModified: styleAffix(t.GitModified), gitUntracked: styleAffix(t.GitUntracked),
		gitAdded: styleAffix(t.GitAdded), gitDeleted: styleAffix(t.GitDeleted),
	}
	themeCache[key] = &t
	return &t
}

func buildTheme(name string) Theme {
	var (
		cBgDark        lipgloss.Color
		cSurface       lipgloss.Color
		cSurfaceBorder lipgloss.Color
		cBorder        lipgloss.Color
		cMuted         lipgloss.Color
		cText          lipgloss.Color
		cTextBright    lipgloss.Color
		cCursorBg      lipgloss.Color
		cMarkedBg      lipgloss.Color
		cMarkedText    lipgloss.Color
		cBlue          lipgloss.Color
		cCyan          lipgloss.Color
		cMint          lipgloss.Color
		cGreen         lipgloss.Color
		cPurple        lipgloss.Color
		cRed           lipgloss.Color
		cOrange        lipgloss.Color
	)

	switch strings.ToLower(name) {
	case "catppuccin":
		cBgDark = lipgloss.Color("#1e1e2e")
		cSurface = lipgloss.Color("#313244")
		cSurfaceBorder = lipgloss.Color("#45475a")
		cBorder = lipgloss.Color("#585b70")
		cMuted = lipgloss.Color("#7f849c")
		cText = lipgloss.Color("#cdd6f4")
		cTextBright = lipgloss.Color("#ffffff")
		cCursorBg = lipgloss.Color("#45475a")
		cMarkedBg = lipgloss.Color("#585b70")
		cMarkedText = lipgloss.Color("#f9e2af")
		cBlue = lipgloss.Color("#89b4fa")
		cCyan = lipgloss.Color("#89dceb")
		cMint = lipgloss.Color("#94e2d5")
		cGreen = lipgloss.Color("#a6e3a1")
		cPurple = lipgloss.Color("#cba6f7")
		cRed = lipgloss.Color("#f38ba8")
		cOrange = lipgloss.Color("#fab387")

	case "nord":
		cBgDark = lipgloss.Color("#242933")
		cSurface = lipgloss.Color("#2e3440")
		cSurfaceBorder = lipgloss.Color("#3b4252")
		cBorder = lipgloss.Color("#4c566a")
		cMuted = lipgloss.Color("#616e88")
		cText = lipgloss.Color("#eceff4")
		cTextBright = lipgloss.Color("#ffffff")
		cCursorBg = lipgloss.Color("#3b4252")
		cMarkedBg = lipgloss.Color("#434c5e")
		cMarkedText = lipgloss.Color("#ebcb8b")
		cBlue = lipgloss.Color("#81a1c1")
		cCyan = lipgloss.Color("#88c0d0")
		cMint = lipgloss.Color("#8fbcbb")
		cGreen = lipgloss.Color("#a3be8c")
		cPurple = lipgloss.Color("#b48ead")
		cRed = lipgloss.Color("#bf616a")
		cOrange = lipgloss.Color("#d08770")

	case "gruvbox":
		cBgDark = lipgloss.Color("#1d2021")
		cSurface = lipgloss.Color("#282828")
		cSurfaceBorder = lipgloss.Color("#3c3836")
		cBorder = lipgloss.Color("#504945")
		cMuted = lipgloss.Color("#7c6f64")
		cText = lipgloss.Color("#ebdbb2")
		cTextBright = lipgloss.Color("#fbf1c7")
		cCursorBg = lipgloss.Color("#3c3836")
		cMarkedBg = lipgloss.Color("#504945")
		cMarkedText = lipgloss.Color("#fabd2f")
		cBlue = lipgloss.Color("#83a598")
		cCyan = lipgloss.Color("#8ec07c")
		cMint = lipgloss.Color("#b8bb26")
		cGreen = lipgloss.Color("#b8bb26")
		cPurple = lipgloss.Color("#d3869b")
		cRed = lipgloss.Color("#fb4934")
		cOrange = lipgloss.Color("#fe8019")

	case "dracula":
		cBgDark = lipgloss.Color("#21222c")
		cSurface = lipgloss.Color("#282a36")
		cSurfaceBorder = lipgloss.Color("#44475a")
		cBorder = lipgloss.Color("#6272a4")
		cMuted = lipgloss.Color("#95a5a6")
		cText = lipgloss.Color("#f8f8f2")
		cTextBright = lipgloss.Color("#ffffff")
		cCursorBg = lipgloss.Color("#44475a")
		cMarkedBg = lipgloss.Color("#6272a4")
		cMarkedText = lipgloss.Color("#f1fa8c")
		cBlue = lipgloss.Color("#8be9fd")
		cCyan = lipgloss.Color("#8be9fd")
		cMint = lipgloss.Color("#50fa7b")
		cGreen = lipgloss.Color("#50fa7b")
		cPurple = lipgloss.Color("#bd93f9")
		cRed = lipgloss.Color("#ff5555")
		cOrange = lipgloss.Color("#ffb86c")

	case "cyberpunk":
		cBgDark = lipgloss.Color("#080811")
		cSurface = lipgloss.Color("#121124")
		cSurfaceBorder = lipgloss.Color("#2a1e4e")
		cBorder = lipgloss.Color("#ff007f")
		cMuted = lipgloss.Color("#625884")
		cText = lipgloss.Color("#e0f7fa")
		cTextBright = lipgloss.Color("#ffffff")
		cCursorBg = lipgloss.Color("#2c1654")
		cMarkedBg = lipgloss.Color("#4a154b")
		cMarkedText = lipgloss.Color("#ffe600")
		cBlue = lipgloss.Color("#00e5ff")
		cCyan = lipgloss.Color("#00ffff")
		cMint = lipgloss.Color("#00ff9f")
		cGreen = lipgloss.Color("#00ff66")
		cPurple = lipgloss.Color("#d500f9")
		cRed = lipgloss.Color("#ff0055")
		cOrange = lipgloss.Color("#ff9100")

	default: // "tokyo-night"
		name = "tokyo-night"
		cBgDark = lipgloss.Color("#16161e")
		cSurface = lipgloss.Color("#1f2335")
		cSurfaceBorder = lipgloss.Color("#292e42")
		cBorder = lipgloss.Color("#3b4261")
		cMuted = lipgloss.Color("#565f89")
		cText = lipgloss.Color("#c0caf5")
		cTextBright = lipgloss.Color("#ffffff")
		cCursorBg = lipgloss.Color("#283457")
		cMarkedBg = lipgloss.Color("#3b382f")
		cMarkedText = lipgloss.Color("#ffc777")
		cBlue = lipgloss.Color("#7aa2f7")
		cCyan = lipgloss.Color("#7dcfff")
		cMint = lipgloss.Color("#73daca")
		cGreen = lipgloss.Color("#9ece6a")
		cPurple = lipgloss.Color("#bb9af7")
		cRed = lipgloss.Color("#f7768e")
		cOrange = lipgloss.Color("#ff9e3b")
	}

	return Theme{
		Name: name,
		HeaderBar: lipgloss.NewStyle().
			Background(cSurface).
			Foreground(cText).
			Bold(true),

		Breadcrumb: lipgloss.NewStyle().
			Foreground(cCyan).
			Bold(true),

		DiskUsage: lipgloss.NewStyle().
			Foreground(cGreen).
			Bold(true),

		ColumnHeader: lipgloss.NewStyle().
			Background(cSurface).
			Foreground(cBlue).
			Bold(true),

		ColumnBorder: lipgloss.NewStyle().
			Foreground(cBorder),

		CursorRow: lipgloss.NewStyle().
			Background(cCursorBg).
			Foreground(cTextBright).
			Bold(true),

		MarkedRow: lipgloss.NewStyle().
			Background(cMarkedBg).
			Foreground(cMarkedText).
			Bold(true),

		NormalRow: lipgloss.NewStyle().
			Foreground(cText),

		DirText: lipgloss.NewStyle().
			Foreground(cCyan).
			Bold(true),

		ExecText: lipgloss.NewStyle().
			Foreground(cMint).
			Bold(true),

		DocText: lipgloss.NewStyle().
			Foreground(cText),

		DimText: lipgloss.NewStyle().
			Foreground(cMuted),

		PreviewBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cBorder).
			Background(cBgDark),

		PreviewHeader: lipgloss.NewStyle().
			Foreground(cPurple).
			Bold(true),

		StatusBar: lipgloss.NewStyle().
			Background(cSurface).
			Foreground(cText),

		FKeyNum: lipgloss.NewStyle().
			Background(cBorder).
			Foreground(cCyan).
			Bold(true),

		FKeyLabel: lipgloss.NewStyle().
			Background(cSurfaceBorder).
			Foreground(cText),

		ModalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cPurple).
			Background(cBgDark).
			Padding(1, 2),

		DangerModalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cRed).
			Background(cBgDark).
			Padding(1, 2),

		GitModified: lipgloss.NewStyle().
			Background(cSurfaceBorder).
			Foreground(cOrange).
			Bold(true),

		GitUntracked: lipgloss.NewStyle().
			Background(cSurfaceBorder).
			Foreground(cCyan).
			Bold(true),

		GitAdded: lipgloss.NewStyle().
			Background(cSurfaceBorder).
			Foreground(cGreen).
			Bold(true),

		GitDeleted: lipgloss.NewStyle().
			Background(cSurfaceBorder).
			Foreground(cRed).
			Bold(true),
	}
}
