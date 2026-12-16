package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// benchFixture builds a directory with many small files and some Go sources
// (copies of this package's model.go) to exercise listing, preview and
// rendering at a realistic scale.
func benchFixture(b *testing.B) string {
	b.Helper()
	dir := b.TempDir()
	src, err := os.ReadFile("model.go")
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 2000; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), nil, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	for i := 0; i < 100; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("code%d.go", i)), src, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	return dir
}

func benchModel(b *testing.B) Model {
	m := InitialModel(benchFixture(b), "")
	m.update(tea.WindowSizeMsg{Width: 200, Height: 60})
	return m
}

func BenchmarkReadDir(b *testing.B) {
	dir := benchFixture(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ReadDirEntries(dir, false, "name", true, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkKeyDown is the cost of one cursor move on the event loop. The
// preview itself is generated in a background command, not here.
func BenchmarkKeyDown(b *testing.B) {
	m := benchModel(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Cursor = i % 100
		m.update(tea.KeyMsg{Type: tea.KeyDown})
		m.pendingCmds()
	}
}

func BenchmarkPreviewGo(b *testing.B) {
	m := benchModel(b)
	m.selectName("code1.go")
	e := *m.cursorEntry()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GeneratePreview(&e, 54, 86)
	}
}

func BenchmarkView(b *testing.B) {
	m := benchModel(b)
	m.selectName("code1.go")
	e := *m.cursorEntry()
	m.PreviewContent = GeneratePreview(&e, 54, 86)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}
