// Command t is a keyboard-first tmux workspace manager, Go/Bubble Tea port
// of the original tmux-session-picker.py, with a persistent left sidebar
// (Sessions/Workspaces/Windows·Panes/Bookmarks/Recent) replacing the
// original's Tab-only two-view toggle.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-isatty"
)

func main() {
	if !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(os.Stderr, "t: 대화형 터미널에서 실행해 주세요.")
		os.Exit(1)
	}

	// The current client decides, after the UI exits, between switch-client
	// (already inside tmux) and attach-session (fresh terminal). Looking it
	// up is a tmux round trip, so it runs alongside the UI instead of
	// delaying its first frame; it never touches the terminal itself.
	type clientInfo struct {
		name   string
		inside bool
	}
	clientCh := make(chan clientInfo, 1)
	go func() {
		name, inside := CurrentClient()
		clientCh <- clientInfo{name, inside}
	}()

	p := tea.NewProgram(InitialModel(), tea.WithAltScreen(), tea.WithMouseCellMotion())
	finalModel, err := p.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "t: %v\n", err)
		os.Exit(1)
	}

	m, ok := finalModel.(Model)
	if !ok || m.PendingOp == "" {
		return
	}
	ci := <-clientCh
	client, insideTmux := ci.name, ci.inside

	// attach-session and switch-client take over the controlling terminal
	// themselves, so they must inherit the real stdin/stdout/stderr rather
	// than go through tmuxRun's captured pipes (see tmuxExecInherit).
	// detach-client is a pure control message to the server and needs no
	// terminal, so it's fine on the buffered helper.
	if m.PendingOp == "detach" && insideTmux {
		stdout, stderr, success := tmuxRun("detach-client", "-t", client)
		if !success {
			fmt.Fprintf(os.Stderr, "t: tmux 작업에 실패했습니다. %s\n", tmuxErrMsg(stdout, stderr))
			os.Exit(1)
		}
		return
	}

	var attachErr error
	if insideTmux {
		attachErr = tmuxExecInherit("switch-client", "-c", client, "-t", m.PendingTarget)
	} else {
		attachErr = tmuxExecInherit("attach-session", "-t", m.PendingTarget)
	}
	if attachErr != nil {
		fmt.Fprintf(os.Stderr, "t: tmux 작업에 실패했습니다. %v\n", attachErr)
		os.Exit(1)
	}
}
