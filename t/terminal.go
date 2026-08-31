package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/cellbuf"
	"github.com/creack/pty"
)

type ptyDataMsg struct {
	target string
	data   []byte
	err    error
}

// terminalConnectedMsg returns the first asynchronous read command only
// after the PTY has been started. Starting tmux must never block Bubble Tea's
// event loop (notably when a tmux server is slow or unavailable).
type terminalConnectedMsg struct {
	readCmd tea.Cmd
}

type TerminalManager struct {
	mu        sync.Mutex
	target    string
	ptmx      *os.File
	cmd       *exec.Cmd
	screen    *cellbuf.Screen
	sw        *cellbuf.ScreenWriter
	outBuf    bytes.Buffer
	width     int
	height    int
	connected bool
	lastError string
}

func NewTerminalManager() *TerminalManager {
	return &TerminalManager{}
}

func (tm *TerminalManager) Target() string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.target
}

func (tm *TerminalManager) IsConnected() bool {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.connected
}

func (tm *TerminalManager) Close() {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if tm.ptmx != nil {
		_ = tm.ptmx.Close()
		tm.ptmx = nil
	}
	if tm.cmd != nil && tm.cmd.Process != nil {
		_ = tm.cmd.Process.Kill()
		tm.cmd = nil
	}
	tm.connected = false
}

func (tm *TerminalManager) Resize(w, h int) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	tm.width = w
	tm.height = h
	if tm.screen != nil {
		tm.screen.Resize(w, h)
	}
	if tm.ptmx != nil {
		_ = pty.Setsize(tm.ptmx, &pty.Winsize{Rows: uint16(h), Cols: uint16(w)})
	}
}

func (tm *TerminalManager) Connect(target string, w, h int) tea.Cmd {
	tm.Close()

	if target == "" {
		return nil
	}

	if w < 5 {
		w = 5
	}
	if h < 3 {
		h = 3
	}
	// Ensure session exists or create it via tmux attach/new
	args := []string{"new-session", "-A", "-s", target}
	cmd := exec.Command("tmux", args...)

	// Clean TMUX environment variables to prevent nested session warnings/conflicts
	env := os.Environ()
	cleanEnv := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "TMUX=") && !strings.HasPrefix(kv, "TMUX_PANE=") {
			cleanEnv = append(cleanEnv, kv)
		}
	}
	cmd.Env = cleanEnv

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(h), Cols: uint16(w)})
	if err != nil {
		tm.mu.Lock()
		tm.lastError = fmt.Sprintf("터미널 시작 실패: %v", err)
		tm.connected = false
		tm.mu.Unlock()
		return nil
	}

	// Starting tmux can take noticeably longer than a render frame. Keep the
	// manager lock out of that work so the list/preview never appears frozen.
	tm.mu.Lock()
	tm.target = target
	tm.width = w
	tm.height = h
	tm.ptmx = ptmx
	tm.cmd = cmd
	tm.connected = true
	tm.outBuf.Reset()

	tm.screen = cellbuf.NewScreen(&tm.outBuf, w, h, nil)
	tm.sw = cellbuf.NewScreenWriter(tm.screen)
	tm.mu.Unlock()
	return tm.ReadCmd()
}

// ConnectCmd moves the potentially blocking PTY/tmux startup off the UI
// update path. The model receives terminalConnectedMsg and begins reading
// output on the next event-loop turn.
func (tm *TerminalManager) ConnectCmd(target string, w, h int) tea.Cmd {
	return func() tea.Msg {
		return terminalConnectedMsg{readCmd: tm.Connect(target, w, h)}
	}
}

func (tm *TerminalManager) ReadCmd() tea.Cmd {
	tm.mu.Lock()
	ptmx := tm.ptmx
	target := tm.target
	tm.mu.Unlock()

	if ptmx == nil {
		return nil
	}

	return func() tea.Msg {
		buf := make([]byte, 4096)
		n, err := ptmx.Read(buf)
		if err != nil {
			return ptyDataMsg{target: target, err: err}
		}
		data := make([]byte, n)
		copy(data, buf[:n])
		return ptyDataMsg{target: target, data: data}
	}
}

func (tm *TerminalManager) ProcessData(msg ptyDataMsg) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if msg.target != tm.target || tm.sw == nil {
		return
	}
	if len(msg.data) > 0 {
		_, _ = tm.sw.Write(msg.data)
	}
	if msg.err != nil {
		tm.connected = false
		if msg.err != io.EOF {
			tm.lastError = msg.err.Error()
		}
	}
}

func (tm *TerminalManager) WriteKey(msg tea.KeyMsg) {
	tm.mu.Lock()
	ptmx := tm.ptmx
	tm.mu.Unlock()

	if ptmx == nil {
		return
	}

	if len(msg.Runes) > 0 && msg.Type == tea.KeyRunes {
		_, _ = ptmx.Write([]byte(string(msg.Runes)))
		return
	}

	switch msg.Type {
	case tea.KeyEnter:
		_, _ = ptmx.Write([]byte("\r"))
	case tea.KeyTab:
		_, _ = ptmx.Write([]byte("\t"))
	case tea.KeyBackspace:
		_, _ = ptmx.Write([]byte{0x7f})
	case tea.KeyEscape:
		_, _ = ptmx.Write([]byte{0x1b})
	case tea.KeyUp:
		_, _ = ptmx.Write([]byte("\x1b[A"))
	case tea.KeyDown:
		_, _ = ptmx.Write([]byte("\x1b[B"))
	case tea.KeyRight:
		_, _ = ptmx.Write([]byte("\x1b[C"))
	case tea.KeyLeft:
		_, _ = ptmx.Write([]byte("\x1b[D"))
	case tea.KeySpace:
		_, _ = ptmx.Write([]byte(" "))
	case tea.KeyCtrlC:
		_, _ = ptmx.Write([]byte{0x03})
	case tea.KeyCtrlD:
		_, _ = ptmx.Write([]byte{0x04})
	case tea.KeyCtrlZ:
		_, _ = ptmx.Write([]byte{0x1a})
	case tea.KeyCtrlL:
		_, _ = ptmx.Write([]byte{0x0c})
	default:
		s := msg.String()
		if len(s) > 0 {
			_, _ = ptmx.Write([]byte(s))
		}
	}
}

func (tm *TerminalManager) Render(w, h int) string {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	if !tm.connected || tm.screen == nil {
		if tm.lastError != "" {
			return fmt.Sprintf("❌ 터미널 연결 오류:\n%s", tm.lastError)
		}
		return "🖥 Tmux 터미널에 연결되지 않았습니다.\n\n왼쪽 목록에서 항목을 선택한 후 Enter를 누르면\n이 영역에서 바로 tmux를 입력할 수 있습니다.\n\n• Ctrl+← / Ctrl+→ 또는 클릭 : 포커스 이동\n• Enter : 연결 후 입력"
	}

	return cellbuf.Render(tm.screen)
}
