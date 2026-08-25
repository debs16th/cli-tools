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

	// Captured before the Bubble Tea program takes over the terminal —
	// mirrors Python's `client = current_client()` call before
	// curses.wrapper(picker), needed after teardown to decide between
	// switch-client (already inside tmux) and attach-session (fresh
	// terminal).
	client, insideTmux := CurrentClient()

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
