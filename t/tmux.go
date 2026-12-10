package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// errString mirrors h/external.go's errString — a plain string that
// satisfies error, used for typed "command not found" / validation errors
// without needing a bespoke error type per failure.
type errString string

func (e errString) Error() string { return string(e) }

const tmuxSep = "\t"

// tmuxRun shells out to `tmux <args...>`, capturing stdout/stderr
// separately and never panicking — mirrors the Python tmux() helper
// (subprocess.run(check=False)) plus h's exec.LookPath-first convention.
func tmuxRun(args ...string) (stdout string, stderr string, ok bool) {
	tmux, err := tmuxPath()
	if err != nil {
		return "", "tmux 명령을 찾을 수 없습니다.", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tmux, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err == nil
}

// tmuxPath resolves the tmux binary once; every list refresh, preview and
// action runs tmux, and a PATH scan per call is wasted work.
var tmuxPath = sync.OnceValues(func() (string, error) { return exec.LookPath("tmux") })

// tmuxExecInherit runs `tmux <args...>` with stdin/stdout/stderr connected
// directly to the real terminal instead of captured into buffers. This is
// required for the handful of tmux commands that take over the controlling
// terminal themselves (attach-session, switch-client) — running them
// through tmuxRun's buffered pipes makes tmux fail with "open terminal
// failed: not a terminal" because, from tmux's point of view, its stdout
// is a pipe rather than a tty. Only used for the one final command main.go
// runs after the Bubble Tea program has already restored the terminal.
func tmuxExecInherit(args ...string) error {
	tmux, err := tmuxPath()
	if err != nil {
		return errString("tmux 명령을 찾을 수 없습니다.")
	}
	cmd := exec.Command(tmux, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// tmuxErrMsg ports Python's error(result): prefer the last non-empty line
// of stderr, falling back to stdout, falling back to a generic message.
func tmuxErrMsg(stdout, stderr string) string {
	text := strings.TrimSpace(stderr)
	if text == "" {
		text = strings.TrimSpace(stdout)
	}
	if text == "" {
		return "tmux 명령에 실패했습니다."
	}
	lines := strings.Split(text, "\n")
	return lines[len(lines)-1]
}

// tmuxAction ports Python's action(): run a mutating tmux command and
// format a ✅/❌ status message from the result. This is the same
// call-with-args-return-status-string shape used at nearly every mutating
// keybinding in the original picker(), kept identical here so each key
// handler in model.go reads as a 1:1 translation of the Python source.
func tmuxAction(success string, args ...string) string {
	stdout, stderr, ok := tmuxRun(args...)
	if ok {
		return "✅  " + success
	}
	return "❌  " + tmuxErrMsg(stdout, stderr)
}

// tmuxQuery ports Python's query(): run a list-* command with a `-F`
// tab-joined format string, split each line on the separator, and treat
// "no server running" as an empty (not erroring) result.
func tmuxQuery(command []string, formats []string) ([][]string, error) {
	args := append(append([]string{}, command...), "-F", strings.Join(formats, tmuxSep))
	stdout, stderr, ok := tmuxRun(args...)
	if !ok {
		msg := tmuxErrMsg(stdout, stderr)
		if strings.Contains(strings.ToLower(msg), "no server running") {
			return nil, nil
		}
		return nil, errString(msg)
	}
	var parsed [][]string
	for _, line := range strings.Split(stdout, "\n") {
		if line == "" {
			continue
		}
		parsed = append(parsed, strings.Split(line, tmuxSep))
	}
	for _, values := range parsed {
		if len(values) != len(formats) {
			return nil, errString("tmux 목록 형식을 해석하지 못했습니다. 화면을 새로고침해 주세요.")
		}
	}
	return parsed, nil
}

func atoiSafe(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// ── Query operations ────────────────────────────────────────────────

func ListSessions() ([]Item, error) {
	rows, err := tmuxQuery([]string{"list-sessions"}, []string{
		"#{session_name}", "#{session_windows}", "#{session_attached}",
		"#{session_created}", "#{session_activity}", "#{session_path}",
	})
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, v := range rows {
		items = append(items, Item{Kind: "sessions", Key: v[0], Name: v[0], Active: atoiSafe(v[2]) > 0, Fields: v[1:]})
	}
	return items, nil
}

func ListWindows(session string) ([]Item, error) {
	rows, err := tmuxQuery([]string{"list-windows", "-t", session}, []string{
		"#{window_index}", "#{window_name}", "#{window_panes}", "#{window_active}",
		"#{pane_current_command}", "#{pane_current_path}",
	})
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, v := range rows {
		fields := append([]string{v[2]}, v[4:]...)
		items = append(items, Item{Kind: "windows", Key: v[0], Name: v[1], Active: v[3] == "1", Fields: fields})
	}
	return items, nil
}

func ListPanes(sessionWindow string) ([]Item, error) {
	rows, err := tmuxQuery([]string{"list-panes", "-t", sessionWindow}, []string{
		"#{pane_id}", "#{pane_index}", "#{pane_title}", "#{pane_active}",
		"#{window_zoomed_flag}", "#{pane_width}", "#{pane_height}",
		"#{pane_current_command}", "#{pane_current_path}", "#{pane_pid}",
	})
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, v := range rows {
		name := v[2]
		if name == "" {
			name = v[7]
		}
		fields := append([]string{v[1]}, v[4:]...)
		items = append(items, Item{Kind: "panes", Key: v[0], Name: name, Active: v[3] == "1", Fields: fields})
	}
	return items, nil
}

func ListClients() ([]Item, error) {
	rows, err := tmuxQuery([]string{"list-clients"}, []string{
		"#{client_name}", "#{session_name}", "#{client_width}", "#{client_height}",
		"#{client_created}", "#{client_activity}", "#{client_tty}",
	})
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, v := range rows {
		items = append(items, Item{Kind: "clients", Key: v[0], Name: v[0], Active: true, Fields: v[1:]})
	}
	return items, nil
}

// LoadItems ports Python's load_items() dispatcher.
func LoadItems(view, session, window string) ([]Item, error) {
	switch view {
	case "workspaces":
		return ScanWorkspaces(), nil
	case "sessions":
		return ListSessions()
	case "windows":
		return ListWindows(session)
	case "panes":
		return ListPanes(session + ":" + window)
	default:
		return ListClients()
	}
}

func CapturePane(target string) (string, error) {
	stdout, stderr, ok := tmuxRun("capture-pane", "-p", "-t", target)
	if !ok {
		return "", errString(tmuxErrMsg(stdout, stderr))
	}
	return stdout, nil
}

// CurrentClient ports Python's current_client(): only meaningful when
// already running inside tmux ($TMUX set).
func CurrentClient() (string, bool) {
	if os.Getenv("TMUX") == "" {
		return "", false
	}
	stdout, _, ok := tmuxRun("display-message", "-p", "#{client_name}")
	if !ok {
		return "", false
	}
	return strings.TrimSpace(stdout), true
}

// CurrentSession returns the current tmux session name if running inside tmux.
func CurrentSession() (string, bool) {
	if os.Getenv("TMUX") == "" {
		return "", false
	}
	stdout, _, ok := tmuxRun("display-message", "-p", "#{session_name}")
	if !ok {
		return "", false
	}
	return strings.TrimSpace(stdout), true
}

func HasSession(name string) bool {
	_, _, ok := tmuxRun("has-session", "-t", "="+name)
	return ok
}

func ServerInfo() (string, error) {
	stdout, stderr, ok := tmuxRun("info")
	if !ok {
		return "", errString(tmuxErrMsg(stdout, stderr))
	}
	return stdout, nil
}

// ── Helpers with extra logic beyond a single command ──────────────────

// SessionNameError ports Python's session_name_error(). original == ""
// means "no original name" (i.e. this is a brand-new session, not a
// rename), matching the Python default of None — a session can never
// legitimately be named "" so this sentinel is safe.
func SessionNameError(name, original string) string {
	if msg := sessionNameSyntaxError(name); msg != "" {
		return msg
	}
	if name != original && HasSession(name) {
		return fmt.Sprintf("'%s' 세션이 이미 있습니다.", name)
	}
	return ""
}

// sessionNameSyntaxError validates a session name without asking tmux.
func sessionNameSyntaxError(name string) string {
	if name == "" {
		return "세션 이름을 입력해 주세요."
	}
	if strings.ContainsAny(name, ".:") {
		return "세션 이름에는 마침표(.)와 콜론(:)을 사용할 수 없습니다."
	}
	if strings.HasPrefix(name, "-") || strings.HasPrefix(name, "=") {
		return "세션 이름은 '-' 또는 '='로 시작할 수 없습니다."
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "세션 이름에 제어 문자를 사용할 수 없습니다."
		}
	}
	return ""
}

// SeparateWindow ports Python's separate_window(): move a window into a
// brand-new session, rolling the placeholder session back on failure.
func SeparateWindow(source, name string) string {
	if msg := SessionNameError(name, ""); msg != "" {
		return "⚠️  " + msg
	}
	stdout, stderr, ok := tmuxRun("new-session", "-d", "-P", "-F", "#{window_id}", "-s", name)
	if !ok {
		return "❌  " + tmuxErrMsg(stdout, stderr)
	}
	placeholder := strings.TrimSpace(stdout)
	_, moveStderr, moveOK := tmuxRun("move-window", "-s", source, "-t", name+":")
	if !moveOK {
		tmuxRun("kill-session", "-t", "="+name)
		return "❌  " + tmuxErrMsg("", moveStderr)
	}
	tmuxRun("kill-window", "-t", placeholder)
	return fmt.Sprintf("✅  '%s' 세션으로 창을 분리했습니다.", name)
}

// ToggleOption ports Python's toggle(): read a global tmux option, flip
// on/off, write it back.
func ToggleOption(option string) string {
	stdout, stderr, ok := tmuxRun("show-options", "-gv", option)
	if !ok {
		return "❌  " + tmuxErrMsg(stdout, stderr)
	}
	value := "on"
	if strings.TrimSpace(stdout) == "on" {
		value = "off"
	}
	return tmuxAction(fmt.Sprintf("%s: %s", option, value), "set-option", "-g", option, value)
}

// CopyPane ports Python's copy_pane(): capture-pane into the tmux paste
// buffer (always), then best-effort into the OS clipboard via whichever of
// wl-copy/xclip/xsel/pbcopy is installed.
func CopyPane(pane string) string {
	stdout, stderr, ok := tmuxRun("capture-pane", "-p", "-t", pane)
	if !ok {
		return "❌  " + tmuxErrMsg(stdout, stderr)
	}
	tmuxRun("set-buffer", "--", stdout)
	for _, cmdArgs := range [][]string{
		{"wl-copy"},
		{"xclip", "-selection", "clipboard"},
		{"xsel", "--clipboard", "--input"},
		{"pbcopy"},
	} {
		if _, err := exec.LookPath(cmdArgs[0]); err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		c := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...)
		c.Stdin = strings.NewReader(stdout)
		err := c.Run()
		cancel()
		if err == nil {
			return "✅  시스템 클립보드와 tmux 버퍼에 복사했습니다."
		}
	}
	return "✅  tmux 버퍼에 복사했습니다."
}
