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

// ptyDataMsg carries one non-blocking read from the embedded shell back into
// Bubble Tea's event loop. generation prevents output from an old shell from
// being painted after a restart.
type ptyDataMsg struct {
	generation uint64
	data       []byte
	err        error
}

// TerminalManager owns an interactive shell and its ANSI screen buffer. It is
// deliberately independent of the file manager so navigation never blocks on
// a running command in the right pane.
type TerminalManager struct {
	mu         sync.Mutex
	ptmx       *os.File
	cmd        *exec.Cmd
	screen     *cellbuf.Screen
	writer     *cellbuf.ScreenWriter
	output     bytes.Buffer
	width      int
	height     int
	connected  bool
	lastError  string
	generation uint64
}

func NewTerminalManager() *TerminalManager { return &TerminalManager{} }

func (tm *TerminalManager) IsConnected() bool {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.connected
}

func (tm *TerminalManager) Close() {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.generation++
	if tm.ptmx != nil {
		_ = tm.ptmx.Close()
		tm.ptmx = nil
	}
	if tm.cmd != nil && tm.cmd.Process != nil {
		_ = tm.cmd.Process.Kill()
		reap(tm.cmd)
	}
	tm.cmd = nil
	tm.connected = false
}

// reap collects the shell's exit status in the background so a closed or
// exited shell never lingers as a zombie process.
func reap(cmd *exec.Cmd) {
	go func() { _ = cmd.Wait() }()
}

func (tm *TerminalManager) Resize(width, height int) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	tm.width, tm.height = width, height
	if tm.screen != nil {
		tm.screen.Resize(width, height)
	}
	if tm.ptmx != nil {
		_ = pty.Setsize(tm.ptmx, &pty.Winsize{Rows: uint16(height), Cols: uint16(width)})
	}
}

// StartShell launches the user's normal shell in dir. The shell remains alive
// while the file manager navigates to other directories; restart it explicitly
// with Ctrl+T when a new working directory is wanted.
func (tm *TerminalManager) StartShell(dir string, width, height int) tea.Cmd {
	tm.Close()
	if width < 5 {
		width = 5
	}
	if height < 3 {
		height = 3
	}

	shell := strings.TrimSpace(os.Getenv("SHELL"))
	if shell == "" {
		shell = "sh"
	}
	cmd := exec.Command(shell)
	cmd.Dir = dir

	tm.mu.Lock()
	tm.width, tm.height = width, height
	tm.output.Reset()
	tm.lastError = ""
	tm.generation++
	generation := tm.generation

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(height), Cols: uint16(width)})
	if err != nil {
		tm.lastError = fmt.Sprintf("셸을 시작할 수 없습니다: %v", err)
		tm.connected = false
		tm.mu.Unlock()
		return nil
	}
	tm.ptmx, tm.cmd = ptmx, cmd
	tm.connected = true
	tm.screen = cellbuf.NewScreen(&tm.output, width, height, nil)
	tm.writer = cellbuf.NewScreenWriter(tm.screen)
	tm.mu.Unlock()
	return tm.readCmd(generation)
}

func (tm *TerminalManager) ReadCmd() tea.Cmd {
	tm.mu.Lock()
	generation := tm.generation
	tm.mu.Unlock()
	return tm.readCmd(generation)
}

func (tm *TerminalManager) readCmd(generation uint64) tea.Cmd {
	tm.mu.Lock()
	ptmx := tm.ptmx
	connected := tm.connected
	tm.mu.Unlock()
	if ptmx == nil || !connected {
		return nil
	}
	return func() tea.Msg {
		buf := make([]byte, 4096)
		n, err := ptmx.Read(buf)
		data := append([]byte(nil), buf[:n]...)
		return ptyDataMsg{generation: generation, data: data, err: err}
	}
}

func (tm *TerminalManager) ProcessData(msg ptyDataMsg) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if msg.generation != tm.generation || tm.writer == nil {
		return
	}
	if len(msg.data) > 0 {
		_, _ = tm.writer.Write(msg.data)
	}
	if msg.err != nil {
		tm.connected = false
		if tm.ptmx != nil {
			_ = tm.ptmx.Close()
			tm.ptmx = nil
		}
		if tm.cmd != nil {
			reap(tm.cmd)
			tm.cmd = nil
		}
		if msg.err != io.EOF {
			tm.lastError = msg.err.Error()
		}
	}
}

// terminalKeySeqs maps named keys to the bytes a VT-style terminal sends.
var terminalKeySeqs = map[string]string{
	"enter": "\r", "tab": "\t", "shift+tab": "\x1b[Z", "backspace": "\x7f", "delete": "\x1b[3~",
	"esc": "\x1b", "up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
	"home": "\x1b[H", "end": "\x1b[F", "pgup": "\x1b[5~", "pgdown": "\x1b[6~", "insert": "\x1b[2~",
	" ": " ", "f1": "\x1bOP", "f2": "\x1bOQ", "f3": "\x1bOR", "f4": "\x1bOS",
	"f5": "\x1b[15~", "f6": "\x1b[17~", "f7": "\x1b[18~", "f8": "\x1b[19~",
	"f9": "\x1b[20~", "f10": "\x1b[21~", "f11": "\x1b[23~", "f12": "\x1b[24~",
}

// keyBytes converts a Bubble Tea key event into the byte sequence a shell
// expects. Returns nil for keys that have no terminal encoding.
func keyBytes(msg tea.KeyMsg) []byte {
	prefix := ""
	if msg.Alt {
		prefix = "\x1b"
	}
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 0 {
		return []byte(prefix + string(msg.Runes))
	}
	if value, ok := terminalKeySeqs[strings.TrimPrefix(msg.String(), "alt+")]; ok {
		return []byte(prefix + value)
	}
	// Bubble Tea's control-key types are the ASCII control codes themselves
	// (KeyCtrlA == 0x01 ... KeyCtrlUnderscore == 0x1f), so every Ctrl+key
	// the user's shell or editor binds is forwarded, not just a fixed list.
	if msg.Type >= 0 && msg.Type < 0x20 {
		return []byte(prefix + string(rune(msg.Type)))
	}
	return nil
}

func (tm *TerminalManager) WriteKey(msg tea.KeyMsg) {
	tm.mu.Lock()
	ptmx := tm.ptmx
	tm.mu.Unlock()
	if ptmx == nil {
		return
	}
	if b := keyBytes(msg); len(b) > 0 {
		_, _ = ptmx.Write(b)
	}
}

func (tm *TerminalManager) Render(width, height int) string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if !tm.connected || tm.screen == nil {
		if tm.lastError != "" {
			return "❌ 터미널 오류\n\n" + tm.lastError + "\n\nCtrl+T로 다시 시작하세요."
		}
		return "터미널이 아직 시작되지 않았습니다.\n\nCtrl+T를 눌러 현재 폴더에서 셸을 여세요."
	}
	return cellbuf.Render(tm.screen)
}
