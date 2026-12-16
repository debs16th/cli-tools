package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;]*m")

func strip(s string) string { return ansiRE.ReplaceAllString(s, "") }

func TestViewWidthConsistency(t *testing.T) {
	sizes := [][2]int{{60, 20}, {70, 20}, {78, 14}, {90, 24}, {100, 30}, {120, 35}, {167, 29}, {200, 50}, {45, 10}}
	for _, sz := range sizes {
		m := InitialModel()
		m.Width, m.Height = sz[0], sz[1]
		// Emoji with variation selectors are where naive width counting
		// and the terminal disagree.
		m.Items = []Item{{Kind: "sessions", Name: "ℹ️ 세션 ⚙️", Fields: []string{"1", "0"}}, {Kind: "sessions", Name: "plain"}}
		m.PreviewText = "출력 ⚙️ line\twith tab"
		m.Message = "ℹ️ 메시지"
		out := m.View()
		lines := strings.Split(out, "\n")
		for i, line := range lines {
			w := ansi.StringWidth(line)
			if w != m.Width {
				t.Errorf("size %dx%d line %d width=%d want=%d: %q", sz[0], sz[1], i, w, m.Width, strip(line))
			}
		}
		if len(lines) != m.Height {
			t.Errorf("size %dx%d got %d lines want %d", sz[0], sz[1], len(lines), m.Height)
		}
	}
}
