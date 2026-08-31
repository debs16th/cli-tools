package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTerminalStartsAndClosesShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	tm := NewTerminalManager()
	cmd := tm.StartShell(t.TempDir(), 80, 20)
	if cmd == nil || !tm.IsConnected() {
		t.Fatal("expected an interactive shell PTY to start")
	}
	tm.Close()
	if tm.IsConnected() {
		t.Fatal("expected shell PTY to close")
	}
}

func TestTerminalAcceptsKeyboardInput(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	tm := NewTerminalManager()
	defer tm.Close()
	cmd := tm.StartShell(t.TempDir(), 80, 20)
	if cmd == nil {
		t.Fatal("expected an interactive shell PTY to start")
	}
	tm.WriteKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("echo H_TERMINAL_INPUT_OK")})
	tm.WriteKey(tea.KeyMsg{Type: tea.KeyEnter})

	for attempts := 0; attempts < 3; attempts++ {
		messages := make(chan tea.Msg, 1)
		go func(read tea.Cmd) { messages <- read() }(cmd)
		select {
		case raw := <-messages:
			msg, ok := raw.(ptyDataMsg)
			if !ok {
				t.Fatalf("unexpected message type %T", raw)
			}
			tm.ProcessData(msg)
			if strings.Contains(string(msg.data), "H_TERMINAL_INPUT_OK") {
				return
			}
			cmd = tm.ReadCmd()
		case <-time.After(2 * time.Second):
			t.Fatal("shell did not return keyboard input")
		}
	}
	t.Fatal("shell output did not include submitted input")
}
