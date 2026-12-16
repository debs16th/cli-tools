package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func benchT() Model {
	m := InitialModel()
	m.Width, m.Height = 200, 60
	m.loading = false
	for i := 0; i < 30; i++ {
		m.Items = append(m.Items, Item{Kind: "sessions", Key: fmt.Sprint(i), Name: fmt.Sprintf("sess%d", i), Fields: []string{"3", "1", "0", "0", "/tmp"}})
	}
	m.PreviewText = strings.Repeat("some terminal output line with text here\n", 60)
	return m
}

func BenchmarkTView(b *testing.B) {
	m := benchT()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

func BenchmarkTKeyDown(b *testing.B) {
	var mm tea.Model = benchT()
	for i := 0; i < b.N; i++ {
		mm, _ = mm.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
}
