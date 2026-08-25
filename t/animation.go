package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// renderTFrame renders one frame of the T-wireframe animation as a slice of
// pre-styled row strings, ported from the Python draw_t()/style_map. Unlike
// the curses original (which addresses the screen cell-by-cell at an
// absolute top/left), this returns just the art block; the caller composes
// it into the layout (centering, joining next to the HUD, etc.) the way
// every other block in this UI is composed, via lipgloss.
func renderTFrame(frameIdx int, theme Theme) []string {
	if len(TFrames) == 0 {
		return nil
	}
	frame := TFrames[frameIdx%len(TFrames)]
	styleOf := func(code int) lipgloss.Style {
		switch code {
		case 1:
			return theme.TFrameAccent
		case 3:
			return theme.TFrameActive
		case 4:
			return theme.TFrameWarning
		case 5:
			return theme.TFrameDanger
		case 6:
			return theme.TFrameSpecial
		default:
			return theme.TFrameDim
		}
	}

	rows := make([]string, len(frame.Rows))
	for i, line := range frame.Rows {
		runes := []rune(line)
		styles := frame.Styles[i]
		var b strings.Builder
		idx := 0
		for idx < len(runes) {
			if runes[idx] == ' ' {
				b.WriteRune(' ')
				idx++
				continue
			}
			code := 0
			if idx < len(styles) {
				code = styles[idx]
			}
			start := idx
			for idx < len(runes) && runes[idx] != ' ' && idx < len(styles) && styles[idx] == code {
				idx++
			}
			b.WriteString(styleOf(code).Render(string(runes[start:idx])))
		}
		rows[i] = b.String()
	}
	return rows
}

// tFrameWidth returns the display-cell width of a frame's widest row —
// mirrors Python's `art_width = max(cell_width(line) for line in art)`,
// used to center the block horizontally.
func tFrameWidth(frameIdx int) int {
	if len(TFrames) == 0 {
		return 0
	}
	frame := TFrames[frameIdx%len(TFrames)]
	w := 0
	for _, line := range frame.Rows {
		if lw := runewidth.StringWidth(line); lw > w {
			w = lw
		}
	}
	return w
}
