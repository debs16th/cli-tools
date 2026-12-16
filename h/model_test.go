package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

var ansiStyleRE = regexp.MustCompile("\\x1b\\[[0-9;]*m")

func TestViewPreservesTerminalDimensions(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {80, 20}, {96, 24}, {120, 32}} {
		for _, panel := range []RightPanelMode{RightPanelPreview, RightPanelTerminal} {
			m := InitialModel(".", "")
			m.Width, m.Height = size[0], size[1]
			m.RightPanel = panel
			// Variation-selector emoji are where naive width counting and
			// the terminal disagree.
			m.setStatus("⚠️ ℹ️ 상태 메시지", time.Minute)
			view := m.View()
			lines := strings.Split(view, "\n")
			if len(lines) != m.Height {
				t.Errorf("%dx%d panel %d: got %d lines", m.Width, m.Height, panel, len(lines))
			}
			for i, line := range lines {
				if got := ansi.StringWidth(line); got != m.Width {
					t.Errorf("%dx%d panel %d line %d: width=%d", m.Width, m.Height, panel, i, got)
				}
			}
		}
	}
}

func TestTerminalDimensions(t *testing.T) {
	m := InitialModel(".", "")
	m.Width, m.Height = 120, 32
	w, h, ok := m.terminalDimensions()
	if !ok || w < 5 || h < 3 {
		t.Fatalf("unexpected terminal dimensions: %dx%d (available=%v)", w, h, ok)
	}
	m.Width = 95
	if _, _, ok := m.terminalDimensions(); ok {
		t.Fatal("terminal must remain hidden below the wide layout threshold")
	}
}

func TestApplyFilterReusesDirectoryListing(t *testing.T) {
	m := InitialModel(".", "")
	entries := m.allEntries
	m.FilterQuery = "definitely-no-match"
	m.applyFilter()
	if len(m.allEntries) != len(entries) {
		t.Fatal("filter must not replace the cached directory listing")
	}
	if len(m.Entries) != 1 || m.Entries[0].Name != ".." {
		t.Fatalf("expected only parent entry after filtering, got %#v", m.Entries)
	}
}
