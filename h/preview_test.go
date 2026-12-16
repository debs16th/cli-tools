package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func previewModel(t *testing.T) Model {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("package "+strings.TrimSuffix(n, ".go")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := InitialModel(dir, "")
	m.update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return m
}

// runPreview executes the queued preview request like Bubble Tea would.
func runPreview(t *testing.T, m *Model) previewMsg {
	t.Helper()
	cmds := m.pendingCmds()
	for _, c := range cmds {
		if msg, ok := c().(previewMsg); ok {
			return msg
		}
	}
	t.Fatal("no preview command was queued")
	return previewMsg{}
}

func TestPreviewIsGeneratedOffTheKeyPath(t *testing.T) {
	m := previewModel(t)
	m.selectName("a.go")
	first := runPreview(t, &m)
	m.update(first)
	if !strings.Contains(ansiStyleRE.ReplaceAllString(m.PreviewContent, ""), "package a") {
		t.Fatalf("preview of a.go not applied: %q", m.PreviewContent)
	}

	// Moving on queues work but keeps the previous body instead of
	// blocking on (or flashing) the new one.
	m.update(tea.KeyMsg{Type: tea.KeyDown})
	if m.previewWant == nil {
		t.Fatal("cursor move must queue a background preview")
	}
	if m.PreviewContent != first.content {
		t.Fatal("previous preview should stay up until the new one arrives")
	}

	// A result for a request the cursor has since left is cached, not shown.
	stale := runPreview(t, &m)
	m.update(tea.KeyMsg{Type: tea.KeyUp})
	m.update(stale)
	if m.PreviewContent != first.content {
		t.Fatal("stale preview result replaced the current one")
	}

	// Returning to a previewed entry is served from the cache, synchronously.
	m.update(tea.KeyMsg{Type: tea.KeyDown})
	if m.previewWant != nil || m.PreviewContent != stale.content {
		t.Fatal("cached preview should be shown without a background request")
	}
}

func TestPreviewNeverOpensFIFO(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("mkfifo unsupported:", err)
	}
	st, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	e := FileEntry{Name: "pipe", Display: "pipe", Path: p, Mode: st.Mode()}
	done := make(chan string, 1)
	go func() { done <- GeneratePreview(&e, 10, 40) }()
	select {
	case out := <-done:
		if !strings.Contains(out, "특수 파일") {
			t.Fatalf("unexpected FIFO preview: %q", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("GeneratePreview blocked opening a FIFO")
	}
}
